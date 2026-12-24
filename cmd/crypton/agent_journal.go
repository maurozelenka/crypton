package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type turnJournalEntry struct {
	TurnID         string   `json:"turnId"`
	ThreadID       string   `json:"threadId,omitempty"`
	Workspace      string   `json:"workspace,omitempty"`
	Model          string   `json:"model"`
	Provider       string   `json:"provider"`
	Goal           string   `json:"goal,omitempty"`
	Status         string   `json:"status"` // running | completed | interrupted
	LastStep       int      `json:"lastStep"`
	FilesModified  []string `json:"filesModified,omitempty"`
	ToolsRun       int      `json:"toolsRun"`
	FailedTools    int      `json:"failedTools"`
	CompactedChars int      `json:"compactedChars"`
	StartedAt      int64    `json:"startedAt"`
	UpdatedAt      int64    `json:"updatedAt"`
	DurationMs     int64    `json:"durationMs"`
}

// turnJournalStore persists agent turn progress atomically to ~/.crypton/turn_journal.json
// so multi-step runs and interrupted tasks remain inspectable across restarts.
type turnJournalStore struct {
	mu      sync.Mutex
	path    string
	loaded  bool
	entries []turnJournalEntry
	maxSize int
}

var defaultTurnJournal = newTurnJournalStore("")

func newTurnJournalStore(customPath string) *turnJournalStore {
	p := customPath
	if p == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			p = filepath.Join(home, ".crypton", "turn_journal.json")
		}
	}
	return &turnJournalStore{
		path:    p,
		maxSize: 50,
	}
}

func (j *turnJournalStore) loadLocked() {
	if j.loaded || j.path == "" {
		return
	}
	j.loaded = true
	raw, err := os.ReadFile(j.path)
	if err != nil {
		return
	}
	var saved []turnJournalEntry
	if err := json.Unmarshal(raw, &saved); err == nil {
		// Any entry left "running" from a previous process crash becomes "interrupted".
		for i := range saved {
			if saved[i].Status == "running" {
				saved[i].Status = "interrupted"
			}
		}
		j.entries = saved
	}
}

func (j *turnJournalStore) saveLocked() {
	if j.path == "" {
		return
	}
	if len(j.entries) > j.maxSize {
		j.entries = j.entries[len(j.entries)-j.maxSize:]
	}
	_ = os.MkdirAll(filepath.Dir(j.path), 0o700)
	raw, err := json.MarshalIndent(j.entries, "", "  ")
	if err != nil {
		return
	}
	tmp := j.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err == nil {
		_ = os.Rename(tmp, j.path)
	}
}

func (j *turnJournalStore) begin(turnID, threadID, workspace, model, provider, goal string) {
	if j == nil || turnID == "" {
		return
	}
	goal = strings.TrimSpace(goal)
	if len(goal) > 200 {
		goal = goal[:200] + "..."
	}
	now := time.Now().Unix()
	j.mu.Lock()
	defer j.mu.Unlock()
	j.loadLocked()
	j.entries = append(j.entries, turnJournalEntry{
		TurnID:    turnID,
		ThreadID:  strings.TrimSpace(threadID),
		Workspace: strings.TrimSpace(workspace),
		Model:     model,
		Provider:  provider,
		Goal:      goal,
		Status:    "running",
		StartedAt: now,
		UpdatedAt: now,
	})
	j.saveLocked()
}

func (j *turnJournalStore) updateStep(turnID string, step int, ledger *turnLedger) {
	if j == nil || turnID == "" {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.loadLocked()
	for i := len(j.entries) - 1; i >= 0; i-- {
		if j.entries[i].TurnID != turnID {
			continue
		}
		j.entries[i].LastStep = step
		j.entries[i].UpdatedAt = time.Now().Unix()
		if ledger != nil {
			ledger.mu.Lock()
			j.entries[i].FilesModified = append([]string(nil), ledger.filesModified...)
			j.entries[i].ToolsRun = ledger.toolsRun
			j.entries[i].FailedTools = ledger.failedTools
			j.entries[i].CompactedChars = ledger.compactedChars
			j.entries[i].DurationMs = time.Since(ledger.startedAt).Milliseconds()
			ledger.mu.Unlock()
		}
		j.saveLocked()
		return
	}
}

func (j *turnJournalStore) finish(turnID, status string, ledger *turnLedger) {
	if j == nil || turnID == "" {
		return
	}
	if status == "" {
		status = "completed"
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.loadLocked()
	for i := len(j.entries) - 1; i >= 0; i-- {
		if j.entries[i].TurnID != turnID {
			continue
		}
		j.entries[i].Status = status
		j.entries[i].UpdatedAt = time.Now().Unix()
		if ledger != nil {
			ledger.mu.Lock()
			j.entries[i].FilesModified = append([]string(nil), ledger.filesModified...)
			j.entries[i].ToolsRun = ledger.toolsRun
			j.entries[i].FailedTools = ledger.failedTools
			j.entries[i].CompactedChars = ledger.compactedChars
			j.entries[i].DurationMs = time.Since(ledger.startedAt).Milliseconds()
			ledger.mu.Unlock()
		}
		j.saveLocked()
		return
	}
}

func (j *turnJournalStore) list(workspace, threadID string, limit int) []turnJournalEntry {
	if j == nil {
		return nil
	}
	if limit <= 0 || limit > 50 {
		limit = 25
	}
	wsFilter := strings.TrimSpace(workspace)
	thFilter := strings.TrimSpace(threadID)

	j.mu.Lock()
	defer j.mu.Unlock()
	j.loadLocked()
	out := make([]turnJournalEntry, 0, min(limit, len(j.entries)))
	for i := len(j.entries) - 1; i >= 0 && len(out) < limit; i-- {
		e := j.entries[i]
		if wsFilter != "" && e.Workspace != wsFilter {
			continue
		}
		if thFilter != "" && e.ThreadID != thFilter {
			continue
		}
		out = append(out, e)
	}
	return out
}

func (s *Server) handleAgentJournal(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := r.URL.Query().Get("workspace")
	th := r.URL.Query().Get("threadId")
	sendJSON(w, http.StatusOK, map[string]any{
		"turns": defaultTurnJournal.list(ws, th, 30),
	})
}
