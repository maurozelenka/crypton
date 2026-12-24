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
)

type explorerHit struct {
	RelPath  string
	Score    int
	Snippets []string
}

var explorerIgnoredDirs = map[string]bool{
	".git": true, "node_modules": true, "dist": true, "build": true,
	"target": true, ".next": true, ".nuxt": true, ".venv": true,
	"venv": true, "__pycache__": true, ".idea": true, ".vscode": true,
	"vendor": true, "coverage": true, "out": true,
}

var explorerBinaryExts = map[string]bool{
	".exe": true, ".dll": true, ".so": true, ".dylib": true, ".bin": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".ico": true,
	".mp4": true, ".mov": true, ".avi": true, ".mp3": true, ".wav": true,
	".zip": true, ".tar": true, ".gz": true, ".7z": true, ".rar": true, ".ova": true,
	".pdf": true, ".woff": true, ".woff2": true, ".ttf": true, ".eot": true,
	".gguf": true, ".safetensors": true, ".pt": true, ".onnx": true, ".lock": true,
}

func tokenizeExplorerQuery(query string) []string {
	replacer := strings.NewReplacer("/", " ", "\\", " ", "_", " ", "-", " ", ".", " ", ":", " ", "(", " ", ")", " ", ",", " ")
	raw := strings.Fields(strings.ToLower(replacer.Replace(query)))
	seen := make(map[string]bool, len(raw))
	tokens := make([]string, 0, len(raw))
	for _, t := range raw {
		if len(t) < 2 || seen[t] {
			continue
		}
		seen[t] = true
		tokens = append(tokens, t)
	}
	return tokens
}

// exploreCodebase concurrently walks a workspace, scores candidate files by path and
// content token matches, and returns the top ranked files with line-numbered snippets.
func exploreCodebase(ctx context.Context, root, query string, maxFiles int) (string, string) {
	if strings.TrimSpace(root) == "" {
		return "No local project folder is currently selected.", "No folder"
	}
	base, err := safeWorkspacePath(root, "")
	if err != nil {
		return "Error: " + err.Error(), "Invalid folder"
	}
	root = base
	tokens := tokenizeExplorerQuery(query)
	if len(tokens) == 0 {
		return "Error: provide a non-empty query with keywords or symbols to explore.", "Empty query"
	}
	if maxFiles <= 0 || maxFiles > 20 {
		maxFiles = 8
	}

	type candidate struct {
		absPath string
		relPath string
		size    int64
	}
	gi := loadWorkspaceGitignore(root)
	var candidates []candidate
	const maxWalkFiles = 4000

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
		if len(candidates) >= maxWalkFiles {
			return fs.SkipAll
		}
		ext := strings.ToLower(filepath.Ext(name))
		if explorerBinaryExts[ext] {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil || info.Size() == 0 || info.Size() > 512*1024 {
			return nil
		}
		candidates = append(candidates, candidate{
			absPath: p,
			relPath: relSlash,
			size:    info.Size(),
		})
		return nil
	})

	if len(candidates) == 0 {
		return "No searchable source files found in workspace.", "0 files"
	}

	workers := runtime.NumCPU()
	if workers < 2 {
		workers = 2
	}
	if workers > 8 {
		workers = 8
	}

	jobs := make(chan candidate, len(candidates))
	for _, c := range candidates {
		jobs <- c
	}
	close(jobs)

	var mu sync.Mutex
	var hits []explorerHit
	var wg sync.WaitGroup

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for c := range jobs {
				if ctx.Err() != nil {
					return
				}
				lowerPath := strings.ToLower(c.relPath)
				lowerBase := strings.ToLower(filepath.Base(c.relPath))
				score := 0
				for _, tok := range tokens {
					if strings.Contains(lowerBase, tok) {
						score += 12
					} else if strings.Contains(lowerPath, tok) {
						score += 6
					}
				}

				f, err := os.Open(c.absPath)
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
				var snippets []string
				matchedTokens := make(map[string]bool)
				scanner := bufio.NewScanner(f)
				scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
				lineNo := 0
				for scanner.Scan() {
					lineNo++
					line := scanner.Text()
					lowerLine := strings.ToLower(line)
					lineHits := 0
					for _, tok := range tokens {
						if strings.Contains(lowerLine, tok) {
							lineHits++
							matchedTokens[tok] = true
						}
					}
					if lineHits > 0 {
						score += lineHits * 2
						if len(snippets) < 4 {
							trimmed := strings.TrimSpace(line)
							if len(trimmed) > 140 {
								trimmed = trimmed[:140] + "..."
							}
							snippets = append(snippets, fmt.Sprintf("  L%d: %s", lineNo, trimmed))
						}
					}
					if lineNo >= 1500 {
						break
					}
				}
				_ = f.Close()

				// Bonus for matching multiple distinct query tokens in the same file.
				if len(matchedTokens) > 1 {
					score += len(matchedTokens) * 8
				}
				if score > 0 {
					mu.Lock()
					hits = append(hits, explorerHit{
						RelPath:  c.relPath,
						Score:    score,
						Snippets: snippets,
					})
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()

	if len(hits) == 0 {
		return fmt.Sprintf("No matching files found for %q.", query), "0 matches"
	}

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].RelPath < hits[j].RelPath
	})
	if len(hits) > maxFiles {
		hits = hits[:maxFiles]
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Top %d relevant files for %q (scanned %d files):\n", len(hits), query, len(candidates))
	for _, h := range hits {
		fmt.Fprintf(&sb, "- %s (score %d)\n", h.RelPath, h.Score)
		for _, snip := range h.Snippets {
			sb.WriteString(snip + "\n")
		}
	}
	return strings.TrimSpace(sb.String()), fmt.Sprintf("%d relevant files", len(hits))
}
