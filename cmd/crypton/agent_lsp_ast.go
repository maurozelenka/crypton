package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type lspDiagnostic struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Col      int    `json:"col"`
	Severity string `json:"severity"` // error | warning | info
	Source   string `json:"source"`
	Message  string `json:"message"`
}

type astSymbol struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"` // func | method | type | interface | struct | const | var
	Line     int    `json:"line"`
	Exported bool   `json:"exported"`
	Receiver string `json:"receiver,omitempty"`
}

func lspDiagnosticsToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "lsp_diagnostics",
			"description": "Run real AST parsing (Go) or resident Language Server Protocol diagnostics (gopls, typescript-language-server, pyright) plus syntax checks on a workspace file to catch type/syntax errors instantly.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Relative file path inside the workspace.",
					},
				},
				"required": []string{"path"},
			},
		},
	}
}

func lspQueryToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "lsp_query",
			"description": "Query the persistent workspace LSP daemon for go-to-definition, hover type info, or workspace symbols (falls back to Go AST / project index when no LSP binary is installed).",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{"type": "string", "enum": []string{"definition", "hover", "symbols"}},
					"path":   map[string]any{"type": "string", "description": "Relative file path for definition or hover."},
					"line":   map[string]any{"type": "integer", "description": "1-based line number for definition or hover."},
					"col":    map[string]any{"type": "integer", "description": "1-based column number for definition or hover."},
					"query":  map[string]any{"type": "string", "description": "Symbol query for workspace symbols."},
				},
				"required": []string{"action"},
			},
		},
	}
}

func extractGoASTOutlineAndDiagnostics(filePath string) ([]astSymbol, []lspDiagnostic) {
	fset := token.NewFileSet()
	src, err := os.ReadFile(filePath)
	if err != nil {
		return nil, []lspDiagnostic{{
			File:     filePath,
			Line:     1,
			Col:      1,
			Severity: "error",
			Source:   "go-ast",
			Message:  err.Error(),
		}}
	}
	f, parseErr := parser.ParseFile(fset, filePath, src, parser.ParseComments)
	var diags []lspDiagnostic
	if parseErr != nil {
		if el, ok := parseErr.(scanner.ErrorList); ok {
			for _, e := range el {
				diags = append(diags, lspDiagnostic{
					File:     filePath,
					Line:     e.Pos.Line,
					Col:      e.Pos.Column,
					Severity: "error",
					Source:   "go-ast",
					Message:  e.Msg,
				})
			}
		} else {
			diags = append(diags, lspDiagnostic{
				File:     filePath,
				Line:     1,
				Col:      1,
				Severity: "error",
				Source:   "go-ast",
				Message:  parseErr.Error(),
			})
		}
	}
	var syms []astSymbol
	if f != nil {
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				kind := "func"
				recv := ""
				if d.Recv != nil && len(d.Recv.List) > 0 {
					kind = "method"
					recv = exprTypeName(d.Recv.List[0].Type)
				}
				syms = append(syms, astSymbol{
					Name:     d.Name.Name,
					Kind:     kind,
					Line:     fset.Position(d.Pos()).Line,
					Exported: d.Name.IsExported(),
					Receiver: recv,
				})
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch sp := spec.(type) {
					case *ast.TypeSpec:
						kind := "type"
						switch sp.Type.(type) {
						case *ast.StructType:
							kind = "struct"
						case *ast.InterfaceType:
							kind = "interface"
						}
						syms = append(syms, astSymbol{
							Name:     sp.Name.Name,
							Kind:     kind,
							Line:     fset.Position(sp.Pos()).Line,
							Exported: sp.Name.IsExported(),
						})
					case *ast.ValueSpec:
						kind := strings.ToLower(d.Tok.String())
						if kind != "const" {
							kind = "var"
						}
						for _, name := range sp.Names {
							syms = append(syms, astSymbol{
								Name:     name.Name,
								Kind:     kind,
								Line:     fset.Position(name.Pos()).Line,
								Exported: name.IsExported(),
							})
						}
					}
				}
			}
		}
	}
	return syms, diags
}

func exprTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return "*" + exprTypeName(t.X)
	case *ast.IndexExpr:
		return exprTypeName(t.X)
	case *ast.IndexListExpr:
		return exprTypeName(t.X)
	default:
		return ""
	}
}

