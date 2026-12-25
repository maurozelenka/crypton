package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type sourcedEvent struct {
	Seq       int64          `json:"seq"`
	RunID     string         `json:"runId"`
	Kind      string         `json:"kind"` // started | step | receipt | outbox | completed | failed
	ReceiptID string         `json:"receiptId,omitempty"`
	Payload   map[string]any `json:"payload,omitempty"`
	At        string         `json:"at"`
}

type recoveryProjection struct {
	RunID          string   `json:"runId"`
	Status         string   `json:"status"`
	LastSeq        int64    `json:"lastSeq"`
	CompletedSteps int      `json:"completedSteps"`
	Receipts       []string `json:"receipts"`
	PendingOutbox  []string `json:"pendingOutbox"`
	UpdatedAt      string   `json:"updatedAt"`
}

type transactionalEventStore struct {
	mu sync.Mutex
}

var defaultEventStore = &transactionalEventStore{}

func eventStoreFilePath(workspace string) string {
	return filepath.Join(strings.TrimSpace(workspace), ".crypton", "event_store.ndjson")
}

func (es *transactionalEventStore) readAllLocked(workspace string) []sourcedEvent {
	raw, err := os.ReadFile(eventStoreFilePath(workspace))
	if err != nil {
		return nil
	}
	var out []sourcedEvent
	for _, ln := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		var ev sourcedEvent
		if json.Unmarshal([]byte(ln), &ev) == nil {
			out = append(out, ev)
		}
	}
	return out
}

func (es *transactionalEventStore) append(workspace, runID, kind, receiptID string, payload map[string]any) (sourcedEvent, bool) {
	ws := strings.TrimSpace(workspace)
	if ws == "" || strings.TrimSpace(runID) == "" {
		return sourcedEvent{}, false
	}
	es.mu.Lock()
	defer es.mu.Unlock()
	existing := es.readAllLocked(ws)
	if receiptID != "" {
		for _, e := range existing {
			if e.RunID == runID && e.Kind == kind && e.ReceiptID == receiptID {
				return e, false // idempotent duplicate skipped
			}
		}
	}
	ev := sourcedEvent{
		Seq:       int64(len(existing) + 1),
		RunID:     runID,
		Kind:      kind,
		ReceiptID: receiptID,
		Payload:   payload,
		At:        time.Now().UTC().Format(time.RFC3339),
	}
	p := eventStoreFilePath(ws)
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return sourcedEvent{}, false
	}
	defer f.Close()
	b, _ := json.Marshal(ev)
	_, _ = f.Write(append(b, '\n'))
	_ = f.Sync()
	return ev, true
}

func (es *transactionalEventStore) hasReceipt(workspace, runID, receiptID string) bool {
	if strings.TrimSpace(receiptID) == "" {
		return false
	}
	es.mu.Lock()
	defer es.mu.Unlock()
	for _, e := range es.readAllLocked(workspace) {
		if e.RunID == runID && e.ReceiptID == receiptID {
			return true
		}
	}
	return false
}

func (es *transactionalEventStore) rebuildProjection(workspace, runID string) recoveryProjection {
	es.mu.Lock()
	defer es.mu.Unlock()
	proj := recoveryProjection{
		RunID:         runID,
		Status:        "unknown",
		Receipts:      []string{},
		PendingOutbox: []string{},
	}
	outbox := map[string]bool{}
	seenR := map[string]bool{}
	for _, e := range es.readAllLocked(workspace) {
		if runID != "" && e.RunID != runID {
			continue
		}
		if proj.RunID == "" {
			proj.RunID = e.RunID
		}
		proj.LastSeq = e.Seq
		proj.UpdatedAt = e.At
		switch e.Kind {
		case "started":
			proj.Status = "running"
		case "step":
			proj.CompletedSteps++
		case "outbox":
			if e.ReceiptID != "" {
				outbox[e.ReceiptID] = true
			}
		case "receipt":
			if e.ReceiptID != "" && !seenR[e.ReceiptID] {
				seenR[e.ReceiptID] = true
				proj.Receipts = append(proj.Receipts, e.ReceiptID)
				delete(outbox, e.ReceiptID)
			}
		case "completed":
			proj.Status = "completed"
		case "failed":
			proj.Status = "failed"
		}
	}
	for id := range outbox {
		proj.PendingOutbox = append(proj.PendingOutbox, id)
	}
	return proj
}

func (es *transactionalEventStore) pendingRuns(workspace string) []recoveryProjection {
	es.mu.Lock()
	runIDs := map[string]bool{}
	for _, e := range es.readAllLocked(workspace) {
		runIDs[e.RunID] = true
	}
	es.mu.Unlock()

	var pending []recoveryProjection
	for id := range runIDs {
		proj := es.rebuildProjection(workspace, id)
		if proj.Status == "running" || len(proj.PendingOutbox) > 0 {
			pending = append(pending, proj)
		}
	}
	return pending
}

func (s *Server) handleAgentRecoveryPending(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	sendJSON(w, http.StatusOK, map[string]any{"pending": defaultEventStore.pendingRuns(ws)})
}

func (s *Server) handleAgentRecoveryResume(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	var body struct {
		Workspace string `json:"workspace"`
		RunID     string `json:"runId"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Workspace) == "" || strings.TrimSpace(body.RunID) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace or runId"})
		return
	}
	proj := defaultEventStore.rebuildProjection(body.Workspace, body.RunID)
	resumePrompt := fmt.Sprintf("Resuming run %s from seq %d (%d completed step(s)). Already committed receipts: %s. Pending outbox actions: %s.",
		proj.RunID, proj.LastSeq, proj.CompletedSteps,
		strings.Join(proj.Receipts, ", "),
		strings.Join(proj.PendingOutbox, ", "),
	)
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "projection": proj, "resumePrompt": resumePrompt})
}
