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
	distDir    string
	embeddedFS fs.FS
	httpClient *http.Client
	engine     *NativeEngine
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
		_ = s.engine.EnsureModelLoaded(context.Background(), m, ctxSize)
	}(strings.TrimSpace(body.Model), body.NumCtx)
	sendJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleHardware(w http.ResponseWriter, _ *http.Request) {
	totalGb, freeGb := detectMemoryGB()
	gpuName, vramGb := detectGPU()
	sendJSON(w, http.StatusOK, map[string]any{
		"totalRamGb": totalGb,
		"freeRamGb":  freeGb,
		"gpuName":    gpuName,
		"vramGb":     vramGb,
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
		Messages    []incomingMessage `json:"messages"`
		Model       string            `json:"model"`
		Temperature *float64          `json:"temperature"`
		System      string            `json:"system"`
		NumCtx      int               `json:"numCtx"`
		Provider    string            `json:"provider"`
		BaseURL     string            `json:"baseUrl"`
		APIKey      string            `json:"apiKey"`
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

	if body.Provider == "native" {
		if err := s.engine.EnsureModelLoaded(r.Context(), body.Model, body.NumCtx); err != nil {
			sendJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
			return
		}
		s.proxyOpenAIChat(w, r, s.engine.BaseURL(), "", body.Model, temp, finalMessages)
		return
	}

	if body.Provider == "openai" {
		s.proxyOpenAIChat(w, r, body.BaseURL, body.APIKey, body.Model, temp, finalMessages)
		return
	}

	opts := map[string]any{"temperature": temp}
	if body.NumCtx >= 2048 && body.NumCtx <= 65536 {
		opts["num_ctx"] = body.NumCtx
	}
	payload, _ := json.Marshal(map[string]any{
		"model":    body.Model,
		"messages": finalMessages,
		"stream":   true,
		"options":  opts,
	})
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, ollamaBase+"/api/chat", bytes.NewReader(payload))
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

func (s *Server) proxyOpenAIChat(
	w http.ResponseWriter,
	r *http.Request,
	baseURL, apiKey, model string,
	temperature float64,
	messages []incomingMessage,
) {
	if !isValidHTTPURL(baseURL) {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid OpenAI-compatible baseUrl"})
		return
	}
	openAIMsgs := make([]map[string]string, 0, len(messages))
	for _, m := range messages {
		openAIMsgs = append(openAIMsgs, map[string]string{"role": m.Role, "content": m.Content})
	}
	payload, _ := json.Marshal(map[string]any{
		"model":       model,
		"messages":    openAIMsgs,
		"stream":      true,
		"temperature": temperature,
	})
	cleanBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, cleanBase+"/chat/completions", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(apiKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	}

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
	if r.Method != http.MethodGet {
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
	}

	if err != nil {
		if reqPath == "/index.html" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="refresh" content="2"><style>body{margin:0;height:100vh;display:grid;place-items:center;background:#000;color:#a1a1aa;font-family:system-ui,sans-serif;font-size:14px}</style></head><body>Rebuilding UI...</body></html>`))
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
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if ext == ".html" {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}

func main() {
	noOpen := flag.Bool("no-open", false, "Do not automatically open the desktop app window")
	flag.Parse()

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
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		<-sigCh
		srv.engine.Stop()
		os.Exit(0)
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", srv.handleStatus)
	mux.HandleFunc("/api/hardware", srv.handleHardware)
	mux.HandleFunc("/api/state", srv.handleState)
	mux.HandleFunc("/api/models", srv.handleModels)
	mux.HandleFunc("/api/engine/warmup", srv.handleEngineWarmup)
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
	mux.HandleFunc("/api/agent", srv.handleAgent)
	mux.HandleFunc("/api/chat", srv.handleChat)
	mux.HandleFunc("/", srv.handleStatic)

	addr := bindHost + ":" + port
	url := "http://" + addr
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// Already running on this port: just open a fresh desktop window and exit cleanly.
		if !*noOpen {
			openDesktopWindow(url)
		}
		return
	}

	fmt.Printf("\n  Crypton Desktop (Go) -> %s\n", url)
	fmt.Printf("  Ollama target        -> %s (local only)\n", ollamaBase)
	fmt.Printf("  Security             -> Loopback only, zero shell, zero file writes\n\n")

	if !*noOpen {
		go func() {
			time.Sleep(250 * time.Millisecond)
			openDesktopWindow(url)
		}()
	}

	httpServer := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Fatal(httpServer.Serve(ln))
}