func writeLSPMessage(w io.Writer, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(data))
	if _, err := io.WriteString(w, header); err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func readLSPMessage(r *bufio.Reader) ([]byte, error) {
	contentLen := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(trimmed), "content-length:") {
			val := strings.TrimSpace(trimmed[len("content-length:"):])
			n, perr := strconv.Atoi(val)
			if perr != nil || n < 0 || n > 16*1024*1024 {
				return nil, fmt.Errorf("invalid Content-Length: %q", val)
			}
			contentLen = n
		}
	}
	if contentLen < 0 {
		return nil, fmt.Errorf("missing Content-Length header")
	}
	body := make([]byte, contentLen)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return body, nil
}

func fileToURI(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	slashed := filepath.ToSlash(abs)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	return (&url.URL{Scheme: "file", Path: slashed}).String()
}

func detectLSPServer(ext string) (string, []string, string) {
	switch strings.ToLower(ext) {
	case ".go":
		if bin, err := exec.LookPath("gopls"); err == nil {
			return bin, nil, "go"
		}
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs":
		if bin, err := exec.LookPath("typescript-language-server"); err == nil {
			return bin, []string{"--stdio"}, "typescript"
		}
	case ".py":
		if bin, err := exec.LookPath("pyright-langserver"); err == nil {
			return bin, []string{"--stdio"}, "python"
		}
	}
	return "", nil, ""
}

type lspDaemonSession struct {
	key        string
	serverName string
	langID     string
	workspace  string
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	stdout     io.ReadCloser
	writeMu    sync.Mutex
	mu         sync.Mutex
	nextID     int
	pending    map[int]chan json.RawMessage
	versions   map[string]int
	diags      map[string][]lspDiagnostic
	diagWait   map[string][]chan struct{}
	lastUsed   time.Time
	closed     bool
}

func newLSPDaemonSessionFromPipes(key, serverName, langID, workspace string, stdin io.WriteCloser, stdout io.ReadCloser, cmd *exec.Cmd) (*lspDaemonSession, error) {
	sess := &lspDaemonSession{
		key:        key,
		serverName: serverName,
		langID:     langID,
		workspace:  workspace,
		cmd:        cmd,
		stdin:      stdin,
		stdout:     stdout,
		pending:    make(map[int]chan json.RawMessage),
		versions:   make(map[string]int),
		diags:      make(map[string][]lspDiagnostic),
		diagWait:   make(map[string][]chan struct{}),
		lastUsed:   time.Now(),
	}
	go sess.readLoop()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	_, err := sess.request(ctx, "initialize", map[string]any{
		"processId": os.Getpid(),
		"rootUri":   fileToURI(workspace),
		"capabilities": map[string]any{
			"textDocument": map[string]any{
				"publishDiagnostics": map[string]any{},
				"definition":         map[string]any{},
				"hover":              map[string]any{},
			},
			"workspace": map[string]any{
				"symbol": map[string]any{},
			},
		},
	})
	if err != nil {
		sess.close()
		return nil, err
	}
	if err := sess.notify("initialized", map[string]any{}); err != nil {
		sess.close()
		return nil, err
	}
	return sess, nil
}

