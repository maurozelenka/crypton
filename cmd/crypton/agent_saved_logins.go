package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type savedLoginProfile struct {
	ID             string   `json:"id"`
	Label          string   `json:"label"`
	AllowedOrigins []string `json:"allowedOrigins"`
	AuthType       string   `json:"authType"` // bearer | cookie | basic | header
	HeaderName     string   `json:"headerName,omitempty"`
	Username       string   `json:"username,omitempty"`
	SecretKeyName  string   `json:"secretKeyName"`
	MaskedPreview  string   `json:"maskedPreview"`
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
}

type savedLoginsStore struct {
	mu          sync.RWMutex
	metaPath    string
	loaded      bool
	profiles    []savedLoginProfile
	secretCache map[string]string // id -> raw secret (in RAM only, never serialized)
}

var defaultSavedLogins = &savedLoginsStore{
	secretCache: make(map[string]string),
}

func newSavedLoginID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("login-%d", time.Now().UnixNano())
	}
	return "login-" + hex.EncodeToString(b[:])
}

func (sl *savedLoginsStore) filePath() string {
	if sl.metaPath != "" {
		return sl.metaPath
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		return ""
	}
	return filepath.Join(cfgDir, "Crypton", "saved_logins.json")
}

func (sl *savedLoginsStore) loadLocked() {
	if sl.loaded {
		return
	}
	sl.loaded = true
	p := sl.filePath()
	if p == "" {
		return
	}
	raw, _, err := readJSONWithBackupFallback(p)
	if err != nil {
		return
	}
	var list []savedLoginProfile
	if json.Unmarshal(raw, &list) == nil {
		sl.profiles = list
		for _, prof := range list {
			if val, gerr := defaultSecretStore.get(prof.SecretKeyName); gerr == nil && val != "" {
				sl.secretCache[prof.ID] = val
			}
		}
	}
}

