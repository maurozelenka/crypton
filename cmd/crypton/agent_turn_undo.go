package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type turnFileSnapshot struct {
	relPath string
	existed bool
	before  string
	mode    os.FileMode
}

type turnRecord struct {
	turnID    string
	workspace string
	files     []turnFileSnapshot
	seen      map[string]bool
	bytes     int
}

// turnRollbackStore snapshots the pre-turn state of every file modified or created
// in an agent turn so an entire multi-file turn can be rolled back atomically even
// in workspaces that do not use Git.
type turnRollbackStore struct {
	mu      sync.Mutex
	turns   []*turnRecord
	byID    map[string]*turnRecord
	totalSz int
}

const (
	maxRollbackTurns = 20
	maxRollbackBytes = 32 << 20
)

func (s *turnRollbackStore) record(turnID string, proposal fileProposal) {
	if s == nil || turnID == "" || proposal.root == "" || proposal.path == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byID == nil {
		s.byID = make(map[string]*turnRecord)
	}
	rec, ok := s.byID[turnID]
	if !ok {
		rec = &turnRecord{
			turnID:    turnID,
			workspace: proposal.root,
			seen:      make(map[string]bool),
		}
		s.turns = append(s.turns, rec)
		s.byID[turnID] = rec
	}
	if rec.seen[proposal.path] {
		// Keep the earliest pre-turn snapshot so rolling back restores the exact original state.
		return
	}
	rec.seen[proposal.path] = true
	snap := turnFileSnapshot{
		relPath: proposal.path,
		existed: proposal.exists,
		before:  proposal.before,
		mode:    proposal.mode,
	}
	if snap.mode == 0 {
		snap.mode = 0o644
	}
	rec.files = append(rec.files, snap)
	rec.bytes += len(snap.before)
	s.totalSz += len(snap.before)

	for len(s.turns) > maxRollbackTurns || s.totalSz > maxRollbackBytes {
		oldest := s.turns[0]
		s.turns = s.turns[1:]
		delete(s.byID, oldest.turnID)
		s.totalSz -= oldest.bytes
	}
}

func (s *turnRollbackStore) rollback(ctx context.Context, turnID, workspace string) ([]string, error) {
	if s == nil || turnID == "" || workspace == "" {
		return nil, fmt.Errorf("missing turnId or workspace")
	}
	absWorkspace, err := safeWorkspacePath(workspace, "")
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	rec, ok := s.byID[turnID]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("turn %s is not available for rollback", turnID)
	}
	recRoot, rerr := safeWorkspacePath(rec.workspace, "")
	if rerr != nil || recRoot != absWorkspace {
		s.mu.Unlock()
		return nil, fmt.Errorf("workspace mismatch for turn %s", turnID)
	}
	snaps := make([]turnFileSnapshot, len(rec.files))
	copy(snaps, rec.files)
	s.mu.Unlock()

	commitMu.Lock()
	defer commitMu.Unlock()

	restored := make([]string, 0, len(snaps))
	for i := len(snaps) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return restored, ctx.Err()
		}
		snap := snaps[i]
		target, err := safeWorkspacePath(absWorkspace, snap.relPath)
		if err != nil {
			return restored, err
		}
		if !snap.existed {
			info, statErr := os.Lstat(target)
			if statErr == nil && info.Mode().IsRegular() {
				if err := os.Remove(target); err != nil {
					return restored, err
				}
			}
			restored = append(restored, snap.relPath)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return restored, err
		}
		tmp, err := os.CreateTemp(filepath.Dir(target), ".crypton-rollback-*")
		if err != nil {
			return restored, err
		}
		tmpName := tmp.Name()
		_, werr := tmp.WriteString(snap.before)
		if werr == nil {
			werr = tmp.Chmod(snap.mode)
		}
		if werr == nil {
			werr = tmp.Sync()
		}
		cerr := tmp.Close()
		if werr != nil {
			_ = os.Remove(tmpName)
			return restored, werr
		}
		if cerr != nil {
			_ = os.Remove(tmpName)
			return restored, cerr
		}
		if err := os.Rename(tmpName, target); err != nil {
			_ = os.Remove(tmpName)
			return restored, err
		}
		restored = append(restored, snap.relPath)
	}

	s.mu.Lock()
	if cur, exists := s.byID[turnID]; exists {
		delete(s.byID, turnID)
		s.totalSz -= cur.bytes
		for i, t := range s.turns {
			if t.turnID == turnID {
				s.turns = append(s.turns[:i], s.turns[i+1:]...)
				break
			}
		}
	}
	s.mu.Unlock()
	return restored, nil
}