func (sess *lspDaemonSession) readLoop() {
	reader := bufio.NewReader(sess.stdout)
	for {
		raw, err := readLSPMessage(reader)
		if err != nil {
			sess.mu.Lock()
			sess.closed = true
			for id, ch := range sess.pending {
				close(ch)
				delete(sess.pending, id)
			}
			for uri, waiters := range sess.diagWait {
				for _, w := range waiters {
					close(w)
				}
				delete(sess.diagWait, uri)
			}
			sess.mu.Unlock()
			return
		}
		var env struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(raw, &env) != nil {
			continue
		}
		if env.ID > 0 && env.Method == "" {
			sess.mu.Lock()
			ch, ok := sess.pending[env.ID]
			if ok {
				delete(sess.pending, env.ID)
			}
			sess.mu.Unlock()
			if ok {
				ch <- raw
				close(ch)
			}
			continue
		}
		if env.Method == "textDocument/publishDiagnostics" {
			var pub struct {
				URI         string `json:"uri"`
				Diagnostics []struct {
					Range struct {
						Start struct {
							Line      int `json:"line"`
							Character int `json:"character"`
						} `json:"start"`
					} `json:"range"`
					Severity int    `json:"severity"`
					Source   string `json:"source"`
					Message  string `json:"message"`
				} `json:"diagnostics"`
			}
			if json.Unmarshal(env.Params, &pub) == nil {
				out := make([]lspDiagnostic, 0, len(pub.Diagnostics))
				for _, d := range pub.Diagnostics {
					sev := "info"
					if d.Severity == 1 {
						sev = "error"
					} else if d.Severity == 2 {
						sev = "warning"
					}
					src := d.Source
					if src == "" {
						src = sess.serverName
					}
					out = append(out, lspDiagnostic{
						File:     pub.URI,
						Line:     d.Range.Start.Line + 1,
						Col:      d.Range.Start.Character + 1,
						Severity: sev,
						Source:   src,
						Message:  d.Message,
					})
				}
				normURI := strings.ToLower(pub.URI)
				sess.mu.Lock()
				sess.diags[normURI] = out
				waiters := sess.diagWait[normURI]
				delete(sess.diagWait, normURI)
				sess.mu.Unlock()
				for _, w := range waiters {
					close(w)
				}
			}
		}
	}
}

func (sess *lspDaemonSession) notify(method string, params any) error {
	sess.writeMu.Lock()
	defer sess.writeMu.Unlock()
	sess.mu.Lock()
	closed := sess.closed
	sess.lastUsed = time.Now()
	sess.mu.Unlock()
	if closed {
		return fmt.Errorf("LSP daemon closed")
	}
	return writeLSPMessage(sess.stdin, map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

func (sess *lspDaemonSession) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	sess.mu.Lock()
	if sess.closed {
		sess.mu.Unlock()
		return nil, fmt.Errorf("LSP daemon closed")
	}
	sess.nextID++
	id := sess.nextID
	ch := make(chan json.RawMessage, 1)
	sess.pending[id] = ch
	sess.lastUsed = time.Now()
	sess.mu.Unlock()

	sess.writeMu.Lock()
	werr := writeLSPMessage(sess.stdin, map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	})
	sess.writeMu.Unlock()
	if werr != nil {
		sess.mu.Lock()
		delete(sess.pending, id)
		sess.mu.Unlock()
		return nil, werr
	}
	select {
	case <-ctx.Done():
		sess.mu.Lock()
		delete(sess.pending, id)
		sess.mu.Unlock()
		return nil, ctx.Err()
	case raw, ok := <-ch:
		if !ok {
			return nil, fmt.Errorf("LSP connection closed during %s", method)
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
			return nil, fmt.Errorf("LSP %s: %s", method, env.Error.Message)
		}
		return env.Result, nil
	}
}

func (sess *lspDaemonSession) syncDocument(filePath string) (string, chan struct{}, error) {
	srcBytes, err := os.ReadFile(filePath)
	if err != nil {
		return "", nil, err
	}
	docURI := fileToURI(filePath)
	normURI := strings.ToLower(docURI)
	waitCh := make(chan struct{})
	sess.mu.Lock()
	ver := sess.versions[normURI] + 1
	sess.versions[normURI] = ver
	sess.diagWait[normURI] = append(sess.diagWait[normURI], waitCh)
	sess.mu.Unlock()

	if ver == 1 {
		err = sess.notify("textDocument/didOpen", map[string]any{
			"textDocument": map[string]any{
				"uri":        docURI,
				"languageId": sess.langID,
				"version":    ver,
				"text":       string(srcBytes),
			},
		})
	} else {
		err = sess.notify("textDocument/didChange", map[string]any{
			"textDocument": map[string]any{
				"uri":     docURI,
				"version": ver,
			},
			"contentChanges": []map[string]any{
				{"text": string(srcBytes)},
			},
		})
	}
	if err != nil {
		return docURI, nil, err
	}
	return docURI, waitCh, nil
}

