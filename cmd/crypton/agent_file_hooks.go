package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type repoFileHook struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Glob        string `json:"glob"`
	Command     string `json:"command"`
	TimeoutSecs int    `json:"timeoutSecs,omitempty"`
	Enabled     bool   `json:"enabled"`
	BlockOnFail bool   `json:"blockOnFail,omitempty"`
}

type fileHookResult struct {
	HookID  string `json:"hookId"`
	Name    string `json:"name"`
	File    string `json:"file"`
	Command string `json:"command"`
	Passed  bool   `json:"passed"`
	Output  string `json:"output"`
}

var fileHooksMu sync.Mutex

func fileHooksPath(workspace string) string {
	return filepath.Join(strings.TrimSpace(workspace), ".crypton", "hooks.json")
}

func loadRepoFileHooks(workspace string) []repoFileHook {
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		return nil
	}
	fileHooksMu.Lock()
	defer fileHooksMu.Unlock()
	raw, _, err := readJSONWithBackupFallback(fileHooksPath(ws))
	if err != nil {
		return nil
	}
	var hooks []repoFileHook
	if json.Unmarshal(raw, &hooks) != nil {
		return nil
	}
	return hooks
}

func saveRepoFileHooks(workspace string, hooks []repoFileHook) error {
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		return fmt.Errorf("missing workspace")
	}
	p := fileHooksPath(ws)
	data, err := json.MarshalIndent(hooks, "", "  ")
	if err != nil {
		return err
	}
	fileHooksMu.Lock()
	defer fileHooksMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return atomicWriteJSONDurable(p, data)
}

func hasUnsafeShellChars(s string) bool {
	return strings.ContainsAny(s, ";&|`$><\r\n")
}

func runMatchingFileHooks(ctx context.Context, workspace, relPath string) []fileHookResult {
	hooks := loadRepoFileHooks(workspace)
	if len(hooks) == 0 {
		return nil
	}
	if _, err := safeWorkspacePath(workspace, relPath); err != nil {
		return nil
	}
	if hasUnsafeShellChars(relPath) {
		return nil
	}
	normRel := filepath.ToSlash(strings.TrimSpace(relPath))
	var results []fileHookResult
	for _, h := range hooks {
		if !h.Enabled || strings.TrimSpace(h.Command) == "" {
			continue
		}
		pat := strings.TrimSpace(h.Glob)
		if pat == "" {
			pat = "**/*"
		}
		if !matchGlobPattern(pat, normRel) {
			continue
		}
		cmdStr := strings.ReplaceAll(h.Command, "{file}", normRel)
		timeout := 20 * time.Second
		if h.TimeoutSecs >= 2 && h.TimeoutSecs <= 120 {
			timeout = time.Duration(h.TimeoutSecs) * time.Second
		}
		out, summary := runLiveCommandWithTimeouts(ctx, workspace, cmdStr, timeout, timeout, nil)
		passed := strings.EqualFold(summary, "Exit 0")
		results = append(results, fileHookResult{
			HookID:  h.ID,
			Name:    h.Name,
			File:    normRel,
			Command: cmdStr,
			Passed:  passed,
			Output:  headTailTrim(out, 600, 400),
		})
	}
	return results
}

func (s *Server) handleAgentHooks(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		sendJSON(w, http.StatusOK, map[string]any{"hooks": loadRepoFileHooks(ws)})
	case http.MethodPost:
		var body struct {
			Workspace string       `json:"workspace"`
			Hook      repoFileHook `json:"hook"`
		}
		if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Workspace) == "" || strings.TrimSpace(body.Hook.Command) == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace or hook.command"})
			return
		}
		hooks := loadRepoFileHooks(body.Workspace)
		h := body.Hook
		if strings.TrimSpace(h.ID) == "" {
			h.ID = fmt.Sprintf("hk-%d", time.Now().UnixNano()/1e3)
		}
		if strings.TrimSpace(h.Name) == "" {
			h.Name = h.Command
		}
		if strings.TrimSpace(h.Glob) == "" {
			h.Glob = "**/*"
		}
		updated := false
		for i := range hooks {
			if hooks[i].ID == h.ID {
				hooks[i] = h
				updated = true
				break
			}
		}
		if !updated {
			hooks = append(hooks, h)
		}
		if err := saveRepoFileHooks(body.Workspace, hooks); err != nil {
			sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "hook": h, "hooks": hooks})
	case http.MethodDelete:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		hooks := loadRepoFileHooks(ws)
		next := make([]repoFileHook, 0, len(hooks))
		found := false
		for _, h := range hooks {
			if h.ID == id {
				found = true
				continue
			}
			next = append(next, h)
		}
		if found {
			_ = saveRepoFileHooks(ws, next)
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": found})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}
