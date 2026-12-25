package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type secretMeta struct {
	Name      string `json:"name"`
	Preview   string `json:"preview"`
	Backend   string `json:"backend"`
	UpdatedAt string `json:"updatedAt"`
}

type secretDiskEntry struct {
	CipherB64 string `json:"cipherB64"`
	Backend   string `json:"backend"`
	UpdatedAt string `json:"updatedAt"`
}

type osSecretStore struct {
	mu      sync.Mutex
	path    string
	loaded  bool
	entries map[string]secretDiskEntry
}

var defaultSecretStore = &osSecretStore{
	entries: make(map[string]secretDiskEntry),
}

func (ss *osSecretStore) filePath() string {
	if ss.path != "" {
		return ss.path
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		return ""
	}
	return filepath.Join(cfgDir, "Crypton", "secrets.dpapi.json")
}

func (ss *osSecretStore) loadLocked() {
	if ss.loaded {
		return
	}
	ss.loaded = true
	p := ss.filePath()
	if p == "" {
		return
	}
	raw, _, err := readJSONWithBackupFallback(p)
	if err != nil {
		return
	}
	var saved map[string]secretDiskEntry
	if json.Unmarshal(raw, &saved) == nil && saved != nil {
		ss.entries = saved
	}
}

func (ss *osSecretStore) saveLocked() error {
	p := ss.filePath()
	if p == "" {
		return fmt.Errorf("secret store path unavailable")
	}
	data, err := json.MarshalIndent(ss.entries, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return atomicWriteJSONDurable(p, data)
}

func maskSecretValue(v string) string {
	v = strings.TrimSpace(v)
	if len(v) <= 6 {
		return "••••••"
	}
	return v[:3] + "••••" + v[len(v)-2:]
}

func (ss *osSecretStore) set(name, value string) error {
	k := strings.TrimSpace(name)
	if k == "" || value == "" {
		return fmt.Errorf("secret name and value required")
	}
	ct, err := platformEncryptSecret([]byte(value))
	if err != nil {
		return err
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	ss.loadLocked()
	ss.entries[k] = secretDiskEntry{
		CipherB64: base64.StdEncoding.EncodeToString(ct),
		Backend:   platformSecretBackend(),
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	return ss.saveLocked()
}

func (ss *osSecretStore) get(name string) (string, error) {
	k := strings.TrimSpace(name)
	ss.mu.Lock()
	ss.loadLocked()
	ent, ok := ss.entries[k]
	ss.mu.Unlock()
	if !ok {
		return "", fmt.Errorf("secret %q not found", k)
	}
	ct, err := base64.StdEncoding.DecodeString(ent.CipherB64)
	if err != nil {
		return "", err
	}
	pt, err := platformDecryptSecret(ct)
	if err != nil {
		return "", err
	}
	return string(pt), nil
}

func (ss *osSecretStore) delete(name string) bool {
	k := strings.TrimSpace(name)
	ss.mu.Lock()
	defer ss.mu.Unlock()
	ss.loadLocked()
	if _, ok := ss.entries[k]; !ok {
		return false
	}
	delete(ss.entries, k)
	_ = ss.saveLocked()
	return true
}

func (ss *osSecretStore) listMeta() []secretMeta {
	ss.mu.Lock()
	ss.loadLocked()
	names := make([]string, 0, len(ss.entries))
	for k := range ss.entries {
		names = append(names, k)
	}
	sort.Strings(names)
	copyMap := make(map[string]secretDiskEntry, len(ss.entries))
	for k, v := range ss.entries {
		copyMap[k] = v
	}
	ss.mu.Unlock()

	out := make([]secretMeta, 0, len(names))
	for _, k := range names {
		ent := copyMap[k]
		preview := "••••••"
		if ct, err := base64.StdEncoding.DecodeString(ent.CipherB64); err == nil {
			if pt, err2 := platformDecryptSecret(ct); err2 == nil {
				preview = maskSecretValue(string(pt))
			}
		}
		out = append(out, secretMeta{
			Name:      k,
			Preview:   preview,
			Backend:   ent.Backend,
			UpdatedAt: ent.UpdatedAt,
		})
	}
	return out
}

// resolveSecretRef resolves literal secret store keys, "secret:<name>", or 1Password "op://..." refs.
func resolveSecretRef(ctx context.Context, ref string) (string, error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return "", nil
	}
	if strings.HasPrefix(trimmed, "secret:") {
		return defaultSecretStore.get(strings.TrimPrefix(trimmed, "secret:"))
	}
	if strings.HasPrefix(trimmed, "op://") {
		c, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		cmd := exec.CommandContext(c, "op", "read", trimmed)
		hideCmdWindow(cmd)
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("1Password CLI lookup failed: %w", err)
		}
		return strings.TrimSpace(string(out)), nil
	}
	return trimmed, nil
}

func (s *Server) handleSecrets(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		sendJSON(w, http.StatusOK, map[string]any{
			"backend": platformSecretBackend(),
			"secrets": defaultSecretStore.listMeta(),
		})
	case http.MethodPost:
		var body struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		}
		if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Name) == "" || body.Value == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing name or value"})
			return
		}
		if err := defaultSecretStore.set(body.Name, body.Value); err != nil {
			sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "name": strings.TrimSpace(body.Name), "backend": platformSecretBackend()})
	case http.MethodDelete:
		name := strings.TrimSpace(r.URL.Query().Get("name"))
		if name == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing name"})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": defaultSecretStore.delete(name)})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}
