package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type cliProviderModel struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Short string `json:"short"`
	Desc  string `json:"desc,omitempty"`
}

type cliProviderInfo struct {
	ID         string             `json:"id"`
	Name       string             `json:"name"`
	CLI        string             `json:"cli"`
	Installed  bool               `json:"installed"`
	Path       string             `json:"path,omitempty"`
	InstallCmd string             `json:"installCmd"`
	LoginHint  string             `json:"loginHint"`
	Models     []cliProviderModel `json:"models"`
}

func isCLIProvider(provider string) bool {
	return provider == "claude-cli" || provider == "codex-cli" || provider == "gemini-cli"
}

func findCLIBinary(names ...string) string {
	for _, name := range names {
		if p, err := exec.LookPath(name); err == nil && p != "" {
			return p
		}
	}
	if runtime.GOOS == "windows" {
		appData := os.Getenv("APPDATA")
		userProfile := os.Getenv("USERPROFILE")
		localAppData := os.Getenv("LOCALAPPDATA")
		for _, name := range names {
			candidates := []string{}
			if appData != "" {
				candidates = append(candidates,
					filepath.Join(appData, "npm", name+".cmd"),
					filepath.Join(appData, "npm", name+".exe"),
				)
			}
			if userProfile != "" {
				candidates = append(candidates,
					filepath.Join(userProfile, ".local", "bin", name+".exe"),
				)
			}
			if localAppData != "" {
				candidates = append(candidates,
					filepath.Join(localAppData, "Programs", name, name+".exe"),
				)
			}
			for _, c := range candidates {
				if info, err := os.Stat(c); err == nil && !info.IsDir() {
					return c
				}
			}
		}
	}
	return ""
}

func cliProviderCatalog() []cliProviderInfo {
	claudePath := findCLIBinary("claude")
	codexPath := findCLIBinary("codex")
	geminiPath := findCLIBinary("gemini")

	return []cliProviderInfo{
		{
			ID:         "claude-cli",
			Name:       "Claude Code",
			CLI:        "claude",
			Installed:  claudePath != "",
			Path:       claudePath,
			InstallCmd: "npm install -g @anthropic-ai/claude-code",
			LoginHint:  "claude login",
			Models: []cliProviderModel{
				{ID: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6", Short: "Sonnet", Desc: "Balanced coding & reasoning"},
				{ID: "claude-opus-4-6", Label: "Claude Opus 4.6", Short: "Opus", Desc: "Deep architecture & complex tasks"},
				{ID: "claude-haiku-4-5", Label: "Claude Haiku 4.5", Short: "Haiku", Desc: "Fast edits & quick lookups"},
			},
		},
		{
			ID:         "codex-cli",
			Name:       "Codex",
			CLI:        "codex",
			Installed:  codexPath != "",
			Path:       codexPath,
			InstallCmd: "npm install -g @openai/codex",
			LoginHint:  "codex login",
			Models: []cliProviderModel{
				{ID: "gpt-5.4", Label: "GPT-5.4", Short: "GPT-5.4", Desc: "Flagship reasoning & code"},
				{ID: "gpt-5.3-codex", Label: "GPT-5.3 Codex", Short: "Codex", Desc: "Agentic software engineering"},
				{ID: "o4-mini", Label: "o4-mini", Short: "o4-mini", Desc: "Fast reasoning model"},
				{ID: "gpt-5.2-codex", Label: "GPT-5.2 Codex", Short: "5.2 Codex", Desc: "Previous Codex generation"},
			},
		},
		{
			ID:         "gemini-cli",
			Name:       "Gemini CLI",
			CLI:        "gemini",
			Installed:  geminiPath != "",
			Path:       geminiPath,
			InstallCmd: "npm install -g @google/gemini-cli",
			LoginHint:  "gemini",
			Models: []cliProviderModel{
				{ID: "gemini-2.5-pro", Label: "Gemini 2.5 Pro", Short: "2.5 Pro", Desc: "Deep reasoning & large context"},
				{ID: "gemini-2.5-flash", Label: "Gemini 2.5 Flash", Short: "2.5 Flash", Desc: "Low-latency coding & chat"},
				{ID: "gemini-3-pro", Label: "Gemini 3 Pro", Short: "3 Pro", Desc: "Next-gen flagship model"},
			},
		},
	}
}

func (s *Server) handleCLIProviders(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"providers": cliProviderCatalog(),
	})
}

