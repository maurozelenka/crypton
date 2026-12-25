package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

const maxSourceBytes = 4 << 20

// One proposal is tied to the exact file contents inspected before approval.
type fileProposal struct {
	root, path, absolute string
	before, after        string
	exists               bool
	mode                 os.FileMode
}

func inspectSource(root, path string) (*fileProposal, error) {
	target, err := safeWorkspacePath(root, path)
	if err != nil {
		return nil, err
	}
	p := &fileProposal{root: root, path: path, absolute: target, mode: 0644}
	info, err := os.Lstat(target)
	if os.IsNotExist(err) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSourceBytes {
		return nil, fmt.Errorf("expected a regular text file up to 4 MiB")
	}
	modNano := info.ModTime().UnixNano()
	if cached, ok := defaultSourceCache.get(target, modNano, info.Size()); ok {
		p.exists, p.mode, p.before = true, info.Mode().Perm(), cached
		return p, nil
	}
	f, err := os.Open(target)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxSourceBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxSourceBytes || !utf8.Valid(b) || strings.ContainsRune(string(b), 0) {
		return nil, fmt.Errorf("expected UTF-8 text up to 4 MiB")
	}
	content := string(b)
	defaultSourceCache.put(target, modNano, info.Size(), content)
	p.exists, p.mode, p.before = true, info.Mode().Perm(), content
	return p, nil
}

func proposeFile(root, tool string, args map[string]any) (*fileProposal, error) {
	path, _ := args["path"].(string)
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("missing file path")
	}
	p, err := inspectSource(root, path)
	if err != nil {
		return nil, err
	}
	switch tool {
	case "write_file":
		content, ok := args["content"].(string)
		if !ok {
			return nil, fmt.Errorf("missing content")
		}
		if blocked, reason := checkTruncatedWrite(path, p.before, content); blocked {
			return nil, fmt.Errorf("%s", reason)
		}
		p.after = content
	case "edit_file":
		old, _ := args["old_text"].(string)
		replacement, ok := args["new_text"].(string)
		if !p.exists || old == "" || !ok {
			return nil, fmt.Errorf("edit_file needs an existing file, nonempty old_text and new_text")
		}
		if strings.Contains(p.before, "\r\n") {
			old = windowsLines(old)
			replacement = windowsLines(replacement)
		}
		updated, matched, ambiguous := locateAndApplyEdit(p.before, old, replacement)
		if !matched {
			hint := ""
			if !ambiguous {
				hint = nearestLineHint(p.before, old)
			}
			return nil, fmt.Errorf("old_text must match exactly once. Read the file and include unique surrounding lines%s", hint)
		}
		p.after = updated
	case "multi_edit":
		if !p.exists {
			return nil, fmt.Errorf("multi_edit needs an existing file")
		}
		rawEdits, ok := args["edits"].([]any)
		if !ok || len(rawEdits) == 0 {
			return nil, fmt.Errorf("multi_edit needs a nonempty edits array")
		}
		if len(rawEdits) > 25 {
			return nil, fmt.Errorf("multi_edit supports at most 25 edits per call")
		}
		crlf := strings.Contains(p.before, "\r\n")
		working := p.before
		for i, item := range rawEdits {
			m, ok := item.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("edit #%d must be an object with old_text and new_text", i+1)
			}
			old, _ := m["old_text"].(string)
			replacement, okNew := m["new_text"].(string)
			if old == "" || !okNew {
				return nil, fmt.Errorf("edit #%d needs nonempty old_text and new_text", i+1)
			}
			if crlf {
				old = windowsLines(old)
				replacement = windowsLines(replacement)
			}
			updated, matched, ambiguous := locateAndApplyEdit(working, old, replacement)
			if !matched {
				hint := ""
				if !ambiguous {
					hint = nearestLineHint(working, old)
				}
				return nil, fmt.Errorf("edit #%d: old_text must match exactly once. Read the file and include unique surrounding lines%s", i+1, hint)
			}
			working = updated
		}
		p.after = working
	default:
		return nil, fmt.Errorf("unsupported file action")
	}
	if p.exists && p.after == p.before {
		return nil, fmt.Errorf("no changes to apply")
	}
	if len(p.after) > maxSourceBytes || strings.ContainsRune(p.after, 0) {
		return nil, fmt.Errorf("invalid output, expected text up to 4 MiB")
	}
	return p, nil
}

func windowsLines(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
}

