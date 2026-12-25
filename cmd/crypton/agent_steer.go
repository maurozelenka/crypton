package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

type liveSteerItem struct {
	ID        string `json:"id"`
	ThreadID  string `json:"threadId,omitempty"`
	TurnID    string `json:"turnId,omitempty"`
	Message   string `json:"message"`
	CreatedAt string `json:"createdAt"`
}

type liveSteerBus struct {
	mu    sync.Mutex
	items []liveSteerItem
}

var defaultSteerBus = &liveSteerBus{}

func newSteerID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("steer-%d", time.Now().UnixNano())
	}
	return "steer-" + hex.EncodeToString(b[:])
}

func steerMatches(item liveSteerItem, threadID, turnID string) bool {
	tid := strings.TrimSpace(threadID)
	runID := strings.TrimSpace(turnID)
	if runID != "" && item.TurnID != "" && item.TurnID == runID {
		return true
	}
	if tid != "" && item.ThreadID != "" && item.ThreadID == tid && (item.TurnID == "" || runID == "" || item.TurnID == runID) {
		return true
	}
	return false
}

func (b *liveSteerBus) push(threadID, turnID, message string) (liveSteerItem, int) {
	msg := strings.TrimSpace(message)
	item := liveSteerItem{
		ID:        newSteerID(),
		ThreadID:  strings.TrimSpace(threadID),
		TurnID:    strings.TrimSpace(turnID),
		Message:   msg,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.items) >= 200 {
		b.items = append([]liveSteerItem(nil), b.items[len(b.items)-199:]...)
	}
	b.items = append(b.items, item)
	pending := 0
	for _, it := range b.items {
		if steerMatches(it, item.ThreadID, item.TurnID) {
			pending++
		}
	}
	return item, pending
}

func (b *liveSteerBus) drain(threadID, turnID string) []liveSteerItem {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.items) == 0 {
		return nil
	}
	var matched []liveSteerItem
	var keep []liveSteerItem
	for _, it := range b.items {
		if steerMatches(it, threadID, turnID) {
			matched = append(matched, it)
		} else {
			keep = append(keep, it)
		}
	}
	b.items = keep
	return matched
}

func (b *liveSteerBus) peek(threadID, turnID string) []liveSteerItem {
	b.mu.Lock()
	defer b.mu.Unlock()
	var matched []liveSteerItem
	for _, it := range b.items {
		if steerMatches(it, threadID, turnID) {
			matched = append(matched, it)
		}
	}
	return matched
}

func (b *liveSteerBus) clear(threadID, turnID string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.items) == 0 {
		return 0
	}
	removed := 0
	var keep []liveSteerItem
	for _, it := range b.items {
		if steerMatches(it, threadID, turnID) {
			removed++
		} else {
			keep = append(keep, it)
		}
	}
	b.items = keep
	return removed
}

func (s *Server) handleAgentSteer(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodPost:
		var body struct {
			ThreadID string `json:"threadId"`
			TurnID   string `json:"turnId"`
			Message  string `json:"message"`
		}
		if err := readJSONBody(r, &body); err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
			return
		}
		if strings.TrimSpace(body.Message) == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Steer message is required"})
			return
		}
		if strings.TrimSpace(body.ThreadID) == "" && strings.TrimSpace(body.TurnID) == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "threadId or turnId is required"})
			return
		}
		item, pending := defaultSteerBus.push(body.ThreadID, body.TurnID, body.Message)
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "item": item, "pending": pending})
	case http.MethodGet:
		tid := strings.TrimSpace(r.URL.Query().Get("threadId"))
		turnID := strings.TrimSpace(r.URL.Query().Get("turnId"))
		items := defaultSteerBus.peek(tid, turnID)
		if items == nil {
			items = []liveSteerItem{}
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "items": items})
	case http.MethodDelete:
		tid := strings.TrimSpace(r.URL.Query().Get("threadId"))
		turnID := strings.TrimSpace(r.URL.Query().Get("turnId"))
		removed := defaultSteerBus.clear(tid, turnID)
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}
