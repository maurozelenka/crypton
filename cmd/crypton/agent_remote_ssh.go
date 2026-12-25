package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	reSafeSSHHost = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)
	reSafeSSHUser = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)
)

type remoteHostSpec struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Host        string `json:"host"`
	User        string `json:"user"`
	Port        int    `json:"port"`
	IdentityKey string `json:"identityKey,omitempty"`
	RemoteWork  string `json:"remoteWorkspace,omitempty"`
	RemotePort  int    `json:"remotePort,omitempty"` // e.g. 11434 for remote Ollama / vLLM
	LocalPort   int    `json:"localPort,omitempty"`
	CreatedAt   string `json:"createdAt"`
}

type remoteHostProbeResult struct {
	HostID   string `json:"hostId"`
	OK       bool   `json:"ok"`
	GPUs     string `json:"gpus,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
	Latency  int64  `json:"latencyMs"`
	Error    string `json:"error,omitempty"`
}

func remoteSSHExecToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "remote_ssh_exec",
			"description": "Execute a non-interactive SSH command on a saved remote Linux/GPU host registered in Crypton (uses BatchMode=yes).",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"host_id": map[string]any{"type": "string", "description": "ID of a registered remote host."},
					"command": map[string]any{"type": "string", "description": "Shell command to run remotely."},
				},
				"required": []string{"host_id", "command"},
			},
		},
	}
}

func validateRemoteHostSpec(h remoteHostSpec) error {
	host := strings.TrimSpace(h.Host)
	user := strings.TrimSpace(h.User)
	if host == "" || !reSafeSSHHost.MatchString(host) || strings.HasPrefix(host, "-") {
		return fmt.Errorf("invalid SSH host: %q", h.Host)
	}
	if user == "" || !reSafeSSHUser.MatchString(user) || strings.HasPrefix(user, "-") {
		return fmt.Errorf("invalid SSH user: %q", h.User)
	}
	port := h.Port
	if port == 0 {
		port = 22
	}
	if port < 1 || port > 65535 {
		return fmt.Errorf("invalid SSH port: %d", h.Port)
	}
	if h.IdentityKey != "" && strings.ContainsAny(h.IdentityKey, "\r\n\x00") {
		return fmt.Errorf("invalid identity key path")
	}
	return nil
}

type remoteHostStore struct {
	mu      sync.Mutex
	path    string
	loaded  bool
	hosts   []remoteHostSpec
	tunnels map[string]*exec.Cmd
}

var defaultRemoteHosts = &remoteHostStore{
	tunnels: make(map[string]*exec.Cmd),
}

func (rs *remoteHostStore) filePath() string {
	if rs.path != "" {
		return rs.path
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		return ""
	}
	return filepath.Join(cfgDir, "crypton", "remote_hosts.json")
}

func (rs *remoteHostStore) loadLocked() {
	if rs.loaded {
		return
	}
	rs.loaded = true
	p := rs.filePath()
	if p == "" {
		return
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var saved []remoteHostSpec
	if json.Unmarshal(raw, &saved) == nil {
		rs.hosts = saved
	}
}

func (rs *remoteHostStore) saveLocked() {
	p := rs.filePath()
	if p == "" {
		return
	}
	data, err := json.MarshalIndent(rs.hosts, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	_ = atomicWriteJSONDurable(p, data)
}

func (rs *remoteHostStore) list() []remoteHostSpec {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.loadLocked()
	cp := make([]remoteHostSpec, len(rs.hosts))
	copy(cp, rs.hosts)
	return cp
}

func (rs *remoteHostStore) get(id string) (remoteHostSpec, bool) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.loadLocked()
	for _, h := range rs.hosts {
		if h.ID == id {
			return h, true
		}
	}
	return remoteHostSpec{}, false
}

func (rs *remoteHostStore) upsert(h remoteHostSpec) (remoteHostSpec, error) {
	if err := validateRemoteHostSpec(h); err != nil {
		return remoteHostSpec{}, err
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.loadLocked()
	now := time.Now().UTC()
	if strings.TrimSpace(h.ID) == "" {
		h.ID = fmt.Sprintf("ssh-%d", now.UnixNano()/1e6)
	}
	if strings.TrimSpace(h.Label) == "" {
		h.Label = fmt.Sprintf("%s@%s", h.User, h.Host)
	}
	if h.Port == 0 {
		h.Port = 22
	}
	if h.CreatedAt == "" {
		h.CreatedAt = now.Format(time.RFC3339)
	}
	found := false
	for i := range rs.hosts {
		if rs.hosts[i].ID == h.ID {
			rs.hosts[i] = h
			found = true
			break
		}
	}
	if !found {
		rs.hosts = append([]remoteHostSpec{h}, rs.hosts...)
	}
	rs.saveLocked()
	return h, nil
}

func (rs *remoteHostStore) delete(id string) bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.loadLocked()
	_ = rs.stopTunnelLocked(id)
	for i := range rs.hosts {
		if rs.hosts[i].ID == id {
			rs.hosts = append(rs.hosts[:i], rs.hosts[i+1:]...)
			rs.saveLocked()
			return true
		}
	}
	return false
}

func (rs *remoteHostStore) activeTunnelIDs() []string {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	out := make([]string, 0, len(rs.tunnels))
	for id, cmd := range rs.tunnels {
		if cmd != nil && cmd.Process != nil {
			out = append(out, id)
		}
	}
	return out
}

func (rs *remoteHostStore) startTunnel(hostID string, localPort, remotePort int) error {
	h, ok := rs.get(hostID)
	if !ok {
		return fmt.Errorf("remote host not found: %s", hostID)
	}
	if localPort == 0 {
		localPort = h.LocalPort
	}
	if remotePort == 0 {
		remotePort = h.RemotePort
	}
	if localPort < 1 || localPort > 65535 || remotePort < 1 || remotePort > 65535 {
		return fmt.Errorf("invalid tunnel ports (local=%d, remote=%d)", localPort, remotePort)
	}
	sshBin, err := exec.LookPath("ssh")
	if err != nil {
		return fmt.Errorf("ssh client not found in PATH")
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	_ = rs.stopTunnelLocked(hostID)
	args := []string{
		"-N",
		"-o", "BatchMode=yes",
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "ServerAliveInterval=30",
		"-p", strconv.Itoa(h.Port),
		"-L", fmt.Sprintf("127.0.0.1:%d:127.0.0.1:%d", localPort, remotePort),
	}
	if h.IdentityKey != "" {
		args = append(args, "-i", h.IdentityKey)
	}
	args = append(args, fmt.Sprintf("%s@%s", h.User, h.Host))
	cmd := exec.Command(sshBin, args...)
	hideCmdWindow(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	rs.tunnels[hostID] = cmd
	go func(id string, c *exec.Cmd) {
		_ = c.Wait()
		rs.mu.Lock()
		if rs.tunnels[id] == c {
			delete(rs.tunnels, id)
		}
		rs.mu.Unlock()
	}(hostID, cmd)
	return nil
}

func (rs *remoteHostStore) stopTunnelLocked(hostID string) bool {
	cmd, ok := rs.tunnels[hostID]
	if !ok {
		return false
	}
	delete(rs.tunnels, hostID)
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	return true
}

func (rs *remoteHostStore) stopTunnel(hostID string) bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.stopTunnelLocked(hostID)
}

func runRemoteSSHCommand(ctx context.Context, h remoteHostSpec, command string) (string, error) {
	if err := validateRemoteHostSpec(h); err != nil {
		return "", err
	}
	if strings.TrimSpace(command) == "" {
		return "", fmt.Errorf("empty remote command")
	}
	sshBin, err := exec.LookPath("ssh")
	if err != nil {
		return "", fmt.Errorf("ssh client not found in PATH")
	}
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	args := []string{
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=8",
		"-o", "StrictHostKeyChecking=accept-new",
		"-p", strconv.Itoa(h.Port),
	}
	if h.IdentityKey != "" {
		args = append(args, "-i", h.IdentityKey)
	}
	args = append(args, fmt.Sprintf("%s@%s", h.User, h.Host), command)
	cmd := exec.CommandContext(c, sshBin, args...)
	hideCmdWindow(cmd)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if rerr := cmd.Run(); rerr != nil {
		return "", fmt.Errorf("ssh failed: %s (%w)", strings.TrimSpace(errBuf.String()), rerr)
	}
	return strings.TrimSpace(out.String()), nil
}

func probeRemoteHostGPU(ctx context.Context, h remoteHostSpec) remoteHostProbeResult {
	started := time.Now()
	res := remoteHostProbeResult{HostID: h.ID}
	out, err := runRemoteSSHCommand(ctx, h, "nvidia-smi --query-gpu=name,memory.total,memory.used,utilization.gpu --format=csv,noheader")
	res.Latency = time.Since(started).Milliseconds()
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.OK = true
	res.GPUs = out
	if h.RemotePort > 0 {
		res.Endpoint = fmt.Sprintf("http://127.0.0.1:%d", h.RemotePort)
	}
	return res
}

func (s *Server) handleRemoteHosts(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		sendJSON(w, http.StatusOK, map[string]any{
			"hosts":         defaultRemoteHosts.list(),
			"activeTunnels": defaultRemoteHosts.activeTunnelIDs(),
		})
	case http.MethodPost:
		var spec remoteHostSpec
		if err := readJSONBody(r, &spec); err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
			return
		}
		saved, err := defaultRemoteHosts.upsert(spec)
		if err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "host": saved})
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing id"})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": defaultRemoteHosts.delete(id)})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func (s *Server) handleRemoteExec(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		HostID  string `json:"hostId"`
		Command string `json:"command"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	h, ok := defaultRemoteHosts.get(body.HostID)
	if !ok {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Remote host not found"})
		return
	}
	out, err := runRemoteSSHCommand(r.Context(), h, body.Command)
	if err != nil {
		sendJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "output": out})
}

