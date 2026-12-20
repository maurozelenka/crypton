package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	pendingApprovals sync.Map
	approvalSeq      uint64
)

func (s *Server) handleAgentApprove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		ID       string `json:"id"`
		Approved bool   `json:"approved"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.ID) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing approval id"})
		return
	}
	chVal, ok := pendingApprovals.LoadAndDelete(body.ID)
	if !ok {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Approval request expired or not found"})
		return
	}
	ch := chVal.(chan bool)
	select {
	case ch <- body.Approved:
	default:
	}
	sendJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type agentMessage struct {
	Role       string          `json:"role"`
	Content    string          `json:"content"`
	Images     []string        `json:"images,omitempty"`
	ToolCalls  []ollamaToolReq `json:"tool_calls,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
}

type ollamaToolReq struct {
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	} `json:"function"`
}

var cryptonAgentTools = []map[string]any{
	{
		"type": "function",
		"function": map[string]any{
			"name":        "web_search",
			"description": "Search the live internet for up-to-date information, documentation, news, CVEs, or facts.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{
						"type":        "string",
						"description": "Concise search query",
					},
				},
				"required": []string{"query"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]any{
			"name":        "fetch_url",
			"description": "Fetch and read the clean text content of a specific http:// or https:// web page.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"url": map[string]any{
						"type":        "string",
						"description": "Full URL starting with http:// or https://",
					},
				},
				"required": []string{"url"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]any{
			"name":        "calculate",
			"description": "Evaluate an exact mathematical expression supporting +, -, *, /, ^, and parentheses.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"expression": map[string]any{
						"type":        "string",
						"description": "Math expression, e.g. '(16 * 1024) / 3.5'",
					},
				},
				"required": []string{"expression"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]any{
			"name":        "current_time",
			"description": "Get the exact current local and UTC date and time.",
			"parameters": map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
	},
}

var workspaceAgentTools = []map[string]any{
	{
		"type": "function",
		"function": map[string]any{
			"name":        "list_files",
			"description": "List files inside the user's selected local project folder (read-only).",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"subdir": map[string]any{
						"type":        "string",
						"description": "Optional relative subdirectory path (leave empty for project root)",
					},
				},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]any{
			"name":        "read_file",
			"description": "Read a text or source code file inside the user's selected local project folder (read-only).",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Relative file path inside the project folder, e.g. 'src/main.py'",
					},
				},
				"required": []string{"path"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]any{
			"name":        "search_files",
			"description": "Search for a text or code snippet across files in the user's selected local project folder.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{
						"type":        "string",
						"description": "Text or symbol to search for",
					},
				},
				"required": []string{"query"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]any{
			"name":        "write_file",
			"description": "Create or overwrite a file inside the user's selected local project folder. Requires explicit user approval before writing.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Relative file path inside the project folder, e.g. 'script.py'",
					},
					"content": map[string]any{
						"type":        "string",
						"description": "Full text content to write to the file",
					},
				},
				"required": []string{"path", "content"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]any{
			"name":        "run_command",
			"description": "Run a shell/terminal command inside the user's selected local project folder. Requires explicit user approval before execution.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"command": map[string]any{
						"type":        "string",
						"description": "Exact command to run, e.g. 'python script.py' or 'npm test'",
					},
				},
				"required": []string{"command"},
			},
		},
	},
}

// Safe recursive-descent arithmetic evaluator (no shell, no eval).
type mathParser struct {
	s   string
	pos int
}

func evalMathExpr(expr string) (float64, error) {
	p := &mathParser{s: strings.ReplaceAll(expr, " ", "")}
	val, err := p.parseAddSub()
	if err != nil {
		return 0, err
	}
	if p.pos < len(p.s) {
		return 0, fmt.Errorf("unexpected token at '%s'", p.s[p.pos:])
	}
	return val, nil
}

func (p *mathParser) parseAddSub() (float64, error) {
	left, err := p.parseMulDiv()
	if err != nil {
		return 0, err
	}
	for p.pos < len(p.s) {
		op := p.s[p.pos]
		if op != '+' && op != '-' {
			break
		}
		p.pos++
		right, err := p.parseMulDiv()
		if err != nil {
			return 0, err
		}
		if op == '+' {
			left += right
		} else {
			left -= right
		}
	}
	return left, nil
}

