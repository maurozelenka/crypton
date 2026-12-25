package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type mcpGatewayServer struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Transport  string            `json:"transport"` // stdio | http
	Command    string            `json:"command,omitempty"`
	Args       []string          `json:"args,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	URL        string            `json:"url,omitempty"`
	AuthSecret string            `json:"authSecret,omitempty"` // secret:<name> or op://...
	ToolPolicy string            `json:"toolPolicy,omitempty"` // allow | ask | deny
	Enabled    bool              `json:"enabled"`
}

type mcpGatewayToolInfo struct {
	ServerID    string         `json:"serverId"`
	ServerName  string         `json:"serverName"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Policy      string         `json:"policy"`
	UIResource  string         `json:"uiResource,omitempty"`
}

type mcpGateway struct {
	mu      sync.Mutex
	path    string
	loaded  bool
	servers []mcpGatewayServer
	tools   map[string][]mcpGatewayToolInfo
	oauth   map[string]string // state -> code_verifier
}

var defaultMCPGateway = &mcpGateway{
	tools: make(map[string][]mcpGatewayToolInfo),
	oauth: make(map[string]string),
}

func (g *mcpGateway) filePath() string {
	if g.path != "" {
		return g.path
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		return ""
	}
	return filepath.Join(cfgDir, "Crypton", "mcp_servers.json")
}

func (g *mcpGateway) loadLocked() {
	if g.loaded {
		return
	}
	g.loaded = true
	p := g.filePath()
	if p == "" {
		return
	}
	raw, _, err := readJSONWithBackupFallback(p)
	if err != nil {
		return
	}
	var saved []mcpGatewayServer
	if json.Unmarshal(raw, &saved) == nil {
		g.servers = saved
	}
}

func (g *mcpGateway) saveLocked() {
	p := g.filePath()
	if p == "" {
		return
	}
	if b, err := json.MarshalIndent(g.servers, "", "  "); err == nil {
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		_ = atomicWriteJSONDurable(p, b)
	}
}

func (g *mcpGateway) listServers() []mcpGatewayServer {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.loadLocked()
	cp := make([]mcpGatewayServer, len(g.servers))
	copy(cp, g.servers)
	return cp
}

func (g *mcpGateway) upsertServer(srv mcpGatewayServer) mcpGatewayServer {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.loadLocked()
	if strings.TrimSpace(srv.ID) == "" {
		srv.ID = fmt.Sprintf("mcp-%d", time.Now().UnixNano()/1e3)
	}
	if srv.Transport == "" {
		if strings.TrimSpace(srv.URL) != "" {
			srv.Transport = "http"
		} else {
			srv.Transport = "stdio"
		}
	}
	if srv.ToolPolicy == "" {
		srv.ToolPolicy = "ask"
	}
	for i := range g.servers {
		if g.servers[i].ID == srv.ID {
			g.servers[i] = srv
			g.saveLocked()
			return srv
		}
	}
	g.servers = append(g.servers, srv)
	g.saveLocked()
	return srv
}

func (g *mcpGateway) deleteServer(id string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.loadLocked()
	for i := range g.servers {
		if g.servers[i].ID == id {
			g.servers = append(g.servers[:i], g.servers[i+1:]...)
			delete(g.tools, id)
			g.saveLocked()
			return true
		}
	}
	return false
}

func (g *mcpGateway) getServer(id string) (mcpGatewayServer, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.loadLocked()
	for _, s := range g.servers {
		if s.ID == id {
			return s, true
		}
	}
	return mcpGatewayServer{}, false
}