func (s *Server) handleRemoteProbe(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		HostID string `json:"hostId"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	h, ok := defaultRemoteHosts.get(body.HostID)
	if !ok {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Remote host not found"})
		return
	}
	sendJSON(w, http.StatusOK, probeRemoteHostGPU(r.Context(), h))
}

func (s *Server) handleRemoteTunnelStart(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		HostID     string `json:"hostId"`
		LocalPort  int    `json:"localPort"`
		RemotePort int    `json:"remotePort"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	if err := defaultRemoteHosts.startTunnel(body.HostID, body.LocalPort, body.RemotePort); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "hostId": body.HostID})
}

func remoteWorkspaceToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "remote_workspace",
			"description": "List, read, write, or diff files inside a saved remote SSH workspace without manual shell quoting.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"host_id": map[string]any{"type": "string"},
					"action":  map[string]any{"type": "string", "enum": []string{"list", "read", "write", "diff"}},
					"path":    map[string]any{"type": "string", "description": "Relative path inside remoteWorkspace."},
					"content": map[string]any{"type": "string", "description": "File contents for write action."},
				},
				"required": []string{"host_id", "action"},
			},
		},
	}
}

var reSafeRemoteRel = regexp.MustCompile(`^[a-zA-Z0-9._/\-]+$`)

