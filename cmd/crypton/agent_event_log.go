package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type persistedTurnEvent struct {
	Seq       int            `json:"seq"`
	Timestamp int64          `json:"ts"`
	Event     map[string]any `json:"event"`
}

// turnEventLogStore persists structured agent SSE events as append-only NDJSON files
// under ~/.crypton/events/<turnId>.ndjson so every audit, tool call, finding, and
// interrupted run can be replayed or resumed cleanly across restarts.
type turnEventLogStore struct {
	mu       sync.Mutex
	dir      string
	seqByID  map[string]int
	maxFiles int
}

var defaultTurnEventLog = newTurnEventLogStore("")

func newTurnEventLogStore(customDir string) *turnEventLogStore {
	d := customDir
	if d == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			d = filepath.Join(home, ".crypton", "events")
		}
	}
	return &turnEventLogStore{
		dir:      d,
		seqByID:  make(map[string]int),
		maxFiles: 80,
	}
}

func isSafeTurnID(id string) bool {
	if id == "" || len(id) > 80 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func (s *turnEventLogStore) shouldPersistEvent(ev map[string]any) bool {
	kind, _ := ev["agent_event"].(string)
	switch kind {
	case "role_active", "tool_call", "tool_result", "plan_updated",
		"finding_recorded", "finding_updated", "checkpoint",
		"security_hook_alert", "context_compacted", "model_fallback", "turn_summary", "followups",
		"claim_verification", "steer_applied", "doom_loop_warning", "browser_handoff":
		return true
	default:
		return false
	}
}

func (s *turnEventLogStore) append(turnID string, ev map[string]any) {
	if s == nil || s.dir == "" || !isSafeTurnID(turnID) || !s.shouldPersistEvent(ev) {
		return
	}
	// Shallow copy and cap very large tool outputs so event replay files stay compact.
	cleanEv := make(map[string]any, len(ev))
	for k, v := range ev {
		if k == "output" {
			if str, ok := v.(string); ok && len(str) > 2500 {
				cleanEv[k] = headTailTrim(str, 1000, 1000)
				continue
			}
		}
		cleanEv[k] = v
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	_ = os.MkdirAll(s.dir, 0o700)
	s.seqByID[turnID]++
	rec := persistedTurnEvent{
		Seq:       s.seqByID[turnID],
		Timestamp: time.Now().Unix(),
		Event:     cleanEv,
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return
	}
	line = append(line, '\n')
	path := filepath.Join(s.dir, turnID+".ndjson")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(line)
	_ = f.Close()

	if rec.Seq == 1 {
		s.pruneOldLocked()
	}
}

func (s *turnEventLogStore) pruneOldLocked() {
	entries, err := os.ReadDir(s.dir)
	if err != nil || len(entries) <= s.maxFiles {
		return
	}
	type fileAge struct {
		name string
		mod  int64
	}
	var files []fileAge
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".ndjson") {
			continue
		}
		if info, err := e.Info(); err == nil {
			files = append(files, fileAge{name: e.Name(), mod: info.ModTime().UnixNano()})
		}
	}
	if len(files) <= s.maxFiles {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod < files[j].mod })
	for i := 0; i < len(files)-s.maxFiles; i++ {
		_ = os.Remove(filepath.Join(s.dir, files[i].name))
	}
}

func (s *turnEventLogStore) read(turnID string) ([]persistedTurnEvent, error) {
	if s == nil || s.dir == "" || !isSafeTurnID(turnID) {
		return nil, fmt.Errorf("invalid turnId")
	}
	path := filepath.Join(s.dir, turnID+".ndjson")
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var events []persistedTurnEvent
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var item persistedTurnEvent
		if json.Unmarshal([]byte(line), &item) == nil {
			events = append(events, item)
		}
	}
	return events, nil
}

// buildCrashRecoveryResumePrompt reconstructs an exact, actionable continuation prompt
// from a persisted turn journal entry + its NDJSON event timeline so interrupted runs
// can resume cleanly across restarts without losing progress.
func buildCrashRecoveryResumePrompt(entry turnJournalEntry, events []persistedTurnEvent) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Resume interrupted Crypton turn `%s`.\n", entry.TurnID)
	if entry.Goal != "" {
		fmt.Fprintf(&sb, "- Original goal: %s\n", entry.Goal)
	}
	fmt.Fprintf(&sb, "- Progress before interruption: step %d (%d tools run, %d failed).\n", entry.LastStep, entry.ToolsRun, entry.FailedTools)
	if len(entry.FilesModified) > 0 {
		fmt.Fprintf(&sb, "- Files already modified: %s\n", strings.Join(entry.FilesModified, ", "))
	}

	var completedTools []string
	var lastPlan string
	var lastError string
	for _, ev := range events {
		kind, _ := ev.Event["agent_event"].(string)
		switch kind {
		case "tool_result":
			tool, _ := ev.Event["tool"].(string)
			target, _ := ev.Event["target"].(string)
			failed, _ := ev.Event["failed"].(bool)
			if failed {
				out, _ := ev.Event["output"].(string)
				lastError = fmt.Sprintf("%s(%s): %s", tool, target, headTailTrim(strings.TrimSpace(out), 120, 80))
			} else if len(completedTools) < 12 {
				completedTools = append(completedTools, fmt.Sprintf("%s(%s)", tool, target))
			}
		case "plan_updated":
			if steps, ok := ev.Event["steps"].([]any); ok && len(steps) > 0 {
				var parts []string
				for _, rawStep := range steps {
					if m, ok := rawStep.(map[string]any); ok {
						parts = append(parts, fmt.Sprintf("[%v] %v", m["status"], m["title"]))
					}
				}
				lastPlan = strings.Join(parts, " | ")
			}
		}
	}
	if lastPlan != "" {
		fmt.Fprintf(&sb, "- Last plan state: %s\n", lastPlan)
	}
	if len(completedTools) > 0 {
		fmt.Fprintf(&sb, "- Already completed steps: %s\n", strings.Join(completedTools, ", "))
	}
	if lastError != "" {
		fmt.Fprintf(&sb, "- Last error seen: %s\n", lastError)
	}
	sb.WriteString("Verify the current disk state of any modified files, avoid repeating completed work, and finish the remaining steps cleanly.")
	return sb.String()
}

func (s *Server) handleAgentReplay(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	turnID := strings.TrimSpace(r.URL.Query().Get("turnId"))
	if !isSafeTurnID(turnID) {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid turnId"})
		return
	}
	events, err := defaultTurnEventLog.read(turnID)
	if err != nil {
		if os.IsNotExist(err) {
			sendJSON(w, http.StatusOK, map[string]any{"turnId": turnID, "events": []any{}, "resumePrompt": ""})
			return
		}
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	var entry turnJournalEntry
	for _, e := range defaultTurnJournal.list("", "", 50) {
		if e.TurnID == turnID {
			entry = e
			break
		}
	}
	if entry.TurnID == "" {
		entry.TurnID = turnID
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"turnId":       turnID,
		"journal":      entry,
		"events":       events,
		"resumePrompt": buildCrashRecoveryResumePrompt(entry, events),
	})
}
