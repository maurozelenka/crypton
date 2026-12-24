package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// workspaceLeaseManager provides T3Code-inspired per-workspace read/write concurrency leases.
// Multiple read-only agent turns (Red/CTI/GRC/DFIR/Plan) share a workspace concurrently,
// while mutating turns acquire an exclusive lease on the canonical workspace path.
type workspaceLeaseEntry struct {
	mu      sync.Mutex
	readers int
	writer  bool
	notify  chan struct{}
}

type workspaceLeaseManager struct {
	mu      sync.Mutex
	entries map[string]*workspaceLeaseEntry
}

var defaultWorkspaceLeases = &workspaceLeaseManager{
	entries: make(map[string]*workspaceLeaseEntry),
}

func canonicalWorkspaceLeaseKey(workspaceRoot string) string {
	clean := strings.TrimSpace(workspaceRoot)
	if clean == "" {
		return ""
	}
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	if realPath, err := filepath.EvalSymlinks(clean); err == nil {
		clean = realPath
	}
	clean = filepath.Clean(clean)
	if runtime.GOOS == "windows" {
		clean = strings.ToLower(clean)
	}
	return clean
}

func (m *workspaceLeaseManager) entryFor(key string) *workspaceLeaseEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.entries == nil {
		m.entries = make(map[string]*workspaceLeaseEntry)
	}
	e, ok := m.entries[key]
	if !ok {
		e = &workspaceLeaseEntry{notify: make(chan struct{})}
		m.entries[key] = e
	}
	return e
}

// acquire grabs either a shared read lease (exclusive=false) or an exclusive write lease
// (exclusive=true) on workspaceRoot, respecting context cancellation.
func (m *workspaceLeaseManager) acquire(ctx context.Context, workspaceRoot string, exclusive bool) (func(), error) {
	key := canonicalWorkspaceLeaseKey(workspaceRoot)
	if key == "" {
		return func() {}, nil
	}
	e := m.entryFor(key)
	for {
		e.mu.Lock()
		if exclusive {
			if !e.writer && e.readers == 0 {
				e.writer = true
				e.mu.Unlock()
				released := false
				return func() {
					e.mu.Lock()
					if !released {
						released = true
						e.writer = false
						close(e.notify)
						e.notify = make(chan struct{})
					}
					e.mu.Unlock()
				}, nil
			}
		} else {
			if !e.writer {
				e.readers++
				e.mu.Unlock()
				released := false
				return func() {
					e.mu.Lock()
					if !released {
						released = true
						e.readers--
						if e.readers <= 0 {
							e.readers = 0
							close(e.notify)
							e.notify = make(chan struct{})
						}
					}
					e.mu.Unlock()
				}, nil
			}
		}
		waitCh := e.notify
		e.mu.Unlock()

		select {
		case <-waitCh:
		case <-ctx.Done():
			return func() {}, fmt.Errorf("workspace %q is busy with another active turn (%w)", filepath.Base(workspaceRoot), ctx.Err())
		}
	}
}

// readSubtreeWithSymbols implements Freebuff's read_subtree pattern enhanced with inline
// top-level declarations so an agent can map an entire module's structure in a single tool call.
func readSubtreeWithSymbols(ctx context.Context, workspaceRoot, subdir string, maxDepth, maxChars int) (string, string, error) {
	root := strings.TrimSpace(workspaceRoot)
	if root == "" {
		return "", "No workspace", fmt.Errorf("no local project folder is currently selected")
	}
	target := root
	if strings.TrimSpace(subdir) != "" {
		var err error
		target, err = safeWorkspacePath(root, subdir)
		if err != nil {
			return "", "Invalid path", err
		}
	}
	info, err := os.Stat(target)
	if err != nil {
		return "", "Not found", err
	}
	if !info.IsDir() {
		return "", "Not a directory", fmt.Errorf("%s is a file; use read_file or file_outline", subdir)
	}
	if maxDepth <= 0 || maxDepth > 6 {
		maxDepth = 3
	}
	if maxChars <= 0 || maxChars > 24000 {
		maxChars = 10000
	}

	var sb strings.Builder
	displayRoot := strings.TrimSpace(subdir)
	if displayRoot == "" {
		displayRoot = "."
	}
	fmt.Fprintf(&sb, "Subtree %s (max_depth=%d):\n", filepath.ToSlash(displayRoot), maxDepth)

	fileCount := 0
	truncated := false
	var walk func(dir string, depth int, indent string)
	walk = func(dir string, depth int, indent string) {
		if ctx.Err() != nil || truncated || depth > maxDepth {
			return
		}
		entries, rerr := os.ReadDir(dir)
		if rerr != nil {
			return
		}
		sort.Slice(entries, func(i, j int) bool {
			di, dj := entries[i].IsDir(), entries[j].IsDir()
			if di != dj {
				return di
			}
			return entries[i].Name() < entries[j].Name()
		})
		for _, entry := range entries {
			if ctx.Err() != nil || truncated {
				return
			}
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			name := entry.Name()
			if entry.IsDir() {
				if skipDirs[name] || name == ".idea" || name == ".vscode" {
					continue
				}
				line := fmt.Sprintf("%s%s/\n", indent, name)
				if sb.Len()+len(line) > maxChars {
					truncated = true
					return
				}
				sb.WriteString(line)
				if depth < maxDepth {
					walk(filepath.Join(dir, name), depth+1, indent+"  ")
				}
				continue
			}
			fileCount++
			syms := quickTopLevelSymbols(filepath.Join(dir, name), 5)
			var line string
			if syms != "" {
				line = fmt.Sprintf("%s%s  [%s]\n", indent, name, syms)
			} else {
				line = fmt.Sprintf("%s%s\n", indent, name)
			}
			if sb.Len()+len(line) > maxChars {
				truncated = true
				return
			}
			sb.WriteString(line)
		}
	}
	walk(target, 1, "  ")
	if truncated {
		sb.WriteString("... [subtree truncated; pass a narrower subdir to inspect deeper]\n")
	}
	return strings.TrimRight(sb.String(), "\n"), fmt.Sprintf("%d files mapped", fileCount), nil
}

func quickTopLevelSymbols(absPath string, limit int) string {
	ext := strings.ToLower(filepath.Ext(absPath))
	switch ext {
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".py", ".rs", ".java", ".cs":
	default:
		return ""
	}
	info, err := os.Stat(absPath)
	if err != nil || info.Size() == 0 || info.Size() > 256*1024 {
		return ""
	}
	f, err := os.Open(absPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	var head [256]byte
	n, _ := f.Read(head[:])
	if n == 0 || bytes.IndexByte(head[:n], 0) >= 0 {
		return ""
	}
	_, _ = f.Seek(0, 0)
	var syms []string
	sc := bufio.NewScanner(f)
	lineNo := 0
	for sc.Scan() && lineNo < 260 && len(syms) < limit {
		lineNo++
		line := sc.Text()
		if m := declarations.FindStringSubmatch(line); m != nil {
			syms = append(syms, fmt.Sprintf("%s:L%d", m[2], lineNo))
		}
	}
	return strings.Join(syms, ", ")
}
