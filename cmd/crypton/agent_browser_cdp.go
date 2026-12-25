package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type browserConsoleEntry struct {
	Level string `json:"level"`
	Text  string `json:"text"`
	At    string `json:"at"`
}

type browserAXNode struct {
	Ref   string `json:"ref"`
	Role  string `json:"role"`
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
}

type browserActionRequest struct {
	Action     string `json:"action"` // navigate | eval | click | click_ax | type | axtree | screenshot | console | close
	URL        string `json:"url,omitempty"`
	Selector   string `json:"selector,omitempty"`
	Text       string `json:"text,omitempty"`
	Expression string `json:"expression,omitempty"`
	WSURL      string `json:"wsUrl,omitempty"`
}

type browserActionResult struct {
	OK          bool                  `json:"ok"`
	Action      string                `json:"action"`
	URL         string                `json:"url,omitempty"`
	Result      string                `json:"result,omitempty"`
	AXTree      []browserAXNode       `json:"axTree,omitempty"`
	Screenshot  string                `json:"screenshot,omitempty"`
	ConsoleLogs []browserConsoleEntry `json:"consoleLogs,omitempty"`
	Error       string                `json:"error,omitempty"`
}

func browserActionToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "browser_action",
			"description": "Drive a headless Chromium/Edge browser over Chrome DevTools Protocol (CDP) to navigate localhost or public https URLs (waiting for load), inspect the compact Accessibility Tree (axtree), click by CSS selector or AX ref (click_ax), type text, evaluate JavaScript, read console errors, and capture screenshots (streamed as multimodal vision input).",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type": "string",
						"enum": []string{"navigate", "axtree", "click", "click_ax", "type", "eval", "screenshot", "console", "close"},
					},
					"url":        map[string]any{"type": "string", "description": "Target URL for navigate (localhost, 127.0.0.1, or public https)."},
					"selector":   map[string]any{"type": "string", "description": "CSS selector for click/type, or AX ref (e.g. ax-1) for click_ax."},
					"text":       map[string]any{"type": "string", "description": "Text to type for type action, or accessible name fallback for click_ax."},
					"expression": map[string]any{"type": "string", "description": "JavaScript expression for eval action."},
				},
				"required": []string{"action"},
			},
		},
	}
}

func validateBrowserTargetURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return fmt.Errorf("missing host in URL")
	}
	if host == "169.254.169.254" || host == "metadata.google.internal" {
		return fmt.Errorf("metadata host blocked: %s", host)
	}
	if scheme == "http" {
		if host == "127.0.0.1" || host == "localhost" || host == "::1" {
			return nil
		}
		return fmt.Errorf("plain http is only allowed for localhost/127.0.0.1")
	}
	if scheme != "https" {
		return fmt.Errorf("unsupported URL scheme: %s", scheme)
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLinkLocalUnicast() {
		return fmt.Errorf("link-local address blocked: %s", host)
	}
	return nil
}

func findHeadlessBrowserBinary() string {
	candidates := []string{"msedge", "chrome", "chromium", "google-chrome"}
	for _, c := range candidates {
		if p, err := exec.LookPath(c); err == nil {
			return p
		}
	}
	winPaths := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LocalAppData"), "Google", "Chrome", "Application", "chrome.exe"),
	}
	for _, p := range winPaths {
		if p != "" {
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	return ""
}

type cdpPending struct {
	ch chan json.RawMessage
}

type cdpClient struct {
	conn      *websocket.Conn
	mu        sync.Mutex
	nextID    int
	pending   map[int]*cdpPending
	console   []browserConsoleEntry
	loadChans []chan struct{}
	lastAX    map[string]browserAXNode
	closed    bool
}

func dialCDPClient(ctx context.Context, wsURL string) (*cdpClient, error) {
	u, err := url.Parse(wsURL)
	if err != nil {
		return nil, err
	}
	host := strings.ToLower(u.Hostname())
	if (u.Scheme != "ws" && u.Scheme != "wss") || (host != "127.0.0.1" && host != "localhost" && host != "::1") {
		return nil, fmt.Errorf("CDP websocket must target loopback (got %s)", wsURL)
	}
	dialer := websocket.Dialer{HandshakeTimeout: 6 * time.Second}
	conn, _, err := dialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return nil, err
	}
	c := &cdpClient{
		conn:    conn,
		pending: make(map[int]*cdpPending),
		lastAX:  make(map[string]browserAXNode),
	}
	go c.readLoop()
	return c, nil
}

