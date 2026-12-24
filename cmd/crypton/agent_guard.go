package main

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// agentLoopGuard prevents local models from getting stuck repeating identical failing
// tool calls or spinning in consecutive error loops.
type agentLoopGuard struct {
	mu                sync.Mutex
	failedCallCounts  map[string]int
	consecutiveErrors int
}

func newAgentLoopGuard() *agentLoopGuard {
	return &agentLoopGuard{
		failedCallCounts: make(map[string]int),
	}
}

func isToolFailure(output string) bool {
	trimmed := strings.TrimSpace(output)
	return strings.HasPrefix(trimmed, "Error:") ||
		strings.HasPrefix(trimmed, "Rejected") ||
		strings.HasPrefix(trimmed, "Approval expired")
}

// checkBefore short-circuits a tool call if the exact same (tool, args) has already failed twice.
func (g *agentLoopGuard) checkBefore(toolName, canonArgs string) (string, bool) {
	if g == nil {
		return "", false
	}
	key := toolName + ":" + canonArgs
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failedCallCounts[key] >= 2 {
		return fmt.Sprintf(
			"Error: blocked repeated failing call to %s with identical arguments (already failed %d times). "+
				"Do NOT retry the same call; inspect the previous error or try a different approach.",
			toolName, g.failedCallCounts[key],
		), true
	}
	return "", false
}

// recordResult updates failure counters and returns an optional steering hint to append to the tool message.
func (g *agentLoopGuard) recordResult(toolName, canonArgs, output string) string {
	if g == nil {
		return ""
	}
	key := toolName + ":" + canonArgs
	g.mu.Lock()
	defer g.mu.Unlock()
	if isToolFailure(output) {
		g.failedCallCounts[key]++
		g.consecutiveErrors++
		if g.failedCallCounts[key] == 2 {
			return "\n[Loop guard: this exact tool call failed twice. Change your arguments or approach instead of repeating it.]"
		}
		if g.consecutiveErrors >= 4 {
			return fmt.Sprintf("\n[Loop guard: %d consecutive tool errors. Step back, re-read the relevant code or error output, or explain the blocker to the user.]", g.consecutiveErrors)
		}
		return ""
	}
	g.consecutiveErrors = 0
	return ""
}

type toolMetric struct {
	Calls   int   `json:"calls"`
	Errors  int   `json:"errors"`
	TotalMs int64 `json:"totalMs"`
	AvgMs   int64 `json:"avgMs"`
}

// turnLedger tracks structured per-turn state (modified files, tools run, failures, compaction savings)
// inspired by T3 Code's projection store.
type turnLedger struct {
	mu              sync.Mutex
	startedAt       time.Time
	filesModified   []string
	fileSet         map[string]bool
	plan            []planStep
	toolMetrics     map[string]toolMetric
	toolsRun        int
	commandsRun     int
	failedTools     int
	compactedChars  int
	verifiedAfterEd bool
}

func newTurnLedger() *turnLedger {
	return &turnLedger{
		startedAt:   time.Now(),
		fileSet:     make(map[string]bool),
		toolMetrics: make(map[string]toolMetric),
	}
}

func (l *turnLedger) recordTool(name string, args map[string]any, output string) {
	l.recordToolTimed(name, args, output, 0)
}

func (l *turnLedger) recordToolTimed(name string, args map[string]any, output string, durationMs int64) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.toolsRun++
	failed := isToolFailure(output)
	if name != "" {
		if l.toolMetrics == nil {
			l.toolMetrics = make(map[string]toolMetric)
		}
		m := l.toolMetrics[name]
		m.Calls++
		if failed {
			m.Errors++
		}
		if durationMs > 0 {
			m.TotalMs += durationMs
		}
		l.toolMetrics[name] = m
	}
	if name == "run_command" {
		l.commandsRun++
		if !failed {
			l.verifiedAfterEd = true
		}
	}
	if failed {
		l.failedTools++
		return
	}
	if name == "edit_file" || name == "write_file" || name == "multi_edit" {
		l.verifiedAfterEd = false
		if p, ok := args["path"].(string); ok {
			p = strings.TrimSpace(p)
			if p != "" && !l.fileSet[p] {
				l.fileSet[p] = true
				l.filesModified = append(l.filesModified, p)
			}
		}
	}
}

func (l *turnLedger) setPlan(steps []planStep) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.plan = append([]planStep(nil), steps...)
}

func (l *turnLedger) planDigest() string {
	if l == nil {
		return ""
	}
	l.mu.Lock()
	steps := append([]planStep(nil), l.plan...)
	l.mu.Unlock()
	return formatPlanDigest(steps)
}

func (l *turnLedger) recordModifiedPath(p string) {
	if l == nil {
		return
	}
	p = strings.TrimSpace(p)
	if p == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.verifiedAfterEd = false
	if !l.fileSet[p] {
		l.fileSet[p] = true
		l.filesModified = append(l.filesModified, p)
	}
}

func (l *turnLedger) needsAutoVerify() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.filesModified) > 0 && !l.verifiedAfterEd
}

func (l *turnLedger) modifiedFilesCopy() []string {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, len(l.filesModified))
	copy(out, l.filesModified)
	return out
}

func (l *turnLedger) recordCompaction(savedChars int) {
	if l == nil || savedChars <= 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.compactedChars += savedChars
}

func (l *turnLedger) summaryEvent() map[string]any {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.toolsRun == 0 && l.compactedChars == 0 {
		return nil
	}
	files := make([]string, len(l.filesModified))
	copy(files, l.filesModified)
	ev := map[string]any{
		"agent_event":    "turn_summary",
		"filesModified":  files,
		"toolsRun":       l.toolsRun,
		"commandsRun":    l.commandsRun,
		"failedTools":    l.failedTools,
		"compactedChars": l.compactedChars,
		"durationMs":     time.Since(l.startedAt).Milliseconds(),
	}
	if len(l.plan) > 0 {
		planCopy := make([]planStep, len(l.plan))
		copy(planCopy, l.plan)
		ev["plan"] = planCopy
	}
	return ev
}
