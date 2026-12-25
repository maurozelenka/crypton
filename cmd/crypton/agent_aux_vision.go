package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type auxVisionConfig struct {
	Enabled          bool   `json:"enabled"`
	Provider         string `json:"provider"` // auto | ollama | openai
	Model            string `json:"model"`
	BaseURL          string `json:"baseUrl"`
	APIKey           string `json:"apiKey,omitempty"`
	AutoDetectOllama bool   `json:"autoDetectOllama"`
}

type auxVisionStore struct {
	mu          sync.Mutex
	configPath  string
	loaded      bool
	cfg         auxVisionConfig
	cache       map[string]string
	cacheOrder  []string
	maxCacheLen int
}

var defaultAuxVision = &auxVisionStore{
	cfg: auxVisionConfig{
		Enabled:          true,
		Provider:         "auto",
		AutoDetectOllama: true,
	},
	cache:       make(map[string]string),
	maxCacheLen: 128,
}

func (av *auxVisionStore) path() string {
	if av.configPath != "" {
		return av.configPath
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		return ""
	}
	return filepath.Join(cfgDir, "Crypton", "aux_vision.json")
}

func (av *auxVisionStore) getConfig() auxVisionConfig {
	av.mu.Lock()
	defer av.mu.Unlock()
	if !av.loaded {
		av.loaded = true
		if p := av.path(); p != "" {
			if raw, _, err := readJSONWithBackupFallback(p); err == nil {
				var saved auxVisionConfig
				if json.Unmarshal(raw, &saved) == nil {
					if saved.Provider == "" {
						saved.Provider = "auto"
					}
					av.cfg = saved
				}
			}
		}
	}
	return av.cfg
}

func (av *auxVisionStore) setConfig(cfg auxVisionConfig) error {
	if cfg.Provider == "" {
		cfg.Provider = "auto"
	}
	av.mu.Lock()
	av.cfg = cfg
	av.loaded = true
	p := av.path()
	av.mu.Unlock()
	if p == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteJSONDurable(p, data)
}

func (av *auxVisionStore) getCached(hash string) (string, bool) {
	av.mu.Lock()
	defer av.mu.Unlock()
	val, ok := av.cache[hash]
	return val, ok
}

func (av *auxVisionStore) putCached(hash, desc string) {
	av.mu.Lock()
	defer av.mu.Unlock()
	if _, exists := av.cache[hash]; !exists {
		av.cacheOrder = append(av.cacheOrder, hash)
		for len(av.cacheOrder) > av.maxCacheLen {
			oldest := av.cacheOrder[0]
			av.cacheOrder = av.cacheOrder[1:]
			delete(av.cache, oldest)
		}
	}
	av.cache[hash] = desc
}

var visionModelKeywords = []string{
	"gpt-4o", "gpt-4.1", "gpt-5", "claude-3", "claude-4", "claude-5", "gemini",
	"qwen2.5vl", "qwen2-vl", "qwen3-vl", "llama3.2-vision", "llama-4", "llava",
	"minicpm-v", "pixtral", "gemma3", "gemma-3", "moondream", "internvl", "molmo",
	"-vl", "vision",
}

func modelSupportsVision(provider, model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return false
	}
	for _, kw := range visionModelKeywords {
		if strings.Contains(m, kw) {
			return true
		}
	}
	return false
}

func isVisionUnsupportedError(errBody string) bool {
	lower := strings.ToLower(errBody)
	return strings.Contains(lower, "does not support image") ||
		strings.Contains(lower, "vision is not supported") ||
		strings.Contains(lower, "multimodal is not supported") ||
		strings.Contains(lower, "image_url is not supported") ||
		strings.Contains(lower, "cannot process image") ||
		strings.Contains(lower, "unknown content type: image")
}

func inspectImageHeaderMetadata(rawB64 string) (format string, width, height, byteLen int, err error) {
	clean := strings.TrimSpace(rawB64)
	if idx := strings.Index(clean, ","); idx >= 0 && strings.HasPrefix(strings.ToLower(clean[:idx]), "data:") {
		clean = clean[idx+1:]
	}
	clean = strings.ReplaceAll(clean, "\n", "")
	clean = strings.ReplaceAll(clean, "\r", "")
	decoded, derr := base64.StdEncoding.DecodeString(clean)
	if derr != nil {
		decoded, derr = base64.RawStdEncoding.DecodeString(clean)
		if derr != nil {
			return "", 0, 0, 0, derr
		}
	}
	byteLen = len(decoded)
	cfg, fmtName, cerr := image.DecodeConfig(bytes.NewReader(decoded))
	if cerr != nil {
		return "unknown", 0, 0, byteLen, cerr
	}
	return fmtName, cfg.Width, cfg.Height, byteLen, nil
}

func discoverOllamaVisionModel(ctx context.Context, client *http.Client) string {
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Second}
	}
	reqCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, ollamaBase+"/api/tags", nil)
	if err != nil {
		return ""
	}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var payload struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&payload) != nil {
		return ""
	}
	for _, m := range payload.Models {
		if modelSupportsVision("ollama", m.Name) {
			return m.Name
		}
	}
	return ""
}