func (c *cdpClient) readLoop() {
	for {
		_, msg, err := c.conn.ReadMessage()
		if err != nil {
			c.mu.Lock()
			c.closed = true
			for id, p := range c.pending {
				close(p.ch)
				delete(c.pending, id)
			}
			for _, lch := range c.loadChans {
				close(lch)
			}
			c.loadChans = nil
			c.mu.Unlock()
			return
		}
		var env struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
		}
		if json.Unmarshal(msg, &env) != nil {
			continue
		}
		if env.ID > 0 {
			c.mu.Lock()
			p, ok := c.pending[env.ID]
			if ok {
				delete(c.pending, env.ID)
			}
			c.mu.Unlock()
			if ok {
				p.ch <- msg
				close(p.ch)
			}
			continue
		}
		switch env.Method {
		case "Page.loadEventFired":
			c.mu.Lock()
			chs := c.loadChans
			c.loadChans = nil
			c.mu.Unlock()
			for _, ch := range chs {
				close(ch)
			}
		case "Runtime.consoleAPICalled":
			var p struct {
				Type string `json:"type"`
				Args []struct {
					Value any    `json:"value"`
					Desc  string `json:"description"`
				} `json:"args"`
			}
			if json.Unmarshal(env.Params, &p) == nil {
				parts := make([]string, 0, len(p.Args))
				for _, a := range p.Args {
					if a.Desc != "" {
						parts = append(parts, a.Desc)
					} else if a.Value != nil {
						parts = append(parts, fmt.Sprint(a.Value))
					}
				}
				c.appendConsole(p.Type, strings.Join(parts, " "))
			}
		case "Runtime.exceptionThrown":
			var p struct {
				ExceptionDetails struct {
					Text string `json:"text"`
				} `json:"exceptionDetails"`
			}
			if json.Unmarshal(env.Params, &p) == nil && p.ExceptionDetails.Text != "" {
				c.appendConsole("error", p.ExceptionDetails.Text)
			}
		}
	}
}

func (c *cdpClient) registerLoadWaiter() chan struct{} {
	ch := make(chan struct{})
	c.mu.Lock()
	c.loadChans = append(c.loadChans, ch)
	c.mu.Unlock()
	return ch
}

func (c *cdpClient) appendConsole(level, text string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if level == "" {
		level = "log"
	}
	c.console = append(c.console, browserConsoleEntry{
		Level: level,
		Text:  text,
		At:    time.Now().UTC().Format(time.RFC3339),
	})
	if len(c.console) > 200 {
		c.console = c.console[len(c.console)-200:]
	}
}

func (c *cdpClient) consoleLogs() []browserConsoleEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]browserConsoleEntry, len(c.console))
	copy(out, c.console)
	return out
}

func (c *cdpClient) call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, fmt.Errorf("CDP session closed")
	}
	c.nextID++
	id := c.nextID
	p := &cdpPending{ch: make(chan json.RawMessage, 1)}
	c.pending[id] = p
	payload := map[string]any{"id": id, "method": method}
	if params != nil {
		payload["params"] = params
	}
	err := c.conn.WriteJSON(payload)
	c.mu.Unlock()
	if err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, err
	}
	select {
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, ctx.Err()
	case raw, ok := <-p.ch:
		if !ok {
			return nil, fmt.Errorf("CDP connection closed during %s", method)
		}
		var env struct {
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			return nil, err
		}
		if env.Error != nil {
			return nil, fmt.Errorf("CDP %s error: %s", method, env.Error.Message)
		}
		return env.Result, nil
	}
}

func (c *cdpClient) close() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	_ = c.conn.Close()
}

var interestingAXRoles = map[string]bool{
	"button":    true,
	"link":      true,
	"textbox":   true,
	"searchbox": true,
	"combobox":  true,
	"checkbox":  true,
	"radio":     true,
	"tab":       true,
	"menuitem":  true,
	"heading":   true,
	"switch":    true,
}

func parseCDPFullAXTree(raw json.RawMessage) []browserAXNode {
	var resp struct {
		Nodes []struct {
			Ignored bool `json:"ignored"`
			Role    struct {
				Value string `json:"value"`
			} `json:"role"`
			Name struct {
				Value string `json:"value"`
			} `json:"name"`
			Value struct {
				Value any `json:"value"`
			} `json:"value"`
		} `json:"nodes"`
	}
	if json.Unmarshal(raw, &resp) != nil {
		return nil
	}
	out := make([]browserAXNode, 0, 32)
	for _, n := range resp.Nodes {
		if n.Ignored {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(n.Role.Value))
		if !interestingAXRoles[role] {
			continue
		}
		name := strings.TrimSpace(n.Name.Value)
		val := ""
		if n.Value.Value != nil {
			val = strings.TrimSpace(fmt.Sprint(n.Value.Value))
		}
		if name == "" && val == "" {
			continue
		}
		out = append(out, browserAXNode{
			Ref:   fmt.Sprintf("ax-%d", len(out)+1),
			Role:  role,
			Name:  headTailTrim(name, 80, 20),
			Value: headTailTrim(val, 60, 20),
		})
		if len(out) >= 80 {
			break
		}
	}
	return out
}