func buildCLIConversationPrompt(system string, messages []incomingMessage) string {
	const maxHistoryBytes = 24 * 1024
	if len(messages) == 0 {
		return strings.TrimSpace(system)
	}

	latest := messages[len(messages)-1]
	prior := messages[:len(messages)-1]

	// Keep the most recent history turns within maxHistoryBytes while keeping the latest message intact.
	var selectedPrior []string
	used := 0
	for i := len(prior) - 1; i >= 0; i-- {
		m := prior[i]
		roleLabel := "User"
		if m.Role == "assistant" {
			roleLabel = "Assistant"
		} else if m.Role == "system" {
			roleLabel = "System"
		}
		entry := roleLabel + ":\n" + strings.TrimSpace(m.Content)
		if strings.TrimSpace(m.Content) == "" {
			continue
		}
		if used+len(entry) > maxHistoryBytes {
			break
		}
		selectedPrior = append(selectedPrior, entry)
		used += len(entry)
	}
	// Reverse selectedPrior to chronological order.
	for i, j := 0, len(selectedPrior)-1; i < j; i, j = i+1, j-1 {
		selectedPrior[i], selectedPrior[j] = selectedPrior[j], selectedPrior[i]
	}

	var b strings.Builder
	sys := strings.TrimSpace(system)
	if sys != "" {
		b.WriteString("Instructions:\n")
		b.WriteString(sys)
		b.WriteString("\n\n")
	}
	if len(selectedPrior) > 0 {
		b.WriteString("Conversation context:\n")
		b.WriteString(strings.Join(selectedPrior, "\n\n"))
		b.WriteString("\n\nLatest user request:\n")
		b.WriteString(strings.TrimSpace(latest.Content))
		return b.String()
	}
	b.WriteString(strings.TrimSpace(latest.Content))
	return b.String()
}

func extractCLISessionID(provider, line string) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
		return ""
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return ""
	}
	switch provider {
	case "claude-cli":
		if sid, ok := obj["session_id"].(string); ok && strings.TrimSpace(sid) != "" {
			return strings.TrimSpace(sid)
		}
	case "codex-cli":
		if typ, _ := obj["type"].(string); typ == "thread.started" {
			if tid, ok := obj["thread_id"].(string); ok && strings.TrimSpace(tid) != "" {
				return strings.TrimSpace(tid)
			}
		}
	}
	return ""
}

