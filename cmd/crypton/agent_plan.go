package main

import (
	"fmt"
	"strings"
)

type planStep struct {
	Title  string `json:"title"`
	Status string `json:"status"` // pending | in_progress | done | blocked
}

func parsePlanSteps(args map[string]any) ([]planStep, error) {
	raw, ok := args["steps"].([]any)
	if !ok || len(raw) == 0 {
		return nil, fmt.Errorf("update_plan requires a non-empty steps array")
	}
	if len(raw) > 15 {
		raw = raw[:15]
	}
	steps := make([]planStep, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		title, _ := m["title"].(string)
		title = strings.TrimSpace(title)
		if title == "" {
			continue
		}
		if len(title) > 120 {
			title = title[:120] + "..."
		}
		status, _ := m["status"].(string)
		status = strings.ToLower(strings.TrimSpace(status))
		switch status {
		case "pending", "in_progress", "done", "blocked":
		default:
			status = "pending"
		}
		steps = append(steps, planStep{Title: title, Status: status})
	}
	if len(steps) == 0 {
		return nil, fmt.Errorf("update_plan received no valid step items")
	}
	return steps, nil
}

func formatPlanDigest(steps []planStep) string {
	if len(steps) == 0 {
		return ""
	}
	parts := make([]string, len(steps))
	for i, s := range steps {
		parts[i] = fmt.Sprintf("[%s] %s", s.Status, s.Title)
	}
	return "Active plan: " + strings.Join(parts, " | ")
}
