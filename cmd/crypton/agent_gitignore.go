package main

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
)

type gitignoreRule struct {
	pattern  string
	negated  bool
	dirOnly  bool
	anchored bool
	hasSlash bool
}

// gitignoreMatcher evaluates root .gitignore rules quickly without spawning git.
type gitignoreMatcher struct {
	rules []gitignoreRule
}

type cachedGitignore struct {
	modNano int64
	size    int64
	matcher *gitignoreMatcher
}

var (
	gitignoreMu    sync.Mutex
	gitignoreCache = make(map[string]cachedGitignore)
)

func loadWorkspaceGitignore(root string) *gitignoreMatcher {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	giPath := filepath.Join(root, ".gitignore")
	info, err := os.Stat(giPath)
	if err != nil || info.IsDir() || info.Size() > 256*1024 {
		return nil
	}
	modNano := info.ModTime().UnixNano()
	gitignoreMu.Lock()
	if cached, ok := gitignoreCache[giPath]; ok && cached.modNano == modNano && cached.size == info.Size() {
		gitignoreMu.Unlock()
		return cached.matcher
	}
	gitignoreMu.Unlock()

	raw, err := os.ReadFile(giPath)
	if err != nil {
		return nil
	}
	m := parseGitignore(string(raw))
	gitignoreMu.Lock()
	gitignoreCache[giPath] = cachedGitignore{modNano: modNano, size: info.Size(), matcher: m}
	gitignoreMu.Unlock()
	return m
}

func parseGitignore(content string) *gitignoreMatcher {
	var rules []gitignoreRule
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		rule := gitignoreRule{}
		if strings.HasPrefix(trimmed, "!") {
			rule.negated = true
			trimmed = trimmed[1:]
		}
		if strings.HasPrefix(trimmed, "/") {
			rule.anchored = true
			trimmed = trimmed[1:]
		}
		if strings.HasSuffix(trimmed, "/") {
			rule.dirOnly = true
			trimmed = strings.TrimSuffix(trimmed, "/")
		}
		trimmed = strings.TrimPrefix(trimmed, "./")
		if trimmed == "" {
			continue
		}
		rule.pattern = trimmed
		rule.hasSlash = strings.Contains(trimmed, "/")
		rules = append(rules, rule)
	}
	return &gitignoreMatcher{rules: rules}
}

func matchGitignorePattern(pattern, target string) bool {
	if strings.Contains(pattern, "**") {
		return matchDoubleStar(pattern, target)
	}
	ok, err := path.Match(pattern, target)
	return err == nil && ok
}

func matchDoubleStar(pattern, target string) bool {
	parts := strings.Split(pattern, "**")
	if len(parts) == 2 {
		prefix := strings.TrimSuffix(parts[0], "/")
		suffix := strings.TrimPrefix(parts[1], "/")
		if prefix == "" && suffix == "" {
			return true
		}
		if prefix == "" {
			if matchGitignorePattern(suffix, target) {
				return true
			}
			segs := strings.Split(target, "/")
			for i := 1; i < len(segs); i++ {
				if matchGitignorePattern(suffix, strings.Join(segs[i:], "/")) {
					return true
				}
			}
			return false
		}
		if suffix == "" {
			return target == prefix || strings.HasPrefix(target, prefix+"/")
		}
		if !strings.HasPrefix(target, prefix+"/") {
			return false
		}
		rest := strings.TrimPrefix(target, prefix+"/")
		if matchGitignorePattern(suffix, rest) {
			return true
		}
		segs := strings.Split(rest, "/")
		for i := 1; i < len(segs); i++ {
			if matchGitignorePattern(suffix, strings.Join(segs[i:], "/")) {
				return true
			}
		}
		return false
	}
	// Fallback for patterns with multiple "**": match each non-empty literal segment in order.
	cur := target
	for _, seg := range parts {
		seg = strings.Trim(seg, "/")
		if seg == "" {
			continue
		}
		idx := strings.Index(cur, seg)
		if idx < 0 {
			return false
		}
		cur = cur[idx+len(seg):]
	}
	return true
}

// Match returns true if relSlash (slash-separated path relative to workspace root) should be ignored.
func (m *gitignoreMatcher) Match(relSlash string, isDir bool) bool {
	if m == nil || len(m.rules) == 0 {
		return false
	}
	relSlash = strings.TrimPrefix(strings.TrimSpace(relSlash), "/")
	if relSlash == "" || relSlash == "." {
		return false
	}
	base := path.Base(relSlash)
	ignored := false
	for _, r := range m.rules {
		if r.dirOnly && !isDir {
			// A directory rule also ignores files nested inside that directory.
			if !strings.Contains(relSlash, "/") {
				continue
			}
			dirMatch := false
			segs := strings.Split(relSlash, "/")
			for i := 0; i < len(segs)-1; i++ {
				prefix := strings.Join(segs[:i+1], "/")
				if r.anchored || r.hasSlash {
					if matchGitignorePattern(r.pattern, prefix) {
						dirMatch = true
						break
					}
				} else if matchGitignorePattern(r.pattern, segs[i]) {
					dirMatch = true
					break
				}
			}
			if dirMatch {
				ignored = !r.negated
			}
			continue
		}

		matched := false
		if r.anchored || r.hasSlash {
			matched = matchGitignorePattern(r.pattern, relSlash)
		} else {
			matched = matchGitignorePattern(r.pattern, base)
		}
		if matched {
			ignored = !r.negated
		}
	}
	return ignored
}