func parseCLIStreamLine(provider, line string) (content, thinking string, agentEvent map[string]any, isDone bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return "", "", nil, false
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return line + "\n", "", nil, false
	}

	switch provider {
	case "claude-cli":
		typ, _ := obj["type"].(string)
		switch typ {
		case "assistant":
			msg, _ := obj["message"].(map[string]any)
			items, _ := msg["content"].([]any)
			var cBuf, tBuf strings.Builder
			for _, raw := range items {
				item, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				it, _ := item["type"].(string)
				switch it {
				case "text":
					if s, ok := item["text"].(string); ok {
						cBuf.WriteString(s)
					}
				case "thinking":
					if s, ok := item["thinking"].(string); ok {
						tBuf.WriteString(s)
					}
				case "tool_use":
					id, _ := item["id"].(string)
					name, _ := item["name"].(string)
					argsBytes, _ := json.Marshal(item["input"])
					agentEvent = map[string]any{
						"agent_event": "tool_call",
						"id":          id,
						"tool":        name,
						"args":        string(argsBytes),
					}
				}
			}
			return cBuf.String(), tBuf.String(), agentEvent, false
		case "stream_event":
			evt, _ := obj["event"].(map[string]any)
			et, _ := evt["type"].(string)
			if et == "content_block_delta" {
				delta, _ := evt["delta"].(map[string]any)
				dt, _ := delta["type"].(string)
				if dt == "text_delta" {
					if s, ok := delta["text"].(string); ok {
						return s, "", nil, false
					}
				} else if dt == "thinking_delta" {
					if s, ok := delta["thinking"].(string); ok {
						return "", s, nil, false
					}
				}
			}
			return "", "", nil, false
		case "content_block_delta":
			delta, _ := obj["delta"].(map[string]any)
			dt, _ := delta["type"].(string)
			if dt == "text_delta" {
				if s, ok := delta["text"].(string); ok {
					return s, "", nil, false
				}
			} else if dt == "thinking_delta" {
				if s, ok := delta["thinking"].(string); ok {
					return "", s, nil, false
				}
			}
			return "", "", nil, false
		case "user":
			msg, _ := obj["message"].(map[string]any)
			items, _ := msg["content"].([]any)
			for _, raw := range items {
				item, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				if it, _ := item["type"].(string); it == "tool_result" {
					id, _ := item["tool_use_id"].(string)
					isErr, _ := item["is_error"].(bool)
					out := ""
					switch v := item["content"].(type) {
					case string:
						out = v
					default:
						rawOut, _ := json.Marshal(v)
						out = string(rawOut)
					}
					if len(out) > 4000 {
						out = out[:4000] + "\n... [truncated]"
					}
					sum := "Completed"
					if isErr {
						sum = "Failed"
					}
					return "", "", map[string]any{
						"agent_event": "tool_result",
						"id":          id,
						"tool":        "tool",
						"summary":     sum,
						"output":      out,
						"failed":      isErr,
					}, false
				}
			}
			return "", "", nil, false
		case "result":
			return "", "", nil, true
		default:
			return "", "", nil, false
		}

	case "codex-cli":
		typ, _ := obj["type"].(string)
		switch typ {
		case "item.completed", "item.updated":
			item, _ := obj["item"].(map[string]any)
			it, _ := item["type"].(string)
			id, _ := item["id"].(string)
			switch it {
			case "agent_message":
				text, _ := item["text"].(string)
				if text != "" && typ == "item.completed" {
					return text, "", nil, false
				}
			case "reasoning":
				text, _ := item["text"].(string)
				if text != "" {
					return "", text, nil, false
				}
			case "command_execution":
				command, _ := item["command"].(string)
				output, _ := item["aggregated_output"].(string)
				exitCode := 0
				if ec, ok := item["exit_code"].(float64); ok {
					exitCode = int(ec)
				}
				if typ == "item.updated" {
					return "", "", map[string]any{
						"agent_event": "tool_call",
						"id":          id,
						"tool":        "run_command",
						"target":      command,
						"args":        command,
					}, false
				}
				sum := fmt.Sprintf("Exit %d", exitCode)
				return "", "", map[string]any{
					"agent_event": "tool_result",
					"id":          id,
					"tool":        "run_command",
					"target":      command,
					"summary":     sum,
					"output":      output,
					"failed":      exitCode != 0,
				}, false
			}
			return "", "", nil, false
		case "turn.completed":
			return "", "", nil, true
		default:
			return "", "", nil, false
		}

	case "gemini-cli":
		typ, _ := obj["type"].(string)
		switch typ {
		case "message", "delta":
			role, _ := obj["role"].(string)
			if role == "user" {
				return "", "", nil, false
			}
			if s, ok := obj["content"].(string); ok {
				return s, "", nil, false
			}
			if s, ok := obj["text"].(string); ok {
				return s, "", nil, false
			}
			if s, ok := obj["delta"].(string); ok {
				return s, "", nil, false
			}
			return "", "", nil, false
		case "text":
			if s, ok := obj["text"].(string); ok {
				return s, "", nil, false
			}
			if s, ok := obj["content"].(string); ok {
				return s, "", nil, false
			}
			return "", "", nil, false
		case "thought":
			if s, ok := obj["thought"].(string); ok {
				return "", s, nil, false
			}
			if s, ok := obj["text"].(string); ok {
				return "", s, nil, false
			}
			if s, ok := obj["content"].(string); ok {
				return "", s, nil, false
			}
			return "", "", nil, false
		case "tool_use":
			id, _ := obj["tool_id"].(string)
			if id == "" {
				id, _ = obj["id"].(string)
			}
			name, _ := obj["tool_name"].(string)
			if name == "" {
				name, _ = obj["name"].(string)
			}
			argsBytes, _ := json.Marshal(obj["parameters"])
			return "", "", map[string]any{
				"agent_event": "tool_call",
				"id":          id,
				"tool":        name,
				"args":        string(argsBytes),
			}, false
		case "tool_result":
			id, _ := obj["tool_id"].(string)
			if id == "" {
				id, _ = obj["id"].(string)
			}
			status, _ := obj["status"].(string)
			out, _ := obj["output"].(string)
			failed := strings.EqualFold(status, "error") || strings.EqualFold(status, "failed")
			sum := "Completed"
			if failed {
				sum = "Failed"
			}
			return "", "", map[string]any{
				"agent_event": "tool_result",
				"id":          id,
				"tool":        "tool",
				"summary":     sum,
				"output":      out,
				"failed":      failed,
			}, false
		case "result":
			return "", "", nil, true
		default:
			if s, ok := obj["text"].(string); ok {
				return s, "", nil, false
			}
			if s, ok := obj["content"].(string); ok {
				return s, "", nil, false
			}
			return "", "", nil, false
		}
	}

	return "", "", nil, false
}

