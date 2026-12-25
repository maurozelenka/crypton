package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/maurozelenka/crypton"
)

const (
	bindHost   = "127.0.0.1"
	ollamaBase = "http://127.0.0.1:11434"
	maxBodyLen = 10 * 1024 * 1024
)

type Server struct {
	index         indexCache
	edits         editHistory
	turnRollbacks turnRollbackStore
	distDir       string
	embeddedFS    fs.FS
	httpClient    *http.Client
	engine        *NativeEngine
}

func sendJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func readJSONBody(r *http.Request, dst any) error {
	defer r.Body.Close()
	limited := io.LimitReader(r.Body, maxBodyLen+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return err
	}
	if len(raw) > maxBodyLen {
		return fmt.Errorf("payload too large")
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

func isValidHTTPURL(u string) bool {
	lower := strings.ToLower(strings.TrimSpace(u))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, ollamaBase+"/api/tags", nil)
	client := &http.Client{Timeout: 2 * time.Second}
	ollamaOK := false
	if resp, err := client.Do(req); err == nil {
		ollamaOK = resp.StatusCode >= 200 && resp.StatusCode < 300
		resp.Body.Close()
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"connected":       ollamaOK,
		"nativeReady":     true,
		"engineInstalled": s.engine.IsBinaryInstalled(),
		"loadedModel":     s.engine.LoadedModel(),
	})
}

func (s *Server) handleEngineWarmup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Model  string `json:"model"`
		NumCtx int    `json:"numCtx"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Model) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing model"})
		return
	}
	// Pre-load model asynchronously so UI stays instant while GPU warms up
	go func(m string, ctxSize int) {
		_ = s.engine.acquire(context.Background(), m, ctxSize, true)
	}(strings.TrimSpace(body.Model), body.NumCtx)
	sendJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleEngineUnload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	s.engine.mu.Lock()
	defer s.engine.mu.Unlock()
	if s.engine.users > 0 {
		sendJSON(w, http.StatusConflict, map[string]string{"error": "Generation in progress"})
		return
	}
	s.engine.stopLocked()
	sendJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleHardware(w http.ResponseWriter, _ *http.Request) {
	totalGb, freeGb := detectMemoryGB()
	gpuName, vramGb := detectGPU()
	freeVramGb := detectFreeVRAMGB()
	sendJSON(w, http.StatusOK, map[string]any{
		"totalRamGb": totalGb,
		"inference":  s.engine.currentPlan(),
		"freeRamGb":  freeGb,
		"gpuName":    gpuName,
		"vramGb":     vramGb,
		"freeVramGb": freeVramGb,
		"cpus":       runtime.NumCPU(),
		"platform":   runtime.GOOS,
		"runtime":    "go",
	})
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		if r.URL.Query().Get("provider") == "native" {
			models, err := s.engine.ListModels()
			if err != nil {
				sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			sendJSON(w, http.StatusOK, map[string]any{
				"models":          models,
				"engineInstalled": s.engine.IsBinaryInstalled(),
			})
			return
		}
		req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, ollamaBase+"/api/tags", nil)
		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			sendJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Ollama is not running on 127.0.0.1:11434"})
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			sendJSON(w, http.StatusBadGateway, map[string]string{"error": "Ollama did not respond"})
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, resp.Body)

	case http.MethodDelete:
		var body struct {
			Name     string `json:"name"`
			Provider string `json:"provider"`
		}
		if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Name) == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing model name"})
			return
		}
		if body.Provider == "native" {
			if err := s.engine.DeleteModel(strings.TrimSpace(body.Name)); err != nil {
				sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			sendJSON(w, http.StatusOK, map[string]bool{"ok": true})
			return
		}
		payload, _ := json.Marshal(map[string]string{"name": strings.TrimSpace(body.Name)})
		req, _ := http.NewRequestWithContext(r.Context(), http.MethodDelete, ollamaBase+"/api/delete", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.httpClient.Do(req)
		if err != nil {
			sendJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			errBody, _ := io.ReadAll(resp.Body)
			msg := strings.TrimSpace(string(errBody))
			if msg == "" {
				msg = "Failed to delete model"
			}
			sendJSON(w, resp.StatusCode, map[string]string{"error": msg})
			return
		}
		sendJSON(w, http.StatusOK, map[string]bool{"ok": true})

	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func (s *Server) handleOpenAIModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		BaseURL string `json:"baseUrl"`
		APIKey  string `json:"apiKey"`
	}
	if err := readJSONBody(r, &body); err != nil || !isValidHTTPURL(body.BaseURL) {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid baseUrl (must start with http:// or https://)"})
		return
	}
	cleanBase := strings.TrimRight(strings.TrimSpace(body.BaseURL), "/")
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, cleanBase+"/models", nil)
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(body.APIKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(body.APIKey))
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		sendJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(resp.Body)
		sendJSON(w, resp.StatusCode, map[string]string{"error": strings.TrimSpace(string(errBody))})
		return
	}

	var parsed struct {
		Data   []struct{ ID, Name string } `json:"data"`
		Models []struct{ ID, Name string } `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		sendJSON(w, http.StatusBadGateway, map[string]string{"error": "Invalid JSON from backend"})
		return
	}
	source := parsed.Data
	if len(source) == 0 {
		source = parsed.Models
	}
	models := make([]map[string]string, 0, len(source))
	for _, m := range source {
		name := m.ID
		if name == "" {
			name = m.Name
		}
		if name != "" {
			models = append(models, map[string]string{"name": name})
		}
	}
	sendJSON(w, http.StatusOK, map[string]any{"models": models})
}

