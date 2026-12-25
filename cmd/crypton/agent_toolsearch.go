package main

import (
	"fmt"
	"strings"
)

type deferredToolEntry struct {
	Name     string
	Category string
	Keywords []string
	Def      map[string]any
}

func deferredToolCatalog() []deferredToolEntry {
	return []deferredToolEntry{
		{
			Name:     "explore_github_repo",
			Category: "research",
			Keywords: []string{"github", "gitlab", "repo", "clone", "librarian", "external", "library", "source"},
			Def:      exploreGitHubRepoToolDef(),
		},
		{
			Name:     "schedule_agent_task",
			Category: "automation",
			Keywords: []string{"schedule", "cron", "recurring", "timer", "automate", "background", "every"},
			Def: map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        "schedule_agent_task",
					"description": "Schedule a recurring autonomous agent or swarm task in Crypton.",
					"parameters": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"name":          map[string]any{"type": "string"},
							"prompt":        map[string]any{"type": "string"},
							"mode":          map[string]any{"type": "string"},
							"every_minutes": map[string]any{"type": "integer"},
						},
						"required": []string{"name", "prompt", "every_minutes"},
					},
				},
			},
		},
	}
}

func searchDeferredTools(query string, limit int) []deferredToolEntry {
	if limit <= 0 {
		limit = 5
	}
	q := strings.ToLower(strings.TrimSpace(query))
	terms := strings.Fields(q)
	out := []deferredToolEntry{}
	for _, entry := range deferredToolCatalog() {
		if len(terms) == 0 {
			out = append(out, entry)
			continue
		}
		hay := strings.ToLower(entry.Name + " " + entry.Category + " " + strings.Join(entry.Keywords, " "))
		matched := false
		for _, t := range terms {
			if strings.Contains(hay, t) {
				matched = true
				break
			}
		}
		if matched {
			out = append(out, entry)
		}
		if len(out) >= limit {
			break
		}
	}
	return out
}

func toolSearchToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "tool_search",
			"description": "Discover and dynamically unlock specialized tools (e.g. 'github repo librarian', 'schedule task') for the next step without bloating your context.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "Short keywords describing the capability you need"},
				},
				"required": []string{"query"},
			},
		},
	}
}

func formatUnlockedToolsSummary(entries []deferredToolEntry) string {
	if len(entries) == 0 {
		return "No matching deferred tools found. Try keywords like 'github', 'repo', or 'schedule'."
	}
	var b strings.Builder
	b.WriteString("Unlocked tools available on your next step:\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "- %s (%s)\n", e.Name, e.Category)
	}
	return strings.TrimSpace(b.String())
}
