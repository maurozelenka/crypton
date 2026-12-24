package main

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// formatGitDirtySummary turns `git status --porcelain` + branch name into a compact,
// high-signal context line for the agent system prompt.
func formatGitDirtySummary(branch, porcelain string) string {
	branch = strings.TrimSpace(branch)
	var modified, untracked []string
	for _, raw := range strings.Split(porcelain, "\n") {
		if len(raw) < 4 {
			continue
		}
		code := raw[:2]
		path := strings.TrimSpace(raw[3:])
		if path == "" {
			continue
		}
		if code == "??" {
			untracked = append(untracked, path)
		} else {
			modified = append(modified, path)
		}
	}
	if branch == "" && len(modified) == 0 && len(untracked) == 0 {
		return ""
	}
	var parts []string
	if branch != "" {
		parts = append(parts, "branch="+branch)
	}
	if len(modified) > 0 {
		if len(modified) > 8 {
			modified = append(modified[:8], fmt.Sprintf("+%d more", len(modified)-8))
		}
		parts = append(parts, "modified=["+strings.Join(modified, ", ")+"]")
	}
	if len(untracked) > 0 {
		if len(untracked) > 5 {
			untracked = append(untracked[:5], fmt.Sprintf("+%d more", len(untracked)-5))
		}
		parts = append(parts, "untracked=["+strings.Join(untracked, ", ")+"]")
	}
	if len(modified) == 0 && len(untracked) == 0 {
		parts = append(parts, "working tree clean")
	}
	return "Workspace git state: " + strings.Join(parts, " | ")
}

// workspaceGitContext captures a fast (1.5s-capped) snapshot of current branch and dirty files.
func workspaceGitContext(ctx context.Context, workspacePath string) string {
	if strings.TrimSpace(workspacePath) == "" {
		return ""
	}
	c, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	branch, err := gitOutput(c, workspacePath, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return ""
	}
	porcelain, err := gitOutput(c, workspacePath, "status", "--porcelain")
	if err != nil {
		return formatGitDirtySummary(branch, "")
	}
	return formatGitDirtySummary(branch, porcelain)
}
