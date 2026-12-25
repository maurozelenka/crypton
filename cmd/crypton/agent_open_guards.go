package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

var reTruncationStub = regexp.MustCompile(`(?im)(//\s*\.\.\.\s*(rest|existing|unchanged|more|omitted)|/\*\s*\.\.\.\s*.*?\*/|#\s*\.\.\.\s*(rest|existing|unchanged|more|omitted)|\.\.\.\s*\(\s*rest\s+of\s+file\s*\))`)

// checkTruncatedWrite detects truncated or stubbed write_file payloads before
// they overwrite an existing file on disk.
func checkTruncatedWrite(path, before, after string) (bool, string) {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(path)))
	trimmedAfter := strings.TrimSpace(after)

	if trimmedAfter == "" && len(strings.TrimSpace(before)) > 0 {
		return true, fmt.Sprintf("truncated write blocked for %s: refusing to overwrite non-empty file with empty content", path)
	}

	// JSON validity check on .json files
	if ext == ".json" && trimmedAfter != "" && !json.Valid([]byte(trimmedAfter)) {
		return true, fmt.Sprintf("truncated write blocked for %s: invalid/incomplete JSON syntax", path)
	}

	// Substantial shrink + omission stub check on overwrites
	if len(before) >= 600 {
		beforeLines := strings.Count(before, "\n") + 1
		afterLines := strings.Count(after, "\n") + 1
		if afterLines*100 < beforeLines*35 {
			if reTruncationStub.MatchString(after) {
				return true, fmt.Sprintf("truncated write blocked for %s: shrank from %d to %d lines and contains omission stub", path, beforeLines, afterLines)
			}
			if isCodeBraceExt(ext) && hasSevereUnbalancedBraces(after) {
				return true, fmt.Sprintf("truncated write blocked for %s: shrank from %d to %d lines with unbalanced braces", path, beforeLines, afterLines)
			}
		}
	}

	// Severe syntax truncation even for new files in brace languages
	if isCodeBraceExt(ext) && len(trimmedAfter) >= 120 {
		if hasSevereUnbalancedBraces(after) {
			return true, fmt.Sprintf("truncated write blocked for %s: severe unbalanced braces detected (likely cut off by token limit)", path)
		}
		if strings.Count(after, "/*") > strings.Count(after, "*/") {
			return true, fmt.Sprintf("truncated write blocked for %s: unclosed block comment /* detected", path)
		}
	}

	return false, ""
}

func isCodeBraceExt(ext string) bool {
	switch ext {
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".rs", ".css":
		return true
	default:
		return false
	}
}

func hasSevereUnbalancedBraces(src string) bool {
	open, closeB := 0, 0
	inStr := byte(0)
	escaped := false
	inLineComment := false
	inBlockComment := false
	for i := 0; i < len(src); i++ {
		c := src[i]
		if inLineComment {
			if c == '\n' {
				inLineComment = false
			}
			continue
		}
		if inBlockComment {
			if c == '*' && i+1 < len(src) && src[i+1] == '/' {
				inBlockComment = false
				i++
			}
			continue
		}
		if inStr != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' && inStr != '`' {
				escaped = true
				continue
			}
			if c == inStr {
				inStr = 0
			}
			continue
		}
		if c == '/' && i+1 < len(src) {
			if src[i+1] == '/' {
				inLineComment = true
				i++
				continue
			}
			if src[i+1] == '*' {
				inBlockComment = true
				i++
				continue
			}
		}
		if c == '"' || c == '\'' || c == '`' {
			inStr = c
			continue
		}
		if c == '{' {
			open++
		} else if c == '}' {
			closeB++
		}
	}
	diff := open - closeB
	if diff < 0 {
		diff = -diff
	}
	return diff > 3
}

// fileEditLoopTracker prevents open-weight models from repeatedly editing the
// same file without re-reading or running verification checks.
type fileEditLoopTracker struct {
	mu     sync.Mutex
	counts map[string]int
}

func newFileEditLoopTracker() *fileEditLoopTracker {
	return &fileEditLoopTracker{counts: make(map[string]int)}
}

func (t *fileEditLoopTracker) normalize(path string) string {
	return strings.ToLower(filepath.ToSlash(strings.TrimSpace(path)))
}

func (t *fileEditLoopTracker) recordEdit(path string, failed bool) (nudge string, block bool) {
	k := t.normalize(path)
	if k == "" {
		return "", false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.counts[k]++
	c := t.counts[k]
	if c >= 6 {
		return fmt.Sprintf("Error: edit-loop guard blocked further edits to %s (%d consecutive edits without reading or running tests). Call read_file or run_command first.", path, c), true
	}
	if c >= 4 || (failed && c >= 3) {
		return fmt.Sprintf("\n[Edit-loop guard: %s has been edited %d times without re-reading or testing. Inspect the file with read_file or run verification before editing again.]", path, c), false
	}
	return "", false
}

func (t *fileEditLoopTracker) reset(path string) {
	k := t.normalize(path)
	t.mu.Lock()
	defer t.mu.Unlock()
	if k == "" {
		clear(t.counts)
		return
	}
	delete(t.counts, k)
}