func (p *mathParser) parseMulDiv() (float64, error) {
	left, err := p.parsePow()
	if err != nil {
		return 0, err
	}
	for p.pos < len(p.s) {
		op := p.s[p.pos]
		if op != '*' && op != '/' && op != '%' {
			break
		}
		p.pos++
		right, err := p.parsePow()
		if err != nil {
			return 0, err
		}
		switch op {
		case '*':
			left *= right
		case '/':
			if right == 0 {
				return 0, fmt.Errorf("division by zero")
			}
			left /= right
		case '%':
			if right == 0 {
				return 0, fmt.Errorf("modulo by zero")
			}
			left = math.Mod(left, right)
		}
	}
	return left, nil
}

func (p *mathParser) parsePow() (float64, error) {
	base, err := p.parseUnary()
	if err != nil {
		return 0, err
	}
	if p.pos < len(p.s) && p.s[p.pos] == '^' {
		p.pos++
		exp, err := p.parsePow()
		if err != nil {
			return 0, err
		}
		return math.Pow(base, exp), nil
	}
	return base, nil
}

func (p *mathParser) parseUnary() (float64, error) {
	if p.pos < len(p.s) && p.s[p.pos] == '-' {
		p.pos++
		v, err := p.parseUnary()
		return -v, err
	}
	if p.pos < len(p.s) && p.s[p.pos] == '+' {
		p.pos++
		return p.parseUnary()
	}
	return p.parsePrimary()
}

func (p *mathParser) parsePrimary() (float64, error) {
	if p.pos < len(p.s) && p.s[p.pos] == '(' {
		p.pos++
		v, err := p.parseAddSub()
		if err != nil {
			return 0, err
		}
		if p.pos >= len(p.s) || p.s[p.pos] != ')' {
			return 0, fmt.Errorf("missing closing parenthesis")
		}
		p.pos++
		return v, nil
	}
	start := p.pos
	for p.pos < len(p.s) && ((p.s[p.pos] >= '0' && p.s[p.pos] <= '9') || p.s[p.pos] == '.') {
		p.pos++
	}
	if start == p.pos {
		return 0, fmt.Errorf("expected number at position %d", p.pos)
	}
	return strconv.ParseFloat(p.s[start:p.pos], 64)
}

func executeAgentTool(ctx context.Context, workspacePath, name string, args map[string]any) (resultText string, summary string, sources []WebSource) {
	switch name {
	case "list_files":
		if strings.TrimSpace(workspacePath) == "" {
			return "No local project folder is currently selected.", "No folder", nil
		}
		subdir, _ := args["subdir"].(string)
		txt, sum := workspaceListFiles(workspacePath, subdir)
		return txt, sum, nil

	case "read_file":
		if strings.TrimSpace(workspacePath) == "" {
			return "No local project folder is currently selected.", "No folder", nil
		}
		rel, _ := args["path"].(string)
		txt, sum := workspaceReadFile(workspacePath, rel)
		return txt, sum, nil

	case "search_files":
		if strings.TrimSpace(workspacePath) == "" {
			return "No local project folder is currently selected.", "No folder", nil
		}
		q, _ := args["query"].(string)
		txt, sum := workspaceSearchFiles(workspacePath, q)
		return txt, sum, nil

	case "write_file":
		if strings.TrimSpace(workspacePath) == "" {
			return "No local project folder is currently selected.", "No folder", nil
		}
		rel, _ := args["path"].(string)
		content, _ := args["content"].(string)
		txt, sum := workspaceWriteFile(workspacePath, rel, content)
		return txt, sum, nil

	case "run_command":
		if strings.TrimSpace(workspacePath) == "" {
			return "No local project folder is currently selected.", "No folder", nil
		}
		command, _ := args["command"].(string)
		txt, sum := workspaceRunCommand(ctx, workspacePath, command)
		return txt, sum, nil

	case "web_search":
		q, _ := args["query"].(string)
		q = strings.TrimSpace(q)
		if q == "" {
			return "Error: empty query", "Empty query", nil
		}
		res := searchDuckDuckGo(ctx, q, 5)
		if len(res) == 0 {
			res = searchWikipediaFallback(ctx, q, 5)
		}
		if len(res) == 0 {
			return "No web results found for query: " + q, "0 sources", nil
		}
		var sb strings.Builder
		for i, r := range res {
			fmt.Fprintf(&sb, "[%d] %s (%s)\n%s\n\n", i+1, r.Title, r.URL, r.Snippet)
		}
		return sb.String(), fmt.Sprintf("%d source(s)", len(res)), res

	case "fetch_url":
		rawURL, _ := args["url"].(string)
		rawURL = strings.TrimSpace(rawURL)
		if !isValidHTTPURL(rawURL) {
			return "Error: invalid URL", "Invalid URL", nil
		}
		src, err := fetchURLSnippet(ctx, rawURL)
		if err != nil {
			return "Error fetching URL: " + err.Error(), "Fetch failed", nil
		}
		return fmt.Sprintf("Title: %s\nURL: %s\nContent:\n%s", src.Title, src.URL, src.Snippet),
			fmt.Sprintf("Read %d chars", len(src.Snippet)),
			[]WebSource{src}

	case "calculate":
		expr, _ := args["expression"].(string)
		val, err := evalMathExpr(expr)
		if err != nil {
			return "Math error: " + err.Error(), "Math error", nil
		}
		formatted := strconv.FormatFloat(val, 'f', -1, 64)
		return fmt.Sprintf("%s = %s", expr, formatted), formatted, nil

	case "current_time":
		now := time.Now()
		txt := fmt.Sprintf("Local: %s | UTC: %s", now.Format(time.RFC3339), now.UTC().Format(time.RFC3339))
		return txt, now.Format("2006-01-02 15:04"), nil

	default:
		return "Unknown tool: " + name, "Unknown tool", nil
	}
}

