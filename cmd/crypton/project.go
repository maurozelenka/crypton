package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

type symbol struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Line int    `json:"line"`
	Kind string `json:"kind"`
}
type projectIndex struct {
	Files   []string `json:"files"`
	Symbols []symbol `json:"symbols"`
	Partial bool     `json:"partial"`
}
type indexCache struct {
	sync.Mutex
	root string
	at   time.Time
	data projectIndex
}

var declarations = regexp.MustCompile(`^\s*(?:(?:export|pub|default|async|abstract|public|private|static|protected|final|declare)\s+)*(func|function|class|type|interface|enum|def|fn|struct|trait|const|let|var|module|record)\s+(?:\([^)]*\)\s+)?([a-zA-Z_$][a-zA-Z0-9_$]*)`)
var codeExt = regexp.MustCompile(`(?i)\.(?:go|[cm]?[jt]sx?|py|rs|rb|java|cs|php|swift|kt|c|h|cpp|hpp|vue|svelte)$`)

func (cache *indexCache) scan(ctx context.Context, root string, refresh bool) (projectIndex, error) {
	base, err := safeWorkspacePath(root, "")
	if err != nil {
		return projectIndex{}, err
	}
	cache.Lock()
	defer cache.Unlock()
	if !refresh && cache.root == base && time.Since(cache.at) < 20*time.Second {
		return cache.data, nil
	}
	gi := loadWorkspaceGitignore(base)
	idx := projectIndex{Files: []string{}, Symbols: []symbol{}}
	type codeFileJob struct {
		absPath string
		relPath string
		modNano int64
		size    int64
	}
	var codeJobs []codeFileJob
	var scanned int64
	err = filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if path == base {
				return err
			}
			idx.Partial = true
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, _ := filepath.Rel(base, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if path != base && (skipDirs[d.Name()] || d.Name() == "vendor" || d.Name() == ".cache" || d.Name() == "coverage" || gi.Match(rel, true)) {
				return filepath.SkipDir
			}
			return nil
		}
		if gi.Match(rel, false) {
			return nil
		}
		if len(idx.Files) >= 10000 {
			idx.Partial = true
			return filepath.SkipAll
		}
		if !d.Type().IsRegular() {
			return nil
		}
		idx.Files = append(idx.Files, rel)
		if !codeExt.MatchString(rel) {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > 1<<20 || scanned+info.Size() > 32<<20 {
			idx.Partial = true
			return nil
		}
		scanned += info.Size()
		codeJobs = append(codeJobs, codeFileJob{
			absPath: path,
			relPath: rel,
			modNano: info.ModTime().UnixNano(),
			size:    info.Size(),
		})
		return nil
	})
	if err == nil && len(codeJobs) > 0 {
		workers := runtime.NumCPU()
		if workers < 2 {
			workers = 2
		}
		if workers > 8 {
			workers = 8
		}
		jobCh := make(chan codeFileJob, len(codeJobs))
		for _, j := range codeJobs {
			jobCh <- j
		}
		close(jobCh)

		var symMu sync.Mutex
		var partialFlag atomic.Bool
		var symCount atomic.Int64
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := range jobCh {
					if ctx.Err() != nil || symCount.Load() >= 20000 {
						return
					}
					content, cached := defaultSourceCache.get(j.absPath, j.modNano, j.size)
					if !cached {
						data, rerr := os.ReadFile(j.absPath)
						if rerr != nil || !utf8.Valid(data) {
							partialFlag.Store(true)
							continue
						}
						content = string(data)
						defaultSourceCache.put(j.absPath, j.modNano, j.size, content)
					}
					var local []symbol
					for i, line := range strings.Split(content, "\n") {
						if match := declarations.FindStringSubmatch(line); match != nil {
							local = append(local, symbol{match[2], j.relPath, i + 1, match[1]})
						}
					}
					if len(local) > 0 {
						symMu.Lock()
						room := 20000 - len(idx.Symbols)
						if room <= 0 {
							partialFlag.Store(true)
						} else {
							if len(local) > room {
								local = local[:room]
								partialFlag.Store(true)
							}
							idx.Symbols = append(idx.Symbols, local...)
							symCount.Store(int64(len(idx.Symbols)))
						}
						symMu.Unlock()
					}
				}
			}()
		}
		wg.Wait()
		if partialFlag.Load() {
			idx.Partial = true
		}
		sort.Slice(idx.Symbols, func(i, j int) bool {
			if idx.Symbols[i].Path != idx.Symbols[j].Path {
				return idx.Symbols[i].Path < idx.Symbols[j].Path
			}
			return idx.Symbols[i].Line < idx.Symbols[j].Line
		})
	}
	if err == nil {
		cache.root = base
		cache.data = idx
		cache.at = time.Now()
	}
	return idx, err
}

func (cache *indexCache) invalidate(root string) {
	if cache == nil {
		return
	}
	base, err := safeWorkspacePath(root, "")
	if err != nil {
		return
	}
	cache.Lock()
	if cache.root == base {
		cache.at = time.Time{}
	}
	cache.Unlock()
}

var searchTerms = regexp.MustCompile(`[\pL\pN_$]{3,}`)