func (sess *lspDaemonSession) diagnosticsForFile(ctx context.Context, filePath string) ([]lspDiagnostic, error) {
	docURI, waitCh, err := sess.syncDocument(filePath)
	if err != nil {
		return nil, err
	}
	select {
	case <-waitCh:
	case <-time.After(3 * time.Second):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	normURI := strings.ToLower(docURI)
	sess.mu.Lock()
	src := sess.diags[normURI]
	out := make([]lspDiagnostic, len(src))
	copy(out, src)
	sess.mu.Unlock()
	return out, nil
}

func (sess *lspDaemonSession) definition(ctx context.Context, filePath string, line, col int) (json.RawMessage, error) {
	docURI, _, err := sess.syncDocument(filePath)
	if err != nil {
		return nil, err
	}
	if line < 1 {
		line = 1
	}
	if col < 1 {
		col = 1
	}
	return sess.request(ctx, "textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": docURI},
		"position":     map[string]any{"line": line - 1, "character": col - 1},
	})
}

func (sess *lspDaemonSession) hover(ctx context.Context, filePath string, line, col int) (json.RawMessage, error) {
	docURI, _, err := sess.syncDocument(filePath)
	if err != nil {
		return nil, err
	}
	if line < 1 {
		line = 1
	}
	if col < 1 {
		col = 1
	}
	return sess.request(ctx, "textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": docURI},
		"position":     map[string]any{"line": line - 1, "character": col - 1},
	})
}

func (sess *lspDaemonSession) workspaceSymbols(ctx context.Context, query string) (json.RawMessage, error) {
	return sess.request(ctx, "workspace/symbol", map[string]any{"query": query})
}

func (sess *lspDaemonSession) isClosed() bool {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return sess.closed
}

func (sess *lspDaemonSession) close() {
	sess.mu.Lock()
	if sess.closed {
		sess.mu.Unlock()
		return
	}
	sess.closed = true
	sess.mu.Unlock()
	if sess.stdin != nil {
		_ = writeLSPMessage(sess.stdin, map[string]any{"jsonrpc": "2.0", "id": 99999, "method": "shutdown"})
		_ = writeLSPMessage(sess.stdin, map[string]any{"jsonrpc": "2.0", "method": "exit"})
		_ = sess.stdin.Close()
	}
	if sess.stdout != nil {
		_ = sess.stdout.Close()
	}
	if sess.cmd != nil && sess.cmd.Process != nil {
		_ = sess.cmd.Process.Kill()
		_, _ = sess.cmd.Process.Wait()
	}
}

type lspDaemonPool struct {
	mu       sync.Mutex
	sessions map[string]*lspDaemonSession
}

var defaultLSPPool = &lspDaemonPool{
	sessions: make(map[string]*lspDaemonSession),
}

func (p *lspDaemonPool) getOrStart(workspace, ext string) (*lspDaemonSession, error) {
	bin, args, lang := detectLSPServer(ext)
	if bin == "" {
		return nil, fmt.Errorf("no LSP server installed for %s", ext)
	}
	absWS, err := filepath.Abs(workspace)
	if err != nil {
		absWS = workspace
	}
	key := strings.ToLower(absWS) + "|" + lang

	p.mu.Lock()
	if existing, ok := p.sessions[key]; ok && !existing.isClosed() {
		p.mu.Unlock()
		return existing, nil
	}
	p.mu.Unlock()

	cmd := exec.Command(bin, args...)
	cmd.Dir = absWS
	hideCmdWindow(cmd)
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
	sess, err := newLSPDaemonSessionFromPipes(key, filepath.Base(bin), lang, absWS, stdin, stdout, cmd)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	if prev, ok := p.sessions[key]; ok {
		prev.close()
	}
	p.sessions[key] = sess
	p.mu.Unlock()
	return sess, nil
}

func (p *lspDaemonPool) pruneIdle(maxIdle time.Duration) int {
	now := time.Now()
	var drop []*lspDaemonSession
	p.mu.Lock()
	for k, sess := range p.sessions {
		sess.mu.Lock()
		idle := now.Sub(sess.lastUsed)
		closed := sess.closed
		sess.mu.Unlock()
		if closed || idle > maxIdle {
			drop = append(drop, sess)
			delete(p.sessions, k)
		}
	}
	p.mu.Unlock()
	for _, s := range drop {
		s.close()
	}
	return len(drop)
}

