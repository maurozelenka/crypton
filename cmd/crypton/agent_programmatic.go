package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func buildInlineParentContext(parentConvo []agentMessage, todoDigest string) string {
	var sb strings.Builder
	if strings.TrimSpace(todoDigest) != "" {
		sb.WriteString("[Active TODOs]\n")
		sb.WriteString(todoDigest)
		sb.WriteString("\n\n")
	}
	if len(parentConvo) > 0 {
		start := len(parentConvo) - 6
		if start < 0 {
			start = 0
		}
		sb.WriteString("[Recent Parent Turn Context]\n")
		for _, m := range parentConvo[start:] {
			if m.Role == "system" {
				continue
			}
			body := headTailTrim(stripThinkingBlocks(m.Content), 320, 180)
			if body == "" {
				continue
			}
			fmt.Fprintf(&sb, "%s: %s\n", strings.ToUpper(m.Role), body)
		}
	}
	return strings.TrimSpace(sb.String())
}

func (d *subagentDispatcher) runInline(ctx context.Context, role, task string, parentConvo []agentMessage, todoDigest string) (string, string) {
	ctxDigest := buildInlineParentContext(parentConvo, todoDigest)
	enriched := task
	if ctxDigest != "" {
		enriched = ctxDigest + "\n\n[Inline Subagent Task]\n" + task
	}
	return d.run(ctx, role, enriched)
}

func spawnInlineSubagentToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "spawn_inline_subagent",
			"description": "Invoke a specialist subagent that inherits the recent parent conversation and active TODOs without re-summarizing everything.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"role": map[string]any{"type": "string", "enum": []string{"explorer", "reviewer", "security_auditor", "developer", "tester"}},
					"task": map[string]any{"type": "string", "description": "Focused task for the inline specialist"},
				},
				"required": []string{"role", "task"},
			},
		},
	}
}

func runProgrammaticWorkflow(ctx context.Context, workspace, pipeline, target string) (string, error) {
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		return "", fmt.Errorf("workspace is required")
	}
	switch strings.ToLower(strings.TrimSpace(pipeline)) {
	case "repo_preflight":
		var sb strings.Builder
		fmt.Fprintf(&sb, "### Programmatic Workflow: repo_preflight (%s)\n", ws)
		for _, mf := range []string{"go.mod", "package.json", "client/package.json", "pyproject.toml", "Cargo.toml"} {
			if fileExists(filepath.Join(ws, filepath.FromSlash(mf))) {
				fmt.Fprintf(&sb, "- manifest: %s\n", mf)
			}
		}
		if isGitRepoWorkspace(ctx, ws) {
			if st, err := gitOutput(ctx, ws, "status", "-sb"); err == nil {
				fmt.Fprintf(&sb, "- git: %s\n", headTailTrim(strings.TrimSpace(st), 300, 150))
			}
		}
		if vCmd := selectAutoVerifyCommandForWorkspace(ws, nil); vCmd != "" {
			fmt.Fprintf(&sb, "- recommended verify: `%s`\n", vCmd)
		}
		return sb.String(), nil

	case "type_and_test_gate":
		var mod []string
		if strings.TrimSpace(target) != "" {
			mod = []string{strings.TrimSpace(target)}
		}
		vCmd := selectAutoVerifyCommandForWorkspace(ws, mod)
		if vCmd == "" {
			return "No automatic verify command detected for this workspace.", nil
		}
		out, sum := runLiveCommandWithTimeouts(ctx, ws, vCmd, 90*time.Second, 45*time.Second, nil)
		return fmt.Sprintf("### Programmatic Workflow: type_and_test_gate\nCommand: `%s`\nResult: %s\n%s", vCmd, sum, headTailTrim(out, 1200, 1200)), nil

	case "diff_review_pack":
		if !isGitRepoWorkspace(ctx, ws) {
			return "Workspace is not a Git repository.", nil
		}
		diff, err := gitOutput(ctx, ws, "diff", "--stat")
		if err != nil {
			return "", err
		}
		patch, _ := gitOutput(ctx, ws, "diff")
		files := parseUnifiedDiffFiles(patch)
		return fmt.Sprintf("### Programmatic Workflow: diff_review_pack\nFiles touched: %d\n%s\n", len(files), headTailTrim(strings.TrimSpace(diff), 1000, 400)), nil

	case "dependency_health":
		var sb strings.Builder
		sb.WriteString("### Programmatic Workflow: dependency_health\n")
		for _, lock := range []string{"go.sum", "package-lock.json", "pnpm-lock.yaml", "bun.lock", "poetry.lock", "Cargo.lock"} {
			if info, err := os.Stat(filepath.Join(ws, lock)); err == nil {
				fmt.Fprintf(&sb, "- lockfile present: %s (%d bytes)\n", lock, info.Size())
			}
		}
		return sb.String(), nil

	default:
		return "", fmt.Errorf("unknown programmatic pipeline %q (valid: repo_preflight, type_and_test_gate, diff_review_pack, dependency_health)", pipeline)
	}
}

func runProgrammaticWorkflowToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "run_programmatic_workflow",
			"description": "Execute a deterministic Go-coded workflow before or after LLM reasoning.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"pipeline": map[string]any{"type": "string", "enum": []string{"repo_preflight", "type_and_test_gate", "diff_review_pack", "dependency_health"}},
					"target":   map[string]any{"type": "string", "description": "Optional target file hint"},
				},
				"required": []string{"pipeline"},
			},
		},
	}
}
