package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

type stagedProposal struct {
	ID          string `json:"id"`
	Workspace   string `json:"workspace"`
	Path        string `json:"path"`
	Before      string `json:"-"`
	After       string `json:"-"`
	UnifiedDiff string `json:"unifiedDiff"`
	Exists      bool   `json:"exists"`
	CreatedAt   string `json:"createdAt"`
	Applied     bool   `json:"applied"`
	proposal    *fileProposal
}

type proposalStore struct {
	mu      sync.Mutex
	byScope map[string][]*stagedProposal
}

var defaultProposalStore = &proposalStore{
	byScope: make(map[string][]*stagedProposal),
}

func proposalScopeKey(workspace string) string {
	return strings.ToLower(strings.TrimSpace(workspace))
}

func buildSimpleUnifiedDiff(path, before, after string) string {
	if before == after {
		return ""
	}
	bLines := strings.Split(strings.ReplaceAll(before, "\r\n", "\n"), "\n")
	aLines := strings.Split(strings.ReplaceAll(after, "\r\n", "\n"), "\n")
	var sb strings.Builder
	fmt.Fprintf(&sb, "--- a/%s\n+++ b/%s\n", path, path)
	fmt.Fprintf(&sb, "@@ -1,%d +1,%d @@\n", len(bLines), len(aLines))
	maxShow := 80
	for i := 0; i < len(bLines) && i < maxShow; i++ {
		if i < len(aLines) && bLines[i] == aLines[i] {
			sb.WriteString(" " + bLines[i] + "\n")
		} else {
			sb.WriteString("-" + bLines[i] + "\n")
		}
	}
	for i := 0; i < len(aLines) && i < maxShow; i++ {
		if i >= len(bLines) || bLines[i] != aLines[i] {
			sb.WriteString("+" + aLines[i] + "\n")
		}
	}
	if len(bLines) > maxShow || len(aLines) > maxShow {
		sb.WriteString("... [diff truncated for preview]\n")
	}
	return sb.String()
}

func (ps *proposalStore) stage(workspace, tool string, args map[string]any) (*stagedProposal, error) {
	p, err := proposeFile(workspace, tool, args)
	if err != nil {
		return nil, err
	}
	sp := &stagedProposal{
		ID:          fmt.Sprintf("prop-%d", time.Now().UnixNano()/1e3),
		Workspace:   strings.TrimSpace(workspace),
		Path:        p.path,
		Before:      p.before,
		After:       p.after,
		UnifiedDiff: buildSimpleUnifiedDiff(p.path, p.before, p.after),
		Exists:      p.exists,
		CreatedAt:   time.Now().UTC().Format(time.RFC3339),
		proposal:    p,
	}
	key := proposalScopeKey(workspace)
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.byScope[key] = append([]*stagedProposal{sp}, ps.byScope[key]...)
	if len(ps.byScope[key]) > 40 {
		ps.byScope[key] = ps.byScope[key][:40]
	}
	return sp, nil
}

func (ps *proposalStore) list(workspace string) []*stagedProposal {
	key := proposalScopeKey(workspace)
	ps.mu.Lock()
	defer ps.mu.Unlock()
	src := ps.byScope[key]
	out := make([]*stagedProposal, 0, len(src))
	for _, it := range src {
		cp := *it
		out = append(out, &cp)
	}
	return out
}

func (ps *proposalStore) delete(workspace, id string) bool {
	key := proposalScopeKey(workspace)
	ps.mu.Lock()
	defer ps.mu.Unlock()
	list := ps.byScope[key]
	for i, it := range list {
		if it.ID == id {
			ps.byScope[key] = append(list[:i], list[i+1:]...)
			return true
		}
	}
	return false
}

func (ps *proposalStore) apply(workspace, id string, server *Server, r *http.Request) (*stagedProposal, error) {
	key := proposalScopeKey(workspace)
	ps.mu.Lock()
	var target *stagedProposal
	for _, it := range ps.byScope[key] {
		if it.ID == id {
			target = it
			break
		}
	}
	ps.mu.Unlock()
	if target == nil || target.proposal == nil {
		return nil, fmt.Errorf("proposal not found")
	}
	if err := target.proposal.commit(r.Context()); err != nil {
		return nil, err
	}
	ps.mu.Lock()
	target.Applied = true
	cp := *target
	ps.mu.Unlock()
	if server != nil {
		server.index.invalidate(workspace)
	}
	return &cp, nil
}

func proposeWriteFileToolDef() map[string]any {
	return projectTool("propose_write_file",
		"Stage a dry-run file write in memory without touching disk. Returns a unified diff for human or verifier approval.",
		map[string]any{
			"path":    map[string]string{"type": "string"},
			"content": map[string]string{"type": "string"},
		},
		"path", "content",
	)
}

func proposeEditFileToolDef() map[string]any {
	return projectTool("propose_edit_file",
		"Stage a dry-run targeted edit in memory without modifying the file on disk. Returns a unified diff preview.",
		map[string]any{
			"path":     map[string]string{"type": "string"},
			"old_text": map[string]string{"type": "string"},
			"new_text": map[string]string{"type": "string"},
		},
		"path", "old_text", "new_text",
	)
}

func (s *Server) handleAgentProposals(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		sendJSON(w, http.StatusOK, map[string]any{"proposals": defaultProposalStore.list(ws)})
	case http.MethodDelete:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing id"})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": defaultProposalStore.delete(ws, id)})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func (s *Server) handleAgentProposalsApply(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Workspace string `json:"workspace"`
		ID        string `json:"id"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Workspace) == "" || strings.TrimSpace(body.ID) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace or id"})
		return
	}
	applied, err := defaultProposalStore.apply(strings.TrimSpace(body.Workspace), strings.TrimSpace(body.ID), s, r)
	if err != nil {
		sendJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "proposal": applied})
}