func validateRemoteRelPath(rel string) error {
	clean := strings.TrimSpace(rel)
	if clean == "" {
		return nil
	}
	if strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "\\") || strings.Contains(clean, "..") || strings.ContainsAny(clean, "\x00\r\n") || !reSafeRemoteRel.MatchString(clean) {
		return fmt.Errorf("invalid remote relative path: %q", rel)
	}
	return nil
}

func validateRemoteRootPath(root string) error {
	clean := strings.TrimSpace(root)
	if clean == "" {
		return fmt.Errorf("remoteWorkspace is not configured on this host")
	}
	if strings.ContainsAny(clean, "\x00\r\n;&|`$()") {
		return fmt.Errorf("unsafe characters in remoteWorkspace: %q", root)
	}
	return nil
}

func runRemoteSSHCommandWithStdin(ctx context.Context, h remoteHostSpec, command, stdinData string) (string, error) {
	if err := validateRemoteHostSpec(h); err != nil {
		return "", err
	}
	sshBin, err := exec.LookPath("ssh")
	if err != nil {
		return "", fmt.Errorf("ssh client not found in PATH")
	}
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	args := []string{
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=8",
		"-o", "StrictHostKeyChecking=accept-new",
		"-p", strconv.Itoa(h.Port),
	}
	if h.IdentityKey != "" {
		args = append(args, "-i", h.IdentityKey)
	}
	args = append(args, fmt.Sprintf("%s@%s", h.User, h.Host), command)
	cmd := exec.CommandContext(c, sshBin, args...)
	hideCmdWindow(cmd)
	if stdinData != "" {
		cmd.Stdin = strings.NewReader(stdinData)
	}
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if rerr := cmd.Run(); rerr != nil {
		return "", fmt.Errorf("ssh failed: %s (%w)", strings.TrimSpace(errBuf.String()), rerr)
	}
	return out.String(), nil
}