func (s *Server) handleAgentUndoTurn(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		TurnID    string `json:"turnId"`
		Workspace string `json:"workspace"`
	}
	if readJSONBody(r, &body) != nil || body.TurnID == "" || body.Workspace == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing turnId or workspace"})
		return
	}
	restored, err := s.turnRollbacks.rollback(r.Context(), body.TurnID, body.Workspace)
	if err != nil {
		sendJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	s.index.invalidate(body.Workspace)
	sendJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"restored": restored,
	})
}

type turnFileDiff struct {
	Path      string `json:"path"`
	Status    string `json:"status"` // "modified" | "created" | "deleted"
	Added     int    `json:"added"`
	Removed   int    `json:"removed"`
	Patch     string `json:"patch"`
	CanUndo   bool   `json:"canUndo"`
}

type turnDiffSummary struct {
	TurnID    string         `json:"turnId"`
	Workspace string         `json:"workspace"`
	Source    string         `json:"source"` // "rollback_store" | "git_checkpoint" | "none"
	Files     []turnFileDiff `json:"files"`
}

func computeSimpleUnifiedDiff(path, before, after string) (added, removed int, patch string) {
	oldLines := []string{}
	if before != "" {
		oldLines = strings.Split(strings.ReplaceAll(before, "\r\n", "\n"), "\n")
	}
	newLines := []string{}
	if after != "" {
		newLines = strings.Split(strings.ReplaceAll(after, "\r\n", "\n"), "\n")
	}
	oldCounts := map[string]int{}
	for _, l := range oldLines {
		oldCounts[l]++
	}
	newCounts := map[string]int{}
	for _, l := range newLines {
		newCounts[l]++
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "--- a/%s\n+++ b/%s\n", path, path)
	// Emit line-aligned unified diff preserving context cleanly for small/medium files.
	maxL := len(oldLines)
	if len(newLines) > maxL {
		maxL = len(newLines)
	}
	emitted := 0
	for i := 0; i < maxL && emitted < 220; i++ {
		hasO := i < len(oldLines)
		hasN := i < len(newLines)
		if hasO && hasN && oldLines[i] == newLines[i] {
			continue
		}
		if hasO {
			removed++
			fmt.Fprintf(&sb, "-%s\n", oldLines[i])
			emitted++
		}
		if hasN {
			added++
			fmt.Fprintf(&sb, "+%s\n", newLines[i])
			emitted++
		}
	}
	if emitted >= 220 {
		sb.WriteString("... [diff preview truncated]\n")
	}
	return added, removed, strings.TrimRight(sb.String(), "\n")
}

func (s *turnRollbackStore) inspectTurnDiff(ctx context.Context, turnID, workspace string) (turnDiffSummary, error) {
	if turnID == "" || workspace == "" {
		return turnDiffSummary{}, fmt.Errorf("missing turnId or workspace")
	}
	absWorkspace, err := safeWorkspacePath(workspace, "")
	if err != nil {
		return turnDiffSummary{}, err
	}

	var snaps []turnFileSnapshot
	if s != nil {
		s.mu.Lock()
		if rec, ok := s.byID[turnID]; ok {
			if recRoot, rerr := safeWorkspacePath(rec.workspace, ""); rerr == nil && recRoot == absWorkspace {
				snaps = make([]turnFileSnapshot, len(rec.files))
				copy(snaps, rec.files)
			}
		}
		s.mu.Unlock()
	}

	if len(snaps) > 0 {
		out := turnDiffSummary{TurnID: turnID, Workspace: workspace, Source: "rollback_store"}
		for _, snap := range snaps {
			abs, err := safeWorkspacePath(absWorkspace, snap.relPath)
			if err != nil {
				continue
			}
			raw, rerr := os.ReadFile(abs)
			after := ""
			existsNow := rerr == nil
			if existsNow {
				after = string(raw)
			}
			status := "modified"
			if !snap.existed && existsNow {
				status = "created"
			} else if snap.existed && !existsNow {
				status = "deleted"
			}
			add, rem, patch := computeSimpleUnifiedDiff(snap.relPath, snap.before, after)
			out.Files = append(out.Files, turnFileDiff{
				Path:    snap.relPath,
				Status:  status,
				Added:   add,
				Removed: rem,
				Patch:   patch,
				CanUndo: true,
			})
		}
		return out, nil
	}

	// Fallback to Git checkpoint ref if turn snapshot is no longer in RAM.
	if numstat, patch, gerr := queryCheckpointDiff(ctx, workspace, turnID); gerr == nil && (numstat != "" || patch != "") {
		out := turnDiffSummary{TurnID: turnID, Workspace: workspace, Source: "git_checkpoint"}
		for _, line := range strings.Split(numstat, "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 3 {
				var a, r int
				_, _ = fmt.Sscanf(fields[0], "%d", &a)
				_, _ = fmt.Sscanf(fields[1], "%d", &r)
				out.Files = append(out.Files, turnFileDiff{
					Path:    strings.Join(fields[2:], " "),
					Status:  "modified",
					Added:   a,
					Removed: r,
					Patch:   patch,
					CanUndo: false,
				})
			}
		}
		return out, nil
	}

	return turnDiffSummary{TurnID: turnID, Workspace: workspace, Source: "none"}, nil
}

