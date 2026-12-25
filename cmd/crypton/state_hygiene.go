package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type stateMetaManifest struct {
	SchemaVersion int               `json:"schemaVersion"`
	UpdatedAt     string            `json:"updatedAt"`
	Files         map[string]string `json:"files"`
}

type maintenanceReport struct {
	SchemaVersion  int      `json:"schemaVersion"`
	StampedFiles   int      `json:"stampedFiles"`
	PrunedTrees    []string `json:"prunedWorktrees,omitempty"`
	RemainingTrees int      `json:"remainingWorktrees"`
}

func runWorkspaceMaintenance(ctx context.Context, workspace string, forcePrune bool) maintenanceReport {
	rep := maintenanceReport{SchemaVersion: 1}
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		return rep
	}
	cryptonDir := filepath.Join(ws, ".crypton")
	_ = os.MkdirAll(cryptonDir, 0o700)
	meta := stateMetaManifest{
		SchemaVersion: 1,
		UpdatedAt:     time.Now().UTC().Format(time.RFC3339),
		Files:         make(map[string]string),
	}
	if entries, err := os.ReadDir(cryptonDir); err == nil {
		for _, ent := range entries {
			if ent.IsDir() || ent.Name() == "state_meta.json" {
				continue
			}
			if strings.HasSuffix(ent.Name(), ".json") || strings.HasSuffix(ent.Name(), ".jsonl") {
				if info, ierr := ent.Info(); ierr == nil {
					meta.Files[ent.Name()] = info.ModTime().UTC().Format(time.RFC3339)
					rep.StampedFiles++
				}
			}
		}
	}
	if b, err := json.MarshalIndent(meta, "", "  "); err == nil {
		_ = atomicWriteJSONDurable(filepath.Join(cryptonDir, "state_meta.json"), b)
	}

	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(c, "git", "worktree", "list", "--porcelain")
	cmd.Dir = ws
	hideCmdWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return rep
	}
	cutoff := time.Now().Add(-24 * time.Hour)
	for _, ln := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		if !strings.HasPrefix(ln, "worktree ") {
			continue
		}
		wtPath := strings.TrimSpace(strings.TrimPrefix(ln, "worktree "))
		base := strings.ToLower(filepath.Base(wtPath))
		if !strings.Contains(base, "crypton-swarm") && !strings.Contains(base, "wt-") {
			continue
		}
		rep.RemainingTrees++
		info, serr := os.Stat(wtPath)
		stale := serr != nil || info.ModTime().Before(cutoff)
		if forcePrune || stale {
			rm := exec.CommandContext(c, "git", "worktree", "remove", "--force", wtPath)
			rm.Dir = ws
			hideCmdWindow(rm)
			if rm.Run() == nil {
				rep.PrunedTrees = append(rep.PrunedTrees, wtPath)
				rep.RemainingTrees--
			}
		}
	}
	pruneCmd := exec.CommandContext(c, "git", "worktree", "prune")
	pruneCmd.Dir = ws
	hideCmdWindow(pruneCmd)
	_ = pruneCmd.Run()
	return rep
}

func (s *Server) handleAgentMaintenanceHygiene(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Workspace  string `json:"workspace"`
		ForcePrune bool   `json:"forcePrune"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Workspace) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace"})
		return
	}
	rep := runWorkspaceMaintenance(r.Context(), body.Workspace, body.ForcePrune)
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "report": rep})
}