func (p *lspDaemonPool) closeAll() {
	p.mu.Lock()
	all := make([]*lspDaemonSession, 0, len(p.sessions))
	for k, sess := range p.sessions {
		all = append(all, sess)
		delete(p.sessions, k)
	}
	p.mu.Unlock()
	for _, s := range all {
		s.close()
	}
}

func runLSPServerDiagnostics(ctx context.Context, serverBin string, serverArgs []string, workspace, filePath string, langID string) ([]lspDiagnostic, error) {
	c, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(c, serverBin, serverArgs...)
	cmd.Dir = workspace
	hideCmdWindow(cmd)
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
	sess, err := newLSPDaemonSessionFromPipes("ephemeral", filepath.Base(serverBin), langID, workspace, stdin, stdout, cmd)
	if err != nil {
		return nil, err
	}
	defer sess.close()
	return sess.diagnosticsForFile(c, filePath)
}

func diagnoseWorkspaceFile(ctx context.Context, workspace, relPath string) ([]lspDiagnostic, string) {
	full, err := safeWorkspacePath(workspace, relPath)
	if err != nil {
		return []lspDiagnostic{{File: relPath, Line: 1, Col: 1, Severity: "error", Source: "path", Message: err.Error()}}, "error"
	}
	ext := strings.ToLower(filepath.Ext(full))
	if ext == ".go" {
		_, astDiags := extractGoASTOutlineAndDiagnostics(full)
		if len(astDiags) > 0 {
			for i := range astDiags {
				astDiags[i].File = relPath
			}
			return astDiags, "go-ast"
		}
		if sess, serr := defaultLSPPool.getOrStart(workspace, ext); serr == nil {
			c, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			if lspDiags, lerr := sess.diagnosticsForFile(c, full); lerr == nil {
				for i := range lspDiags {
					lspDiags[i].File = relPath
				}
				return lspDiags, sess.serverName + "-daemon"
			}
		}
		return nil, "go-ast"
	}
	if sess, serr := defaultLSPPool.getOrStart(workspace, ext); serr == nil {
		c, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		if lspDiags, lerr := sess.diagnosticsForFile(c, full); lerr == nil {
			for i := range lspDiags {
				lspDiags[i].File = relPath
			}
			return lspDiags, sess.serverName + "-daemon"
		}
	}
	if ext == ".json" {
		data, rerr := os.ReadFile(full)
		if rerr != nil {
			return []lspDiagnostic{{File: relPath, Line: 1, Col: 1, Severity: "error", Source: "json", Message: rerr.Error()}}, "json"
		}
		var v any
		if jerr := json.Unmarshal(data, &v); jerr != nil {
			return []lspDiagnostic{{File: relPath, Line: 1, Col: 1, Severity: "error", Source: "json", Message: jerr.Error()}}, "json"
		}
		return nil, "json"
	}
	if ext == ".py" {
		if py, perr := exec.LookPath("python"); perr == nil {
			c, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(c, py, "-m", "py_compile", full)
			hideCmdWindow(cmd)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			if cerr := cmd.Run(); cerr != nil {
				return []lspDiagnostic{{File: relPath, Line: 1, Col: 1, Severity: "error", Source: "py_compile", Message: strings.TrimSpace(stderr.String())}}, "py_compile"
			}
			return nil, "py_compile"
		}
	}
	return nil, "none"
}

func formatDiagnosticsSnippet(diags []lspDiagnostic, engine string) string {
	if len(diags) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n[LSP/AST Diagnostics (%s)]", engine)
	limit := len(diags)
	if limit > 12 {
		limit = 12
	}
	for i := 0; i < limit; i++ {
		d := diags[i]
		fmt.Fprintf(&b, "\n- %s:%d:%d [%s] %s", d.File, d.Line, d.Col, d.Severity, d.Message)
	}
	if len(diags) > limit {
		fmt.Fprintf(&b, "\n- ... %d more diagnostic(s)", len(diags)-limit)
	}
	return b.String()
}