func buildDiffPreview(workspacePath, target, newContent string) string {
	newLines := strings.Split(strings.ReplaceAll(newContent, "\r\n", "\n"), "\n")
	var oldLines []string
	if absPath, err := safeWorkspacePath(workspacePath, target); err == nil {
		if raw, err := os.ReadFile(absPath); err == nil {
			oldLines = strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
		}
	}
	var out []string
	if len(oldLines) == 0 {
		for _, l := range newLines {
			out = append(out, "+ "+l)
			if len(out) >= 80 {
				out = append(out, "... [diff truncated]")
				break
			}
		}
		return strings.Join(out, "\n")
	}
	// Compact line-by-line diff preview showing changed regions
	oldSet := make(map[string]int, len(oldLines))
	for _, l := range oldLines {
		oldSet[l]++
	}
	newSet := make(map[string]int, len(newLines))
	for _, l := range newLines {
		newSet[l]++
	}
	for _, l := range oldLines {
		if newSet[l] > 0 {
			newSet[l]--
		} else {
			out = append(out, "- "+l)
		}
		if len(out) >= 45 {
			break
		}
	}
	for _, l := range newLines {
		if oldSet[l] > 0 {
			oldSet[l]--
		} else {
			out = append(out, "+ "+l)
		}
		if len(out) >= 90 {
			out = append(out, "... [diff truncated]")
			break
		}
	}
	if len(out) == 0 {
		return "  (no content changes)"
	}
	return strings.Join(out, "\n")
}

func emitSSE(w http.ResponseWriter, flusher http.Flusher, payload any) {
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
	if flusher != nil {
		flusher.Flush()
	}
}