// nearestLineHint locates the closest matching line in content for a failed edit_file,
// multi_edit, or patch_files block so the model can jump straight to the right line range.
func nearestLineHint(content, oldText string) string {
	oldLines := strings.Split(oldText, "\n")
	firstLine := ""
	longestLine := ""
	for _, l := range oldLines {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		if firstLine == "" {
			firstLine = t
		}
		if len(t) > len(longestLine) {
			longestLine = t
		}
	}
	if firstLine == "" {
		return ""
	}
	contentLines := strings.Split(content, "\n")
	// Pass 1: exact trimmed match on first non-empty line or longest distinctive line.
	for _, anchor := range []string{firstLine, longestLine} {
		if anchor == "" {
			continue
		}
		for i, l := range contentLines {
			if strings.TrimSpace(l) == anchor {
				return fmt.Sprintf(" (hint: similar line near line %d; call read_file around that line)", i+1)
			}
		}
	}
	// Pass 2: token overlap fallback when line 1 had a minor typo.
	tokens := tokenizeExplorerQuery(longestLine)
	if len(tokens) < 2 {
		return ""
	}
	bestLine, bestScore := -1, 1
	for i, l := range contentLines {
		lower := strings.ToLower(l)
		score := 0
		for _, tok := range tokens {
			if strings.Contains(lower, tok) {
				score++
			}
		}
		if score > bestScore {
			bestScore = score
			bestLine = i + 1
		}
	}
	if bestLine > 0 {
		return fmt.Sprintf(" (hint: closest matching line near line %d; call read_file around that line)", bestLine)
	}
	return ""
}

// Trim only identical edges. Reorders, repeated lines and trailing newlines stay visible.
func (p *fileProposal) preview() (string, error) {
	before, after := strings.Split(p.before, "\n"), strings.Split(p.after, "\n")
	if !p.exists {
		before = nil
	}
	start := 0
	for start < len(before) && start < len(after) && before[start] == after[start] {
		start++
	}
	endOld, endNew := len(before), len(after)
	for endOld > start && endNew > start && before[endOld-1] == after[endNew-1] {
		endOld--
		endNew--
	}
	var out strings.Builder
	fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", start+1, endOld-start, start+1, endNew-start)
	line := func(prefix, s string) {
		out.WriteString(prefix)
		out.WriteString(strings.ReplaceAll(s, "\r", "␍"))
		out.WriteByte('\n')
	}
	for _, s := range before[max(0, start-2):start] {
		line("  ", s)
	}
	for _, s := range before[start:endOld] {
		line("- ", s)
	}
	for _, s := range after[start:endNew] {
		line("+ ", s)
	}
	for _, s := range after[endNew:min(len(after), endNew+2)] {
		line("  ", s)
	}
	if out.Len() > 64<<10 || strings.Count(out.String(), "\n") > 1000 {
		return "", fmt.Errorf("change too large to review. Split into smaller edit_file calls")
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}

var commitMu sync.Mutex

func (p *fileProposal) commit(ctx context.Context) error {
	commitMu.Lock()
	defer commitMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := safeWorkspacePath(p.root, p.path)
	if err != nil || target != p.absolute {
		return fmt.Errorf("workspace path changed")
	}
	if !p.exists {
		if err := os.MkdirAll(filepath.Dir(p.absolute), 0755); err != nil {
			return err
		}
	}
	f, err := os.CreateTemp(filepath.Dir(p.absolute), ".crypton-edit-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(p.after)
	if err == nil {
		err = f.Chmod(p.mode)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	current, err := inspectSource(p.root, p.path)
	if err != nil {
		return err
	}
	if current.absolute != p.absolute || current.exists != p.exists || current.before != p.before || current.mode != p.mode {
		return fmt.Errorf("file changed while awaiting approval. Read it again before proposing an edit")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(f.Name(), p.absolute)
}

func readSourceRange(root, path string, start, end int) (string, string) {
	p, err := inspectSource(root, path)
	if err != nil {
		return "Error: " + err.Error(), "Read failed"
	}
	if !p.exists {
		return "Error: file not found", "Not found"
	}
	lines := strings.Split(p.before, "\n")
	if start == 0 {
		start = 1
	}
	if end == 0 || end > len(lines) {
		end = len(lines)
	}
	if start < 1 || start > end {
		return fmt.Sprintf("Error: invalid line range. File has %d lines", len(lines)), "Invalid range"
	}
	var out strings.Builder
	last := start - 1
	for i := start; i <= end; i++ {
		numbered := fmt.Sprintf("%d: %s\n", i, lines[i-1])
		if out.Len()+len(numbered) > 12000 {
			break
		}
		out.WriteString(numbered)
		last = i
	}
	if last < start {
		return "Error: single line exceeds 12000 bytes", "Line too large"
	}
	summary := fmt.Sprintf("Lines %d–%d of %d", start, last, len(lines))
	result := summary + "\n" + out.String()
	if last < end {
		result += fmt.Sprintf("... [truncated at 12KB; %d more lines remain. Use file_outline or read_file(path=%q, start_line=%d) to continue.]\n", len(lines)-last, path, last+1)
	}
	return result, summary
}
