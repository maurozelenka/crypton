package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// expandGlobBraces expands a single level of {a,b,c} brace alternatives into concrete patterns.
func expandGlobBraces(pattern string) []string {
	open := strings.IndexByte(pattern, '{')
	if open < 0 {
		return []string{pattern}
	}
	closeIdx := strings.IndexByte(pattern[open:], '}')
	if closeIdx < 0 {
		return []string{pattern}
	}
	closePos := open + closeIdx
	prefix := pattern[:open]
	suffix := pattern[closePos+1:]
	parts := strings.Split(pattern[open+1:closePos], ",")
	var out []string
	for _, p := range parts {
		for _, sub := range expandGlobBraces(prefix + strings.TrimSpace(p) + suffix) {
			out = append(out, sub)
		}
		if len(out) >= 32 {
			break
		}
	}
	return out
}

func compileGlobRegex(pattern string) (*regexp.Regexp, bool) {
	p := filepath.ToSlash(strings.TrimSpace(pattern))
	p = strings.TrimPrefix(p, "./")
	if p == "" {
		return nil, false
	}
	hasSlash := strings.Contains(p, "/")
	expanded := expandGlobBraces(p)
	alts := make([]string, 0, len(expanded))
	for _, pat := range expanded {
		var sb strings.Builder
		sb.WriteString("(?i)^")
		for i := 0; i < len(pat); i++ {
			c := pat[i]
			if c == '*' {
				if i+1 < len(pat) && pat[i+1] == '*' {
					if i+2 < len(pat) && pat[i+2] == '/' {
						sb.WriteString("(?:.*/)?")
						i += 2
					} else {
						sb.WriteString(".*")
						i++
					}
				} else {
					sb.WriteString("[^/]*")
				}
				continue
			}
			if c == '?' {
				sb.WriteString("[^/]")
				continue
			}
			sb.WriteString(regexp.QuoteMeta(string(c)))
		}
		sb.WriteByte('$')
		alts = append(alts, sb.String())
	}
	combined := strings.Join(alts, "|")
	re, err := regexp.Compile(combined)
	if err != nil {
		return nil, false
	}
	return re, hasSlash
}

func matchGlobPattern(pattern, relSlash string) bool {
	re, hasSlash := compileGlobRegex(pattern)
	if re == nil {
		return false
	}
	relSlash = filepath.ToSlash(strings.TrimPrefix(strings.TrimSpace(relSlash), "./"))
	if hasSlash {
		return re.MatchString(relSlash)
	}
	return re.MatchString(filepath.Base(relSlash))
}

// workspaceGlobFiles finds workspace files matching a glob pattern (supporting **, *, ?,
// and {a,b} brace alternatives) while respecting .gitignore and skipping symlinks.
func workspaceGlobFiles(ctx context.Context, root, pattern, subdir string, limit int) (string, string) {
	if strings.TrimSpace(root) == "" {
		return "No local project folder is currently selected.", "No folder"
	}
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return "Error: glob_files requires a non-empty pattern (e.g. '**/*.go' or '*.test.ts').", "Empty pattern"
	}
	re, hasSlash := compileGlobRegex(pattern)
	if re == nil {
		return "Error: invalid glob pattern", "Invalid pattern"
	}
	absRoot, err := safeWorkspacePath(root, "")
	if err != nil {
		return "Error: " + err.Error(), "Invalid workspace"
	}
	walkBase := absRoot
	if strings.TrimSpace(subdir) != "" {
		walkBase, err = safeWorkspacePath(root, subdir)
		if err != nil {
			return "Error: " + err.Error(), "Invalid subdir"
		}
	}
	if limit <= 0 {
		limit = 80
	}
	if limit > 200 {
		limit = 200
	}

	gi := loadWorkspaceGitignore(absRoot)
	var matches []string
	totalFound := 0

	_ = filepath.WalkDir(walkBase, func(path string, d os.DirEntry, walkErr error) error {
		if ctx != nil && ctx.Err() != nil {
			return filepath.SkipAll
		}
		if walkErr != nil || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, rerr := filepath.Rel(absRoot, path)
		if rerr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			name := d.Name()
			if path != walkBase && (skipDirs[name] || name == "vendor" || name == ".cache" || name == "coverage" || gi.Match(relSlash, true)) {
				return filepath.SkipDir
			}
			return nil
		}
		if gi.Match(relSlash, false) {
			return nil
		}
		candidate := relSlash
		if !hasSlash {
			candidate = d.Name()
		}
		if re.MatchString(candidate) {
			totalFound++
			if len(matches) < limit*2 {
				matches = append(matches, relSlash)
			}
		}
		if totalFound >= 2000 {
			return filepath.SkipAll
		}
		return nil
	})

	if ctx != nil && ctx.Err() != nil {
		return "Error: glob cancelled", "Cancelled"
	}
	if len(matches) == 0 {
		return fmt.Sprintf("No files matched pattern %q.", pattern), "0 files"
	}
	sort.Strings(matches)
	truncated := len(matches) > limit || totalFound > limit
	if len(matches) > limit {
		matches = matches[:limit]
	}
	out := strings.Join(matches, "\n")
	if truncated {
		out += fmt.Sprintf("\n... (showing %d of %d matching files; narrow the pattern or subdir)", len(matches), totalFound)
	}
	return out, fmt.Sprintf("%d file(s)", len(matches))
}
