package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

var reGitHubRepo = regexp.MustCompile(`^(?:https?://github\.com/)?([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)

var skipDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	"__pycache__":  true,
	".next":        true,
	".venv":        true,
	"venv":         true,
	"target":       true,
}

func safeWorkspacePath(root, rel string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("no workspace selected")
	}
	absRoot, err := filepath.Abs(strings.TrimSpace(root))
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absRoot)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("workspace folder does not exist")
	}
	absRoot, err = filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", err
	}
	cleanRel := strings.TrimSpace(rel)
	if cleanRel == "" || cleanRel == "." || cleanRel == "/" {
		return absRoot, nil
	}
	if !filepath.IsLocal(cleanRel) || (runtime.GOOS == "windows" && strings.Contains(cleanRel, ":")) {
		return "", fmt.Errorf("expected a relative project path")
	}
	target := absRoot
	for _, part := range strings.Split(filepath.Clean(cleanRel), string(filepath.Separator)) {
		target = filepath.Join(target, part)
		entry, statErr := os.Lstat(target)
		if statErr != nil && !os.IsNotExist(statErr) {
			return "", statErr
		}
		if entry != nil && entry.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("symbolic links are not supported")
		}
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	relCheck, err := filepath.Rel(absRoot, absTarget)
	if err != nil || strings.HasPrefix(relCheck, "..") {
		return "", fmt.Errorf("access outside selected workspace is forbidden")
	}
	return absTarget, nil
}

func workspaceListFiles(root, subdir string) (string, string) {
	base, err := safeWorkspacePath(root, subdir)
	if err != nil {
		return "Error: " + err.Error(), "Invalid path"
	}
	absRoot, _ := filepath.Abs(root)
	gi := loadWorkspaceGitignore(absRoot)
	var entries []string
	const maxEntries = 120

	_ = filepath.WalkDir(base, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, relErr := filepath.Rel(absRoot, path)
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if path != base && (skipDirs[d.Name()] || (relErr == nil && gi.Match(relSlash, true))) {
				return filepath.SkipDir
			}
			return nil
		}
		if relErr == nil && gi.Match(relSlash, false) {
			return nil
		}
		if len(entries) >= maxEntries {
			return filepath.SkipAll
		}
		if relErr == nil {
			entries = append(entries, relSlash)
		}
		return nil
	})

	if len(entries) == 0 {
		return "No files found in workspace.", "0 files"
	}
	return strings.Join(entries, "\n"), fmt.Sprintf("%d file(s)", len(entries))
}

func workspaceReadFile(root, relPath string) (string, string) {
	target, err := safeWorkspacePath(root, relPath)
	if err != nil {
		return "Error: " + err.Error(), "Invalid path"
	}
	info, err := os.Stat(target)
	if err != nil {
		return "Error: file not found", "Not found"
	}
	if info.IsDir() {
		return "Error: path is a directory, use list_files instead", "Is directory"
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return "Error reading file: " + err.Error(), "Read error"
	}
	// Reject obvious binary files (NUL byte in first 512 bytes)
	checkLen := len(data)
	if checkLen > 512 {
		checkLen = 512
	}
	for i := 0; i < checkLen; i++ {
		if data[i] == 0 {
			return "Error: binary file cannot be read as text", "Binary file"
		}
	}
	const maxChars = 12000
	text := string(data)
	truncated := false
	if len(text) > maxChars {
		text = text[:maxChars] + "\n... [truncated]"
		truncated = true
	}
	summary := fmt.Sprintf("%d bytes", len(data))
	if truncated {
		summary += " (truncated)"
	}
	return text, summary
}

func workspaceSearchFiles(root, query string) (string, string) {
	return workspaceSearchFilesFiltered(root, query, "", false)
}

func workspaceSearchFilesFiltered(root, query, include string, isRegex bool) (string, string) {
	return workspaceSearchFilesContext(context.Background(), root, query, include, isRegex)
}

func workspaceSearchFilesContext(ctx context.Context, root, query, include string, isRegex bool) (string, string) {
	rawQuery := strings.TrimSpace(query)
	if rawQuery == "" {
		return "Error: empty search query", "Empty query"
	}
	absRoot, err := safeWorkspacePath(root, "")
	if err != nil {
		return "Error: " + err.Error(), "Invalid workspace"
	}

	var re *regexp.Regexp
	q := strings.ToLower(rawQuery)
	if isRegex {
		re, err = regexp.Compile("(?i)" + rawQuery)
		if err != nil {
			return "Error: invalid regex: " + err.Error(), "Invalid regex"
		}
	}
	inc := strings.TrimSpace(strings.ReplaceAll(include, "\\", "/"))
	incLower := strings.ToLower(inc)

	gi := loadWorkspaceGitignore(absRoot)
	type searchJob struct {
		absPath  string
		relSlash string
	}
	var jobsList []searchJob
	const maxMatches = 40

	_ = filepath.WalkDir(absRoot, func(path string, d os.DirEntry, walkErr error) error {
		if ctx != nil && ctx.Err() != nil {
			return filepath.SkipAll
		}
		if walkErr != nil || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, _ := filepath.Rel(absRoot, path)
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			name := d.Name()
			if path != absRoot && (skipDirs[name] || name == "vendor" || name == ".cache" || name == "coverage" || gi.Match(relSlash, true)) {
				return filepath.SkipDir
			}
			return nil
		}
		if gi.Match(relSlash, false) || explorerBinaryExts[strings.ToLower(filepath.Ext(d.Name()))] {
			return nil
		}
		if len(jobsList) >= 4000 {
			return filepath.SkipAll
		}
		if inc != "" {
			base := filepath.Base(relSlash)
			matchedGlob, _ := filepath.Match(incLower, strings.ToLower(base))
			matchedRelGlob, _ := filepath.Match(incLower, strings.ToLower(relSlash))
			if !matchedGlob && !matchedRelGlob && !strings.Contains(strings.ToLower(relSlash), incLower) {
				return nil
			}
		}
		info, err := d.Info()
		if err != nil || info.Size() == 0 || info.Size() > 512*1024 {
			return nil
		}
		jobsList = append(jobsList, searchJob{absPath: path, relSlash: relSlash})
		return nil
	})
	if ctx != nil && ctx.Err() != nil {
		return "Error: search cancelled", "Cancelled"
	}

	type searchHit struct {
		rel  string
		line int
		text string
	}
	workers := runtime.NumCPU()
	if workers < 2 {
		workers = 2
	}
	if workers > 8 {
		workers = 8
	}
	jobCh := make(chan searchJob, len(jobsList))
	for _, j := range jobsList {
		jobCh <- j
	}
	close(jobCh)

	var hitMu sync.Mutex
	var hits []searchHit
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobCh {
				if ctx != nil && ctx.Err() != nil {
					return
				}
				hitMu.Lock()
				full := len(hits) >= maxMatches*2
				hitMu.Unlock()
				if full {
					return
				}
				f, err := os.Open(j.absPath)
				if err != nil {
					continue
				}
				var probe [512]byte
				pn, _ := f.Read(probe[:])
				isBin := false
				for i := 0; i < pn; i++ {
					if probe[i] == 0 {
						isBin = true
						break
					}
				}
				if isBin {
					_ = f.Close()
					continue
				}
				_, _ = f.Seek(0, 0)
				scanner := bufio.NewScanner(f)
				scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
				lineNo := 0
				var local []searchHit
				for scanner.Scan() {
					lineNo++
					line := scanner.Text()
					hit := false
					if re != nil {
						hit = re.MatchString(line)
					} else {
						hit = strings.Contains(strings.ToLower(line), q)
					}
					if hit {
						trimmed := strings.TrimSpace(line)
						if len(trimmed) > 160 {
							trimmed = trimmed[:160] + "..."
						}
						local = append(local, searchHit{rel: j.relSlash, line: lineNo, text: trimmed})
						if len(local) >= 10 {
							break
						}
					}
				}
				_ = f.Close()
				if len(local) > 0 {
					hitMu.Lock()
					hits = append(hits, local...)
					hitMu.Unlock()
				}
			}
		}()
	}
	wg.Wait()

	if len(hits) == 0 {
		return "No matches found for: " + rawQuery, "0 matches"
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].rel != hits[j].rel {
			return hits[i].rel < hits[j].rel
		}
		return hits[i].line < hits[j].line
	})
	if len(hits) > maxMatches {
		hits = hits[:maxMatches]
	}
	matches := make([]string, len(hits))
	for i, h := range hits {
		matches[i] = fmt.Sprintf("%s:%d: %s", h.rel, h.line, h.text)
	}
	return strings.Join(matches, "\n"), fmt.Sprintf("%d match(es)", len(matches))
}

func (s *Server) handlePickFolder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()

	selected, err := pickFolderOS(ctx)
	if err != nil || selected == "" {
		sendJSON(w, http.StatusOK, map[string]any{"cancelled": true})
		return
	}

	clean := filepath.Clean(selected)
	sendJSON(w, http.StatusOK, map[string]any{
		"cancelled": false,
		"path":      clean,
		"name":      filepath.Base(clean),
	})
}

func (s *Server) handleWorkspaceTree(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Path string `json:"path"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Path) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace path"})
		return
	}
	absRoot, err := safeWorkspacePath(body.Path, "")
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	gi := loadWorkspaceGitignore(absRoot)
	files := make([]string, 0, 64)
	const maxFiles = 200
	_ = filepath.WalkDir(absRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, relErr := filepath.Rel(absRoot, path)
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if path != absRoot && (skipDirs[d.Name()] || (relErr == nil && gi.Match(relSlash, true))) {
				return filepath.SkipDir
			}
			return nil
		}
		if relErr == nil && gi.Match(relSlash, false) {
			return nil
		}
		if len(files) >= maxFiles {
			return filepath.SkipAll
		}
		if relErr == nil {
			files = append(files, relSlash)
		}
		return nil
	})
	sendJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (s *Server) handleWorkspaceRead(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Root string `json:"root"`
		Path string `json:"path"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Root) == "" || strings.TrimSpace(body.Path) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing root or path"})
		return
	}
	content, summary := workspaceReadFile(body.Root, body.Path)
	if strings.HasPrefix(content, "Error:") {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": content})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"name":    filepath.Base(body.Path),
		"path":    body.Path,
		"content": content,
		"summary": summary,
	})
}

// Drain both pipes even after reaching the display limit, keeping both the opening head
// and the latest tail bytes so build/test errors at the end are never lost.
type terminalOutput struct {
	head      bytes.Buffer
	tail      []byte
	omitted   int
	truncated bool
}

const (
	termHeadMax = 4000
	termTailMax = 8000
)

func (out *terminalOutput) Write(p []byte) (int, error) {
	rem := p
	if !out.truncated && out.head.Len() < termHeadMax {
		take := min(len(rem), termHeadMax-out.head.Len())
		out.head.Write(rem[:take])
		rem = rem[take:]
	}
	if len(rem) > 0 {
		out.tail = append(out.tail, rem...)
		if len(out.tail) > termTailMax {
			drop := len(out.tail) - termTailMax
			out.omitted += drop
			out.truncated = true
			out.tail = append([]byte(nil), out.tail[drop:]...)
		}
	}
	return len(p), nil
}

func (out *terminalOutput) String() string {
	if out.omitted == 0 {
		return out.head.String() + string(out.tail)
	}
	return out.head.String() + fmt.Sprintf("\n... [%d bytes omitted] ...\n", out.omitted) + string(out.tail)
}

func (s *Server) handleWorkspaceClone(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Repo string `json:"repo"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Repo) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing GitHub repository"})
		return
	}
	m := reGitHubRepo.FindStringSubmatch(strings.TrimSpace(body.Repo))
	if len(m) != 3 {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Use format owner/repo or https://github.com/owner/repo"})
		return
	}
	owner, repo := m[1], m[2]
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	reposDir := filepath.Join(cfgDir, "Crypton", "repos")
	if err := os.MkdirAll(reposDir, 0o755); err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	dest := filepath.Join(reposDir, owner+"__"+repo)
	if info, err := os.Stat(dest); err != nil || !info.IsDir() {
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		cloneURL := fmt.Sprintf("https://github.com/%s/%s.git", owner, repo)
		cmd := exec.CommandContext(ctx, "git", "clone", "--depth", "1", cloneURL, dest)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		hideCmdWindow(cmd)
		out, err := cmd.CombinedOutput()
		if err != nil {
			sendJSON(w, http.StatusBadGateway, map[string]string{"error": "git clone failed: " + strings.TrimSpace(string(out))})
			return
		}
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"path": dest,
		"name": owner + "/" + repo,
	})
}
