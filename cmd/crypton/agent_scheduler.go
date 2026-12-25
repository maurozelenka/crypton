package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type scheduledAgentTask struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	WorkspacePath string `json:"workspacePath,omitempty"`
	Prompt        string `json:"prompt"`
	Mode          string `json:"mode"`
	EveryMinutes  int    `json:"everyMinutes"`
	Enabled       bool   `json:"enabled"`
	LastRunAt     string `json:"lastRunAt,omitempty"`
	NextRunAt     string `json:"nextRunAt,omitempty"`
	LastStatus    string `json:"lastStatus,omitempty"`
	LastSummary   string `json:"lastSummary,omitempty"`
	CreatedAt     string `json:"createdAt"`
}

type agentSchedulerStore struct {
	mu      sync.Mutex
	path    string
	loaded  bool
	tasks   []scheduledAgentTask
	running map[string]bool
	started bool
}

var defaultScheduler = &agentSchedulerStore{
	running: make(map[string]bool),
}

func (sc *agentSchedulerStore) filePath() string {
	if sc.path != "" {
		return sc.path
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		return ""
	}
	return filepath.Join(cfgDir, "crypton", "schedules.json")
}

func (sc *agentSchedulerStore) loadLocked() {
	if sc.loaded {
		return
	}
	sc.loaded = true
	p := sc.filePath()
	if p == "" {
		return
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var saved []scheduledAgentTask
	if json.Unmarshal(raw, &saved) == nil {
		sc.tasks = saved
	}
}

func (sc *agentSchedulerStore) saveLocked() {
	p := sc.filePath()
	if p == "" {
		return
	}
	data, err := json.MarshalIndent(sc.tasks, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	_ = atomicWriteJSONDurable(p, data)
}

func (sc *agentSchedulerStore) list() []scheduledAgentTask {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.loadLocked()
	cp := make([]scheduledAgentTask, len(sc.tasks))
	copy(cp, sc.tasks)
	return cp
}

func (sc *agentSchedulerStore) upsert(t scheduledAgentTask) scheduledAgentTask {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.loadLocked()
	now := time.Now().UTC()
	if strings.TrimSpace(t.ID) == "" {
		t.ID = fmt.Sprintf("sch-%d", now.UnixNano()/1e6)
	}
	if t.EveryMinutes < 5 {
		t.EveryMinutes = 60
	}
	if t.EveryMinutes > 10080 {
		t.EveryMinutes = 10080
	}
	if strings.TrimSpace(t.Mode) == "" {
		t.Mode = "auto"
	}
	if t.CreatedAt == "" {
		t.CreatedAt = now.Format(time.RFC3339)
	}
	if t.Enabled && t.NextRunAt == "" {
		t.NextRunAt = now.Add(time.Duration(t.EveryMinutes) * time.Minute).Format(time.RFC3339)
	}
	found := false
	for i := range sc.tasks {
		if sc.tasks[i].ID == t.ID {
			sc.tasks[i] = t
			found = true
			break
		}
	}
	if !found {
		sc.tasks = append([]scheduledAgentTask{t}, sc.tasks...)
	}
	sc.saveLocked()
	return t
}

func (sc *agentSchedulerStore) delete(id string) bool {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.loadLocked()
	for i := range sc.tasks {
		if sc.tasks[i].ID == id {
			sc.tasks = append(sc.tasks[:i], sc.tasks[i+1:]...)
			sc.saveLocked()
			return true
		}
	}
	return false
}

func (sc *agentSchedulerStore) markTriggered(id, status, summary string) (scheduledAgentTask, bool) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.loadLocked()
	now := time.Now().UTC()
	for i := range sc.tasks {
		if sc.tasks[i].ID == id {
			sc.tasks[i].LastRunAt = now.Format(time.RFC3339)
			sc.tasks[i].NextRunAt = now.Add(time.Duration(sc.tasks[i].EveryMinutes) * time.Minute).Format(time.RFC3339)
			sc.tasks[i].LastStatus = status
			sc.tasks[i].LastSummary = summary
			sc.saveLocked()
			return sc.tasks[i], true
		}
	}
	return scheduledAgentTask{}, false
}

func (sc *agentSchedulerStore) start(ctx context.Context, srv *Server) {
	sc.mu.Lock()
	if sc.started {
		sc.mu.Unlock()
		return
	}
	sc.started = true
	sc.mu.Unlock()
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				tasks := sc.list()
				for _, task := range tasks {
					if !task.Enabled || task.NextRunAt == "" {
						continue
					}
					due, err := time.Parse(time.RFC3339, task.NextRunAt)
					if err != nil || now.Before(due) {
						continue
					}
					sc.mu.Lock()
					if sc.running[task.ID] {
						sc.mu.Unlock()
						continue
					}
					sc.running[task.ID] = true
					sc.mu.Unlock()
					go func(tk scheduledAgentTask) {
						defer func() {
							sc.mu.Lock()
							delete(sc.running, tk.ID)
							sc.mu.Unlock()
						}()
						dec := chooseOptimalTopology(tk.Prompt, 2, isGitRepoWorkspace(ctx, tk.WorkspacePath))
						sc.markTriggered(tk.ID, "queued", fmt.Sprintf("Scheduled trigger -> %s (%d%%)", dec.ChosenMode, dec.Confidence))
						_ = srv
					}(task)
				}
			}
		}
	}()
}

func (s *Server) handleAgentSchedules(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		sendJSON(w, http.StatusOK, map[string]any{"schedules": defaultScheduler.list()})
	case http.MethodPost:
		var body scheduledAgentTask
		if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Name) == "" || strings.TrimSpace(body.Prompt) == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing name or prompt"})
			return
		}
		saved := defaultScheduler.upsert(body)
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "schedule": saved})
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing id"})
			return
		}
		ok := defaultScheduler.delete(id)
		sendJSON(w, http.StatusOK, map[string]any{"ok": ok})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func (s *Server) handleAgentSchedulesRun(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.ID) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing id"})
		return
	}
	tasks := defaultScheduler.list()
	var target *scheduledAgentTask
	for i := range tasks {
		if tasks[i].ID == body.ID {
			target = &tasks[i]
			break
		}
	}
	if target == nil {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Schedule not found"})
		return
	}
	dec := chooseOptimalTopology(target.Prompt, 2, isGitRepoWorkspace(r.Context(), target.WorkspacePath))
	updated, _ := defaultScheduler.markTriggered(target.ID, "triggered", fmt.Sprintf("Manual run routed to %s (%d%%)", dec.ChosenMode, dec.Confidence))
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "schedule": updated, "routing": dec})
}