func runStdioMCPRPC(ctx context.Context, srv mcpGatewayServer, method string, params map[string]any) (json.RawMessage, error) {
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(c, srv.Command, srv.Args...)
	hideCmdWindow(cmd)
	env := os.Environ()
	for k, v := range srv.Env {
		resolved, _ := resolveSecretRef(c, v)
		env = append(env, k+"="+resolved)
	}
	cmd.Env = env

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	writeMsg := func(msg map[string]any) error {
		b, _ := json.Marshal(msg)
		_, werr := stdin.Write(append(b, '\n'))
		return werr
	}
	reader := bufio.NewScanner(io.LimitReader(stdout, 4<<20))
	reader.Buffer(make([]byte, 4096), 2<<20)

	readReply := func(wantID int) (json.RawMessage, error) {
		for reader.Scan() {
			line := strings.TrimSpace(reader.Text())
			if line == "" {
				continue
			}
			var rep struct {
				ID     int             `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal([]byte(line), &rep) == nil && rep.ID == wantID {
				if rep.Error != nil {
					return nil, fmt.Errorf("MCP stdio error: %s", rep.Error.Message)
				}
				return rep.Result, nil
			}
		}
		if err := reader.Err(); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("stdio MCP closed before reply %d", wantID)
	}

	_ = writeMsg(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2024-11-05",
			"clientInfo":      map[string]string{"name": "crypton-gateway", "version": "1.0"},
			"capabilities":    map[string]any{},
		},
	})
	if _, err := readReply(1); err != nil {
		return nil, err
	}
	_ = writeMsg(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized", "params": map[string]any{}})

	if params == nil {
		params = map[string]any{}
	}
	if err := writeMsg(map[string]any{"jsonrpc": "2.0", "id": 2, "method": method, "params": params}); err != nil {
		return nil, err
	}
	return readReply(2)
}

func runHTTPMCPRPC(ctx context.Context, srv mcpGatewayServer, method string, params map[string]any) (json.RawMessage, error) {
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	token := ""
	if strings.TrimSpace(srv.AuthSecret) != "" {
		token, _ = resolveSecretRef(c, srv.AuthSecret)
	}
	payload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
		"params":  params,
	})
	req, err := http.NewRequestWithContext(c, http.MethodPost, srv.URL, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("MCP HTTP %d", resp.StatusCode)
	}
	var rep struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rep); err != nil {
		return nil, err
	}
	if rep.Error != nil {
		return nil, fmt.Errorf("MCP HTTP error: %s", rep.Error.Message)
	}
	return rep.Result, nil
}

func (g *mcpGateway) connect(ctx context.Context, serverID string) ([]mcpGatewayToolInfo, error) {
	srv, ok := g.getServer(serverID)
	if !ok {
		return nil, fmt.Errorf("MCP server %q not found", serverID)
	}
	var raw json.RawMessage
	var err error
	if srv.Transport == "stdio" {
		raw, err = runStdioMCPRPC(ctx, srv, "tools/list", map[string]any{})
	} else {
		raw, err = runHTTPMCPRPC(ctx, srv, "tools/list", map[string]any{})
	}
	if err != nil {
		return nil, err
	}
	var listRes struct {
		Tools []struct {
			Name        string         `json:"name"`
			Description string         `json:"description"`
			InputSchema map[string]any `json:"inputSchema"`
			Meta        map[string]any `json:"_meta"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &listRes); err != nil {
		return nil, err
	}
	infos := make([]mcpGatewayToolInfo, 0, len(listRes.Tools))
	for _, t := range listRes.Tools {
		uiRes := ""
		if t.Meta != nil {
			if u, ok := t.Meta["uiResource"].(string); ok && strings.HasPrefix(u, "ui://") {
				uiRes = u
			}
		}
		infos = append(infos, mcpGatewayToolInfo{
			ServerID:    srv.ID,
			ServerName:  srv.Name,
			Name:        t.Name,
			Description: t.Description,
			InputSchema: t.InputSchema,
			Policy:      srv.ToolPolicy,
			UIResource:  uiRes,
		})
	}
	g.mu.Lock()
	g.tools[srv.ID] = infos
	g.mu.Unlock()
	return infos, nil
}

func (g *mcpGateway) listConnectedTools() []mcpGatewayToolInfo {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.loadLocked()
	enabled := map[string]mcpGatewayServer{}
	for _, s := range g.servers {
		if s.Enabled && s.ToolPolicy != "deny" {
			enabled[s.ID] = s
		}
	}
	var out []mcpGatewayToolInfo
	for srvID, list := range g.tools {
		srv, ok := enabled[srvID]
		if !ok {
			continue
		}
		for _, t := range list {
			t.Policy = srv.ToolPolicy
			if t.Policy == "deny" {
				continue
			}
			out = append(out, t)
		}
	}
	return out
}

func (g *mcpGateway) callTool(ctx context.Context, serverID, toolName string, args map[string]any) (string, error) {
	srv, ok := g.getServer(serverID)
	if !ok {
		return "", fmt.Errorf("MCP server %q not found", serverID)
	}
	if srv.ToolPolicy == "deny" {
		return "", fmt.Errorf("tool policy denies calls to server %s", srv.Name)
	}
	params := map[string]any{"name": toolName, "arguments": args}
	var raw json.RawMessage
	var err error
	if srv.Transport == "stdio" {
		raw, err = runStdioMCPRPC(ctx, srv, "tools/call", params)
	} else {
		raw, err = runHTTPMCPRPC(ctx, srv, "tools/call", params)
	}
	if err != nil {
		return "", err
	}
	return headTailTrim(string(raw), 4000, 4000), nil
}

func (g *mcpGateway) startOAuthPKCE(serverID string) (state, challenge string) {
	vb := make([]byte, 32)
	_, _ = rand.Read(vb)
	verifier := base64.RawURLEncoding.EncodeToString(vb)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	sb := make([]byte, 12)
	_, _ = rand.Read(sb)
	state = serverID + "." + base64.RawURLEncoding.EncodeToString(sb)
	g.mu.Lock()
	g.oauth[state] = verifier
	g.mu.Unlock()
	return state, challenge
}

func (s *Server) handleMCPGatewayServers(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		sendJSON(w, http.StatusOK, map[string]any{"servers": defaultMCPGateway.listServers()})
	case http.MethodPost:
		var body mcpGatewayServer
		if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Name) == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing server name"})
			return
		}
		saved := defaultMCPGateway.upsertServer(body)
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "server": saved})
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		sendJSON(w, http.StatusOK, map[string]any{"ok": defaultMCPGateway.deleteServer(id)})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func (s *Server) handleMCPGatewayConnect(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.ID) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing server id"})
		return
	}
	tools, err := defaultMCPGateway.connect(r.Context(), body.ID)
	if err != nil {
		sendJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "tools": tools})
}

func (s *Server) handleMCPGatewayCall(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	var body struct {
		ServerID string         `json:"serverId"`
		Tool     string         `json:"tool"`
		Args     map[string]any `json:"args"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.ServerID) == "" || strings.TrimSpace(body.Tool) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing serverId or tool"})
		return
	}
	out, err := defaultMCPGateway.callTool(r.Context(), body.ServerID, body.Tool, body.Args)
	if err != nil {
		sendJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "result": out})
}

func (s *Server) handleMCPGatewayOAuthStart(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	var body struct {
		ServerID string `json:"serverId"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.ServerID) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing serverId"})
		return
	}
	state, challenge := defaultMCPGateway.startOAuthPKCE(body.ServerID)
	sendJSON(w, http.StatusOK, map[string]any{
		"serverId":            body.ServerID,
		"state":               state,
		"codeChallenge":       challenge,
		"codeChallengeMethod": "S256",
	})
}
