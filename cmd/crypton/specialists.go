package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

var specialties = map[string]string{
	"developer":        "Design a minimal implementation. Identify exact files, symbols, dependencies and interfaces, with concrete code suggestions.",
	"reviewer":         "Independently review relevant code for correctness, regressions and data loss. Rank findings by impact and cite paths and lines.",
	"tester":           "Design reproducible checks. Identify real test commands and specific edge cases, expected outcomes and missing coverage.",
	"security_auditor": "Perform a defensive security audit of the codebase (OWASP Top 10, CWE, auth/authz boundaries, input validation, secret hygiene, and configuration hardening). Cite exact file paths, line numbers, severity, and concrete remediation steps.",
	"explorer":         "Map the relevant architecture, entrypoints, call graph, and key data structures quickly. Cite exact file paths and line numbers.",
}

func projectTool(name, desc string, props map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "function", "function": map[string]any{
		"name": name, "description": desc, "parameters": map[string]any{"type": "object", "properties": props, "required": required},
	}}
}

// A specialist runs a separate, bounded inspection loop. Only its final report
// enters the parent context. It has no shell, edits, network tools or delegation.
type reportWriter struct {
	header  http.Header
	content strings.Builder
	pending bytes.Buffer
	failed  bool
}

func (w *reportWriter) Header() http.Header  { return w.header }
func (w *reportWriter) WriteHeader(code int) { w.failed = code >= 400 }
func (w *reportWriter) Write(p []byte) (int, error) {
	w.pending.Write(p)
	for {
		raw := w.pending.Bytes()
		i := bytes.IndexByte(raw, '\n')
		if i < 0 {
			break
		}
		line := w.pending.Next(i + 1)
		if !bytes.HasPrefix(line, []byte("data: ")) {
			continue
		}
		var ev struct{ Message struct{ Content string } }
		if json.Unmarshal(line[6:], &ev) == nil && w.content.Len() < 6000 {
			w.content.WriteString(ev.Message.Content)
		}
	}
	return len(p), nil
}
func (s *Server) specialist(r *http.Request, parent agentRequest, role, task string) (string, error) {
	description, ok := specialties[role]
	if !ok || strings.TrimSpace(task) == "" {
		return "", fmt.Errorf("select developer, reviewer or tester and supply a task")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	// Prefetch explicitly named source files and top ranked explorer matches so
	// specialists start with high-signal context on step 1 instead of searching blindly.
	if idx, err := s.index.scan(ctx, parent.WorkspacePath, false); err == nil {
		task += idx.explicitContext(parent.WorkspacePath, task)
	}
	if strings.TrimSpace(parent.WorkspacePath) != "" {
		if explored, _ := exploreCodebase(ctx, parent.WorkspacePath, task, 5); strings.HasPrefix(explored, "Top ") {
			task += "\n\nRelevant workspace files:\n" + explored
		}
	}
	child := agentRequest{
		Model: parent.Model, Provider: parent.Provider, BaseURL: parent.BaseURL, APIKey: parent.APIKey,
		ThinkingLevel: "off", NumCtx: parent.NumCtx, WorkspacePath: parent.WorkspacePath, Mode: "plan",
		MaxSteps: 4, Memory: parent.Memory, Policy: parent.Policy, internal: true,
		System:   "You are the " + role + ". " + description + " Inspect files if needed. Return a concise report under 350 words. Do not claim to have changed files or run commands.",
		Messages: []incomingMessage{{Role: "user", Content: task}},
	}
	out := &reportWriter{header: http.Header{}}
	s.runAgent(out, r.WithContext(ctx), child)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	result := strings.TrimSpace(out.content.String())
	if out.failed || result == "" {
		return "", fmt.Errorf("%s returned no report", role)
	}
	if strings.HasPrefix(result, "Agent error:") || strings.HasPrefix(result, "Ollama error:") || strings.HasPrefix(result, "Engine error:") || strings.HasPrefix(result, "The model reached its context limit") {
		return "", fmt.Errorf("%s", result)
	}
	if len(result) > 4000 {
		result = result[:4000] + "\n[truncated]"
	}
	return result, nil
}
