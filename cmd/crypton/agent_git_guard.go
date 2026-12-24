package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type preCommitCheckReport struct {
	Workspace    string            `json:"workspace"`
	SafeToCommit bool              `json:"safeToCommit"`
	StagedFiles  []string          `json:"stagedFiles"`
	Hits         []securityScanHit `json:"hits"`
	DurationMs   int64             `json:"durationMs"`
}

// runStagedPreCommitGuard inspects every currently staged Git file (git diff --cached --name-only)
// with Crypton's SAST & Secret detector before code is committed, preventing secret leaks or
// critical security regressions from ever entering Git history.
func runStagedPreCommitGuard(ctx context.Context, workspaceRoot string) (preCommitCheckReport, error) {
	start := time.Now()
	root := strings.TrimSpace(workspaceRoot)
	if root == "" {
		return preCommitCheckReport{}, fmt.Errorf("no workspace selected")
	}
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := gitOutput(c, root, "diff", "--cached", "--name-only", "--diff-filter=ACMR")
	if err != nil {
		return preCommitCheckReport{}, fmt.Errorf("git staged diff failed: %w", err)
	}
	var staged []string
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		p := strings.TrimSpace(line)
		if p != "" {
			staged = append(staged, p)
		}
	}
	if len(staged) == 0 {
		return preCommitCheckReport{
			Workspace:    root,
			SafeToCommit: true,
			DurationMs:   time.Since(start).Milliseconds(),
		}, nil
	}
	_, hits := scanEditedFilesSecurityHook(root, staged)
	safe := true
	for _, h := range hits {
		if h.Severity == "critical" || h.Severity == "high" || h.Category == "secrets" {
			safe = false
			break
		}
	}
	return preCommitCheckReport{
		Workspace:    root,
		SafeToCommit: safe,
		StagedFiles:  staged,
		Hits:         hits,
		DurationMs:   time.Since(start).Milliseconds(),
	}, nil
}

func formatPreCommitGuardText(rep preCommitCheckReport) string {
	var sb strings.Builder
	status := "SAFE TO COMMIT"
	if !rep.SafeToCommit {
		status = "BLOCK RECOMMENDED (secrets or high/critical findings in staged files)"
	}
	fmt.Fprintf(&sb, "Pre-Commit Security Guard (%d staged file(s), %dms): %s\n", len(rep.StagedFiles), rep.DurationMs, status)
	if len(rep.Hits) == 0 {
		sb.WriteString("No secrets or SAST rule violations detected in staged files.")
		return sb.String()
	}
	for _, h := range rep.Hits {
		fmt.Fprintf(&sb, "- [%s] %s (%s) @ %s:%d -> %s\n",
			strings.ToUpper(h.Severity), h.Title, h.CWE, h.File, h.Line, h.Snippet)
	}
	return strings.TrimRight(sb.String(), "\n")
}

// queryCheckpointDiff returns the unified diff and per-file numstat between a captured
// checkpoint commit ref and the current workspace (inspired by T3Code CheckpointDiffQuery).
func queryCheckpointDiff(ctx context.Context, workspaceRoot, checkpointRef string) (numstat string, patch string, err error) {
	ref := strings.TrimSpace(checkpointRef)
	if ref == "" || strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, " \t\n\r;") {
		return "", "", fmt.Errorf("invalid checkpoint reference")
	}
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	gitRef := ref
	if !strings.HasPrefix(ref, "refs/") && checkpointIDPattern.MatchString(ref) {
		cand := "refs/crypton/checkpoints/" + ref
		if _, rerr := gitOutput(c, workspaceRoot, "rev-parse", "--verify", "--quiet", cand); rerr == nil {
			gitRef = cand
		}
	}
	numstat, err = gitOutput(c, workspaceRoot, "diff", "--numstat", gitRef)
	if err != nil {
		return "", "", err
	}
	patch, err = gitOutput(c, workspaceRoot, "diff", "--no-ext-diff", "--no-textconv", gitRef)
	if err != nil {
		return "", "", err
	}
	if len(patch) > 48*1024 {
		patch = patch[:48*1024] + "\n... [checkpoint diff truncated at 48 KiB]"
	}
	return strings.TrimSpace(numstat), strings.TrimSpace(patch), nil
}

func (s *Server) handleAgentPreCommitCheck(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	if r.Method == http.MethodPost {
		var body struct {
			Workspace string `json:"workspace"`
		}
		if err := readJSONBody(r, &body); err == nil && strings.TrimSpace(body.Workspace) != "" {
			ws = strings.TrimSpace(body.Workspace)
		}
	}
	rep, err := runStagedPreCommitGuard(r.Context(), ws)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, rep)
}

func (s *Server) handleAgentCheckpointDiff(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	cp := strings.TrimSpace(r.URL.Query().Get("checkpoint"))
	if ws == "" || cp == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace or checkpoint"})
		return
	}
	numstat, patch, err := queryCheckpointDiff(r.Context(), ws, cp)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"checkpoint": cp,
		"numstat":    numstat,
		"patch":      patch,
	})
}
