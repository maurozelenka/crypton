package main

import (
	"bufio"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// readMultipleFiles reads up to 8 workspace files concurrently under a shared character budget,
// letting local models inspect related files in a single tool call instead of 4-6 sequential turns.
func readMultipleFiles(root string, paths []string, maxLines int) (string, string) {
	if strings.TrimSpace(root) == "" {
		return "No local project folder is currently selected.", "No folder"
	}
	if len(paths) == 0 {
		return "Error: read_files requires a non-empty paths array.", "Empty paths"
	}
	if len(paths) > 8 {
		paths = paths[:8]
	}
	if maxLines <= 0 || maxLines > 400 {
		maxLines = 160
	}

	type fileOut struct {
		path string
		body string
		ok   bool
	}
	results := make([]fileOut, len(paths))
	var wg sync.WaitGroup
	for i, p := range paths {
		wg.Add(1)
		go func(idx int, rel string) {
			defer wg.Done()
			rel = strings.TrimSpace(rel)
			if rel == "" {
				results[idx] = fileOut{path: rel, body: "Error: empty path"}
				return
			}
			txt, _ := readSourceRange(root, rel, 1, maxLines)
			results[idx] = fileOut{path: rel, body: txt, ok: !strings.HasPrefix(txt, "Error:")}
		}(i, p)
	}
	wg.Wait()

	const totalBudget = 18000
	perFileMax := totalBudget / len(paths)
	if perFileMax < 1500 {
		perFileMax = 1500
	}

	var sb strings.Builder
	okCount := 0
	for _, r := range results {
		if r.ok {
			okCount++
		}
		body := r.body
		if len(body) > perFileMax {
			body = headTailTrim(body, perFileMax*2/3, perFileMax/4)
		}
		fmt.Fprintf(&sb, "=== %s ===\n%s\n\n", r.path, strings.TrimSpace(body))
	}
	return strings.TrimSpace(sb.String()), fmt.Sprintf("Read %d/%d files", okCount, len(paths))
}

func isIdentChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func containsWholeWord(line, symbol string) bool {
	if symbol == "" || len(line) < len(symbol) {
		return false
	}
	start := 0
	for {
		idx := strings.Index(line[start:], symbol)
		if idx < 0 {
			return false
		}
		abs := start + idx
		leftOK := abs == 0
		if !leftOK {
			r, _ := utf8.DecodeLastRuneInString(line[:abs])
			leftOK = !isIdentChar(r)
		}
		rightPos := abs + len(symbol)
		rightOK := rightPos >= len(line)
		if !rightOK {
			r, _ := utf8.DecodeRuneInString(line[rightPos:])
			rightOK = !isIdentChar(r)
		}
		if leftOK && rightOK {
			return true
		}
		start = abs + 1
	}
}

// findSymbolReferences concurrently locates whole-word usages of a symbol across the workspace.
func findSymbolReferences(ctx context.Context, root, symbol string, maxHits int) (string, string) {
	if strings.TrimSpace(root) == "" {
		return "No local project folder is currently selected.", "No folder"
	}
	base, err := safeWorkspacePath(root, "")
	if err != nil {
		return "Error: " + err.Error(), "Invalid folder"
	}
	root = base
	symbol = strings.TrimSpace(symbol)
	if len(symbol) < 2 {
		return "Error: symbol must be at least 2 characters.", "Invalid symbol"
	}
	if maxHits <= 0 || maxHits > 100 {
		maxHits = 50
	}

	type fileJob struct {
		abs string
		rel string
	}
	gi := loadWorkspaceGitignore(root)
	var jobsList []fileJob
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return fs.SkipAll
		}
		if err != nil || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		name := d.Name()
		rel, rerr := filepath.Rel(root, p)
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if p != root && (explorerIgnoredDirs[name] || strings.HasPrefix(name, ".") || (rerr == nil && gi.Match(relSlash, true))) {
				return filepath.SkipDir
			}
			return nil
		}
		if rerr != nil || gi.Match(relSlash, false) {
			return nil
		}
		if len(jobsList) >= 4000 {
			return fs.SkipAll
		}
		if explorerBinaryExts[strings.ToLower(filepath.Ext(name))] {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil || info.Size() == 0 || info.Size() > 512*1024 {
			return nil
		}
		jobsList = append(jobsList, fileJob{abs: p, rel: relSlash})
		return nil
	})

	workers := runtime.NumCPU()
	if workers < 2 {
		workers = 2
	}
	if workers > 8 {
		workers = 8
	}
	jobs := make(chan fileJob, len(jobsList))
	for _, j := range jobsList {
		jobs <- j
	}
	close(jobs)

	type refHit struct {
		rel  string
		line int
		text string
	}
	var mu sync.Mutex
	var hits []refHit
	var wg sync.WaitGroup

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				if ctx.Err() != nil {
					return
				}
				f, err := os.Open(j.abs)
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
				var local []refHit
				for scanner.Scan() {
					lineNo++
					txt := scanner.Text()
					if containsWholeWord(txt, symbol) {
						t := strings.TrimSpace(txt)
						if len(t) > 140 {
							t = t[:140] + "..."
						}
						local = append(local, refHit{rel: j.rel, line: lineNo, text: t})
						if len(local) >= 12 {
							break
						}
					}
				}
				_ = f.Close()
				if len(local) > 0 {
					mu.Lock()
					hits = append(hits, local...)
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()

	if len(hits) == 0 {
		return fmt.Sprintf("No references found for symbol %q.", symbol), "0 references"
	}

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].rel != hits[j].rel {
			return hits[i].rel < hits[j].rel
		}
		return hits[i].line < hits[j].line
	})
	total := len(hits)
	if len(hits) > maxHits {
		hits = hits[:maxHits]
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "References to %q (%d shown of %d total):\n", symbol, len(hits), total)
	for _, h := range hits {
		fmt.Fprintf(&sb, "%s:%d: %s\n", h.rel, h.line, h.text)
	}
	return strings.TrimSpace(sb.String()), fmt.Sprintf("%d references", total)
}
