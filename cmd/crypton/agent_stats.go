package main

import (
	"net/http"
	"sync"
	"time"
)

type agentRunStat struct {
	Model          string   `json:"model"`
	Provider       string   `json:"provider"`
	FilesModified  []string `json:"filesModified"`
	ToolsRun       int      `json:"toolsRun"`
	CommandsRun    int      `json:"commandsRun"`
	FailedTools    int      `json:"failedTools"`
	CompactedChars int      `json:"compactedChars"`
	DurationMs     int64    `json:"durationMs"`
	FinishedAt     int64    `json:"finishedAt"`
}

// agentStatsRing stores the last N agent run telemetry snapshots and cumulative
// per-tool call/error/latency metrics in memory for diagnostics.
type agentStatsRing struct {
	mu          sync.Mutex
	items       []agentRunStat
	toolTotals  map[string]toolMetric
	cap         int
}

var defaultAgentStats = &agentStatsRing{
	cap:        30,
	toolTotals: make(map[string]toolMetric),
}

func (r *agentStatsRing) record(model, provider string, l *turnLedger) {
	if r == nil || l == nil {
		return
	}
	l.mu.Lock()
	if l.toolsRun == 0 && l.compactedChars == 0 {
		l.mu.Unlock()
		return
	}
	files := make([]string, len(l.filesModified))
	copy(files, l.filesModified)
	var perTool map[string]toolMetric
	if len(l.toolMetrics) > 0 {
		perTool = make(map[string]toolMetric, len(l.toolMetrics))
		for k, v := range l.toolMetrics {
			perTool[k] = v
		}
	}
	stat := agentRunStat{
		Model:          model,
		Provider:       provider,
		FilesModified:  files,
		ToolsRun:       l.toolsRun,
		CommandsRun:    l.commandsRun,
		FailedTools:    l.failedTools,
		CompactedChars: l.compactedChars,
		DurationMs:     time.Since(l.startedAt).Milliseconds(),
		FinishedAt:     time.Now().Unix(),
	}
	l.mu.Unlock()

	r.mu.Lock()
	defer r.mu.Unlock()
	r.items = append(r.items, stat)
	if len(r.items) > r.cap {
		r.items = r.items[len(r.items)-r.cap:]
	}
	if len(perTool) > 0 {
		if r.toolTotals == nil {
			r.toolTotals = make(map[string]toolMetric)
		}
		for name, m := range perTool {
			cur := r.toolTotals[name]
			cur.Calls += m.Calls
			cur.Errors += m.Errors
			cur.TotalMs += m.TotalMs
			if cur.Calls > 0 {
				cur.AvgMs = cur.TotalMs / int64(cur.Calls)
			}
			r.toolTotals[name] = cur
		}
	}
}

func (r *agentStatsRing) snapshot() []agentRunStat {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]agentRunStat, len(r.items))
	copy(out, r.items)
	return out
}

func (r *agentStatsRing) toolBreakdown() map[string]toolMetric {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]toolMetric, len(r.toolTotals))
	for k, v := range r.toolTotals {
		out[k] = v
	}
	return out
}

func (s *Server) handleAgentStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"runs":  defaultAgentStats.snapshot(),
		"tools": defaultAgentStats.toolBreakdown(),
	})
}