type tailBuffer struct {
	buf bytes.Buffer
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	if t.max <= 0 {
		t.max = 4096
	}
	t.buf.Write(p)
	if t.buf.Len() > t.max {
		excess := t.buf.Len() - t.max
		t.buf.Next(excess)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	return strings.TrimSpace(t.buf.String())
}

func (s *Server) streamCLIProvider(
	w http.ResponseWriter,
	r *http.Request,
	provider, model, system, thinkingLevel, approvalMode, mode, workspacePath, cliSessionID string,
	messages []incomingMessage,
) {
	var bin, installCmd, loginHint string
	switch provider {
	case "claude-cli":
		bin = findCLIBinary("claude")
		installCmd = "npm install -g @anthropic-ai/claude-code"
		loginHint = "claude login"
	case "codex-cli":
		bin = findCLIBinary("codex")
		installCmd = "npm install -g @openai/codex"
		loginHint = "codex login"
	case "gemini-cli":
		bin = findCLIBinary("gemini")
		installCmd = "npm install -g @google/gemini-cli"
		loginHint = "gemini"
	default:
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Unsupported CLI provider"})
		return
	}

	if bin == "" {
		sendJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": fmt.Sprintf("%s CLI is not installed. Run `%s`, then `%s`.", provider, installCmd, loginHint),
		})
		return
	}

	resuming := strings.TrimSpace(cliSessionID) != "" && (provider == "claude-cli" || provider == "codex-cli")
	prompt := buildCLIConversationPrompt(system, messages)
	if resuming && len(messages) > 0 {
		// Native resume already holds prior conversation history server-side.
		prompt = strings.TrimSpace(messages[len(messages)-1].Content)
	}
	model = strings.TrimSpace(model)
	var args []string
	switch provider {
	case "claude-cli":
		args = []string{"-p", prompt, "--output-format", "stream-json", "--verbose", "--include-partial-messages"}
		if resuming {
			args = append(args, "--resume", strings.TrimSpace(cliSessionID))
		}
		if model != "" {
			args = append(args, "--model", model)
		}
		if thinkingLevel != "" && thinkingLevel != "off" {
			effort := thinkingLevel
			if effort == "extra" {
				effort = "max"
			}
			args = append(args, "--effort", effort)
		}
		if mode == "plan" {
			args = append(args, "--permission-mode", "plan")
		} else if approvalMode == "full" {
			args = append(args, "--permission-mode", "bypassPermissions")
		} else if approvalMode == "auto_edits" {
			args = append(args, "--permission-mode", "acceptEdits")
		}
	case "codex-cli":
		if resuming {
			args = []string{"exec", "resume", strings.TrimSpace(cliSessionID), "--json"}
		} else {
			args = []string{"exec", "--json"}
		}
		if model != "" {
			args = append(args, "--model", model)
		}
		if thinkingLevel != "" && thinkingLevel != "off" {
			effort := thinkingLevel
			if effort == "extra" {
				effort = "xhigh"
			}
			args = append(args, "-c", "model_reasoning_effort="+effort)
		}
		if approvalMode != "" && approvalMode != "ask" {
			args = append(args, "--full-auto")
		}
		args = append(args, prompt)
	case "gemini-cli":
		args = []string{"-p", prompt, "--output-format", "stream-json"}
		if model != "" {
			args = append(args, "--model", model)
		}
		if approvalMode == "full" {
			args = append(args, "--yolo")
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)
	if strings.TrimSpace(workspacePath) != "" {
		if absRoot, err := safeWorkspacePath(workspacePath, ""); err == nil {
			cmd.Dir = absRoot
		}
	}
	hideCmdWindow(cmd)
	configureTerminal(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to capture CLI output: " + err.Error()})
		return
	}
	stderrBuf := &tailBuffer{max: 4096}
	cmd.Stderr = stderrBuf

	if err := cmd.Start(); err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to start CLI: " + err.Error()})
		return
	}

	flusher, _ := w.(http.Flusher)
	setSSEHeaders(w)

	start := time.Now()
	chunkCount := 0
	sawOutput := false
	emittedSessionID := ""
	streamedPartialText := false

	scanner := jsonLinesScanner(stdout)
	for scanner.Scan() {
		line := scanner.Text()
		if emittedSessionID == "" {
			if sid := extractCLISessionID(provider, line); sid != "" {
				emittedSessionID = sid
				emitSSE(w, flusher, map[string]any{
					"cli_session_id": sid,
					"cli_provider":   provider,
				})
			}
		}
		content, thinking, agentEvt, _ := parseCLIStreamLine(provider, line)
		if provider == "claude-cli" {
			trimmed := strings.TrimSpace(line)
			if strings.Contains(trimmed, `"type":"stream_event"`) || strings.Contains(trimmed, `"type": "stream_event"`) {
				if content != "" || thinking != "" {
					streamedPartialText = true
				}
			} else if strings.Contains(trimmed, `"type":"assistant"`) || strings.Contains(trimmed, `"type": "assistant"`) {
				// Avoid duplicating text/thinking that was already streamed via partial stream_event deltas.
				if streamedPartialText {
					content = ""
					thinking = ""
				}
			} else if strings.Contains(trimmed, `"type":"result"`) || strings.Contains(trimmed, `"type": "result"`) {
				streamedPartialText = false
			}
		}
		if agentEvt != nil {
			sawOutput = true
			emitSSE(w, flusher, agentEvt)
		}
		if content != "" || thinking != "" {
			sawOutput = true
			chunkCount++
			emitSSE(w, flusher, map[string]any{
				"message": map[string]string{
					"content":  content,
					"thinking": thinking,
				},
				"done": false,
			})
		}
	}

	waitErr := cmd.Wait()
	if waitErr != nil && !sawOutput && ctx.Err() == nil {
		errText := stderrBuf.String()
		if errText == "" {
			errText = waitErr.Error()
		}
		emitSSE(w, flusher, map[string]any{
			"message": map[string]string{
				"content": fmt.Sprintf("CLI error (%s): %s\n\nMake sure you ran `%s` first.", provider, errText, loginHint),
			},
			"done": false,
		})
	}

	emitSSE(w, flusher, map[string]any{
		"done":          true,
		"eval_count":    chunkCount,
		"eval_duration": time.Since(start).Nanoseconds(),
	})
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
}
