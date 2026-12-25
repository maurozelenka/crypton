package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

type preflightFinding struct {
	Kind     string `json:"kind"` // diagnostic | secret | impact
	File     string `json:"file,omitempty"`
	Severity string `json:"severity"` // error | warning | info
	Message  string `json:"message"`
}

type preflightReport struct {
	OK              bool               `json:"ok"`
	FilesChecked    int                `json:"filesChecked"`
	DiagnosticCount int                `json:"diagnosticCount"`
	SecretHits      int                `json:"secretHits"`
	ImpactedFiles   int                `json:"impactedFiles"`
	BlastRadius     string             `json:"blastRadius,omitempty"`
	SuggestedTests  []string           `json:"suggestedTests,omitempty"`
	DurationMs      int64              `json:"durationMs"`
	Findings        []preflightFinding `json:"findings,omitempty"`
}

func preflightVerifyToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "preflight_verify",
			"description": "Run a fast parallel shadow verification (AST/LSP diagnostics + secret leak detection + impact graph & recommended tests) on modified or specified files before finishing a turn.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"files": map[string]any{
						"type":        "array",
						"items":       map[string]string{"type": "string"},
						"description": "Relative paths to verify. If omitted, checks files modified in git status.",
					},
				},
			},
		},
	}
}

func listDirtyWorkspaceFiles(ctx context.Context, workspace string) []string {
	c, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := gitOutput(c, workspace, "status", "--porcelain")
	if err != nil || strings.TrimSpace(out) == "" {
		return nil
	}
	var files []string
	seen := map[string]bool{}
	for _, raw := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		if len(raw) < 4 {
			continue
		}
		p := strings.TrimSpace(raw[3:])
		if idx := strings.Index(p, " -> "); idx >= 0 {
			p = strings.TrimSpace(p[idx+4:])
		}
		p = strings.Trim(p, `"`)
		if p != "" && !seen[p] {
			seen[p] = true
			files = append(files, p)
		}
		if len(files) >= 16 {
			break
		}
	}
	return files
}

func scanTextForHardcodedSecrets(relPath, content string) []preflightFinding {
	var hits []preflightFinding
	checks := []struct {
		label string
		re    func(string) bool
	}{
		{"OpenAI-style API key", func(s string) bool { return reTrajSecretSK.MatchString(s) }},
		{"GitHub token", func(s string) bool { return reTrajSecretGHP.MatchString(s) }},
		{"AWS access key", func(s string) bool { return reTrajSecretAWS.MatchString(s) }},
		{"Private key PEM block", func(s string) bool { return reTrajSecretPEM.MatchString(s) }},
	}
	for _, ch := range checks {
		if ch.re(content) {
			hits = append(hits, preflightFinding{
				Kind:     "secret",
				File:     relPath,
				Severity: "error",
				Message:  fmt.Sprintf("Potential %s detected (value redacted)", ch.label),
			})
		}
	}
	return hits
}

func runPreflightVerification(ctx context.Context, workspace string, rawFiles []string) preflightReport {
	start := time.Now()
	files := make([]string, 0, 16)
	seen := map[string]bool{}
	for _, f := range rawFiles {
		cf := strings.TrimSpace(f)
		if cf != "" && !seen[cf] {
			seen[cf] = true
			files = append(files, cf)
		}
		if len(files) >= 16 {
			break
		}
	}
	if len(files) == 0 && strings.TrimSpace(workspace) != "" {
		files = listDirtyWorkspaceFiles(ctx, workspace)
	}
	rep := preflightReport{OK: true, FilesChecked: len(files)}
	if len(files) == 0 || strings.TrimSpace(workspace) == "" {
		rep.DurationMs = time.Since(start).Milliseconds()
		return rep
	}

	var mu sync.Mutex
	var wg sync.WaitGroup

	// Lane 1: AST/LSP Diagnostics
	wg.Add(1)
	go func() {
		defer wg.Done()
		for _, f := range files {
			diags, eng := diagnoseWorkspaceFile(ctx, workspace, f)
			if len(diags) == 0 {
				continue
			}
			mu.Lock()
			for _, d := range diags {
				rep.DiagnosticCount++
				sev := d.Severity
				if sev == "" {
					sev = "error"
				}
				if sev == "error" {
					rep.OK = false
				}
				rep.Findings = append(rep.Findings, preflightFinding{
					Kind:     "diagnostic",
					File:     f,
					Severity: sev,
					Message:  fmt.Sprintf("[%s L%d:%d] %s", eng, d.Line, d.Col, d.Message),
				})
			}
			mu.Unlock()
		}
	}()

	// Lane 2: Fast secret leak detection on touched files
	wg.Add(1)
	go func() {
		defer wg.Done()
		for _, f := range files {
			full, err := safeWorkspacePath(workspace, f)
			if err != nil {
				continue
			}
			data, rerr := os.ReadFile(full)
			if rerr != nil || len(data) > 512*1024 {
				continue
			}
			hits := scanTextForHardcodedSecrets(f, string(data))
			if len(hits) > 0 {
				mu.Lock()
				rep.SecretHits += len(hits)
				rep.OK = false
				rep.Findings = append(rep.Findings, hits...)
				mu.Unlock()
			}
		}
	}()

	// Lane 3: Impact graph & targeted test suggestions
	wg.Add(1)
	go func() {
		defer wg.Done()
		imp, err := analyzeWorkspaceImpact(ctx, workspace, files, 2)
		if err != nil {
			return
		}
		mu.Lock()
		rep.ImpactedFiles = len(imp.Impacted)
		rep.BlastRadius = imp.BlastRadiusScore
		rep.SuggestedTests = imp.RecommendedTests
		mu.Unlock()
	}()

	wg.Wait()
	rep.DurationMs = time.Since(start).Milliseconds()
	return rep
}

func (s *Server) handleAgentPreflight(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Workspace string   `json:"workspace"`
		Files     []string `json:"files"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Workspace) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace"})
		return
	}
	rep := runPreflightVerification(r.Context(), body.Workspace, body.Files)
	sendJSON(w, http.StatusOK, rep)
}