func buildRemoteWorkspaceCommand(root, action, rel string) (string, error) {
	if err := validateRemoteRootPath(root); err != nil {
		return "", err
	}
	if err := validateRemoteRelPath(rel); err != nil {
		return "", err
	}
	target := root
	if strings.TrimSpace(rel) != "" {
		target = strings.TrimRight(root, "/") + "/" + strings.TrimSpace(rel)
	}
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "list":
		return fmt.Sprintf("find '%s' -maxdepth 3 -not -path '*/.git/*' -not -path '*/node_modules/*' | head -n 200", target), nil
	case "read":
		if strings.TrimSpace(rel) == "" {
			return "", fmt.Errorf("missing path for read")
		}
		return fmt.Sprintf("cat '%s'", target), nil
	case "write":
		if strings.TrimSpace(rel) == "" {
			return "", fmt.Errorf("missing path for write")
		}
		return fmt.Sprintf("mkdir -p \"$(dirname '%s')\" && base64 -d > '%s'", target, target), nil
	case "diff":
		return fmt.Sprintf("git -C '%s' diff", root), nil
	default:
		return "", fmt.Errorf("unsupported remote workspace action: %s", action)
	}
}

func executeRemoteWorkspaceAction(ctx context.Context, h remoteHostSpec, action, rel, content string) (string, error) {
	cmd, err := buildRemoteWorkspaceCommand(h.RemoteWork, action, rel)
	if err != nil {
		return "", err
	}
	if strings.EqualFold(action, "write") {
		encoded := base64.StdEncoding.EncodeToString([]byte(content))
		if _, err := runRemoteSSHCommandWithStdin(ctx, h, cmd, encoded); err != nil {
			return "", err
		}
		return fmt.Sprintf("Wrote %d bytes to %s", len(content), rel), nil
	}
	return runRemoteSSHCommand(ctx, h, cmd)
}

func (s *Server) handleRemoteWorkspace(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		HostID  string `json:"hostId"`
		Action  string `json:"action"`
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	h, ok := defaultRemoteHosts.get(body.HostID)
	if !ok {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Remote host not found"})
		return
	}
	out, err := executeRemoteWorkspaceAction(r.Context(), h, body.Action, body.Path, body.Content)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "output": out})
}

func (s *Server) handleRemoteTunnelStop(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		HostID string `json:"hostId"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": defaultRemoteHosts.stopTunnel(body.HostID)})
}