func (s *Server) handlePull(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Model    string `json:"model"`
		Provider string `json:"provider"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Model) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing model name"})
		return
	}
	if body.Provider == "native" {
		flusher, _ := w.(http.Flusher)
		setSSEHeaders(w)
		emit := func(status string, completed, total int64) {
			msg, _ := json.Marshal(map[string]any{
				"status":    status,
				"completed": completed,
				"total":     total,
			})
			_, _ = fmt.Fprintf(w, "data: %s\n\n", msg)
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err := s.engine.PullModel(r.Context(), strings.TrimSpace(body.Model), emit); err != nil {
			errMsg, _ := json.Marshal(map[string]any{"error": err.Error()})
			_, _ = fmt.Fprintf(w, "data: %s\n\n", errMsg)
		}
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"model":  strings.TrimSpace(body.Model),
		"stream": true,
	})
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, ollamaBase+"/api/pull", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		sendJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(resp.Body)
		sendJSON(w, resp.StatusCode, map[string]string{"error": strings.TrimSpace(string(errBody))})
		return
	}

	s.streamNDJSONAsSSE(w, resp.Body)
}

type incomingMessage struct {
	Role    string   `json:"role"`
	Content string   `json:"content"`
	Images  []string `json:"images,omitempty"`
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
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
		Provider      string            `json:"provider"`
		BaseURL       string            `json:"baseUrl"`
		APIKey        string            `json:"apiKey"`
		ThinkingLevel string            `json:"thinkingLevel"`
		WorkspacePath string            `json:"workspacePath"`
		ApprovalMode  string            `json:"approvalMode"`
		Mode          string            `json:"mode"`
		CLISessionID  string            `json:"cliSessionId"`
		ThreadID      string            `json:"threadId"`
		CLIPaths      map[string]string `json:"cliPaths"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Model) == "" || body.Messages == nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing model or messages"})
		return
	}

	temp := 0.7
	if body.Temperature != nil {
		temp = *body.Temperature
	}

	finalMessages := make([]incomingMessage, 0, len(body.Messages)+1)
	if strings.TrimSpace(body.System) != "" {
		finalMessages = append(finalMessages, incomingMessage{
			Role:    "system",
			Content: strings.TrimSpace(body.System),
		})
	}
	for _, m := range body.Messages {
		if m.Role == "user" || m.Role == "assistant" {
			finalMessages = append(finalMessages, m)
		}
	}

	if isCLIProvider(body.Provider) {
		s.streamCLIProvider(w, r, body.Provider, body.Model, body.System, body.ThinkingLevel, body.ApprovalMode, body.Mode, body.WorkspacePath, body.CLISessionID, body.ThreadID, body.Messages, body.CLIPaths)
		return
	}

	if body.Provider == "native" {
		if err := s.engine.acquireModel(r.Context(), body.Model, body.NumCtx); err != nil {
			sendJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
			return
		}
		defer s.engine.releaseModel()
		s.proxyOpenAIChat(w, r, s.engine.BaseURL(), "", s.engine.describe(w), temp, finalMessages, true, body.ThinkingLevel)
		return
	}

	if body.Provider == "openai" {
		s.proxyOpenAIChat(w, r, body.BaseURL, body.APIKey, body.Model, temp, finalMessages, false, body.ThinkingLevel)
		return
	}

	opts := map[string]any{"temperature": temp}
	if body.NumCtx >= 2048 && body.NumCtx <= 65536 {
		opts["num_ctx"] = body.NumCtx
	}
	ollamaBody := map[string]any{
		"model":    body.Model,
		"messages": finalMessages,
		"stream":   true,
		"options":  opts,
	}
	if body.ThinkingLevel == "off" {
		ollamaBody["think"] = false
	}
	payload, _ := json.Marshal(ollamaBody)
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, ollamaBase+"/api/chat", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		sendJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	if resp.StatusCode == http.StatusBadRequest && body.ThinkingLevel == "off" {
		errBody, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if strings.Contains(strings.ToLower(string(errBody)), "think") {
			delete(ollamaBody, "think")
			payload, _ = json.Marshal(ollamaBody)
			req, _ = http.NewRequestWithContext(r.Context(), http.MethodPost, ollamaBase+"/api/chat", bytes.NewReader(payload))
			req.Header.Set("Content-Type", "application/json")
			resp, err = s.httpClient.Do(req)
			if err != nil {
				sendJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
				return
			}
		} else {
			sendJSON(w, resp.StatusCode, map[string]string{"error": strings.TrimSpace(string(errBody))})
			return
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(resp.Body)
		sendJSON(w, resp.StatusCode, map[string]string{"error": strings.TrimSpace(string(errBody))})
		return
	}

	s.streamNDJSONAsSSE(w, resp.Body)
}

