package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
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
