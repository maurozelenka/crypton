package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

func anyToInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case int64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	default:
		return 0
	}
}

const (
	toolOutputSpillThresholdSSE   = 12500
	toolOutputSpillThresholdModel = 24000
	toolOutputMaxFiles            = 40
	toolOutputMaxFileBytes        = 2 * 1024 * 1024 // 2 MiB per spilled output
	toolOutputMaxResponseChars    = 16000
)

type spilledOutputMeta struct {
	id         string
	tool       string
	path       string
	totalBytes int
	totalLines int
}

// toolOutputStore persists oversized tool outputs to a bounded per-process temp
// directory (Freebuff / Claude Code spill-to-disk pattern) so trimmed middle lines
// remain inspectable via read_tool_output without re-running commands.
type toolOutputStore struct {
	mu       sync.Mutex
	dir      string
	maxFiles int
	maxBytes int
	entries  map[string]spilledOutputMeta
	order    []string
}

func newToolOutputStore(dir string) *toolOutputStore {
	return &toolOutputStore{
		dir:      dir,
		maxFiles: toolOutputMaxFiles,
		maxBytes: toolOutputMaxFileBytes,
		entries:  make(map[string]spilledOutputMeta),
	}
}

var defaultToolOutputs = newToolOutputStore(
	filepath.Join(os.TempDir(), fmt.Sprintf("crypton-tool-outputs-%d", os.Getpid())),
)

func isValidOutputID(id string) bool {
	if len(id) != 12 || !strings.HasPrefix(id, "out_") {
		return false
	}
	for i := 4; i < len(id); i++ {
		c := id[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func (s *toolOutputStore) store(toolName, content string) (string, int, int, error) {
	if s == nil {
		return "", 0, 0, fmt.Errorf("output store unavailable")
	}
	maxBytes := s.maxBytes
	if maxBytes <= 0 {
		maxBytes = toolOutputMaxFileBytes
	}
	payload := content
	if len(payload) > maxBytes {
		payload = payload[:maxBytes]
	}
	lines := strings.Count(payload, "\n") + 1
	var raw [4]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", 0, 0, err
	}
	id := "out_" + hex.EncodeToString(raw[:])

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil {
		s.entries = make(map[string]spilledOutputMeta)
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", 0, 0, err
	}
	fullPath := filepath.Join(s.dir, id+".txt")
	if err := os.WriteFile(fullPath, []byte(payload), 0o600); err != nil {
		return "", 0, 0, err
	}
	s.entries[id] = spilledOutputMeta{
		id:         id,
		tool:       toolName,
		path:       fullPath,
		totalBytes: len(payload),
		totalLines: lines,
	}
	s.order = append(s.order, id)
	maxFiles := s.maxFiles
	if maxFiles <= 0 {
		maxFiles = toolOutputMaxFiles
	}
	for len(s.order) > maxFiles {
		evictID := s.order[0]
		s.order = s.order[1:]
		if meta, ok := s.entries[evictID]; ok {
			_ = os.Remove(meta.path)
			delete(s.entries, evictID)
		}
	}
	return id, len(payload), lines, nil
}

func (s *toolOutputStore) read(id string, offset, limit int, query string) (string, string, error) {
	id = strings.TrimSpace(id)
	if !isValidOutputID(id) {
		return "", "Invalid output ID", fmt.Errorf("invalid output id %q (expected out_<8 hex chars>)", id)
	}
	s.mu.Lock()
	meta, ok := s.entries[id]
	s.mu.Unlock()
	if !ok {
		return "", "Output not found", fmt.Errorf("tool output %s not found or expired", id)
	}
	f, err := os.Open(meta.path)
	if err != nil {
		return "", "Output unavailable", fmt.Errorf("could not open %s: %w", id, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)

	q := strings.TrimSpace(query)
	if q != "" {
		if offset < 0 {
			offset = 0
		}
		if limit <= 0 {
			limit = 80
		}
		if limit > 200 {
			limit = 200
		}
		qLower := strings.ToLower(q)
		var sb strings.Builder
		matched := 0
		emitted := 0
		lineNo := 0
		truncatedByChars := false
		for scanner.Scan() {
			lineNo++
			line := scanner.Text()
			if !strings.Contains(strings.ToLower(line), qLower) {
				continue
			}
			matched++
			if matched <= offset {
				continue
			}
			if emitted >= limit {
				continue
			}
			entry := fmt.Sprintf("L%d: %s\n", lineNo, line)
			if len(entry) > 600 {
				entry = entry[:600] + "...\n"
			}
			if sb.Len()+len(entry) > toolOutputMaxResponseChars {
				truncatedByChars = true
				break
			}
			sb.WriteString(entry)
			emitted++
		}
		if err := scanner.Err(); err != nil {
			return "", "Read error", err
		}
		if emitted == 0 {
			return fmt.Sprintf("No matches for %q in %s (%s, %d lines, %d bytes).", q, id, meta.tool, meta.totalLines, meta.totalBytes), "0 matches", nil
		}
		header := fmt.Sprintf("Matches for %q in %s (%s, showing %d of %d matching lines, total %d lines):\n", q, id, meta.tool, emitted, matched, meta.totalLines)
		footer := ""
		if truncatedByChars || matched > offset+emitted {
			footer = fmt.Sprintf("\n... [more matches available; pass offset=%d to continue]", offset+emitted)
		}
		return header + sb.String() + footer, fmt.Sprintf("%d match(es)", emitted), nil
	}

	// Line-range pagination mode (1-based offset).
	if offset < 1 {
		offset = 1
	}
	if limit <= 0 {
		limit = 120
	}
	if limit > 300 {
		limit = 300
	}
	endLine := offset + limit - 1
	var sb strings.Builder
	lineNo := 0
	emitted := 0
	lastEmitted := offset - 1
	truncatedByChars := false
	for scanner.Scan() {
		lineNo++
		if lineNo < offset {
			continue
		}
		if lineNo > endLine {
			break
		}
		line := scanner.Text()
		entry := fmt.Sprintf("%d: %s\n", lineNo, line)
		if sb.Len()+len(entry) > toolOutputMaxResponseChars {
			truncatedByChars = true
			break
		}
		sb.WriteString(entry)
		emitted++
		lastEmitted = lineNo
	}
	if err := scanner.Err(); err != nil {
		return "", "Read error", err
	}
	if emitted == 0 {
		return fmt.Sprintf("Offset %d exceeds %s length (%d lines).", offset, id, meta.totalLines), "Past EOF", nil
	}
	header := fmt.Sprintf("%s (%s, lines %d-%d of %d, %d bytes):\n", id, meta.tool, offset, lastEmitted, meta.totalLines, meta.totalBytes)
	footer := ""
	if truncatedByChars || lastEmitted < meta.totalLines {
		footer = fmt.Sprintf("\n... [more lines remaining; call read_tool_output(id=%q, offset=%d, limit=%d) or pass query]", id, lastEmitted+1, limit)
	}
	return header + sb.String() + footer, fmt.Sprintf("Lines %d-%d", offset, lastEmitted), nil
}

func (s *toolOutputStore) count() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}

func (s *toolOutputStore) cleanup() {
	if s == nil {
		return
	}
	s.mu.Lock()
	dir := s.dir
	s.entries = make(map[string]spilledOutputMeta)
	s.order = nil
	s.mu.Unlock()
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}