func (s *Server) executeLSPQuery(ctx context.Context, workspace, action, relPath string, line, col int, query string) (any, string, error) {
	act := strings.ToLower(strings.TrimSpace(action))
	if act == "symbols" {
		for _, ext := range []string{".go", ".ts", ".py"} {
			if sess, err := defaultLSPPool.getOrStart(workspace, ext); err == nil {
				c, cancel := context.WithTimeout(ctx, 4*time.Second)
				raw, qerr := sess.workspaceSymbols(c, query)
				cancel()
				if qerr == nil {
					var parsed any
					_ = json.Unmarshal(raw, &parsed)
					return parsed, sess.serverName + "-daemon", nil
				}
			}
		}
		idx, err := s.index.scan(ctx, workspace, false)
		if err != nil {
			return nil, "index", err
		}
		ql := strings.ToLower(strings.TrimSpace(query))
		var matches []symbol
		for _, sym := range idx.Symbols {
			if ql == "" || strings.Contains(strings.ToLower(sym.Name), ql) {
				matches = append(matches, sym)
				if len(matches) >= 50 {
					break
				}
			}
		}
		return matches, "index", nil
	}
	if relPath == "" {
		return nil, "error", fmt.Errorf("missing path for LSP %s", act)
	}
	full, err := safeWorkspacePath(workspace, relPath)
	if err != nil {
		return nil, "error", err
	}
	sess, serr := defaultLSPPool.getOrStart(workspace, filepath.Ext(full))
	if serr != nil {
		return nil, "fallback", serr
	}
	c, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var raw json.RawMessage
	switch act {
	case "definition":
		raw, err = sess.definition(c, full, line, col)
	case "hover":
		raw, err = sess.hover(c, full, line, col)
	default:
		return nil, "error", fmt.Errorf("unsupported lsp_query action: %s", act)
	}
	if err != nil {
		return nil, sess.serverName + "-daemon", err
	}
	var parsed any
	_ = json.Unmarshal(raw, &parsed)
	return parsed, sess.serverName + "-daemon", nil
}

func (s *Server) handleAgentLSPDiagnostics(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	workspace := strings.TrimSpace(r.URL.Query().Get("workspace"))
	relPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if workspace == "" || relPath == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace or path"})
		return
	}
	diags, engine := diagnoseWorkspaceFile(r.Context(), workspace, relPath)
	sendJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"path":        relPath,
		"engine":      engine,
		"diagnostics": diags,
	})
}

func (s *Server) handleAgentLSPCodemap(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	workspace := strings.TrimSpace(r.URL.Query().Get("workspace"))
	relPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if workspace == "" || relPath == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace or path"})
		return
	}
	full, err := safeWorkspacePath(workspace, relPath)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if strings.EqualFold(filepath.Ext(full), ".go") {
		syms, diags := extractGoASTOutlineAndDiagnostics(full)
		for i := range diags {
			diags[i].File = relPath
		}
		sendJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"path":        relPath,
			"engine":      "go-ast",
			"symbols":     syms,
			"diagnostics": diags,
		})
		return
	}
	idx, ierr := s.index.scan(r.Context(), workspace, false)
	if ierr != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": ierr.Error()})
		return
	}
	norm := filepath.ToSlash(relPath)
	var syms []astSymbol
	for _, sym := range idx.Symbols {
		if sym.Path == norm {
			syms = append(syms, astSymbol{Name: sym.Name, Kind: sym.Kind, Line: sym.Line})
		}
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"path":    relPath,
		"engine":  "index",
		"symbols": syms,
	})
}

func (s *Server) handleAgentLSPQuery(w http.ResponseWriter, r *http.Request) {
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
		Action    string `json:"action"`
		Path      string `json:"path"`
		Line      int    `json:"line"`
		Col       int    `json:"col"`
		Query     string `json:"query"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Workspace) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace or invalid JSON"})
		return
	}
	res, eng, err := s.executeLSPQuery(r.Context(), body.Workspace, body.Action, body.Path, body.Line, body.Col, body.Query)
	if err != nil {
		sendJSON(w, http.StatusOK, map[string]any{"ok": false, "engine": eng, "error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "engine": eng, "result": res})
}

func (s *Server) handleAgentLSPSymbols(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	workspace := strings.TrimSpace(r.URL.Query().Get("workspace"))
	if workspace == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace"})
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	res, eng, err := s.executeLSPQuery(r.Context(), workspace, "symbols", "", 0, 0, query)
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "engine": eng, "symbols": res})
}
