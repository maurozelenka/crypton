package main

import (
	"net/http"
	"sync"
)

// Session-only snapshots. The client never supplies a replacement path or file contents.
type editHistory struct {
	mu      sync.Mutex
	entries []undoEntry
	size    int
}

type undoEntry struct {
	id      string
	reverse fileProposal
}

func (h *editHistory) remember(id string, proposal fileProposal) {
	h.mu.Lock()
	defer h.mu.Unlock()
	proposal.before, proposal.after = proposal.after, proposal.before
	h.entries = append(h.entries, undoEntry{id, proposal})
	h.size += len(proposal.before) + len(proposal.after)
	for len(h.entries) > 20 || h.size > 16<<20 {
		h.remove(0)
	}
}

func (h *editHistory) remove(i int) {
	p := h.entries[i].reverse
	h.size -= len(p.before) + len(p.after)
	h.entries = append(h.entries[:i], h.entries[i+1:]...)
	clear(h.entries[len(h.entries):cap(h.entries)])
}

func (s *Server) handleAgentUndo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, 405, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		ID        string `json:"id"`
		Workspace string `json:"workspace"`
	}
	if readJSONBody(r, &body) != nil || body.ID == "" || body.Workspace == "" {
		sendJSON(w, 400, map[string]string{"error": "Missing edit or workspace"})
		return
	}
	h := &s.edits
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, entry := range h.entries {
		p := entry.reverse
		if entry.id != body.ID || p.root != body.Workspace {
			continue
		}
		if err := p.commit(r.Context()); err != nil {
			sendJSON(w, 409, map[string]string{"error": "Could not restore the original file. Check for newer edits or changed permissions."})
			return
		}
		h.remove(i)
		sendJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	sendJSON(w, 404, map[string]string{"error": "This edit is no longer available to undo."})
}
