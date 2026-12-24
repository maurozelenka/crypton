package main

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"
)

type activeRunInfo struct {
	TurnID    string `json:"turnId"`
	ThreadID  string `json:"threadId,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Model     string `json:"model"`
	Provider  string `json:"provider"`
	Step      int    `json:"step"`
	StartedAt int64  `json:"startedAt"`
	Running   bool   `json:"running"`
}

type recordedAgentEvent struct {
	Timestamp int64          `json:"ts"`
	Event     map[string]any `json:"event"`
}

type trackedRun struct {
	info         activeRunInfo
	cancel       context.CancelFunc
	releaseAwake func()
	events       []recordedAgentEvent
}

// activeRunRegistry tracks live agent turns (for server-side cancellation and active-run
// inspection) plus a bounded per-turn SSE event replay buffer (T3 Code Orchestrator pattern).
type activeRunRegistry struct {
	mu      sync.Mutex
	byID    map[string]*trackedRun
	order   []string
	maxKeep int
}

var defaultRunRegistry = &activeRunRegistry{
	byID:    make(map[string]*trackedRun),
	maxKeep: 20,
}

const maxEventsPerTurn = 120

func (r *activeRunRegistry) register(turnID, threadID, workspace, model, provider string, cancel context.CancelFunc) {
	if r == nil || turnID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byID == nil {
		r.byID = make(map[string]*trackedRun)
	}
	r.byID[turnID] = &trackedRun{
		info: activeRunInfo{
			TurnID:    turnID,
			ThreadID:  strings.TrimSpace(threadID),
			Workspace: strings.TrimSpace(workspace),
			Model:     model,
			Provider:  provider,
			Step:      1,
			StartedAt: time.Now().Unix(),
			Running:   true,
		},
		cancel:       cancel,
		releaseAwake: defaultKeepAwake.acquire(),
	}
	r.order = append(r.order, turnID)
	r.pruneLocked()
}

func (r *activeRunRegistry) pruneLocked() {
	maxKeep := r.maxKeep
	if maxKeep <= 0 {
		maxKeep = 20
	}
	for len(r.order) > maxKeep {
		evictIdx := -1
		for i, id := range r.order {
			if tr, ok := r.byID[id]; !ok || !tr.info.Running {
				evictIdx = i
				break
			}
		}
		if evictIdx < 0 {
			// All tracked turns are actively running; never evict them.
			break
		}
		evictID := r.order[evictIdx]
		r.order = append(r.order[:evictIdx], r.order[evictIdx+1:]...)
		delete(r.byID, evictID)
	}
}

func (r *activeRunRegistry) setStep(turnID string, step int) {
	if r == nil || turnID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if tr, ok := r.byID[turnID]; ok {
		tr.info.Step = step
	}
}

func (r *activeRunRegistry) recordEvent(turnID string, ev map[string]any) {
	if r == nil || turnID == "" || ev == nil {
		return
	}
	// Shallow-copy map so callers cannot mutate stored events later.
	cp := make(map[string]any, len(ev))
	for k, v := range ev {
		cp[k] = v
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	tr, ok := r.byID[turnID]
	if !ok {
		return
	}
	tr.events = append(tr.events, recordedAgentEvent{
		Timestamp: time.Now().UnixMilli(),
		Event:     cp,
	})
	if len(tr.events) > maxEventsPerTurn {
		tr.events = tr.events[len(tr.events)-maxEventsPerTurn:]
	}
}

func (r *activeRunRegistry) finish(turnID string) {
	if r == nil || turnID == "" {
		return
	}
	var releaseAwake func()
	r.mu.Lock()
	if tr, ok := r.byID[turnID]; ok {
		tr.info.Running = false
		tr.cancel = nil
		releaseAwake = tr.releaseAwake
		tr.releaseAwake = nil
	}
	r.pruneLocked()
	r.mu.Unlock()
	if releaseAwake != nil {
		releaseAwake()
	}
}

func (r *activeRunRegistry) cancel(turnID string) bool {
	if r == nil || turnID == "" {
		return false
	}
	r.mu.Lock()
	tr, ok := r.byID[turnID]
	var fn context.CancelFunc
	if ok && tr.info.Running && tr.cancel != nil {
		fn = tr.cancel
	}
	r.mu.Unlock()
	if fn != nil {
		fn()
		return true
	}
	return false
}

func (r *activeRunRegistry) cancelAll() int {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	var cancels []context.CancelFunc
	for _, tr := range r.byID {
		if tr.info.Running && tr.cancel != nil {
			cancels = append(cancels, tr.cancel)
		}
	}
	r.mu.Unlock()
	for _, fn := range cancels {
		fn()
	}
	return len(cancels)
}

func (r *activeRunRegistry) activeList() []activeRunInfo {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]activeRunInfo, 0)
	for _, id := range r.order {
		if tr, ok := r.byID[id]; ok && tr.info.Running {
			out = append(out, tr.info)
		}
	}
	return out
}

func (r *activeRunRegistry) eventsFor(turnID string) ([]recordedAgentEvent, bool) {
	if r == nil || turnID == "" {
		return nil, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	tr, ok := r.byID[turnID]
	if !ok {
		return nil, false
	}
	out := make([]recordedAgentEvent, len(tr.events))
	copy(out, tr.events)
	return out, true
}

func (s *Server) handleAgentActive(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"runs": defaultRunRegistry.activeList()})
}

func (s *Server) handleAgentCancel(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		TurnID string `json:"turnId"`
	}
	if readJSONBody(r, &body) != nil || strings.TrimSpace(body.TurnID) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing turnId"})
		return
	}
	cancelled := defaultRunRegistry.cancel(strings.TrimSpace(body.TurnID))
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "cancelled": cancelled})
}

func (s *Server) handleAgentEvents(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	turnID := strings.TrimSpace(r.URL.Query().Get("turnId"))
	events, ok := defaultRunRegistry.eventsFor(turnID)
	if !ok {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Turn events not found"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"turnId": turnID, "events": events})
}
