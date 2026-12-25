package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

type agentTerminalInfo struct {
	SessionID string `json:"sessionId"`
	Name      string `json:"name"`
	Workspace string `json:"workspace"`
	Command   string `json:"command"`
	Running   bool   `json:"running"`
	ExitCode  int    `json:"exitCode"`
	StartedAt string `json:"startedAt"`
}

type agentTerminalSession struct {
	mu         sync.Mutex
	info       agentTerminalInfo
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	buf        []byte
	readOffset int
	done       chan struct{}
}

const agentTermBufMax = 128 * 1024

func (ts *agentTerminalSession) appendOutput(p []byte) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.buf = append(ts.buf, p...)
	if len(ts.buf) > agentTermBufMax {
		drop := len(ts.buf) - agentTermBufMax
		ts.buf = append([]byte(nil), ts.buf[drop:]...)
		ts.readOffset -= drop
		if ts.readOffset < 0 {
			ts.readOffset = 0
		}
	}
}

type agentTerminalManager struct {
	mu       sync.Mutex
	sessions map[string]*agentTerminalSession
}

var defaultAgentTerminals = &agentTerminalManager{
	sessions: make(map[string]*agentTerminalSession),
}

func (m *agentTerminalManager) start(ctx context.Context, workspace, command, name string) (agentTerminalInfo, error) {
	if strings.TrimSpace(command) == "" {
		return agentTerminalInfo{}, fmt.Errorf("missing command")
	}
	m.mu.Lock()
	active := 0
	for _, s := range m.sessions {
		s.mu.Lock()
		if s.info.Running {
			active++
		}
		s.mu.Unlock()
	}
	if active >= 4 {
		m.mu.Unlock()
		return agentTerminalInfo{}, fmt.Errorf("max 4 concurrent agent terminals reached")
	}
	m.mu.Unlock()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("powershell", "-NoProfile", "-Command", command)
	} else {
		cmd = exec.Command("sh", "-c", command)
	}
	if strings.TrimSpace(workspace) != "" {
		cmd.Dir = workspace
	}
	hideCmdWindow(cmd)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return agentTerminalInfo{}, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return agentTerminalInfo{}, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return agentTerminalInfo{}, err
	}
	if err := cmd.Start(); err != nil {
		return agentTerminalInfo{}, err
	}

	id := fmt.Sprintf("term-%d", time.Now().UnixNano()/1e3)
	if strings.TrimSpace(name) == "" {
		name = id
	}
	sess := &agentTerminalSession{
		info: agentTerminalInfo{
			SessionID: id,
			Name:      name,
			Workspace: workspace,
			Command:   command,
			Running:   true,
			StartedAt: time.Now().UTC().Format(time.RFC3339),
		},
		cmd:   cmd,
		stdin: stdin,
		done:  make(chan struct{}),
	}

	copyLoop := func(r io.Reader) {
		tmp := make([]byte, 4096)
		for {
			n, rerr := r.Read(tmp)
			if n > 0 {
				sess.appendOutput(tmp[:n])
			}
			if rerr != nil {
				return
			}
		}
	}
	go copyLoop(stdout)
	go copyLoop(stderr)
	go func() {
		waitErr := cmd.Wait()
		code := 0
		if waitErr != nil {
			if ee, ok := waitErr.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				code = 1
			}
		}
		sess.mu.Lock()
		sess.info.Running = false
		sess.info.ExitCode = code
		sess.mu.Unlock()
		close(sess.done)
	}()

	m.mu.Lock()
	m.sessions[id] = sess
	m.mu.Unlock()
	_ = ctx
	return sess.info, nil
}