func applyThinkingToNative(payload map[string]any, level string) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "off":
		payload["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
		payload["reasoning_effort"] = "none"
	case "low":
		payload["reasoning_effort"] = "low"
	case "medium":
		payload["reasoning_effort"] = "medium"
	case "high", "extra":
		payload["reasoning_effort"] = "high"
	}
}

func isReasoningModelID(model string) bool {
	m := strings.ToLower(model)
	for _, token := range []string{"o1", "o3", "o4", "gpt-5", "reasoner", "r1", "thinking", "claude", "gemini-2.5", "gemini-3"} {
		if strings.Contains(m, token) {
			return true
		}
	}
	return false
}

func (s *Server) proxyOpenAIChat(
	w http.ResponseWriter,
	r *http.Request,
	baseURL, apiKey, model string,
	temperature float64,
	messages []incomingMessage, native bool, thinkingLevel string,
) {
	if !isValidHTTPURL(baseURL) {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid OpenAI-compatible baseUrl"})
		return
	}
	openAIMsgs := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		openAIMsgs = append(openAIMsgs, map[string]any{"role": m.Role, "content": m.Content})
	}
	data := map[string]any{
		"model":       model,
		"messages":    openAIMsgs,
		"stream":      true,
		"temperature": temperature,
	}
	if native {
		applyThinkingToNative(data, thinkingLevel)
	} else if thinkingLevel != "" && thinkingLevel != "off" && isReasoningModelID(model) {
		effort := thinkingLevel
		if effort == "extra" {
			effort = "high"
		}
		data["reasoning_effort"] = effort
	}
	var resp *http.Response
	var err error
	if native {
		resp, err = s.nativeCompletion(r.Context(), data)
	} else {
		payload, _ := json.Marshal(data)
		cleanBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
		req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, cleanBase+"/chat/completions", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		if strings.TrimSpace(apiKey) != "" {
			req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
		}

		resp, err = s.httpClient.Do(req)
	}
	if err != nil {
		sendJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(resp.Body)
		sendJSON(w, resp.StatusCode, map[string]string{"error": strings.TrimSpace(string(errBody))})
		return
	}

	flusher, _ := w.(http.Flusher)
	setSSEHeaders(w)

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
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
					Reasoning        string `json:"reasoning"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil || len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta
		thinking := delta.ReasoningContent
		if thinking == "" {
			thinking = delta.Reasoning
		}
		if delta.Content == "" && thinking == "" {
			continue
		}
		chunkCount++
		normalized, _ := json.Marshal(map[string]any{
			"message": map[string]string{
				"content":  delta.Content,
				"thinking": thinking,
			},
			"done": false,
		})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", normalized)
		if flusher != nil {
			flusher.Flush()
		}
	}

	if err := scanner.Err(); err != nil {
		emitSSE(w, flusher, map[string]any{"message": map[string]string{"content": "Stream interrupted: " + err.Error()}, "done": true})
		return
	}
	donePayload, _ := json.Marshal(map[string]any{
		"done":          true,
		"eval_count":    chunkCount,
		"eval_duration": time.Since(start).Nanoseconds(),
	})
	_, _ = fmt.Fprintf(w, "data: %s\n\n", donePayload)
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
}

func setSSEHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
}

func jsonLinesScanner(body io.Reader) *bufio.Scanner {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	return scanner
}

func (s *Server) streamNDJSONAsSSE(w http.ResponseWriter, body io.Reader) {
	flusher, _ := w.(http.Flusher)
	setSSEHeaders(w)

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

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Unknown API endpoint"})
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	reqPath := r.URL.Path
	if reqPath == "/" {
		reqPath = "/index.html"
	}
	cleaned := filepath.Clean(strings.TrimPrefix(reqPath, "/"))
	slashPath := filepath.ToSlash(cleaned)

	var content []byte
	var err error
	fromEmbedded := false

	// Prefer local client/dist when running from a dev checkout; otherwise use embedded bundle.
	if s.distDir != "" {
		absDist, _ := filepath.Abs(s.distDir)
		target := filepath.Join(absDist, cleaned)
		if strings.HasPrefix(target, absDist) {
			content, err = os.ReadFile(target)
		} else {
			sendJSON(w, http.StatusForbidden, map[string]string{"error": "Forbidden"})
			return
		}
	}
	if (s.distDir == "" || err != nil) && s.embeddedFS != nil {
		content, err = fs.ReadFile(s.embeddedFS, slashPath)
		if err == nil {
			fromEmbedded = true
		}
	}

	if err != nil {
		if reqPath == "/index.html" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusServiceUnavailable)
			if r.Method != http.MethodHead {
				_, _ = w.Write([]byte(`<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="refresh" content="2"><style>body{margin:0;height:100vh;display:grid;place-items:center;background:#000;color:#a1a1aa;font-family:system-ui,sans-serif;font-size:14px}</style></head><body>Rebuilding UI...</body></html>`))
			}
			return
		}
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Not found"})
		return
	}

	ext := strings.ToLower(filepath.Ext(slashPath))
	contentType := mime.TypeByExtension(ext)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	writeStaticBytes(w, r, slashPath, ext, contentType, content, fromEmbedded)
}