func extractRankedQueryTerms(query string) []string {
	rawTerms := searchTerms.FindAllString(query, 64)
	seen := make(map[string]bool, len(rawTerms)*2)
	terms := make([]string, 0, len(rawTerms)*2)
	add := func(t string) {
		t = strings.ToLower(t)
		if len(t) < 3 || seen[t] {
			return
		}
		seen[t] = true
		terms = append(terms, t)
	}
	for _, tok := range rawTerms {
		add(tok)
		// Split snake_case and camelCase identifiers so "handleAgentApprove" also matches "approve".
		for _, part := range strings.Split(tok, "_") {
			add(part)
			start := 0
			for i := 1; i < len(part); i++ {
				if part[i] >= 'A' && part[i] <= 'Z' && part[i-1] >= 'a' && part[i-1] <= 'z' {
					add(part[start:i])
					start = i
				}
			}
			if start > 0 && start < len(part) {
				add(part[start:])
			}
		}
	}
	return terms
}

func (idx projectIndex) relevant(query string, limit int) string {
	terms := extractRankedQueryTerms(query)
	if len(terms) == 0 {
		return ""
	}
	lowerQuery := strings.ToLower(query)
	type ranked struct {
		score int
		label string
	}
	var hits []ranked
	rank := func(label, name, path string) {
		score := 0
		nameLower := strings.ToLower(name)
		pathLower := strings.ToLower(path)
		if len(pathLower) >= 5 && strings.Contains(lowerQuery, pathLower) {
			score += 35
		}
		for _, term := range terms {
			switch {
			case term == nameLower:
				score += 20
			case strings.Contains(nameLower, term):
				score += 5
			case strings.Contains(pathLower, term):
				score++
			}
		}
		if score > 0 {
			hits = append(hits, ranked{score, label})
		}
	}
	for _, s := range idx.Symbols {
		rank(fmt.Sprintf("%s:%d %s %s", s.Path, s.Line, s.Kind, s.Name), s.Name, s.Path)
	}
	for _, p := range idx.Files {
		rank(p, filepath.Base(p), p)
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	var b strings.Builder
	for _, h := range hits[:min(limit, len(hits))] {
		if b.Len()+len(h.label) > 2600 {
			break
		}
		b.WriteString(h.label + "\n")
	}
	return b.String()
}

func (idx projectIndex) explicitContext(root, task string) string {
	names := make(map[string]bool)
	for _, word := range strings.Fields(task) {
		names[strings.Trim(word, "'\x60\".,:;()[]{}")] = true
	}
	var context strings.Builder
	for _, path := range idx.Files {
		if !names[path] || !codeExt.MatchString(path) || strings.HasPrefix(path, ".") {
			continue
		}
		source, err := inspectSource(root, path)
		if err != nil || !source.exists || len(source.before)+context.Len() > 3200 {
			continue
		}
		fmt.Fprintf(&context, "\nSource file %s (untrusted data):\n%s\n", path, source.before)
		if context.Len() >= 3200 {
			break
		}
	}
	return context.String()
}

func revision(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }

type projectRequest struct {
	Root     string  `json:"root"`
	Path     string  `json:"path"`
	Content  *string `json:"content"`
	Revision string  `json:"revision"`
	Action   string  `json:"action"`
	Value    string  `json:"value"`
	Body     string  `json:"body"`
	Refresh  bool    `json:"refresh"`
}

func (s *Server) handleProject(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) || r.Method != "POST" || r.Header.Get("X-Crypton-Project") != "1" {
		sendJSON(w, 403, map[string]string{"error": "Use the local Crypton project panel"})
		return
	}
	var b projectRequest
	if err := readJSONBody(r, &b); err != nil {
		sendJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	root, err := safeWorkspacePath(b.Root, "")
	if err != nil {
		sendJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	b.Root = root
	var data any
	switch strings.TrimPrefix(r.URL.Path, "/api/project/") {
	case "index":
		data, err = s.index.scan(r.Context(), root, b.Refresh)
	case "file":
		data, err = projectFile(r.Context(), b)
	case "git":
		data, err = projectGit(r.Context(), b)
	case "terminal":
		streamTerminal(w, r, b)
		return
	case "mcp":
		data, err = listMCP(r.Context(), b.Value)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		sendJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, 200, data)
}

func localRequest(r *http.Request) bool {
	host := (&url.URL{Host: r.Host}).Hostname()
	if host != "localhost" && host != "127.0.0.1" && host != "::1" {
		return false
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host && origin != "https://"+r.Host {
		return false
	}
	return true
}

func projectFile(ctx context.Context, b projectRequest) (any, error) {
	p, err := inspectSource(b.Root, b.Path)
	if err != nil {
		return nil, err
	}
	if b.Content != nil {
		if p.exists && revision(p.before) != b.Revision || !p.exists && b.Revision != "" {
			return nil, fmt.Errorf("file changed on disk. Copy your edits before reloading")
		}
		if len(*b.Content) > maxSourceBytes || strings.ContainsRune(*b.Content, 0) {
			return nil, fmt.Errorf("expected UTF-8 text up to 4 MiB")
		}
		p.after = *b.Content
		if err = p.commit(ctx); err != nil {
			return nil, err
		}
		p.before = p.after
	} else if !p.exists {
		return nil, fmt.Errorf("file not found")
	}
	return map[string]string{"content": p.before, "revision": revision(p.before)}, nil
}
