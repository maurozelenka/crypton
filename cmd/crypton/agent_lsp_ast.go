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
			"description": "Run real AST parsing (Go) or installed Language Server Protocol diagnostics (gopls, typescript-language-server, pyright) plus syntax checks on a workspace file to catch type/syntax errors instantly.",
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

func runLSPServerDiagnostics(ctx context.Context, serverBin string, serverArgs []string, workspace, filePath string, langID string) ([]lspDiagnostic, error) {
	c, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	srcBytes, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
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
	defer func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	rootURI := fileToURI(workspace)
	docURI := fileToURI(filePath)
	_ = writeLSPMessage(stdin, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"processId": os.Getpid(),
			"rootUri":   rootURI,
			"capabilities": map[string]any{
				"textDocument": map[string]any{
					"publishDiagnostics": map[string]any{},
				},
			},
		},
	})
	reader := bufio.NewReader(stdout)
	for {
		raw, rerr := readLSPMessage(reader)
		if rerr != nil {
			return nil, rerr
		}
		var env struct {
			ID int `json:"id"`
		}
		if json.Unmarshal(raw, &env) == nil && env.ID == 1 {
			break
		}
	}
	_ = writeLSPMessage(stdin, map[string]any{
		"jsonrpc": "2.0",
		"method":  "initialized",
		"params":  map[string]any{},
	})
	_ = writeLSPMessage(stdin, map[string]any{
		"jsonrpc": "2.0",
		"method":  "textDocument/didOpen",
		"params": map[string]any{
			"textDocument": map[string]any{
				"uri":        docURI,
				"languageId": langID,
				"version":    1,
				"text":       string(srcBytes),
			},
		},
	})

	type lspPub struct {
		Method string `json:"method"`
		Params struct {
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
		} `json:"params"`
	}
	for {
		raw, rerr := readLSPMessage(reader)
		if rerr != nil {
			return nil, rerr
		}
		var pub lspPub
		if json.Unmarshal(raw, &pub) != nil || pub.Method != "textDocument/publishDiagnostics" {
			continue
		}
		if !strings.EqualFold(pub.Params.URI, docURI) && !strings.HasSuffix(strings.ToLower(pub.Params.URI), strings.ToLower(filepath.ToSlash(filepath.Base(filePath)))) {
			continue
		}
		out := make([]lspDiagnostic, 0, len(pub.Params.Diagnostics))
		for _, d := range pub.Params.Diagnostics {
			sev := "info"
			if d.Severity == 1 {
				sev = "error"
			} else if d.Severity == 2 {
				sev = "warning"
			}
			src := d.Source
			if src == "" {
				src = filepath.Base(serverBin)
			}
			out = append(out, lspDiagnostic{
				File:     filePath,
				Line:     d.Range.Start.Line + 1,
				Col:      d.Range.Start.Character + 1,
				Severity: sev,
				Source:   src,
				Message:  d.Message,
			})
		}
		_ = writeLSPMessage(stdin, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "shutdown"})
		_ = writeLSPMessage(stdin, map[string]any{"jsonrpc": "2.0", "method": "exit"})
		return out, nil
	}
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
		if bin, args, lang := detectLSPServer(ext); bin != "" {
			if lspDiags, lerr := runLSPServerDiagnostics(ctx, bin, args, workspace, full, lang); lerr == nil {
				for i := range lspDiags {
					lspDiags[i].File = relPath
				}
				return lspDiags, "gopls"
			}
		}
		return nil, "go-ast"
	}
	if bin, args, lang := detectLSPServer(ext); bin != "" {
		if lspDiags, lerr := runLSPServerDiagnostics(ctx, bin, args, workspace, full, lang); lerr == nil {
			for i := range lspDiags {
				lspDiags[i].File = relPath
			}
			return lspDiags, filepath.Base(bin)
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
