package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type workflowStepSpec struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"` // shell | verify | docs | programmatic | reflexion
	Command string `json:"command,omitempty"`
	Target  string `json:"target,omitempty"`
}

type declarativeWorkflow struct {
	Name        string             `json:"name"`
	Description string             `json:"description,omitempty"`
	Steps       []workflowStepSpec `json:"steps"`
}

type workflowStepResult struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Passed bool   `json:"passed"`
	Output string `json:"output"`
}

func workflowsDir(workspace string) string {
	return filepath.Join(strings.TrimSpace(workspace), ".crypton", "workflows")
}

func listDeclarativeWorkflows(workspace string) []declarativeWorkflow {
	dir := workflowsDir(workspace)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []declarativeWorkflow
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, ent.Name()))
		if err != nil {
			continue
		}
		var wf declarativeWorkflow
		if json.Unmarshal(raw, &wf) == nil && strings.TrimSpace(wf.Name) != "" {
			out = append(out, wf)
		}
	}
	return out
}

func saveDeclarativeWorkflow(workspace string, wf declarativeWorkflow) error {
	if strings.TrimSpace(workspace) == "" || strings.TrimSpace(wf.Name) == "" {
		return fmt.Errorf("missing workspace or workflow name")
	}
	safeName := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, strings.ToLower(strings.TrimSpace(wf.Name)))
	dir := workflowsDir(workspace)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(wf, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteJSONDurable(filepath.Join(dir, safeName+".json"), b)
}

func runDeclarativeWorkflow(ctx context.Context, workspace string, wf declarativeWorkflow) ([]workflowStepResult, bool) {
	results := make([]workflowStepResult, 0, len(wf.Steps))
	allPass := true
	for _, st := range wf.Steps {
		res := workflowStepResult{Name: st.Name, Kind: st.Kind, Passed: true}
		switch strings.ToLower(strings.TrimSpace(st.Kind)) {
		case "shell":
			out, sum := runLiveCommandWithTimeouts(ctx, workspace, st.Command, 60*time.Second, 30*time.Second, nil)
			res.Output = headTailTrim(out, 600, 400)
			res.Passed = strings.EqualFold(sum, "Exit 0")
		case "verify":
			vCmd := selectAutoVerifyCommandForWorkspace(workspace, nil)
			if vCmd == "" {
				res.Output = "No auto-verify command detected."
			} else {
				out, sum := runLiveCommandWithTimeouts(ctx, workspace, vCmd, 90*time.Second, 45*time.Second, nil)
				res.Output = vCmd + " -> " + sum + "\n" + headTailTrim(out, 500, 400)
				res.Passed = strings.EqualFold(sum, "Exit 0")
			}
		case "programmatic":
			out, err := runProgrammaticWorkflow(ctx, workspace, st.Command, st.Target)
			if err != nil {
				res.Passed = false
				res.Output = err.Error()
			} else {
				res.Output = out
			}
		case "docs":
			d, err := readLibraryDocs(ctx, workspace, st.Target, st.Command, "", true)
			if err != nil {
				res.Passed = false
				res.Output = err.Error()
			} else {
				res.Output = d.Summary
			}
		case "reflexion":
			res.Output = renderReflexionLessonsPromptDigest(workspace, st.Target)
		default:
			res.Passed = false
			res.Output = "unknown workflow step kind: " + st.Kind
		}
		if !res.Passed {
			allPass = false
		}
		results = append(results, res)
		if !res.Passed {
			break
		}
	}
	return results, allPass
}

func (s *Server) handleAgentWorkflows(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		sendJSON(w, http.StatusOK, map[string]any{"workflows": listDeclarativeWorkflows(ws)})
	case http.MethodPost:
		var body struct {
			Workspace string              `json:"workspace"`
			Workflow  declarativeWorkflow `json:"workflow"`
		}
		if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Workspace) == "" || strings.TrimSpace(body.Workflow.Name) == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace or workflow.name"})
			return
		}
		if err := saveDeclarativeWorkflow(body.Workspace, body.Workflow); err != nil {
			sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "workflow": body.Workflow})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func (s *Server) handleAgentWorkflowsRun(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	var body struct {
		Workspace string `json:"workspace"`
		Name      string `json:"name"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Workspace) == "" || strings.TrimSpace(body.Name) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace or name"})
		return
	}
	for _, wf := range listDeclarativeWorkflows(body.Workspace) {
		if strings.EqualFold(wf.Name, body.Name) {
			results, ok := runDeclarativeWorkflow(r.Context(), body.Workspace, wf)
			sendJSON(w, http.StatusOK, map[string]any{"ok": ok, "workflow": wf.Name, "results": results})
			return
		}
	}
	sendJSON(w, http.StatusNotFound, map[string]string{"error": "Workflow not found"})
}
