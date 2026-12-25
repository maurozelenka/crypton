package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type agentTodoItem struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"` // pending | in_progress | done | blocked
}

type agentTodoStore struct {
	mu      sync.Mutex
	byScope map[string][]agentTodoItem
	loaded  map[string]bool
}

var defaultTodoStore = &agentTodoStore{
	byScope: make(map[string][]agentTodoItem),
	loaded:  make(map[string]bool),
}

func todoScopeKey(threadID, workspace string) string {
	return strings.ToLower(strings.TrimSpace(workspace)) + "::" + strings.TrimSpace(threadID)
}

func todoFilePath(workspace string) string {
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		return ""
	}
	return filepath.Join(ws, ".crypton", "todos.json")
}

func (ts *agentTodoStore) loadLocked(workspace string) {
	wsKey := strings.ToLower(strings.TrimSpace(workspace))
	if wsKey == "" || ts.loaded[wsKey] {
		return
	}
	ts.loaded[wsKey] = true
	path := todoFilePath(workspace)
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var disk map[string][]agentTodoItem
	if json.Unmarshal(raw, &disk) == nil {
		for k, v := range disk {
			ts.byScope[k] = v
		}
	}
}

func (ts *agentTodoStore) saveLocked(workspace string) {
	path := todoFilePath(workspace)
	if path == "" {
		return
	}
	wsPrefix := strings.ToLower(strings.TrimSpace(workspace)) + "::"
	subset := map[string][]agentTodoItem{}
	for k, v := range ts.byScope {
		if strings.HasPrefix(k, wsPrefix) {
			subset[k] = v
		}
	}
	data, err := json.MarshalIndent(subset, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	_ = atomicWriteJSONDurable(path, data)
}

func (ts *agentTodoStore) set(threadID, workspace string, items []agentTodoItem) []agentTodoItem {
	normalized := make([]agentTodoItem, 0, len(items))
	for i, it := range items {
		title := strings.TrimSpace(it.Title)
		if title == "" {
			continue
		}
		id := strings.TrimSpace(it.ID)
		if id == "" {
			id = fmt.Sprintf("t%d", i+1)
		}
		status := strings.ToLower(strings.TrimSpace(it.Status))
		switch status {
		case "pending", "in_progress", "done", "blocked":
		case "completed":
			status = "done"
		default:
			status = "pending"
		}
		normalized = append(normalized, agentTodoItem{ID: id, Title: title, Status: status})
		if len(normalized) >= 24 {
			break
		}
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.loadLocked(workspace)
	key := todoScopeKey(threadID, workspace)
	ts.byScope[key] = normalized
	ts.saveLocked(workspace)
	cp := make([]agentTodoItem, len(normalized))
	copy(cp, normalized)
	return cp
}

func (ts *agentTodoStore) get(threadID, workspace string) []agentTodoItem {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.loadLocked(workspace)
	src := ts.byScope[todoScopeKey(threadID, workspace)]
	if len(src) == 0 {
		return nil
	}
	cp := make([]agentTodoItem, len(src))
	copy(cp, src)
	return cp
}

func (ts *agentTodoStore) digest(threadID, workspace string) string {
	items := ts.get(threadID, workspace)
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Active task checklist (preserve across compaction):\n")
	for _, it := range items {
		mark := "[ ]"
		switch it.Status {
		case "done":
			mark = "[x]"
		case "in_progress":
			mark = "[~]"
		case "blocked":
			mark = "[!]"
		}
		fmt.Fprintf(&b, "- %s %s (%s)\n", mark, it.Title, it.ID)
	}
	return strings.TrimSpace(b.String())
}

func (ts *agentTodoStore) unfinishedCount(threadID, workspace string) (int, []string) {
	items := ts.get(threadID, workspace)
	if len(items) == 0 {
		return 0, nil
	}
	var open []string
	for _, it := range items {
		if it.Status == "pending" || it.Status == "in_progress" {
			open = append(open, fmt.Sprintf("[%s] %s", it.Status, it.Title))
		}
	}
	return len(open), open
}

func writeTodosToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "write_todos",
			"description": "Create or update your structured task checklist for this turn. Remaining items survive context compaction.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"todos": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"id":     map[string]any{"type": "string"},
								"title":  map[string]any{"type": "string"},
								"status": map[string]any{"type": "string", "enum": []string{"pending", "in_progress", "done", "blocked"}},
							},
							"required": []string{"title", "status"},
						},
					},
				},
				"required": []string{"todos"},
			},
		},
	}
}

func parseTodoArgs(args map[string]any) []agentTodoItem {
	raw, ok := args["todos"]
	if !ok || raw == nil {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var items []agentTodoItem
	if err := json.Unmarshal(b, &items); err != nil {
		return nil
	}
	return items
}

func (s *Server) handleAgentTodos(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := r.URL.Query().Get("workspace")
	threadID := r.URL.Query().Get("threadId")
	todos := defaultTodoStore.get(threadID, ws)
	if todos == nil {
		todos = []agentTodoItem{}
	}
	sendJSON(w, http.StatusOK, map[string]any{"todos": todos})
}