func (m *agentTerminalManager) read(sessionID string, waitMs int) (output string, running bool, exitCode int, err error) {
	m.mu.Lock()
	sess, ok := m.sessions[strings.TrimSpace(sessionID)]
	m.mu.Unlock()
	if !ok {
		return "", false, 0, fmt.Errorf("terminal session not found")
	}
	if waitMs > 0 {
		if waitMs > 5000 {
			waitMs = 5000
		}
		select {
		case <-sess.done:
		case <-time.After(time.Duration(waitMs) * time.Millisecond):
		}
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.readOffset < len(sess.buf) {
		output = stripANSIEscapes(string(sess.buf[sess.readOffset:]))
		sess.readOffset = len(sess.buf)
	}
	return output, sess.info.Running, sess.info.ExitCode, nil
}

func (m *agentTerminalManager) send(sessionID, input, signal string) error {
	m.mu.Lock()
	sess, ok := m.sessions[strings.TrimSpace(sessionID)]
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("terminal session not found")
	}
	sig := strings.ToLower(strings.TrimSpace(signal))
	if sig == "ctrl+c" || sig == "sigint" || sig == "kill" || sig == "stop" {
		if sess.stdin != nil {
			_ = sess.stdin.Close()
		}
		if sess.cmd != nil && sess.cmd.Process != nil {
			_ = sess.cmd.Process.Kill()
		}
		return nil
	}
	if sess.stdin == nil {
		return fmt.Errorf("terminal stdin closed")
	}
	_, err := io.WriteString(sess.stdin, input)
	return err
}

func (m *agentTerminalManager) list() []agentTerminalInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]agentTerminalInfo, 0, len(m.sessions))
	for _, s := range m.sessions {
		s.mu.Lock()
		out = append(out, s.info)
		s.mu.Unlock()
	}
	return out
}

func (m *agentTerminalManager) close(sessionID string) bool {
	m.mu.Lock()
	sess, ok := m.sessions[strings.TrimSpace(sessionID)]
	if ok {
		delete(m.sessions, strings.TrimSpace(sessionID))
	}
	m.mu.Unlock()
	if !ok {
		return false
	}
	if sess.stdin != nil {
		_ = sess.stdin.Close()
	}
	if sess.cmd != nil && sess.cmd.Process != nil {
		_ = sess.cmd.Process.Kill()
	}
	return true
}

func terminalStartToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "terminal_start",
			"description": "Start a persistent background terminal session (e.g., dev server, watcher, or interactive shell) without blocking the turn.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"command": map[string]string{"type": "string"},
					"name":    map[string]string{"type": "string"},
				},
				"required": []string{"command"},
			},
		},
	}
}

func terminalReadToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "terminal_read",
			"description": "Read unread ANSI-stripped output from a persistent terminal session started with terminal_start.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"session_id": map[string]string{"type": "string"},
					"wait_ms":    map[string]any{"type": "integer"},
				},
				"required": []string{"session_id"},
			},
		},
	}
}

func terminalSendToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "terminal_send",
			"description": "Send stdin input or a stop/interrupt signal (ctrl+c, kill) to a persistent terminal session.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"session_id": map[string]string{"type": "string"},
					"input":      map[string]string{"type": "string"},
					"signal":     map[string]string{"type": "string"},
				},
				"required": []string{"session_id"},
			},
		},
	}
}

func (s *Server) handleAgentTerminals(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"terminals": defaultAgentTerminals.list()})
}

func (s *Server) handleAgentTerminalsStart(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	var body struct {
		Workspace string `json:"workspace"`
		Command   string `json:"command"`
		Name      string `json:"name"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Command) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing command"})
		return
	}
	info, err := defaultAgentTerminals.start(r.Context(), body.Workspace, body.Command, body.Name)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "terminal": info})
}

func (s *Server) handleAgentTerminalsRead(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	var body struct {
		SessionID string `json:"sessionId"`
		WaitMs    int    `json:"waitMs"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.SessionID) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing sessionId"})
		return
	}
	out, running, code, err := defaultAgentTerminals.read(body.SessionID, body.WaitMs)
	if err != nil {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"output": out, "running": running, "exitCode": code})
}

func (s *Server) handleAgentTerminalsSend(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	var body struct {
		SessionID string `json:"sessionId"`
		Input     string `json:"input"`
		Signal    string `json:"signal"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.SessionID) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing sessionId"})
		return
	}
	if err := defaultAgentTerminals.send(body.SessionID, body.Input, body.Signal); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true})
}
