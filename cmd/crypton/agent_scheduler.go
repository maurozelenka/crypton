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
	ID              string                 `json:"id"`
	Name            string                 `json:"name"`
	WorkspacePath   string                 `json:"workspacePath,omitempty"`
	Prompt          string                 `json:"prompt"`
	Mode            string                 `json:"mode"`
	EveryMinutes    int                    `json:"everyMinutes"`
	Enabled         bool                   `json:"enabled"`
	ExecuteLive     bool                   `json:"executeLive,omitempty"`
	Model           *orchestratorModelSpec `json:"model,omitempty"`
	MaxDurationSecs int                    `json:"maxDurationSecs,omitempty"`
	LastRunAt       string                 `json:"lastRunAt,omitempty"`
	NextRunAt       string                 `json:"nextRunAt,omitempty"`
	LastStatus      string                 `json:"lastStatus,omitempty"`
	LastSummary     string                 `json:"lastSummary,omitempty"`
	LastReportPath  string                 `json:"lastReportPath,omitempty"`
	RunCount        int                    `json:"runCount,omitempty"`
	CreatedAt       string                 `json:"createdAt"`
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

func (sc *agentSchedulerStore) reportsDir(workspace string) string {
	if strings.TrimSpace(workspace) != "" {
		return filepath.Join(workspace, ".crypton", "schedule_reports")
	}
	p := sc.filePath()
	if p != "" {
		return filepath.Join(filepath.Dir(p), "schedule_reports")
	}
	return filepath.Join(os.TempDir(), "crypton-schedule-reports")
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

func (sc *agentSchedulerStore) get(id string) (scheduledAgentTask, bool) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.loadLocked()
	for _, t := range sc.tasks {
		if t.ID == id {
			return t, true
		}
	}
	return scheduledAgentTask{}, false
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
	if t.MaxDurationSecs < 0 {
		t.MaxDurationSecs = 0
	}
	if t.MaxDurationSecs > 300 {
		t.MaxDurationSecs = 300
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
			if t.RunCount == 0 {
				t.RunCount = sc.tasks[i].RunCount
			}
			if t.LastReportPath == "" {
				t.LastReportPath = sc.tasks[i].LastReportPath
			}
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

func (sc *agentSchedulerStore) markTriggered(id, status, summary, reportPath string) (scheduledAgentTask, bool) {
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
			sc.tasks[i].RunCount++
			if reportPath != "" {
				sc.tasks[i].LastReportPath = reportPath
			}
			sc.saveLocked()
			return sc.tasks[i], true
		}
	}
	return scheduledAgentTask{}, false
}

func (sc *agentSchedulerStore) executeScheduledTask(ctx context.Context, srv *Server, tk scheduledAgentTask) (string, string, string) {
	started := time.Now()
	dec := chooseOptimalTopology(tk.Prompt, 2, isGitRepoWorkspace(ctx, tk.WorkspacePath))
	if !tk.ExecuteLive || tk.Model == nil || srv == nil {
		status := "queued"
		summary := fmt.Sprintf("Scheduled trigger -> %s (%d%%)", dec.ChosenMode, dec.Confidence)
		defaultObservability.recordSpan(tk.ID, "scheduler.run", status, time.Since(started).Milliseconds(), map[string]any{"task": tk.ID, "mode": dec.ChosenMode})
		return status, summary, ""
	}
	timeoutSecs := tk.MaxDurationSecs
	if timeoutSecs <= 0 {
		timeoutSecs = 90
	}
	if timeoutSecs > 300 {
		timeoutSecs = 300
	}
	execCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSecs)*time.Second)
	defer cancel()
	baseReq, _ := http.NewRequestWithContext(execCtx, http.MethodPost, "http://127.0.0.1/api/agent", nil)
	mode := tk.Mode
	if mode == "" || mode == "auto" {
		mode = "plan"
	}
	out, toolCalls, err := srv.runOrchestratorAgentStep(
		execCtx,
		baseReq,
		*tk.Model,
		mode,
		tk.WorkspacePath,
		"You are executing a scheduled unattended task in Crypton. Be concise, factual, and produce a structured Markdown summary.",
		tk.Prompt,
		orchestratorRequest{
			Mode:          mode,
			WorkspacePath: tk.WorkspacePath,
			TimeoutSecs:   timeoutSecs,
		},
		nil,
		nil,
	)
	status := "completed"
	summary := ""
	body := out
	if err != nil {
		status = "failed"
		summary = headTailTrim(err.Error(), 120, 40)
		body = fmt.Sprintf("Error: %s\n", err.Error())
	} else {
		summary = fmt.Sprintf("Live %s (%d tools) -> %s", tk.Model.displayName(), toolCalls, headTailTrim(strings.ReplaceAll(out, "\n", " "), 90, 20))
	}
	reportPath := ""
	dir := sc.reportsDir(tk.WorkspacePath)
	if errMk := os.MkdirAll(dir, 0o700); errMk == nil {
		fileName := fmt.Sprintf("%s-%d.md", tk.ID, time.Now().UTC().Unix())
		rp := filepath.Join(dir, fileName)
		report := fmt.Sprintf("# Scheduled Run: %s\n\n- **ID:** `%s`\n- **Status:** `%s`\n- **Model:** `%s`\n- **Routed Topology:** `%s` (%d%%)\n- **Tool Calls:** %d\n- **Duration:** %dms\n- **Timestamp:** %s\n\n## Prompt\n\n%s\n\n## Output\n\n%s\n",
			tk.Name, tk.ID, status, tk.Model.displayName(), dec.ChosenMode, dec.Confidence, toolCalls, time.Since(started).Milliseconds(), time.Now().UTC().Format(time.RFC3339), tk.Prompt, body)
		if os.WriteFile(rp, []byte(report), 0o600) == nil {
			reportPath = rp
		}
	}
	defaultObservability.recordSpan(tk.ID, "scheduler.run", status, time.Since(started).Milliseconds(), map[string]any{"task": tk.ID, "mode": mode, "live": true})
	return status, summary, reportPath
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
						status, summary, reportPath := sc.executeScheduledTask(ctx, srv, tk)
						sc.markTriggered(tk.ID, status, summary, reportPath)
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
	target, ok := defaultScheduler.get(body.ID)
	if !ok {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Schedule not found"})
		return
	}
	dec := chooseOptimalTopology(target.Prompt, 2, isGitRepoWorkspace(r.Context(), target.WorkspacePath))
	status, summary, reportPath := defaultScheduler.executeScheduledTask(r.Context(), s, target)
	if !target.ExecuteLive || target.Model == nil {
		status = "triggered"
		summary = fmt.Sprintf("Manual run routed to %s (%d%%)", dec.ChosenMode, dec.Confidence)
	}
	updated, _ := defaultScheduler.markTriggered(target.ID, status, summary, reportPath)
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "schedule": updated, "routing": dec, "reportPath": reportPath})
}

func (s *Server) handleAgentSchedulesReport(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing id"})
		return
	}
	tk, ok := defaultScheduler.get(id)
	if !ok {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Schedule not found"})
		return
	}
	if tk.LastReportPath == "" {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "No report saved for this schedule yet"})
		return
	}
	raw, err := os.ReadFile(tk.LastReportPath)
	if err != nil {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"id":         tk.ID,
		"reportPath": tk.LastReportPath,
		"content":    string(raw),
	})
}