func main() {
	if handled, code := maybeRunCLISubcommand(os.Args[1:]); handled {
		os.Exit(code)
	}
	headlessUp := len(os.Args) > 1 && strings.EqualFold(os.Args[1], "up")
	if headlessUp {
		os.Args = append([]string{os.Args[0]}, os.Args[2:]...)
	}
	noOpen := flag.Bool("no-open", false, "Do not automatically open the desktop app window")
	allowLan := flag.Bool("lan", false, "Allow access from phones and devices on your local Wi-Fi network")
	flag.Parse()
	skipOpen := *noOpen || headlessUp
	lanModeEnabled = *allowLan || os.Getenv("CRYPTON_LAN") == "1"

	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "3005"
	}
	cwd, _ := os.Getwd()
	distDir := filepath.Join(cwd, "client", "dist")
	if _, err := os.Stat(filepath.Join(distDir, "index.html")); err != nil {
		distDir = ""
	}
	embeddedDist, _ := fs.Sub(crypton.DistFS, "client/dist")

	srv := &Server{
		distDir:    distDir,
		embeddedFS: embeddedDist,
		httpClient: &http.Client{Timeout: 0},
		engine:     &NativeEngine{},
	}
	defer srv.engine.Stop()
	defer defaultToolOutputs.cleanup()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/project/", srv.handleProject)
	mux.HandleFunc("/api/terminal/shells", srv.handleTerminalShells)
	mux.HandleFunc("/api/terminal/ws", srv.handleTerminalWS)
	mux.HandleFunc("/api/status", srv.handleStatus)
	mux.HandleFunc("/api/health", srv.handleHealth)
	mux.HandleFunc("/api/hardware", srv.handleHardware)
	mux.HandleFunc("/api/update-check", srv.handleUpdateCheck)
	mux.HandleFunc("/api/network", srv.handleNetworkInfo)
	mux.HandleFunc("/api/cli-providers", srv.handleCLIProviders)
	mux.HandleFunc("/api/cli-providers/login", srv.handleCLIProviderLogin)
	mux.HandleFunc("/api/cli-providers/logout", srv.handleCLIProviderLogout)
	mux.HandleFunc("/api/open-path", srv.handleOpenLocalPath)
	mux.HandleFunc("/api/local-image", srv.handleLocalImage)
	mux.HandleFunc("/api/generate-image", srv.handleGenerateImage)
	mux.HandleFunc("/api/video/status", srv.handleVideoStatus)
	mux.HandleFunc("/api/generate-video", srv.handleGenerateVideo)
	mux.HandleFunc("/api/video/job", srv.handleVideoJob)
	mux.HandleFunc("/api/video/file", srv.handleVideoFile)
	mux.HandleFunc("/api/state", srv.handleState)
	mux.HandleFunc("/api/models", srv.handleModels)
	mux.HandleFunc("/api/models/import", srv.handleImportModel)
	mux.HandleFunc("/api/extract-pdf", srv.handleExtractPDF)
	mux.HandleFunc("/api/engine/warmup", srv.handleEngineWarmup)
	mux.HandleFunc("/api/engine/unload", srv.handleEngineUnload)
	mux.HandleFunc("/api/catalog/live", srv.handleCatalogLive)
	mux.HandleFunc("/api/catalog/synced", srv.handleCatalogSynced)
	mux.HandleFunc("/api/openai/models", srv.handleOpenAIModels)
	mux.HandleFunc("/api/pull", srv.handlePull)
	mux.HandleFunc("/api/web-search", srv.handleWebSearch)
	mux.HandleFunc("/api/pick-folder", srv.handlePickFolder)
	mux.HandleFunc("/api/workspace/tree", srv.handleWorkspaceTree)
	mux.HandleFunc("/api/workspace/read", srv.handleWorkspaceRead)
	mux.HandleFunc("/api/workspace/clone", srv.handleWorkspaceClone)
	mux.HandleFunc("/api/agent/approve", srv.handleAgentApprove)
	mux.HandleFunc("/api/agent/steer", srv.handleAgentSteer)
	mux.HandleFunc("/api/agent/browser-handoff", srv.handleAgentBrowserHandoffList)
	mux.HandleFunc("/api/agent/browser-handoff/resolve", srv.handleAgentBrowserHandoffResolve)
	mux.HandleFunc("/api/agent/goals", srv.handleAgentGoals)
	mux.HandleFunc("/api/agent/goals/evaluate", srv.handleAgentGoalsEvaluate)
	mux.HandleFunc("/api/agent/aux-vision/config", srv.handleAgentAuxVisionConfig)
	mux.HandleFunc("/api/agent/aux-vision/describe", srv.handleAgentAuxVisionDescribe)
	mux.HandleFunc("/api/agent/context/diagnostics", srv.handleAgentContextDiagnostics)
	mux.HandleFunc("/api/system/notify", srv.handleSystemNotify)
	mux.HandleFunc("/api/agent/sandbox/config", srv.handleAgentSandboxConfig)
	mux.HandleFunc("/api/agent/sandbox/health", srv.handleAgentSandboxHealth)
	mux.HandleFunc("/api/agent/sandbox/exec", srv.handleAgentSandboxExec)
	mux.HandleFunc("/api/agent/saved-logins", srv.handleAgentSavedLogins)
	mux.HandleFunc("/api/agent/saved-logins/test-guard", srv.handleAgentSavedLoginsTestGuard)
	mux.HandleFunc("/api/agent/mcts/tree", srv.handleAgentMCTSTree)
	mux.HandleFunc("/api/agent/rag/search", srv.handleAgentRAGSearch)
	mux.HandleFunc("/api/agent/rag/status", srv.handleAgentRAGStatus)
	mux.HandleFunc("/api/agent/verify-claims", srv.handleAgentVerifyClaims)
	mux.HandleFunc("/api/agent/bandit/stats", srv.handleAgentBanditStats)
	mux.HandleFunc("/api/agent/bandit/route", srv.handleAgentBanditRoute)
	mux.HandleFunc("/api/agent/bandit/feedback", srv.handleAgentBanditFeedback)
	mux.HandleFunc("/api/agent/timetravel/turns", srv.handleAgentTimeTravelTurns)
	mux.HandleFunc("/api/agent/timetravel/inspect", srv.handleAgentTimeTravelInspect)
	mux.HandleFunc("/api/agent/timetravel/fork-step", srv.handleAgentTimeTravelForkStep)
	mux.HandleFunc("/api/agent/engine/selftest", srv.handleAgentEngineSelfTest)
	mux.HandleFunc("/api/agent/undo", srv.handleAgentUndo)
	mux.HandleFunc("/api/agent/undo-turn", srv.handleAgentUndoTurn)
	mux.HandleFunc("/api/agent/undo-file", srv.handleAgentUndoFile)
	mux.HandleFunc("/api/agent/turn-diff", srv.handleAgentTurnDiff)
	mux.HandleFunc("/api/agent/journal", srv.handleAgentJournal)
	mux.HandleFunc("/api/agent/replay", srv.handleAgentReplay)
	mux.HandleFunc("/api/agent/memory", srv.handleAgentMemory)
	mux.HandleFunc("/api/agent/git/precommit-check", srv.handleAgentPreCommitCheck)
	mux.HandleFunc("/api/agent/git/diff-audit", srv.handleAgentGitDiffAudit)
	mux.HandleFunc("/api/agent/git/history-secrets", srv.handleAgentGitHistorySecrets)
	mux.HandleFunc("/api/agent/omni-search", srv.handleAgentOmniSearch)
	mux.HandleFunc("/api/agent/demo/create", srv.handleAgentDemoCreate)
	mux.HandleFunc("/api/agent/checkpoint/diff", srv.handleAgentCheckpointDiff)
	mux.HandleFunc("/api/agent/pipeline", srv.handleAgentPipeline)
	mux.HandleFunc("/api/agent/orchestrate", srv.handleAgentOrchestrate)
	mux.HandleFunc("/api/agent/orchestrate/runs", srv.handleAgentOrchestrateRuns)
	mux.HandleFunc("/api/agent/orchestrate/cancel", srv.handleAgentOrchestrateCancel)
	mux.HandleFunc("/api/agent/orchestrate/apply", srv.handleAgentOrchestrateApply)
	mux.HandleFunc("/api/agent/orchestrate/compare", srv.handleAgentOrchestrateCompare)
	mux.HandleFunc("/api/agent/orchestrate/recommend", srv.handleAgentOrchestrateRecommend)
	mux.HandleFunc("/api/agent/orchestrate/steer", srv.handleAgentOrchestrateSteer)
	mux.HandleFunc("/api/agent/orchestrate/leaderboard", srv.handleAgentOrchestrateLeaderboard)
	mux.HandleFunc("/api/agent/orchestrate/fork", srv.handleAgentOrchestrateFork)
	mux.HandleFunc("/api/agent/orchestrate/presets", srv.handleAgentOrchestratePresets)
	mux.HandleFunc("/api/agent/orchestrate/recommend-team", srv.handleAgentOrchestrateRecommendTeam)
	mux.HandleFunc("/api/agent/repomap", srv.handleAgentRepoMap)
	mux.HandleFunc("/api/agent/preflight", srv.handleAgentPreflight)
	mux.HandleFunc("/api/agent/diff/revise", srv.handleAgentDiffRevise)
	mux.HandleFunc("/api/system/doctor", srv.handleSystemDoctor)
	mux.HandleFunc("/api/agent/todos", srv.handleAgentTodos)
	mux.HandleFunc("/api/agent/librarian", srv.handleAgentLibrarian)
	mux.HandleFunc("/api/agent/schedules", srv.handleAgentSchedules)
	mux.HandleFunc("/api/agent/schedules/run", srv.handleAgentSchedulesRun)
	mux.HandleFunc("/api/agent/schedules/report", srv.handleAgentSchedulesReport)
	mux.HandleFunc("/api/agent/lsp/diagnostics", srv.handleAgentLSPDiagnostics)
	mux.HandleFunc("/api/agent/lsp/codemap", srv.handleAgentLSPCodemap)
	mux.HandleFunc("/api/agent/lsp/query", srv.handleAgentLSPQuery)
	mux.HandleFunc("/api/agent/lsp/symbols", srv.handleAgentLSPSymbols)
	mux.HandleFunc("/api/agent/browser", srv.handleAgentBrowser)
	mux.HandleFunc("/api/agent/semantic-search", srv.handleAgentSemanticSearch)
	mux.HandleFunc("/api/remote/hosts", srv.handleRemoteHosts)
	mux.HandleFunc("/api/remote/exec", srv.handleRemoteExec)
	mux.HandleFunc("/api/remote/workspace", srv.handleRemoteWorkspace)
	mux.HandleFunc("/api/remote/probe", srv.handleRemoteProbe)
	mux.HandleFunc("/api/remote/tunnel/start", srv.handleRemoteTunnelStart)
	mux.HandleFunc("/api/remote/tunnel/stop", srv.handleRemoteTunnelStop)
	mux.HandleFunc("/api/agent/pr/create", srv.handleAgentPRCreate)
	mux.HandleFunc("/api/agent/pr/comments", srv.handleAgentPRComments)
	mux.HandleFunc("/api/agent/pr/detect", srv.handleAgentPRDetect)
	mux.HandleFunc("/api/agent/pr/reply", srv.handleAgentPRReply)
	mux.HandleFunc("/api/agent/open-bench/profiles", srv.handleOpenBenchProfiles)
	mux.HandleFunc("/api/agent/open-bench/tasks", srv.handleOpenBenchTasks)
	mux.HandleFunc("/api/agent/open-bench/history", srv.handleOpenBenchHistory)
	mux.HandleFunc("/api/agent/open-bench/run", srv.handleOpenBenchRun)
	mux.HandleFunc("/api/agent/terminals/exec", srv.handleAgentTerminalsExec)
	mux.HandleFunc("/api/agent/maintenance/hygiene", srv.handleAgentMaintenanceHygiene)
	mux.HandleFunc("/api/mobile/questions", srv.handleMobileQuestions)
	mux.HandleFunc("/api/mobile/diff", srv.handleMobileDiff)
	mux.HandleFunc("/api/mobile/events", srv.handleMobileEvents)
	mux.HandleFunc("/api/mcp", srv.handleNativeMCP)
	mux.HandleFunc("/api/mcp/config", srv.handleNativeMCPConfig)
	mux.HandleFunc("/api/agent/reflexion", srv.handleAgentReflexion)
	mux.HandleFunc("/api/agent/trajectories", srv.handleAgentTrajectories)
	mux.HandleFunc("/api/agent/trajectories/export", srv.handleAgentTrajectoriesExport)
	mux.HandleFunc("/api/agent/proposals", srv.handleAgentProposals)
	mux.HandleFunc("/api/agent/proposals/apply", srv.handleAgentProposalsApply)
	mux.HandleFunc("/api/agent/ask-user/answer", srv.handleAgentAskUserAnswer)
	mux.HandleFunc("/api/agent/docs", srv.handleAgentDocs)
	mux.HandleFunc("/api/agent/hooks", srv.handleAgentHooks)
	mux.HandleFunc("/api/agent/terminals", srv.handleAgentTerminals)
	mux.HandleFunc("/api/agent/terminals/start", srv.handleAgentTerminalsStart)
	mux.HandleFunc("/api/agent/terminals/read", srv.handleAgentTerminalsRead)
	mux.HandleFunc("/api/agent/terminals/send", srv.handleAgentTerminalsSend)
	mux.HandleFunc("/api/agent/compact/schedule", srv.handleAgentCompactSchedule)
	mux.HandleFunc("/api/agent/compact/status", srv.handleAgentCompactStatus)
	mux.HandleFunc("/api/agent/handoff", srv.handleAgentHandoff)
	mux.HandleFunc("/api/secrets", srv.handleSecrets)
	mux.HandleFunc("/api/mcp/gateway/servers", srv.handleMCPGatewayServers)
	mux.HandleFunc("/api/mcp/gateway/connect", srv.handleMCPGatewayConnect)
	mux.HandleFunc("/api/mcp/gateway/call", srv.handleMCPGatewayCall)
	mux.HandleFunc("/api/mcp/gateway/oauth/start", srv.handleMCPGatewayOAuthStart)
	mux.HandleFunc("/api/agent/recovery/pending", srv.handleAgentRecoveryPending)
	mux.HandleFunc("/api/agent/recovery/resume", srv.handleAgentRecoveryResume)
	mux.HandleFunc("/api/threads/search", srv.handleThreadsSearch)
	mux.HandleFunc("/api/threads/import/discover", srv.handleThreadsImportDiscover)
	mux.HandleFunc("/api/threads/import", srv.handleThreadsImport)
	mux.HandleFunc("/api/agent/workflows", srv.handleAgentWorkflows)
	mux.HandleFunc("/api/agent/workflows/run", srv.handleAgentWorkflowsRun)
	mux.HandleFunc("/api/observability/metrics", srv.handleObservabilityMetrics)
	mux.HandleFunc("/api/observability/traces", srv.handleObservabilityTraces)
	mux.HandleFunc("/api/observability/otlp", srv.handleObservabilityOTLP)
	mux.HandleFunc("/api/agent/diff/hunks", srv.handleAgentDiffHunks)
	mux.HandleFunc("/api/agent/diff/apply-hunks", srv.handleAgentDiffApplyHunks)
	mux.HandleFunc("/api/agent/checkpoint/safety-check", srv.handleCheckpointSafetyCheck)
	mux.HandleFunc("/api/voice/cleanup", srv.handleVoiceCleanup)
	mux.HandleFunc("/api/connectors/issues", srv.handleConnectorsIssues)
	mux.HandleFunc("/api/mobile/pair", srv.handleMobilePair)
	mux.HandleFunc("/api/mobile/token", srv.handleMobileToken)
	mux.HandleFunc("/api/mobile/status", srv.handleMobileStatus)
	mux.HandleFunc("/api/mobile/approve", srv.handleMobileApprove)
	mux.HandleFunc("/mobile", srv.handleMobileDashboard)
	mux.HandleFunc("/api/agent/rules/custom", srv.handleAgentCustomRuleCRUD)
	mux.HandleFunc("/api/agent/rules/test", srv.handleAgentCustomRuleTest)
	mux.HandleFunc("/api/agent/rules", srv.handleAgentRules)
	mux.HandleFunc("/api/agent/eval/tfm", srv.handleAgentTFMEval)
	mux.HandleFunc("/api/agent/supply-chain", srv.handleAgentSupplyChain)
	mux.HandleFunc("/api/agent/telemetry/summary", srv.handleAgentTelemetrySummary)
	mux.HandleFunc("/api/agent/impact", srv.handleAgentImpact)
	mux.HandleFunc("/api/agent/worktrees", srv.handleAgentWorktrees)
	mux.HandleFunc("/api/agent/providers/health", srv.handleAgentProviderHealth)
	mux.HandleFunc("/api/agent/bundle/export", srv.handleAgentBundleExport)
	mux.HandleFunc("/api/agent/bundle/verify", srv.handleAgentBundleVerify)
	mux.HandleFunc("/api/agent/ci/workflow", srv.handleAgentCIWorkflow)
	mux.HandleFunc("/api/agent/triage", srv.handleAgentTriage)
	mux.HandleFunc("/api/agent/suppressions", srv.handleAgentSuppressions)
	mux.HandleFunc("/api/agent/history", srv.handleAgentHistory)
	mux.HandleFunc("/api/agent/findings/verify", srv.handleAgentFindingVerify)
	mux.HandleFunc("/api/agent/import-report", srv.handleAgentImportReport)
	mux.HandleFunc("/api/agent/active", srv.handleAgentActive)
	mux.HandleFunc("/api/agent/cancel", srv.handleAgentCancel)
	mux.HandleFunc("/api/agent/events", srv.handleAgentEvents)
	mux.HandleFunc("/api/agent/stats", srv.handleAgentStats)
	mux.HandleFunc("/api/agent/policy", srv.handleAgentPolicy)
	mux.HandleFunc("/api/agent/audit/verify", srv.handleAgentAuditVerify)
	mux.HandleFunc("/api/agent/audit", srv.handleAgentAudit)
	mux.HandleFunc("/api/agent/evidence", srv.handleAgentEvidence)
	mux.HandleFunc("/api/agent/scan", srv.handleAgentScan)
	mux.HandleFunc("/api/agent/sbom", srv.handleAgentSBOM)
	mux.HandleFunc("/api/agent/cve", srv.handleAgentCVEScan)
	mux.HandleFunc("/api/agent/dfir/triage", srv.handleAgentDFIRTriage)
	mux.HandleFunc("/api/agent/surface", srv.handleAgentSurface)
	mux.HandleFunc("/api/agent/posture", srv.handleAgentPosture)
	mux.HandleFunc("/api/agent/compliance", srv.handleAgentCompliance)
	mux.HandleFunc("/api/agent/benchmark", srv.handleAgentBenchmark)
	mux.HandleFunc("/api/agent/skills", srv.handleAgentSkills)
	mux.HandleFunc("/api/agent/profiles", srv.handleAgentProfiles)
	mux.HandleFunc("/api/agent/findings", srv.handleAgentFindings)
	mux.HandleFunc("/api/agent/report", srv.handleAgentReport)
	mux.HandleFunc("/api/agent", srv.handleAgent)
	var httpServer *http.Server
	mux.HandleFunc("/api/system/shutdown", func(w http.ResponseWriter, r *http.Request) {
		if !localRequest(r) {
			sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
			return
		}
		if r.Method != http.MethodPost {
			sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true})
		go func() {
			time.Sleep(80 * time.Millisecond)
			gracefulShutdown(httpServer, srv.engine)
		}()
	})
	mux.HandleFunc("/api/chat", srv.handleChat)
	mux.HandleFunc("/", srv.handleStatic)

	listenHost := bindHost
	if lanModeEnabled {
		listenHost = "0.0.0.0"
	}
	addr := listenHost + ":" + port
	url := "http://" + bindHost + ":" + port
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		if tryReplaceStaleServer(bindHost, port) {
			for attempt := 0; attempt < 12; attempt++ {
				time.Sleep(200 * time.Millisecond)
				if retryLn, rerr := net.Listen("tcp", addr); rerr == nil {
					ln = retryLn
					err = nil
					break
				}
			}
		}
		if err != nil {
			// Already running on this port: just open a fresh desktop window and exit cleanly.
			if !skipOpen {
				openDesktopWindow(url)
			}
			return
		}
	}

	fmt.Printf("\n  Crypton Desktop (Go) -> %s\n", url)
	fmt.Printf("  Ollama target        -> %s (local only)\n", ollamaBase)
	fmt.Printf("  Security             -> Loopback only. Project commands run with your account permissions.\n\n")

	defaultScheduler.start(context.Background(), srv)

	if !skipOpen {
		go func() {
			time.Sleep(250 * time.Millisecond)
			openDesktopWindow(url)
		}()
	}

	httpServer = &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") && !lanModeEnabled && !localRequest(r) {
				http.Error(w, "Local requests only", http.StatusForbidden)
				return
			}
			mux.ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		<-sigCh
		gracefulShutdown(httpServer, srv.engine)
	}()
	if err := httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func tryReplaceStaleServer(bindHost, port string) bool {
	myMod := currentExeModTime()
	if myMod == 0 {
		return false
	}
	hc := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := hc.Get("http://" + bindHost + ":" + port + "/api/health")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var health struct {
		ExeModTime int64 `json:"exeModTime"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		return false
	}
	if health.ExeModTime == myMod {
		return false
	}
	sReq, err := http.NewRequest(http.MethodPost, "http://"+bindHost+":"+port+"/api/system/shutdown", nil)
	if err != nil {
		return false
	}
	sResp, err := hc.Do(sReq)
	if err != nil {
		return false
	}
	_ = sResp.Body.Close()
	return sResp.StatusCode == http.StatusOK
}
