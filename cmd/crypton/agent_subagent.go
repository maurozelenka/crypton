package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
)

type subagentDispatcher struct {
	server   *Server
	parent   agentRequest
	baseReq  *http.Request
	sem      chan struct{}
	nativeMu sync.Mutex
}

func newSubagentDispatcher(s *Server, r *http.Request, parent agentRequest, activePolicy EngagementPolicy) *subagentDispatcher {
	pCopy := parent
	if activePolicy.Enabled {
		pol := activePolicy
		pCopy.Policy = &pol
	}
	return &subagentDispatcher{
		server:  s,
		parent:  pCopy,
		baseReq: r,
		sem:     make(chan struct{}, 3),
	}
}

func (d *subagentDispatcher) run(ctx context.Context, role, task string) (string, string) {
	if d == nil || d.server == nil {
		return "Error: subagent dispatcher unavailable", "Unavailable"
	}
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "" {
		role = "explorer"
	}
	if specialties[role] == "" {
		return fmt.Sprintf("Error: unknown subagent role %q (valid: developer, reviewer, tester, security_auditor, explorer)", role), "Invalid role"
	}
	task = strings.TrimSpace(task)
	if task == "" {
		return "Error: spawn_subagent requires a non-empty task description", "Empty task"
	}

	// Respect bounded concurrency (max 3 parallel subagents) and serialize single-slot native engine calls.
	select {
	case d.sem <- struct{}{}:
		defer func() { <-d.sem }()
	case <-ctx.Done():
		return "Error: subagent cancelled", "Cancelled"
	}
	if d.parent.Provider == "native" {
		d.nativeMu.Lock()
		defer d.nativeMu.Unlock()
	}

	req := d.baseReq.WithContext(ctx)
	report, err := d.server.specialist(req, d.parent, role, task)
	if err != nil {
		return "Error: " + err.Error(), "Subagent failed"
	}
	return fmt.Sprintf("[Subagent %s report]\n%s", role, report), fmt.Sprintf("%s report (%d chars)", role, len(report))
}

func spawnSubagentToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "spawn_subagent",
			"description": "Delegate an independent read-only investigation to a specialist subagent with its own clean context window. Multiple spawn_subagent calls in the same step run in parallel.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"role": map[string]any{
						"type":        "string",
						"enum":        []string{"explorer", "reviewer", "security_auditor", "developer", "tester"},
						"description": "Specialist role for the subagent",
					},
					"task": map[string]any{
						"type":        "string",
						"description": "Focused question or audit scope for the subagent to investigate and summarize",
					},
				},
				"required": []string{"role", "task"},
			},
		},
	}
}
