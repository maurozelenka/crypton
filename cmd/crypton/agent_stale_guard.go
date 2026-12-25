package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

type fileStamp struct {
	modNano int64
	size    int64
}

// turnFileTracker records the exact (modTimeNano, size) of every workspace file read
// or written during an agent turn. If a file changes externally on disk (for example
// via an IDE save, formatter, or shell command) between the agent's last read and a
// subsequent edit/overwrite, checkBeforeMutate blocks the stale mutation and tells
// the model to re-read the file first.
type turnFileTracker struct {
	mu     sync.Mutex
	stamps map[string]fileStamp
}

func newTurnFileTracker() *turnFileTracker {
	return &turnFileTracker{
		stamps: make(map[string]fileStamp),
	}
}

func (t *turnFileTracker) recordPath(root, relPath string) {
	if t == nil || root == "" || relPath == "" {
		return
	}
	absPath, err := safeWorkspacePath(root, relPath)
	if err != nil {
		return
	}
	t.recordAbs(absPath)
}

func canonicalStampPath(p string) string {
	clean := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil && resolved != "" {
		clean = filepath.Clean(resolved)
	} else {
		dir := filepath.Dir(clean)
		base := filepath.Base(clean)
		if resolvedDir, derr := filepath.EvalSymlinks(dir); derr == nil && resolvedDir != "" {
			clean = filepath.Join(resolvedDir, base)
		}
	}
	if abs, err := filepath.Abs(clean); err == nil && abs != "" {
		clean = filepath.Clean(abs)
	}
	return clean
}

func (t *turnFileTracker) recordAbs(absPath string) {
	if t == nil || absPath == "" {
		return
	}
	info, err := os.Lstat(absPath)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	t.mu.Lock()
	if t.stamps == nil {
		t.stamps = make(map[string]fileStamp)
	}
	t.stamps[canonicalStampPath(absPath)] = fileStamp{
		modNano: info.ModTime().UnixNano(),
		size:    info.Size(),
	}
	t.mu.Unlock()
}

// checkBeforeMutate verifies that if absPath was previously read in this turn, its
// on-disk metadata has not drifted externally before applying an edit or overwrite.
func (t *turnFileTracker) checkBeforeMutate(absPath, displayPath string) error {
	if t == nil || absPath == "" {
		return nil
	}
	clean := canonicalStampPath(absPath)
	t.mu.Lock()
	prev, seen := t.stamps[clean]
	t.mu.Unlock()
	if !seen {
		return nil
	}
	info, err := os.Lstat(clean)
	if os.IsNotExist(err) {
		return fmt.Errorf("file %s was deleted externally since you read it. Inspect the workspace before modifying it", displayPath)
	}
	if err != nil {
		return nil
	}
	if info.ModTime().UnixNano() != prev.modNano || info.Size() != prev.size {
		return fmt.Errorf("file %s changed on disk since you last read it (external edit or command). Call read_file on %s before modifying it", displayPath, displayPath)
	}
	return nil
}

// detectExternalChanges proactively checks all tracked workspace files between agent steps
// so if a shell command or editor save modified files on disk, the model is informed before
// reasoning from stale contents. Returns relative paths of changed/deleted files.
func (t *turnFileTracker) detectExternalChanges(workspaceRoot string) []string {
	if t == nil || workspaceRoot == "" {
		return nil
	}
	rootClean := canonicalStampPath(workspaceRoot)
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.stamps) == 0 {
		return nil
	}
	var changed []string
	for absPath, prev := range t.stamps {
		info, err := os.Lstat(absPath)
		if os.IsNotExist(err) {
			if rel, rerr := filepath.Rel(rootClean, absPath); rerr == nil {
				changed = append(changed, filepath.ToSlash(rel)+" (deleted)")
			}
			continue
		}
		if err != nil {
			continue
		}
		if info.ModTime().UnixNano() != prev.modNano || info.Size() != prev.size {
			if rel, rerr := filepath.Rel(rootClean, absPath); rerr == nil {
				changed = append(changed, filepath.ToSlash(rel))
			}
			// Keep the stale stamp intact so checkBeforeMutate still enforces a fresh read_file before editing!
		}
	}
	sort.Strings(changed)
	return changed
}
