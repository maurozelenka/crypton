package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type sandboxConfig struct {
	Mode           string `json:"mode"` // local | docker | ssh | e2b
	DockerImage    string `json:"dockerImage,omitempty"`
	DockerNetwork  string `json:"dockerNetwork,omitempty"` // none | bridge
	DockerMemoryMB int    `json:"dockerMemoryMb,omitempty"`
	SSHHostID      string `json:"sshHostId,omitempty"`
	E2BTemplate    string `json:"e2bTemplate,omitempty"`
}

type sandboxHealthResult struct {
	Mode      string `json:"mode"`
	Healthy   bool   `json:"healthy"`
	Detail    string `json:"detail"`
	DockerOK  bool   `json:"dockerOk"`
	SSHOK     bool   `json:"sshOk"`
	E2BKeySet bool   `json:"e2bKeySet"`
}

type sandboxConfigStore struct {
	mu      sync.Mutex
	global  sandboxConfig
	perRepo map[string]sandboxConfig
}

var defaultSandboxConfigs = &sandboxConfigStore{
	global: sandboxConfig{
		Mode:           "local",
		DockerImage:    "alpine:3.20",
		DockerNetwork:  "none",
		DockerMemoryMB: 512,
		E2BTemplate:    "base",
	},
	perRepo: make(map[string]sandboxConfig),
}

func normalizeSandboxConfig(cfg sandboxConfig) sandboxConfig {
	switch strings.ToLower(strings.TrimSpace(cfg.Mode)) {
	case "docker", "ssh", "e2b":
		cfg.Mode = strings.ToLower(strings.TrimSpace(cfg.Mode))
	default:
		cfg.Mode = "local"
	}
	if strings.TrimSpace(cfg.DockerImage) == "" {
		cfg.DockerImage = "alpine:3.20"
	}
	if strings.ToLower(strings.TrimSpace(cfg.DockerNetwork)) == "bridge" {
		cfg.DockerNetwork = "bridge"
	} else {
		cfg.DockerNetwork = "none"
	}
	if cfg.DockerMemoryMB <= 0 {
		cfg.DockerMemoryMB = 512
	}
	if cfg.DockerMemoryMB > 8192 {
		cfg.DockerMemoryMB = 8192
	}
	if strings.TrimSpace(cfg.E2BTemplate) == "" {
		cfg.E2BTemplate = "base"
	}
	return cfg
}

func sandboxConfigFilePath(workspace string) string {
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		return ""
	}
	return filepath.Join(ws, ".crypton", "sandbox.json")
}

func loadWorkspaceSandboxConfig(workspace string) sandboxConfig {
	ws := strings.TrimSpace(workspace)
	if ws != "" {
		p := sandboxConfigFilePath(ws)
		if raw, _, err := readJSONWithBackupFallback(p); err == nil {
			var cfg sandboxConfig
			if json.Unmarshal(raw, &cfg) == nil {
				return normalizeSandboxConfig(cfg)
			}
		}
		defaultSandboxConfigs.mu.Lock()
		if cfg, ok := defaultSandboxConfigs.perRepo[ws]; ok {
			defaultSandboxConfigs.mu.Unlock()
			return normalizeSandboxConfig(cfg)
		}
		defaultSandboxConfigs.mu.Unlock()
	}
	defaultSandboxConfigs.mu.Lock()
	defer defaultSandboxConfigs.mu.Unlock()
	return normalizeSandboxConfig(defaultSandboxConfigs.global)
}

func saveWorkspaceSandboxConfig(workspace string, cfg sandboxConfig) (sandboxConfig, error) {
	cfg = normalizeSandboxConfig(cfg)
	ws := strings.TrimSpace(workspace)
	defaultSandboxConfigs.mu.Lock()
	if ws == "" {
		defaultSandboxConfigs.global = cfg
	} else {
		defaultSandboxConfigs.perRepo[ws] = cfg
	}
	defaultSandboxConfigs.mu.Unlock()

	if ws != "" {
		p := sandboxConfigFilePath(ws)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return cfg, err
		}
		data, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return cfg, err
		}
		if err := atomicWriteJSONDurable(p, data); err != nil {
			return cfg, err
		}
	}
	return cfg, nil
}

func getE2BAPIKey() string {
	if v := strings.TrimSpace(os.Getenv("E2B_API_KEY")); v != "" {
		return v
	}
	if v, err := defaultSecretStore.get("E2B_API_KEY"); err == nil && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return ""
}