func (sl *savedLoginsStore) saveLocked() error {
	p := sl.filePath()
	if p == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(sl.profiles, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteJSONDurable(p, data)
}

func (sl *savedLoginsStore) list() []savedLoginProfile {
	sl.mu.Lock()
	sl.loadLocked()
	out := make([]savedLoginProfile, len(sl.profiles))
	copy(out, sl.profiles)
	sl.mu.Unlock()
	return out
}

func (sl *savedLoginsStore) get(id string) (savedLoginProfile, string, bool) {
	sl.mu.Lock()
	sl.loadLocked()
	for _, p := range sl.profiles {
		if p.ID == strings.TrimSpace(id) {
			sec := sl.secretCache[p.ID]
			if sec == "" && p.SecretKeyName != "" {
				if val, err := defaultSecretStore.get(p.SecretKeyName); err == nil && val != "" {
					sec = val
					sl.secretCache[p.ID] = val
				}
			}
			sl.mu.Unlock()
			return p, sec, true
		}
	}
	sl.mu.Unlock()
	return savedLoginProfile{}, "", false
}

func (sl *savedLoginsStore) upsert(prof savedLoginProfile, secretValue string) (savedLoginProfile, error) {
	prof.Label = strings.TrimSpace(prof.Label)
	if prof.Label == "" {
		return prof, fmt.Errorf("label is required")
	}
	var origins []string
	for _, o := range prof.AllowedOrigins {
		ot := strings.TrimRight(strings.ToLower(strings.TrimSpace(o)), "/")
		if ot != "" {
			origins = append(origins, ot)
		}
	}
	if len(origins) == 0 {
		return prof, fmt.Errorf("at least one allowed origin is required")
	}
	prof.AllowedOrigins = origins
	switch strings.ToLower(strings.TrimSpace(prof.AuthType)) {
	case "bearer", "cookie", "basic", "header":
		prof.AuthType = strings.ToLower(strings.TrimSpace(prof.AuthType))
	default:
		prof.AuthType = "bearer"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if strings.TrimSpace(prof.ID) == "" {
		prof.ID = newSavedLoginID()
	}
	if prof.SecretKeyName == "" {
		prof.SecretKeyName = "saved_login:" + prof.ID
	}
	if prof.CreatedAt == "" {
		prof.CreatedAt = now
	}
	prof.UpdatedAt = now

	if strings.TrimSpace(secretValue) != "" {
		if err := defaultSecretStore.set(prof.SecretKeyName, secretValue); err != nil {
			return prof, fmt.Errorf("failed to encrypt secret: %w", err)
		}
		prof.MaskedPreview = maskSecretValue(secretValue)
	}

	sl.mu.Lock()
	defer sl.mu.Unlock()
	sl.loadLocked()
	if strings.TrimSpace(secretValue) != "" {
		sl.secretCache[prof.ID] = secretValue
	}
	found := false
	for i := range sl.profiles {
		if sl.profiles[i].ID == prof.ID {
			if prof.MaskedPreview == "" {
				prof.MaskedPreview = sl.profiles[i].MaskedPreview
			}
			sl.profiles[i] = prof
			found = true
			break
		}
	}
	if !found {
		sl.profiles = append(sl.profiles, prof)
	}
	if err := sl.saveLocked(); err != nil {
		return prof, err
	}
	return prof, nil
}

func (sl *savedLoginsStore) delete(id string) bool {
	tid := strings.TrimSpace(id)
	sl.mu.Lock()
	defer sl.mu.Unlock()
	sl.loadLocked()
	out := make([]savedLoginProfile, 0, len(sl.profiles))
	removed := false
	secKey := ""
	for _, p := range sl.profiles {
		if p.ID == tid {
			removed = true
			secKey = p.SecretKeyName
			continue
		}
		out = append(out, p)
	}
	if removed {
		sl.profiles = out
		delete(sl.secretCache, tid)
		_ = sl.saveLocked()
		if secKey != "" {
			_ = defaultSecretStore.delete(secKey)
		}
	}
	return removed
}

func (sl *savedLoginsStore) redactText(input string) string {
	if input == "" {
		return input
	}
	sl.mu.RLock()
	if len(sl.secretCache) == 0 {
		sl.mu.RUnlock()
		return input
	}
	secrets := make([]string, 0, len(sl.secretCache))
	for _, sec := range sl.secretCache {
		if len(sec) >= 6 {
			secrets = append(secrets, sec)
		}
	}
	sl.mu.RUnlock()
	if len(secrets) == 0 {
		return input
	}
	out := input
	const mask = "[REDACTED:SAVED_LOGIN]"
	for _, sec := range secrets {
		if strings.Contains(out, sec) {
			out = strings.ReplaceAll(out, sec, mask)
		}
		if escaped := url.QueryEscape(sec); escaped != sec && strings.Contains(out, escaped) {
			out = strings.ReplaceAll(out, escaped, mask)
		}
		if b64 := base64.StdEncoding.EncodeToString([]byte(sec)); len(b64) >= 8 && strings.Contains(out, b64) {
			out = strings.ReplaceAll(out, b64, mask)
		}
	}
	return out
}

func normalizeOrigin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if scheme == "" || host == "" {
		return "", fmt.Errorf("invalid origin URL: %s", raw)
	}
	port := u.Port()
	if port != "" {
		if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
			port = ""
		}
	}
	if port != "" {
		return scheme + "://" + host + ":" + port, nil
	}
	return scheme + "://" + host, nil
}

func isOriginAllowedForLogin(p savedLoginProfile, rawURL string) error {
	targetOrigin, err := normalizeOrigin(rawURL)
	if err != nil {
		return fmt.Errorf("invalid target URL: %w", err)
	}
	for _, allowed := range p.AllowedOrigins {
		normAllowed, aerr := normalizeOrigin(allowed)
		if aerr != nil {
			continue
		}
		if targetOrigin == normAllowed {
			return nil
		}
	}
	return fmt.Errorf("origin %s is not allowed for saved login %q", targetOrigin, p.Label)
}

func authenticatedFetchToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "authenticated_fetch",
			"description": "Perform an HTTP request using an encrypted, origin-locked Saved Login profile. Credentials are injected strictly in runtime memory and automatically redacted from responses so the secret never leaks to the LLM.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"login_id": map[string]any{"type": "string", "description": "ID of the Saved Login profile"},
					"url":      map[string]any{"type": "string", "description": "Target URL (must match the profile's allowedOrigins)"},
					"method":   map[string]any{"type": "string", "enum": []string{"GET", "POST", "PUT", "PATCH", "DELETE"}},
					"body":     map[string]any{"type": "string", "description": "Optional JSON/text request body"},
				},
				"required": []string{"login_id", "url"},
			},
		},
	}
}

func executeAuthenticatedFetch(ctx context.Context, client *http.Client, loginID, rawURL, method, reqBody string) (string, error) {
	if err := validateBrowserTargetURL(rawURL); err != nil {
		return "", err
	}
	prof, secret, ok := defaultSavedLogins.get(loginID)
	if !ok {
		return "", fmt.Errorf("saved login profile not found: %s", loginID)
	}
	if secret == "" {
		return "", fmt.Errorf("saved login secret is unavailable in vault")
	}
	if err := isOriginAllowedForLogin(prof, rawURL); err != nil {
		return "", err
	}
	m := strings.ToUpper(strings.TrimSpace(method))
	if m == "" {
		m = http.MethodGet
	}
	var bodyReader io.Reader
	if reqBody != "" {
		bodyReader = bytes.NewBufferString(reqBody)
	}
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, m, rawURL, bodyReader)
	if err != nil {
		return "", err
	}
	switch prof.AuthType {
	case "bearer":
		req.Header.Set("Authorization", "Bearer "+secret)
	case "cookie":
		req.Header.Set("Cookie", secret)
	case "basic":
		req.SetBasicAuth(prof.Username, secret)
	case "header":
		hName := strings.TrimSpace(prof.HeaderName)
		if hName == "" {
			hName = "X-API-Key"
		}
		req.Header.Set(hName, secret)
	}
	if reqBody != "" && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	result := fmt.Sprintf("HTTP %d %s\n%s", resp.StatusCode, resp.Status, string(rawResp))
	return defaultSavedLogins.redactText(result), nil
}

func (s *Server) handleAgentSavedLogins(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		list := defaultSavedLogins.list()
		if list == nil {
			list = []savedLoginProfile{}
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "logins": list})
	case http.MethodPost:
		var body struct {
			ID             string   `json:"id"`
			Label          string   `json:"label"`
			AllowedOrigins []string `json:"allowedOrigins"`
			AuthType       string   `json:"authType"`
			HeaderName     string   `json:"headerName"`
			Username       string   `json:"username"`
			Secret         string   `json:"secret"`
		}
		if err := readJSONBody(r, &body); err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
			return
		}
		saved, err := defaultSavedLogins.upsert(savedLoginProfile{
			ID:             body.ID,
			Label:          body.Label,
			AllowedOrigins: body.AllowedOrigins,
			AuthType:       body.AuthType,
			HeaderName:     body.HeaderName,
			Username:       body.Username,
		}, body.Secret)
		if err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "login": saved})
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing id"})
			return
		}
		ok := defaultSavedLogins.delete(id)
		sendJSON(w, http.StatusOK, map[string]any{"ok": ok})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func (s *Server) handleAgentSavedLoginsTestGuard(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		LoginID string `json:"loginId"`
		URL     string `json:"url"`
		Sample  string `json:"sample"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	prof, _, ok := defaultSavedLogins.get(body.LoginID)
	if !ok {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Saved login not found"})
		return
	}
	originErr := isOriginAllowedForLogin(prof, body.URL)
	redacted := defaultSavedLogins.redactText(body.Sample)
	sendJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"originAllowed": originErr == nil,
		"originError":   func() string { if originErr != nil { return originErr.Error() }; return "" }(),
		"redacted":      redacted,
	})
}
