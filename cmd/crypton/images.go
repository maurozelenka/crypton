package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var sharedImageHTTPClient = &http.Client{Timeout: 2 * time.Minute}

func (s *Server) handleLocalImage(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		http.Error(w, "Local requests only", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p := strings.TrimSpace(r.URL.Query().Get("path"))
	p = strings.TrimPrefix(p, "file:///")
	p = strings.TrimPrefix(p, "file://")
	if idx := strings.IndexAny(p, "#?"); idx > 0 {
		p = p[:idx]
	}
	p = filepath.Clean(filepath.FromSlash(p))
	if p == "" || !filepath.IsAbs(p) {
		http.Error(w, "Absolute path required", http.StatusBadRequest)
		return
	}
	ext := strings.ToLower(filepath.Ext(p))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
	default:
		http.Error(w, "Only image files are allowed", http.StatusForbidden)
		return
	}
	info, err := os.Lstat(p)
	if err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		http.Error(w, "Image not found", http.StatusNotFound)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, p)
}

type imageGenRequest struct {
	Prompt  string `json:"prompt"`
	BaseURL string `json:"baseUrl"`
	APIKey  string `json:"apiKey"`
	Model   string `json:"model"`
	Size    string `json:"size"`
}

func (s *Server) handleGenerateImage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req imageGenRequest
	if err := readJSONBody(r, &req); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Prompt is required"})
		return
	}
	baseURL := strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
	if baseURL == "" {
		// Fall back to 100% local ComfyUI (Wan 2.2 single-frame image) when no Cloud API is configured.
		s.handleGenerateLocalImage(w, r, prompt)
		return
	}
	if !isValidHTTPURL(baseURL) {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid image API baseUrl"})
		return
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		if strings.Contains(strings.ToLower(baseURL), "x.ai") {
			model = "grok-2-image"
		} else {
			model = "gpt-image-1"
		}
	}
	size := strings.TrimSpace(req.Size)
	if size == "" {
		size = "1024x1024"
	}

	payload, _ := json.Marshal(map[string]any{
		"model":  model,
		"prompt": prompt,
		"n":      1,
		"size":   size,
	})

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/images/generations", bytes.NewReader(payload))
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(req.APIKey) != "" {
		httpReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(req.APIKey))
	}

	resp, err := sharedImageHTTPClient.Do(httpReq)
	if err != nil {
		sendJSON(w, http.StatusBadGateway, map[string]string{"error": "Could not reach image provider: " + err.Error()})
		return
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if resp.StatusCode >= 400 {
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		sendJSON(w, resp.StatusCode, map[string]string{"error": fmt.Sprintf("Image API error (%d): %s", resp.StatusCode, msg)})
		return
	}

	var parsed struct {
		Data []struct {
			URL           string `json:"url"`
			B64JSON       string `json:"b64_json"`
			RevisedPrompt string `json:"revised_prompt"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Data) == 0 {
		sendJSON(w, http.StatusBadGateway, map[string]string{"error": "Unexpected response from image provider"})
		return
	}
	first := parsed.Data[0]
	imageURL := first.URL
	if imageURL == "" && first.B64JSON != "" {
		imageURL = "data:image/png;base64," + first.B64JSON
	}
	if imageURL == "" {
		sendJSON(w, http.StatusBadGateway, map[string]string{"error": "Provider returned no image data"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"imageUrl":      imageURL,
		"revisedPrompt": first.RevisedPrompt,
		"model":         model,
	})
}