// rollbackSingleFile restores ONLY one specific file modified during a turn without
// reverting other files touched by the same turn.
func (s *turnRollbackStore) rollbackSingleFile(ctx context.Context, turnID, workspace, relPath string) error {
	if s == nil || turnID == "" || workspace == "" || strings.TrimSpace(relPath) == "" {
		return fmt.Errorf("missing turnId, workspace, or path")
	}
	absWorkspace, err := safeWorkspacePath(workspace, "")
	if err != nil {
		return err
	}
	want := filepath.ToSlash(strings.TrimSpace(relPath))

	s.mu.Lock()
	rec, ok := s.byID[turnID]
	if !ok {
		s.mu.Unlock()
		return fmt.Errorf("turn %s is not available for selective rollback", turnID)
	}
	recRoot, rerr := safeWorkspacePath(rec.workspace, "")
	if rerr != nil || recRoot != absWorkspace {
		s.mu.Unlock()
		return fmt.Errorf("workspace mismatch for turn %s", turnID)
	}
	foundIdx := -1
	var snap turnFileSnapshot
	for i, f := range rec.files {
		if filepath.ToSlash(f.relPath) == want {
			foundIdx = i
			snap = f
			break
		}
	}
	s.mu.Unlock()
	if foundIdx < 0 {
		return fmt.Errorf("file %q was not recorded in turn %s", want, turnID)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	commitMu.Lock()
	defer commitMu.Unlock()
	target, err := safeWorkspacePath(absWorkspace, snap.relPath)
	if err != nil {
		return err
	}
	if !snap.existed {
		if info, statErr := os.Lstat(target); statErr == nil && info.Mode().IsRegular() {
			if err := os.Remove(target); err != nil {
				return err
			}
		}
	} else {
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		tmp, err := os.CreateTemp(filepath.Dir(target), ".crypton-undofile-*")
		if err != nil {
			return err
		}
		tmpName := tmp.Name()
		_, werr := tmp.WriteString(snap.before)
		if werr == nil {
			werr = tmp.Chmod(snap.mode)
		}
		if werr == nil {
			werr = tmp.Sync()
		}
		cerr := tmp.Close()
		if werr != nil || cerr != nil {
			_ = os.Remove(tmpName)
			if werr != nil {
				return werr
			}
			return cerr
		}
		if err := renameWithRetry(tmpName, target); err != nil {
			_ = os.Remove(tmpName)
			return err
		}
	}

	// Remove restored file from the turn snapshot so subsequent rollbacks stay consistent.
	s.mu.Lock()
	if cur, exists := s.byID[turnID]; exists {
		newFiles := make([]turnFileSnapshot, 0, len(cur.files))
		for _, f := range cur.files {
			if filepath.ToSlash(f.relPath) == want {
				cur.bytes -= len(f.before)
				s.totalSz -= len(f.before)
				delete(cur.seen, f.relPath)
				continue
			}
			newFiles = append(newFiles, f)
		}
		cur.files = newFiles
	}
	s.mu.Unlock()
	return nil
}

func (s *Server) handleAgentTurnDiff(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	turnID := strings.TrimSpace(r.URL.Query().Get("turnId"))
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	rep, err := s.turnRollbacks.inspectTurnDiff(r.Context(), turnID, ws)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, rep)
}

func (s *Server) handleAgentUndoFile(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		TurnID    string `json:"turnId"`
		Workspace string `json:"workspace"`
		Path      string `json:"path"`
	}
	if readJSONBody(r, &body) != nil || body.TurnID == "" || body.Workspace == "" || strings.TrimSpace(body.Path) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing turnId, workspace, or path"})
		return
	}
	if err := s.turnRollbacks.rollbackSingleFile(r.Context(), body.TurnID, body.Workspace, body.Path); err != nil {
		sendJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	s.index.invalidate(body.Workspace)
	sendJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"restored": body.Path,
	})
}