func checkSandboxHealth(ctx context.Context, cfg sandboxConfig) sandboxHealthResult {
	cfg = normalizeSandboxConfig(cfg)
	res := sandboxHealthResult{
		Mode:      cfg.Mode,
		E2BKeySet: getE2BAPIKey() != "",
	}
	if cfg.SSHHostID != "" {
		if _, ok := defaultRemoteHosts.get(cfg.SSHHostID); ok {
			res.SSHOK = true
		}
	}
	if dockerPath, err := exec.LookPath("docker"); err == nil && dockerPath != "" {
		dCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		cmd := exec.CommandContext(dCtx, dockerPath, "version", "--format", "{{.Server.Version}}")
		hideCmdWindow(cmd)
		if out, derr := cmd.Output(); derr == nil && strings.TrimSpace(string(out)) != "" {
			res.DockerOK = true
		}
		cancel()
	}

	switch cfg.Mode {
	case "local":
		res.Healthy = true
		res.Detail = "Local execution ready"
	case "docker":
		res.Healthy = res.DockerOK
		if res.DockerOK {
			res.Detail = "Docker daemon reachable (" + cfg.DockerImage + ", network=" + cfg.DockerNetwork + ")"
		} else {
			res.Detail = "Docker daemon not reachable"
		}
	case "ssh":
		res.Healthy = res.SSHOK
		if res.SSHOK {
			res.Detail = "SSH host configured: " + cfg.SSHHostID
		} else {
			res.Detail = "Configured SSH host not found"
		}
	case "e2b":
		res.Healthy = res.E2BKeySet
		if res.E2BKeySet {
			res.Detail = "E2B API key configured (template=" + cfg.E2BTemplate + ")"
		} else {
			res.Detail = "E2B_API_KEY not set in environment or Secret Vault"
		}
	}
	return res
}

func executeInSandbox(ctx context.Context, workspace string, cfg sandboxConfig, command string, onChunk func(string)) (string, string) {
	cfg = normalizeSandboxConfig(cfg)
	switch cfg.Mode {
	case "local":
		return runLiveCommand(ctx, workspace, command, onChunk)
	case "docker":
		dockerPath, err := exec.LookPath("docker")
		if err != nil {
			return "Error: docker binary not found on PATH.", "Exit 1"
		}
		absWS := strings.TrimSpace(workspace)
		if absWS == "" {
			return "Error: workspace path required for docker sandbox.", "Exit 1"
		}
		dCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
		defer cancel()
		args := []string{
			"run", "--rm",
			"--memory=" + strconv.Itoa(cfg.DockerMemoryMB) + "m",
			"--cpus=1",
			"--network=" + cfg.DockerNetwork,
			"-v", absWS + ":/workspace",
			"-w", "/workspace",
			cfg.DockerImage,
			"sh", "-lc", command,
		}
		cmd := exec.CommandContext(dCtx, dockerPath, args...)
		hideCmdWindow(cmd)
		out, cerr := cmd.CombinedOutput()
		text := string(out)
		if onChunk != nil && text != "" {
			onChunk(text)
		}
		if cerr != nil {
			code := 1
			if ee, ok := cerr.(*exec.ExitError); ok {
				code = ee.ExitCode()
			}
			return text + "\n" + cerr.Error(), fmt.Sprintf("Exit %d", code)
		}
		return text, "Exit 0"
	case "ssh":
		h, ok := defaultRemoteHosts.get(cfg.SSHHostID)
		if !ok {
			return "Error: configured SSH host not found: " + cfg.SSHHostID, "Exit 1"
		}
		out, serr := runRemoteSSHCommand(ctx, h, command)
		if onChunk != nil && out != "" {
			onChunk(out)
		}
		if serr != nil {
			return "Error: " + serr.Error() + "\n" + out, "Exit 1"
		}
		return out, "Exit 0"
	case "e2b":
		apiKey := getE2BAPIKey()
		if apiKey == "" {
			return "Error: E2B_API_KEY not configured in environment or Encrypted Secret Vault.", "Exit 1"
		}
		payload, _ := json.Marshal(map[string]any{
			"templateID": cfg.E2BTemplate,
			"timeout":    120,
			"metadata":   map[string]string{"source": "crypton"},
		})
		eCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(eCtx, http.MethodPost, "https://api.e2b.dev/sandboxes", bytes.NewReader(payload))
		if err != nil {
			return "Error: " + err.Error(), "Exit 1"
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-API-Key", apiKey)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "Error reaching E2B API: " + err.Error(), "Exit 1"
		}
		defer resp.Body.Close()
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Sprintf("Error: E2B returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(bodyBytes))), "Exit 1"
		}
		return fmt.Sprintf("E2B sandbox provisioned (HTTP %d): %s\n(Note: remote command execution channel requires active E2B daemon relay.)", resp.StatusCode, strings.TrimSpace(string(bodyBytes))), "Exit 0"
	default:
		return runLiveCommand(ctx, workspace, command, onChunk)
	}
}

func (s *Server) handleAgentSandboxConfig(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "config": loadWorkspaceSandboxConfig(ws)})
	case http.MethodPost:
		var body struct {
			Workspace string        `json:"workspace"`
			Config    sandboxConfig `json:"config"`
		}
		if err := readJSONBody(r, &body); err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
			return
		}
		saved, err := saveWorkspaceSandboxConfig(body.Workspace, body.Config)
		if err != nil {
			sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "config": saved})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func (s *Server) handleAgentSandboxHealth(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	cfg := loadWorkspaceSandboxConfig(ws)
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "health": checkSandboxHealth(r.Context(), cfg)})
}

func (s *Server) handleAgentSandboxExec(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Workspace string `json:"workspace"`
		Command   string `json:"command"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Command) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing command"})
		return
	}
	cfg := loadWorkspaceSandboxConfig(body.Workspace)
	out, summary := executeInSandbox(r.Context(), body.Workspace, cfg, body.Command, nil)
	sendJSON(w, http.StatusOK, map[string]any{
		"ok":      summary == "Exit 0",
		"mode":    cfg.Mode,
		"summary": summary,
		"output":  defaultSavedLogins.redactText(out),
	})
}