func (s *Server) handleAgent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Messages      []incomingMessage `json:"messages"`
		Model         string            `json:"model"`
		Temperature   *float64          `json:"temperature"`
		System        string            `json:"system"`
		NumCtx        int               `json:"numCtx"`
		MaxSteps      int               `json:"maxSteps"`
		WorkspacePath string            `json:"workspacePath"`
		Provider      string            `json:"provider"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Model) == "" || len(body.Messages) == 0 {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing model or messages"})
		return
	}

	useNative := body.Provider == "native"
	if useNative {
		if err := s.engine.EnsureModelLoaded(r.Context(), body.Model, body.NumCtx); err != nil {
			sendJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
			return
		}
	}

	temp := 0.4
	if body.Temperature != nil {
		temp = *body.Temperature
	}
	opts := map[string]any{"temperature": temp}
	if body.NumCtx >= 2048 && body.NumCtx <= 65536 {
		opts["num_ctx"] = body.NumCtx
	}

	workspacePath := strings.TrimSpace(body.WorkspacePath)
	activeTools := append([]map[string]any{}, cryptonAgentTools...)
	toolDesc := "web_search, fetch_url, calculate, current_time"
	workspaceHint := ""
	if workspacePath != "" {
		activeTools = append(activeTools, workspaceAgentTools...)
		toolDesc += ", list_files, read_file, search_files, write_file, run_command"
		workspaceHint = fmt.Sprintf("Active local project folder: %s. Use list_files/search_files/read_file to inspect code, and write_file/run_command (user-approved) to create/edit files and run commands.", workspacePath)
	}

	agentSys := strings.TrimSpace(strings.Join([]string{
		fmt.Sprintf("You are Crypton Agent, an autonomous research & analysis assistant with real tools (%s).", toolDesc),
		workspaceHint,
		"Use tools whenever current facts, URLs, local project files, or exact math are needed. You may call multiple tools across steps before giving a concise, well-cited final answer. Never use emojis.",
		body.System,
	}, "\n"))

	convo := make([]agentMessage, 0, len(body.Messages)+6)
	convo = append(convo, agentMessage{Role: "system", Content: agentSys})
	for _, m := range body.Messages {
		if m.Role == "user" || m.Role == "assistant" {
			convo = append(convo, agentMessage{Role: m.Role, Content: m.Content, Images: m.Images})
		}
	}

	flusher, _ := w.(http.Flusher)
	setSSEHeaders(w)

	maxSteps := body.MaxSteps
	if maxSteps < 1 || maxSteps > 10 {
		maxSteps = 5
	}
	startAll := time.Now()

	for step := 1; step <= maxSteps; step++ {
		var stepContent, stepThinking string
		var stepToolCalls []ollamaToolReq
		var stepEvalCount int
		var stepEvalDur int64
		alreadyStreamed := false

		if useNative {
			oaiMsgs := make([]map[string]any, 0, len(convo))
			for _, m := range convo {
				msg := map[string]any{"role": m.Role, "content": m.Content}
				if m.ToolCallID != "" {
					msg["tool_call_id"] = m.ToolCallID
				}
				if len(m.ToolCalls) > 0 {
					tcs := make([]map[string]any, 0, len(m.ToolCalls))
					for idx, tc := range m.ToolCalls {
						id := tc.ID
						if id == "" {
							id = fmt.Sprintf("call_%d_%d", step, idx)
						}
						argsBytes, _ := json.Marshal(tc.Function.Arguments)
						tcs = append(tcs, map[string]any{
							"id":   id,
							"type": "function",
							"function": map[string]any{
								"name":      tc.Function.Name,
								"arguments": string(argsBytes),
							},
						})
					}
					msg["tool_calls"] = tcs
				}
				oaiMsgs = append(oaiMsgs, msg)
			}
			reqPayload, _ := json.Marshal(map[string]any{
				"model":       body.Model,
				"messages":    oaiMsgs,
				"tools":       activeTools,
				"stream":      true,
				"temperature": temp,
			})
			req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, s.engine.BaseURL()+"/chat/completions", bytes.NewReader(reqPayload))
			req.Header.Set("Content-Type", "application/json")
			resp, err := s.httpClient.Do(req)
			if err != nil {
				emitSSE(w, flusher, map[string]any{
					"message": map[string]string{"content": "Engine error: " + err.Error()},
					"done":    true,
				})
				_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
				if flusher != nil {
					flusher.Flush()
				}
				return
			}
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				resp.Body.Close()
				plainMsgs := make([]incomingMessage, 0, len(convo))
				for _, m := range convo {
					if m.Role == "system" || m.Role == "user" || m.Role == "assistant" {
						plainMsgs = append(plainMsgs, incomingMessage{Role: m.Role, Content: m.Content})
					}
				}
				s.streamNativeFallbackBodyOnly(w, r, flusher, body.Model, temp, plainMsgs)
				return
			}

			type tcAccum struct {
				id   string
				name string
				args strings.Builder
			}
			var tcMap = make(map[int]*tcAccum)
			var contentBuf, thinkBuf strings.Builder
			stepStart := time.Now()
			alreadyStreamed = true

			scanner := jsonLinesScanner(resp.Body)
			for scanner.Scan() {
				line := strings.TrimSpace(scanner.Text())
				if !strings.HasPrefix(line, "data:") {
					continue
				}
				data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				if data == "" || data == "[DONE]" {
					continue
				}
				var chunk struct {
					Choices []struct {
						Delta struct {
							Content          string `json:"content"`
							ReasoningContent string `json:"reasoning_content"`
							Reasoning        string `json:"reasoning"`
							ToolCalls        []struct {
								Index    int    `json:"index"`
								ID       string `json:"id"`
								Function struct {
									Name      string `json:"name"`
									Arguments string `json:"arguments"`
								} `json:"function"`
							} `json:"tool_calls"`
						} `json:"delta"`
					} `json:"choices"`
				}
				if err := json.Unmarshal([]byte(data), &chunk); err != nil || len(chunk.Choices) == 0 {
					continue
				}
				d := chunk.Choices[0].Delta
				thinkDelta := d.ReasoningContent
				if thinkDelta == "" {
					thinkDelta = d.Reasoning
				}
				if d.Content != "" || thinkDelta != "" {
					stepEvalCount++
					contentBuf.WriteString(d.Content)
					thinkBuf.WriteString(thinkDelta)
					emitSSE(w, flusher, map[string]any{
						"message": map[string]string{
							"content":  d.Content,
							"thinking": thinkDelta,
						},
						"done": false,
					})
				}
				for _, tc := range d.ToolCalls {
					acc, ok := tcMap[tc.Index]
					if !ok {
						acc = &tcAccum{}
						tcMap[tc.Index] = acc
					}
					if tc.ID != "" {
						acc.id = tc.ID
					}
					if tc.Function.Name != "" {
						acc.name += tc.Function.Name
					}
					if tc.Function.Arguments != "" {
						acc.args.WriteString(tc.Function.Arguments)
					}
				}
			}
			resp.Body.Close()

			stepContent = contentBuf.String()
			stepThinking = thinkBuf.String()
			stepEvalDur = time.Since(stepStart).Nanoseconds()
			for i := 0; i < len(tcMap); i++ {
				acc, ok := tcMap[i]
				if !ok || acc.name == "" {
					continue
				}
				var parsedArgs map[string]any
				_ = json.Unmarshal([]byte(acc.args.String()), &parsedArgs)
				if parsedArgs == nil {
					parsedArgs = map[string]any{}
				}
				var item ollamaToolReq
				item.ID = acc.id
				if item.ID == "" {
					item.ID = fmt.Sprintf("call_%d_%d", step, i)
				}
				item.Type = "function"
				item.Function.Name = acc.name
				item.Function.Arguments = parsedArgs
				stepToolCalls = append(stepToolCalls, item)
			}
		} else {
			reqPayload, _ := json.Marshal(map[string]any{
				"model":    body.Model,
				"messages": convo,
				"tools":    activeTools,
				"stream":   false,
				"options":  opts,
			})
			req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, ollamaBase+"/api/chat", bytes.NewReader(reqPayload))
			req.Header.Set("Content-Type", "application/json")
			resp, err := s.httpClient.Do(req)
			if err != nil {
				emitSSE(w, flusher, map[string]any{
					"message": map[string]string{"content": "Agent error: " + err.Error()},
					"done":    true,
				})
				_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
				if flusher != nil {
					flusher.Flush()
				}
				return
			}
			respBytes, _ := io.ReadAll(resp.Body)
			resp.Body.Close()

			// Graceful silent fallback if this model does not support native Ollama tool calling
			if resp.StatusCode == http.StatusBadRequest && strings.Contains(strings.ToLower(string(respBytes)), "tool") {
				fbPayload, _ := json.Marshal(map[string]any{
					"model":    body.Model,
					"messages": convo,
					"stream":   true,
					"options":  opts,
				})
				fbReq, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, ollamaBase+"/api/chat", bytes.NewReader(fbPayload))
				fbReq.Header.Set("Content-Type", "application/json")
				fbResp, fbErr := s.httpClient.Do(fbReq)
				if fbErr == nil {
					defer fbResp.Body.Close()
					s.streamNDJSONAsSSEBodyOnly(w, flusher, fbResp.Body)
					return
				}
				break
			}

			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				emitSSE(w, flusher, map[string]any{
					"message": map[string]string{"content": "Ollama error: " + strings.TrimSpace(string(respBytes))},
					"done":    true,
				})
				_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
				if flusher != nil {
					flusher.Flush()
				}
				return
			}

			var stepResp struct {
				Message struct {
					Role      string          `json:"role"`
					Content   string          `json:"content"`
					Thinking  string          `json:"thinking"`
					ToolCalls []ollamaToolReq `json:"tool_calls"`
				} `json:"message"`
				EvalCount    int   `json:"eval_count"`
				EvalDuration int64 `json:"eval_duration"`
			}
			if err := json.Unmarshal(respBytes, &stepResp); err != nil {
				emitSSE(w, flusher, map[string]any{
					"message": map[string]string{"content": "Failed to parse agent response."},
					"done":    true,
				})
				_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
				if flusher != nil {
					flusher.Flush()
				}
				return
			}
			stepContent = stepResp.Message.Content
			stepThinking = stepResp.Message.Thinking
			stepToolCalls = stepResp.Message.ToolCalls
			stepEvalCount = stepResp.EvalCount
			stepEvalDur = stepResp.EvalDuration
		}

		// No tool calls -> final answer reached!
		if len(stepToolCalls) == 0 {
			if alreadyStreamed {
				if strings.TrimSpace(stepContent) == "" && strings.TrimSpace(stepThinking) != "" {
					emitSSE(w, flusher, map[string]any{
						"message": map[string]string{
							"content": "The model reached its context limit while reasoning. Try increasing Context Window in Settings or sending a shorter follow-up.",
						},
						"done": false,
					})
				}
				emitSSE(w, flusher, map[string]any{
					"done":          true,
					"eval_count":    stepEvalCount,
					"eval_duration": stepEvalDur,
				})
			} else {
				emitSSE(w, flusher, map[string]any{
					"message": map[string]string{
						"content":  stepContent,
						"thinking": stepThinking,
					},
					"done":          true,
					"eval_count":    stepEvalCount,
					"eval_duration": stepEvalDur,
				})
			}
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			return
		}

		// Record assistant's tool call message
		convo = append(convo, agentMessage{
			Role:      "assistant",
			Content:   stepContent,
			ToolCalls: stepToolCalls,
		})

		// Execute each tool call and feed results back
		for _, tc := range stepToolCalls {
			toolName := tc.Function.Name
			argsJSON, _ := json.Marshal(tc.Function.Arguments)

			// Human-in-the-Loop approval gate for write_file and run_command
			if toolName == "write_file" || toolName == "run_command" {
				approvalID := fmt.Sprintf("apr-%d-%d", time.Now().UnixMilli(), atomic.AddUint64(&approvalSeq, 1))
				ch := make(chan bool, 1)
				pendingApprovals.Store(approvalID, ch)

				preview := ""
				target := ""
				if toolName == "write_file" {
					target, _ = tc.Function.Arguments["path"].(string)
					content, _ := tc.Function.Arguments["content"].(string)
					preview = buildDiffPreview(workspacePath, target, content)
					if len(preview) > 2500 {
						preview = preview[:2500] + "\n... [preview truncated]"
					}
				} else {
					target, _ = tc.Function.Arguments["command"].(string)
					preview = target
				}

				emitSSE(w, flusher, map[string]any{
					"agent_event": "approval_request",
					"id":          approvalID,
					"tool":        toolName,
					"target":      target,
					"args":        target,
					"preview":     preview,
				})

				approved := false
				select {
				case approved = <-ch:
				case <-r.Context().Done():
					pendingApprovals.Delete(approvalID)
					return
				case <-time.After(5 * time.Minute):
					pendingApprovals.Delete(approvalID)
					approved = false
				}

				if !approved {
					emitSSE(w, flusher, map[string]any{
						"agent_event": "tool_result",
						"id":          approvalID,
						"tool":        toolName,
						"rejected":    true,
						"summary":     "Rejected by user",
					})
					convo = append(convo, agentMessage{
						Role:       "tool",
						Content:    "Action rejected by user. Do not retry this exact action unless asked.",
						ToolCallID: tc.ID,
					})
					continue
				}

				emitSSE(w, flusher, map[string]any{
					"agent_event": "tool_approved",
					"id":          approvalID,
					"tool":        toolName,
				})
				resText, summary, sources := executeAgentTool(r.Context(), workspacePath, toolName, tc.Function.Arguments)
				outPreview := resText
				if len(outPreview) > 2500 {
					outPreview = outPreview[:2500] + "\n... [truncated]"
				}
				emitSSE(w, flusher, map[string]any{
					"agent_event": "tool_result",
					"id":          approvalID,
					"tool":        toolName,
					"target":      target,
					"summary":     summary,
					"output":      outPreview,
					"sources":     sources,
				})
				convo = append(convo, agentMessage{
					Role:       "tool",
					Content:    resText,
					ToolCallID: tc.ID,
				})
				continue
			}

			emitSSE(w, flusher, map[string]any{
				"agent_event": "tool_call",
				"tool":        toolName,
				"args":        string(argsJSON),
			})

			resText, summary, sources := executeAgentTool(r.Context(), workspacePath, toolName, tc.Function.Arguments)
			outPreview := resText
			if len(outPreview) > 2000 {
				outPreview = outPreview[:2000] + "\n... [truncated]"
			}

			emitSSE(w, flusher, map[string]any{
				"agent_event": "tool_result",
				"tool":        toolName,
				"summary":     summary,
				"output":      outPreview,
				"sources":     sources,
			})

			convo = append(convo, agentMessage{
				Role:       "tool",
				Content:    resText,
				ToolCallID: tc.ID,
			})
		}
	}

	// If maxSteps hit, stream a final synthesis without tools
	if useNative {
		plainMsgs := make([]incomingMessage, 0, len(convo))
		for _, m := range convo {
			if m.Role == "system" || m.Role == "user" || m.Role == "assistant" {
				plainMsgs = append(plainMsgs, incomingMessage{Role: m.Role, Content: m.Content})
			}
		}
		s.streamNativeFallbackBodyOnly(w, r, flusher, body.Model, temp, plainMsgs)
		return
	}
	finalPayload, _ := json.Marshal(map[string]any{
		"model":    body.Model,
		"messages": convo,
		"stream":   true,
		"options":  opts,
	})
	finalReq, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, ollamaBase+"/api/chat", bytes.NewReader(finalPayload))
	finalReq.Header.Set("Content-Type", "application/json")
	finalResp, err := s.httpClient.Do(finalReq)
	if err != nil {
		emitSSE(w, flusher, map[string]any{
			"message":       map[string]string{"content": "Agent stopped after max steps."},
			"done":          true,
			"eval_duration": time.Since(startAll).Nanoseconds(),
		})
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		return
	}
	defer finalResp.Body.Close()
	s.streamNDJSONAsSSEBodyOnly(w, flusher, finalResp.Body)
}

func (s *Server) streamNativeFallbackBodyOnly(
	w http.ResponseWriter,
	r *http.Request,
	flusher http.Flusher,
	model string,
	temp float64,
	messages []incomingMessage,
) {
	openAIMsgs := make([]map[string]string, 0, len(messages))
	for _, m := range messages {
		openAIMsgs = append(openAIMsgs, map[string]string{"role": m.Role, "content": m.Content})
	}
	payload, _ := json.Marshal(map[string]any{
		"model":       model,
		"messages":    openAIMsgs,
		"stream":      true,
		"temperature": temp,
	})
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, s.engine.BaseURL()+"/chat/completions", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		emitSSE(w, flusher, map[string]any{
			"message": map[string]string{"content": "Engine error: " + err.Error()},
			"done":    true,
		})
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		return
	}
	defer resp.Body.Close()

	scanner := jsonLinesScanner(resp.Body)
	chunkCount := 0
	start := time.Now()
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil || len(chunk.Choices) == 0 {
			continue
		}
		d := chunk.Choices[0].Delta
		if d.Content == "" && d.ReasoningContent == "" {
			continue
		}
		chunkCount++
		emitSSE(w, flusher, map[string]any{
			"message": map[string]string{"content": d.Content, "thinking": d.ReasoningContent},
			"done":    false,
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

func (s *Server) streamNDJSONAsSSEBodyOnly(w http.ResponseWriter, flusher http.Flusher, body io.Reader) {
	scanner := jsonLinesScanner(body)
	for scanner.Scan() {
		trimmed := strings.TrimSpace(scanner.Text())
		if trimmed == "" {
			continue
		}
		_, _ = fmt.Fprintf(w, "data: %s\n\n", trimmed)
		if flusher != nil {
			flusher.Flush()
		}
	}
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
}
