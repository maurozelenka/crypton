package main

import (
	"net/http"
	"strings"
	"sync"
	"time"
)

type bgCompactedSnapshot struct {
	ThreadID    string         `json:"threadId"`
	SourceLen   int            `json:"sourceLen"`
	SavedChars  int            `json:"savedChars"`
	Ready       bool           `json:"ready"`
	ComputedAt  string         `json:"computedAt"`
	compacted   []agentMessage `json:"-"`
}

type bgCompactionService struct {
	mu      sync.Mutex
	results map[string]*bgCompactedSnapshot
}

var defaultBgCompactor = &bgCompactionService{
	results: make(map[string]*bgCompactedSnapshot),
}

func (b *bgCompactionService) schedule(threadID string, convo []agentMessage, numCtx int, planDigest string) {
	tid := strings.TrimSpace(threadID)
	if tid == "" || len(convo) == 0 {
		return
	}
	srcCopy := make([]agentMessage, len(convo))
	copy(srcCopy, convo)
	srcLen := len(srcCopy)

	b.mu.Lock()
	b.results[tid] = &bgCompactedSnapshot{ThreadID: tid, SourceLen: srcLen, Ready: false}
	b.mu.Unlock()

	go func() {
		compacted, stats := pruneAndCompactCacheAware(srcCopy, numCtx, planDigest, time.Time{}, 5*time.Minute)
		b.mu.Lock()
		b.results[tid] = &bgCompactedSnapshot{
			ThreadID:   tid,
			SourceLen:  srcLen,
			SavedChars: stats.SavedChars,
			Ready:      true,
			ComputedAt: time.Now().UTC().Format(time.RFC3339),
			compacted:  compacted,
		}
		b.mu.Unlock()
	}()
}

func (b *bgCompactionService) status(threadID string) (*bgCompactedSnapshot, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	snap, ok := b.results[strings.TrimSpace(threadID)]
	if !ok {
		return nil, false
	}
	cp := *snap
	return &cp, true
}

func (b *bgCompactionService) consume(threadID string, expectedLen int) ([]agentMessage, bool) {
	tid := strings.TrimSpace(threadID)
	b.mu.Lock()
	defer b.mu.Unlock()
	snap, ok := b.results[tid]
	if !ok || !snap.Ready || snap.SourceLen != expectedLen {
		return nil, false
	}
	out := snap.compacted
	delete(b.results, tid)
	return out, true
}

func (s *Server) handleAgentCompactSchedule(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	var body struct {
		ThreadID   string         `json:"threadId"`
		Messages   []agentMessage `json:"messages"`
		NumCtx     int            `json:"numCtx"`
		PlanDigest string         `json:"planDigest"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.ThreadID) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing threadId"})
		return
	}
	if body.NumCtx < 2048 {
		body.NumCtx = 8192
	}
	defaultBgCompactor.schedule(body.ThreadID, body.Messages, body.NumCtx, body.PlanDigest)
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "scheduled": true, "threadId": body.ThreadID})
}

func (s *Server) handleAgentCompactStatus(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	tid := strings.TrimSpace(r.URL.Query().Get("threadId"))
	snap, ok := defaultBgCompactor.status(tid)
	if !ok {
		sendJSON(w, http.StatusOK, map[string]any{"found": false})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"found": true, "snapshot": snap})
}