type browserAgentManager struct {
	mu      sync.Mutex
	client  *cdpClient
	cmd     *exec.Cmd
	tempDir string
	wsURL   string
}

var defaultBrowserAgent = &browserAgentManager{}

func (b *browserAgentManager) ensureSession(ctx context.Context, explicitWS string) (*cdpClient, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if explicitWS != "" && (b.client == nil || b.wsURL != explicitWS) {
		if b.client != nil {
			b.client.close()
			b.client = nil
		}
		cl, err := dialCDPClient(ctx, explicitWS)
		if err != nil {
			return nil, err
		}
		b.client = cl
		b.wsURL = explicitWS
		_, _ = cl.call(ctx, "Page.enable", nil)
		_, _ = cl.call(ctx, "Runtime.enable", nil)
		_, _ = cl.call(ctx, "Accessibility.enable", nil)
		return cl, nil
	}
	if b.client != nil {
		b.client.mu.Lock()
		closed := b.client.closed
		c := b.client
		c.mu.Unlock()
		if !closed {
			return c, nil
		}
	}
	bin := findHeadlessBrowserBinary()
	if bin == "" {
		return nil, fmt.Errorf("no headless browser binary found (msedge/chrome/chromium)")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	td, err := os.MkdirTemp("", "crypton-cdp-*")
	if err != nil {
		return nil, err
	}
	args := []string{
		"--headless=new",
		"--disable-gpu",
		"--no-first-run",
		"--no-default-browser-check",
		fmt.Sprintf("--remote-debugging-port=%d", port),
		"--user-data-dir=" + td,
		"about:blank",
	}
	cmd := exec.Command(bin, args...)
	hideCmdWindow(cmd)
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(td)
		return nil, err
	}
	b.cmd = cmd
	b.tempDir = td
	var ws string
	hc := &http.Client{Timeout: 1 * time.Second}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		resp, gerr := hc.Get(fmt.Sprintf("http://127.0.0.1:%d/json/list", port))
		if gerr == nil {
			var tabs []struct {
				Type                 string `json:"type"`
				WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&tabs)
			_ = resp.Body.Close()
			for _, t := range tabs {
				if t.Type == "page" && t.WebSocketDebuggerURL != "" {
					ws = t.WebSocketDebuggerURL
					break
				}
			}
			if ws != "" {
				break
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	if ws == "" {
		b.closeLocked()
		return nil, fmt.Errorf("timed out waiting for headless CDP debugger on port %d", port)
	}
	cl, err := dialCDPClient(ctx, ws)
	if err != nil {
		b.closeLocked()
		return nil, err
	}
	b.client = cl
	b.wsURL = ws
	_, _ = cl.call(ctx, "Page.enable", nil)
	_, _ = cl.call(ctx, "Runtime.enable", nil)
	_, _ = cl.call(ctx, "Accessibility.enable", nil)
	return cl, nil
}

func (b *browserAgentManager) closeLocked() {
	if b.client != nil {
		b.client.close()
		b.client = nil
	}
	b.wsURL = ""
	if b.cmd != nil && b.cmd.Process != nil {
		_ = b.cmd.Process.Kill()
		_, _ = b.cmd.Process.Wait()
		b.cmd = nil
	}
	if b.tempDir != "" {
		_ = os.RemoveAll(b.tempDir)
		b.tempDir = ""
	}
}

func (b *browserAgentManager) executeAction(ctx context.Context, req browserActionRequest) browserActionResult {
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "close" {
		b.mu.Lock()
		b.closeLocked()
		b.mu.Unlock()
		return browserActionResult{OK: true, Action: "close", Result: "Browser session closed"}
	}
	c, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cl, err := b.ensureSession(c, strings.TrimSpace(req.WSURL))
	if err != nil {
		return browserActionResult{OK: false, Action: action, Error: err.Error()}
	}
	switch action {
	case "navigate":
		if err := validateBrowserTargetURL(req.URL); err != nil {
			return browserActionResult{OK: false, Action: action, Error: err.Error()}
		}
		loadCh := cl.registerLoadWaiter()
		raw, cerr := cl.call(c, "Page.navigate", map[string]any{"url": req.URL})
		if cerr != nil {
			return browserActionResult{OK: false, Action: action, Error: cerr.Error()}
		}
		select {
		case <-loadCh:
		case <-time.After(1500 * time.Millisecond):
		case <-c.Done():
		}
		return browserActionResult{
			OK:          true,
			Action:      action,
			URL:         req.URL,
			Result:      string(raw),
			ConsoleLogs: cl.consoleLogs(),
		}
	case "axtree":
		raw, cerr := cl.call(c, "Accessibility.getFullAXTree", nil)
		if cerr != nil {
			return browserActionResult{OK: false, Action: action, Error: cerr.Error()}
		}
		nodes := parseCDPFullAXTree(raw)
		cl.mu.Lock()
		cl.lastAX = make(map[string]browserAXNode, len(nodes))
		for _, n := range nodes {
			cl.lastAX[n.Ref] = n
		}
		cl.mu.Unlock()
		return browserActionResult{
			OK:          true,
			Action:      action,
			AXTree:      nodes,
			ConsoleLogs: cl.consoleLogs(),
		}
	case "click_ax":
		target := strings.TrimSpace(req.Selector)
		targetName := strings.TrimSpace(req.Text)
		if target != "" {
			cl.mu.Lock()
			if node, ok := cl.lastAX[target]; ok && node.Name != "" {
				targetName = node.Name
			}
			cl.mu.Unlock()
		}
		if targetName == "" {
			return browserActionResult{OK: false, Action: action, Error: "unknown AX ref or empty target name"}
		}
		nameJSON, _ := json.Marshal(strings.ToLower(targetName))
		expr := fmt.Sprintf(`(()=>{const want=%s;const els=Array.from(document.querySelectorAll('button,a,input,select,textarea,[role="button"],[role="link"],[role="tab"],[role="menuitem"]'));const el=els.find(e=>((e.getAttribute('aria-label')||e.innerText||e.value||e.textContent||'').trim().toLowerCase().includes(want)));if(!el)return {ok:false,error:"ax target not found"};el.click();return {ok:true,tag:el.tagName,text:(el.innerText||el.getAttribute('aria-label')||'').slice(0,60)};})()`, string(nameJSON))
		raw, cerr := cl.call(c, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true})
		if cerr != nil {
			return browserActionResult{OK: false, Action: action, Error: cerr.Error()}
		}
		return browserActionResult{OK: true, Action: action, Result: string(raw), ConsoleLogs: cl.consoleLogs()}
	case "eval":
		raw, cerr := cl.call(c, "Runtime.evaluate", map[string]any{
			"expression":    req.Expression,
			"returnByValue": true,
		})
		if cerr != nil {
			return browserActionResult{OK: false, Action: action, Error: cerr.Error()}
		}
		return browserActionResult{
			OK:          true,
			Action:      action,
			Result:      string(raw),
			ConsoleLogs: cl.consoleLogs(),
		}
	case "click":
		selJSON, _ := json.Marshal(req.Selector)
		expr := fmt.Sprintf(`(()=>{const el=document.querySelector(%s);if(!el)return {ok:false,error:"selector not found"};el.click();return {ok:true,tag:el.tagName};})()`, string(selJSON))
		raw, cerr := cl.call(c, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true})
		if cerr != nil {
			return browserActionResult{OK: false, Action: action, Error: cerr.Error()}
		}
		return browserActionResult{OK: true, Action: action, Result: string(raw), ConsoleLogs: cl.consoleLogs()}
	case "type":
		selJSON, _ := json.Marshal(req.Selector)
		txtJSON, _ := json.Marshal(req.Text)
		expr := fmt.Sprintf(`(()=>{const el=document.querySelector(%s);if(!el)return {ok:false,error:"selector not found"};el.focus();el.value=%s;el.dispatchEvent(new Event("input",{bubbles:true}));el.dispatchEvent(new Event("change",{bubbles:true}));return {ok:true};})()`, string(selJSON), string(txtJSON))
		raw, cerr := cl.call(c, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true})
		if cerr != nil {
			return browserActionResult{OK: false, Action: action, Error: cerr.Error()}
		}
		return browserActionResult{OK: true, Action: action, Result: string(raw), ConsoleLogs: cl.consoleLogs()}
	case "screenshot":
		raw, cerr := cl.call(c, "Page.captureScreenshot", map[string]any{"format": "png"})
		if cerr != nil {
			return browserActionResult{OK: false, Action: action, Error: cerr.Error()}
		}
		var out struct {
			Data string `json:"data"`
		}
		_ = json.Unmarshal(raw, &out)
		return browserActionResult{OK: true, Action: action, Screenshot: out.Data, ConsoleLogs: cl.consoleLogs()}
	case "console":
		return browserActionResult{OK: true, Action: action, ConsoleLogs: cl.consoleLogs()}
	default:
		return browserActionResult{OK: false, Action: action, Error: "unknown browser action: " + action}
	}
}

func (s *Server) handleAgentBrowser(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req browserActionRequest
	if err := readJSONBody(r, &req); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	res := defaultBrowserAgent.executeAction(r.Context(), req)
	status := http.StatusOK
	if !res.OK {
		status = http.StatusBadRequest
	}
	sendJSON(w, status, res)
}