func describeImageWithAuxVision(ctx context.Context, client *http.Client, cfg auxVisionConfig, rawB64, promptHint string) (description, usedModel string) {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	clean := strings.TrimSpace(rawB64)
	if idx := strings.Index(clean, ","); idx >= 0 && strings.HasPrefix(strings.ToLower(clean[:idx]), "data:") {
		clean = clean[idx+1:]
	}
	sum := sha256.Sum256([]byte(clean + "|" + promptHint + "|" + cfg.Model))
	hash := hex.EncodeToString(sum[:12])
	if cached, ok := defaultAuxVision.getCached(hash); ok {
		return cached, "cache"
	}

	if strings.TrimSpace(promptHint) == "" {
		promptHint = "Describe this image concisely for a software engineering assistant: visible text, UI state, errors, diagrams, or code."
	}

	prov := strings.ToLower(strings.TrimSpace(cfg.Provider))
	model := strings.TrimSpace(cfg.Model)
	if (prov == "" || prov == "auto") && model == "" && cfg.AutoDetectOllama {
		if found := discoverOllamaVisionModel(ctx, client); found != "" {
			prov = "ollama"
			model = found
		}
	} else if prov == "auto" && model != "" {
		if strings.TrimSpace(cfg.BaseURL) != "" {
			prov = "openai"
		} else {
			prov = "ollama"
		}
	}

	if prov == "openai" && strings.TrimSpace(cfg.BaseURL) != "" && model != "" {
		cleanBase := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
		payload, _ := json.Marshal(map[string]any{
			"model": model,
			"messages": []map[string]any{
				{
					"role": "user",
					"content": []map[string]any{
						{"type": "text", "text": promptHint},
						{"type": "image_url", "image_url": map[string]string{"url": "data:image/png;base64," + clean}},
					},
				},
			},
			"max_tokens": 300,
		})
		reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, cleanBase+"/chat/completions", bytes.NewReader(payload))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			if strings.TrimSpace(cfg.APIKey) != "" {
				req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.APIKey))
			}
			if resp, rerr := client.Do(req); rerr == nil {
				defer resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					var res struct {
						Choices []struct {
							Message struct {
								Content string `json:"content"`
							} `json:"message"`
						} `json:"choices"`
					}
					if json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&res) == nil && len(res.Choices) > 0 {
						txt := strings.TrimSpace(res.Choices[0].Message.Content)
						if txt != "" {
							defaultAuxVision.putCached(hash, txt)
							return txt, model
						}
					}
				}
			}
		}
	} else if prov == "ollama" && model != "" {
		payload, _ := json.Marshal(map[string]any{
			"model": model,
			"messages": []map[string]any{
				{"role": "user", "content": promptHint, "images": []string{clean}},
			},
			"stream": false,
		})
		reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, ollamaBase+"/api/chat", bytes.NewReader(payload))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			if resp, rerr := client.Do(req); rerr == nil {
				defer resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					var res struct {
						Message struct {
							Content string `json:"content"`
						} `json:"message"`
					}
					if json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&res) == nil {
						txt := strings.TrimSpace(res.Message.Content)
						if txt != "" {
							defaultAuxVision.putCached(hash, txt)
							return txt, model
						}
					}
				}
			}
		}
	}

	// Offline/fallback metadata description when no vision model is configured or reachable.
	format, w, h, byteLen, herr := inspectImageHeaderMetadata(clean)
	if herr == nil && w > 0 && h > 0 {
		fallback := fmt.Sprintf("Image attached (%s, %dx%d px, %.1f KB). No auxiliary vision model is currently configured or reachable to inspect pixels; configure one in Settings -> Models if visual OCR/UI analysis is needed.", format, w, h, float64(byteLen)/1024.0)
		return fallback, "metadata-fallback"
	}
	return "Image attached (binary payload unreadable by text-only model; configure an auxiliary vision model in Settings -> Models).", "metadata-fallback"
}

func adaptConvoImagesForTextModel(ctx context.Context, client *http.Client, provider, model string, convo []agentMessage) ([]agentMessage, int) {
	cfg := defaultAuxVision.getConfig()
	if !cfg.Enabled || modelSupportsVision(provider, model) {
		return convo, 0
	}
	hasImages := false
	for _, m := range convo {
		if len(m.Images) > 0 {
			hasImages = true
			break
		}
	}
	if !hasImages {
		return convo, 0
	}
	out := make([]agentMessage, len(convo))
	converted := 0
	for i, m := range convo {
		if len(m.Images) == 0 {
			out[i] = m
			continue
		}
		var sb strings.Builder
		sb.WriteString(m.Content)
		for idx, rawImg := range m.Images {
			desc, usedModel := describeImageWithAuxVision(ctx, client, cfg, rawImg, "")
			fmt.Fprintf(&sb, "\n\n[Auxiliary Vision Analysis #%d (%s): %s]", idx+1, usedModel, desc)
			converted++
		}
		out[i] = agentMessage{
			Role:       m.Role,
			Content:    sb.String(),
			ToolCalls:  m.ToolCalls,
			ToolCallID: m.ToolCallID,
		}
	}
	return out, converted
}

func (s *Server) handleAgentAuxVisionConfig(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		cfg := defaultAuxVision.getConfig()
		cfg.APIKey = ""
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "config": cfg})
	case http.MethodPost:
		var body auxVisionConfig
		if err := readJSONBody(r, &body); err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
			return
		}
		if strings.TrimSpace(body.APIKey) == "" {
			prev := defaultAuxVision.getConfig()
			body.APIKey = prev.APIKey
		}
		if err := defaultAuxVision.setConfig(body); err != nil {
			sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		body.APIKey = ""
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "config": body})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func (s *Server) handleAgentAuxVisionDescribe(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		ImageBase64 string `json:"imageBase64"`
		Prompt      string `json:"prompt"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.ImageBase64) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing imageBase64"})
		return
	}
	desc, usedModel := describeImageWithAuxVision(r.Context(), s.httpClient, defaultAuxVision.getConfig(), body.ImageBase64, body.Prompt)
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "description": desc, "model": usedModel})
}
