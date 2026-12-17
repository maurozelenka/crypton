package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type agentMessage struct {
	Role      string          `json:"role"`
	Content   string          `json:"content"`
	Images    []string        `json:"images,omitempty"`
	ToolCalls []ollamaToolReq `json:"tool_calls,omitempty"`
}

type ollamaToolReq struct {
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

func executeAgentTool(ctx context.Context, name string, args map[string]any) (resultText string, summary string, sources []WebSource) {
	switch name {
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
		Messages    []incomingMessage `json:"messages"`
		Model       string            `json:"model"`
		Temperature *float64          `json:"temperature"`
		System      string            `json:"system"`
		NumCtx      int               `json:"numCtx"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Model) == "" || len(body.Messages) == 0 {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing model or messages"})
		return
	}

	temp := 0.4
	if body.Temperature != nil {
		temp = *body.Temperature
	}
	opts := map[string]any{"temperature": temp}
	if body.NumCtx >= 2048 && body.NumCtx <= 65536 {
		opts["num_ctx"] = body.NumCtx
	}

	agentSys := strings.TrimSpace(strings.Join([]string{
		"You are Crypton Agent, an autonomous research & analysis assistant with real tools (web_search, fetch_url, calculate, current_time).",
		"Use tools whenever current facts, URLs, or exact math are needed. You may call multiple tools across steps before giving a concise, well-cited final answer.",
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

	const maxSteps = 5
	startAll := time.Now()

	for step := 1; step <= maxSteps; step++ {
		reqPayload, _ := json.Marshal(map[string]any{
			"model":    body.Model,
			"messages": convo,
			"tools":    cryptonAgentTools,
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

		// No tool calls -> final answer reached!
		if len(stepResp.Message.ToolCalls) == 0 {
			emitSSE(w, flusher, map[string]any{
				"message": map[string]string{
					"content":  stepResp.Message.Content,
					"thinking": stepResp.Message.Thinking,
				},
				"done":          true,
				"eval_count":    stepResp.EvalCount,
				"eval_duration": stepResp.EvalDuration,
			})
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			return
		}

		// Record assistant's tool call message
		convo = append(convo, agentMessage{
			Role:      "assistant",
			Content:   stepResp.Message.Content,
			ToolCalls: stepResp.Message.ToolCalls,
		})

		// Execute each tool call and feed results back
		for _, tc := range stepResp.Message.ToolCalls {
			toolName := tc.Function.Name
			argsJSON, _ := json.Marshal(tc.Function.Arguments)
			emitSSE(w, flusher, map[string]any{
				"agent_event": "tool_call",
				"tool":        toolName,
				"args":        string(argsJSON),
			})

			resText, summary, sources := executeAgentTool(r.Context(), toolName, tc.Function.Arguments)

			emitSSE(w, flusher, map[string]any{
				"agent_event": "tool_result",
				"tool":        toolName,
				"summary":     summary,
				"sources":     sources,
			})

			convo = append(convo, agentMessage{
				Role:    "tool",
				Content: resText,
			})
		}
	}

	// If maxSteps hit, stream a final synthesis without tools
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
