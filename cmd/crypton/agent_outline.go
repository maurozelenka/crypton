package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	outlineMaxSymbols = 150
	outlineMaxChars   = 10000
)

type outlineEntry struct {
	Kind      string
	Name      string
	Signature string
	StartLine int
	EndLine   int
}

var (
	rePythonDecl = regexp.MustCompile(`^(\s*)(?:async\s+)?(def|class)\s+([A-Za-z_][A-Za-z0-9_]*)\s*(\([^)]*\))?`)
	reArrowDecl  = regexp.MustCompile(`^\s*(?:export\s+)?(const|let|var)\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*(?::[^=]+)?=\s*(?:async\s+)?(?:\([^)]*\)|[A-Za-z_$][A-Za-z0-9_$]*)\s*=>`)
)

// workspaceFileOutline extracts a compact structural outline with accurate start-end line
// ranges so the agent can target exact read_file ranges without reading entire large files.
func workspaceFileOutline(root, relPath string) (string, string) {
	if strings.TrimSpace(root) == "" {
		return "No local project folder is currently selected.", "No folder"
	}
	target, err := safeWorkspacePath(root, relPath)
	if err != nil {
		return "Error: " + err.Error(), "Invalid path"
	}
	info, err := os.Lstat(target)
	if err != nil {
		return "Error: file not found", "Not found"
	}
	if info.IsDir() {
		return "Error: path is a directory, use list_files instead", "Is directory"
	}
	if info.Size() > 2<<20 {
		return "Error: file exceeds 2 MiB outline limit", "Too large"
	}

	content, ok := defaultSourceCache.get(target, info.ModTime().UnixNano(), info.Size())
	if !ok {
		raw, rErr := os.ReadFile(target)
		if rErr != nil {
			return "Error reading file: " + rErr.Error(), "Read error"
		}
		if bytes.IndexByte(raw[:min(len(raw), 512)], 0) >= 0 || !utf8.Valid(raw) {
			return "Error: binary or non-UTF8 file cannot be outlined", "Binary file"
		}
		content = string(raw)
		defaultSourceCache.put(target, info.ModTime().UnixNano(), info.Size(), content)
	}

	totalLines := strings.Count(content, "\n") + 1
	ext := strings.ToLower(filepath.Ext(target))

	var entries []outlineEntry
	var headerMeta string
	if ext == ".go" {
		entries, headerMeta, err = extractGoASTOutline(filepath.Base(target), content)
		if err != nil {
			// Fall back to line-based outline if file has syntax errors in progress.
			entries = extractGenericOutline(content, ext)
			headerMeta = "Go syntax error fallback"
		}
	} else {
		entries = extractGenericOutline(content, ext)
	}

	cleanRel := filepath.ToSlash(strings.TrimSpace(relPath))
	if len(entries) == 0 {
		return fmt.Sprintf("%s (%d lines): no top-level declarations detected. Use read_file to inspect directly.", cleanRel, totalLines), "0 symbols"
	}

	var sb strings.Builder
	if headerMeta != "" {
		fmt.Fprintf(&sb, "%s (%d lines, %s):\n", cleanRel, totalLines, headerMeta)
	} else {
		fmt.Fprintf(&sb, "%s (%d lines):\n", cleanRel, totalLines)
	}

	emitted := 0
	for _, e := range entries {
		if emitted >= outlineMaxSymbols {
			fmt.Fprintf(&sb, "... (+%d more declarations omitted)\n", len(entries)-emitted)
			break
		}
		var line string
		if e.EndLine > e.StartLine {
			line = fmt.Sprintf("L%d-%d  %s\n", e.StartLine, e.EndLine, e.Signature)
		} else {
			line = fmt.Sprintf("L%d  %s\n", e.StartLine, e.Signature)
		}
		if sb.Len()+len(line) > outlineMaxChars {
			fmt.Fprintf(&sb, "... (+%d more declarations omitted)\n", len(entries)-emitted)
			break
		}
		sb.WriteString(line)
		emitted++
	}
	return strings.TrimRight(sb.String(), "\n"), fmt.Sprintf("%d symbol(s)", emitted)
}

func extractGoASTOutline(filename, src string) ([]outlineEntry, string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, parser.SkipObjectResolution)
	if err != nil && file == nil {
		return nil, "", err
	}
	meta := fmt.Sprintf("package %s, %d imports", file.Name.Name, len(file.Imports))
	var entries []outlineEntry
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			start := fset.Position(d.Pos()).Line
			end := fset.Position(d.End()).Line
			sig := formatGoFuncSignature(fset, d)
			entries = append(entries, outlineEntry{
				Kind:      "func",
				Name:      d.Name.Name,
				Signature: sig,
				StartLine: start,
				EndLine:   end,
			})
		case *ast.GenDecl:
			if d.Tok == token.IMPORT {
				continue
			}
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					start := fset.Position(s.Pos()).Line
					end := fset.Position(s.End()).Line
					sig := formatGoTypeSpec(fset, s)
					entries = append(entries, outlineEntry{
						Kind:      "type",
						Name:      s.Name.Name,
						Signature: sig,
						StartLine: start,
						EndLine:   end,
					})
				case *ast.ValueSpec:
					start := fset.Position(s.Pos()).Line
					end := fset.Position(s.End()).Line
					names := make([]string, 0, len(s.Names))
					for _, n := range s.Names {
						if n.Name != "_" {
							names = append(names, n.Name)
						}
					}
					if len(names) == 0 {
						continue
					}
					kind := strings.ToLower(d.Tok.String())
					sig := kind + " " + strings.Join(names, ", ")
					if s.Type != nil {
						sig += " " + compactASTNode(fset, s.Type, 48)
					}
					entries = append(entries, outlineEntry{
						Kind:      kind,
						Name:      names[0],
						Signature: sig,
						StartLine: start,
						EndLine:   end,
					})
				}
			}
		}
	}
	return entries, meta, err
}

func formatGoFuncSignature(fset *token.FileSet, fn *ast.FuncDecl) string {
	var sb strings.Builder
	sb.WriteString("func ")
	if fn.Recv != nil && len(fn.Recv.List) > 0 {
		sb.WriteByte('(')
		sb.WriteString(compactFieldList(fset, fn.Recv))
		sb.WriteString(") ")
	}
	sb.WriteString(fn.Name.Name)
	sb.WriteByte('(')
	if fn.Type.Params != nil {
		sb.WriteString(compactFieldList(fset, fn.Type.Params))
	}
	sb.WriteByte(')')
	if fn.Type.Results != nil && len(fn.Type.Results.List) > 0 {
		res := compactFieldList(fset, fn.Type.Results)
		if len(fn.Type.Results.List) > 1 || (len(fn.Type.Results.List) == 1 && len(fn.Type.Results.List[0].Names) > 0) {
			sb.WriteString(" (")
			sb.WriteString(res)
			sb.WriteByte(')')
		} else {
			sb.WriteByte(' ')
			sb.WriteString(res)
		}
	}
	s := sb.String()
	if len(s) > 140 {
		s = s[:137] + "..."
	}
	return s
}

func formatGoTypeSpec(fset *token.FileSet, ts *ast.TypeSpec) string {
	switch t := ts.Type.(type) {
	case *ast.StructType:
		fields := []string{}
		if t.Fields != nil {
			for _, f := range t.Fields.List {
				if len(f.Names) == 0 {
					fields = append(fields, compactASTNode(fset, f.Type, 24))
				} else {
					for _, n := range f.Names {
						fields = append(fields, n.Name)
					}
				}
				if len(fields) >= 6 {
					break
				}
			}
		}
		extra := ""
		if t.Fields != nil && t.Fields.NumFields() > len(fields) {
			extra = fmt.Sprintf(", +%d", t.Fields.NumFields()-len(fields))
		}
		if len(fields) == 0 {
			return fmt.Sprintf("type %s struct{}", ts.Name.Name)
		}
		return fmt.Sprintf("type %s struct { %s%s }", ts.Name.Name, strings.Join(fields, ", "), extra)
	case *ast.InterfaceType:
		methods := []string{}
		if t.Methods != nil {
			for _, m := range t.Methods.List {
				if len(m.Names) == 0 {
					methods = append(methods, compactASTNode(fset, m.Type, 24))
				} else {
					for _, n := range m.Names {
						methods = append(methods, n.Name+"()")
					}
				}
				if len(methods) >= 6 {
					break
				}
			}
		}
		if len(methods) == 0 {
			return fmt.Sprintf("type %s interface{}", ts.Name.Name)
		}
		return fmt.Sprintf("type %s interface { %s }", ts.Name.Name, strings.Join(methods, ", "))
	default:
		return fmt.Sprintf("type %s %s", ts.Name.Name, compactASTNode(fset, ts.Type, 60))
	}
}

func compactFieldList(fset *token.FileSet, fl *ast.FieldList) string {
	if fl == nil || len(fl.List) == 0 {
		return ""
	}
	parts := make([]string, 0, len(fl.List))
	for _, f := range fl.List {
		typ := compactASTNode(fset, f.Type, 40)
		if len(f.Names) == 0 {
			parts = append(parts, typ)
			continue
		}
		names := make([]string, len(f.Names))
		for i, n := range f.Names {
			names[i] = n.Name
		}
		parts = append(parts, strings.Join(names, ", ")+" "+typ)
	}
	return strings.Join(parts, ", ")
}

func compactASTNode(fset *token.FileSet, node ast.Node, maxLen int) string {
	var buf bytes.Buffer
	_ = printer.Fprint(&buf, fset, node)
	s := strings.Join(strings.Fields(buf.String()), " ")
	if maxLen > 3 && len(s) > maxLen {
		return s[:maxLen-3] + "..."
	}
	return s
}

func extractGenericOutline(content, ext string) []outlineEntry {
	lines := strings.Split(content, "\n")
	if ext == ".py" {
		return extractPythonOutline(lines)
	}
	var entries []outlineEntry
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*") {
			continue
		}
		var kind, name string
		if m := declarations.FindStringSubmatch(raw); m != nil {
			kind, name = m[1], m[2]
		} else if m := reArrowDecl.FindStringSubmatch(raw); m != nil {
			kind, name = m[1], m[2]
		} else {
			continue
		}
		// Skip indented local variables (2-space or 4-space indented inside functions/blocks).
		indent := len(leadingWhitespace(raw))
		if indent > 0 && (kind == "const" || kind == "let" || kind == "var") {
			continue
		}
		endLine := findBraceBlockEnd(lines, i)
		sig := trimmed
		if idx := strings.IndexByte(sig, '{'); idx > 0 {
			sig = strings.TrimSpace(sig[:idx])
		}
		if len(sig) > 120 {
			sig = sig[:117] + "..."
		}
		entries = append(entries, outlineEntry{
			Kind:      kind,
			Name:      name,
			Signature: sig,
			StartLine: i + 1,
			EndLine:   endLine + 1,
		})
	}
	return entries
}

func extractPythonOutline(lines []string) []outlineEntry {
	var entries []outlineEntry
	for i, raw := range lines {
		m := rePythonDecl.FindStringSubmatch(raw)
		if m == nil {
			continue
		}
		indent := len(m[1])
		kind := m[2]
		name := m[3]
		end := i
		for j := i + 1; j < len(lines); j++ {
			t := strings.TrimSpace(lines[j])
			if t == "" || strings.HasPrefix(t, "#") {
				continue
			}
			nextIndent := len(leadingWhitespace(lines[j]))
			if nextIndent <= indent {
				break
			}
			end = j
		}
		sig := strings.TrimSuffix(strings.TrimSpace(raw), ":")
		if indent > 0 {
			sig = "  " + sig
		}
		if len(sig) > 120 {
			sig = sig[:117] + "..."
		}
		entries = append(entries, outlineEntry{
			Kind:      kind,
			Name:      name,
			Signature: sig,
			StartLine: i + 1,
			EndLine:   end + 1,
		})
	}
	return entries
}

// findBraceBlockEnd scans forward from startIdx to locate the matching closing brace
// of a declaration block, returning startIdx for single-line declarations.
func findBraceBlockEnd(lines []string, startIdx int) int {
	depth := 0
	opened := false
	limit := min(len(lines), startIdx+400)
	for i := startIdx; i < limit; i++ {
		line := lines[i]
		inSingle, inDouble, inBacktick := false, false, false
		for k := 0; k < len(line); k++ {
			ch := line[k]
			if ch == '\\' && (inSingle || inDouble) {
				k++
				continue
			}
			if !inSingle && !inDouble && !inBacktick && ch == '/' && k+1 < len(line) && line[k+1] == '/' {
				break
			}
			switch ch {
			case '\'':
				if !inDouble && !inBacktick {
					inSingle = !inSingle
				}
			case '"':
				if !inSingle && !inBacktick {
					inDouble = !inDouble
				}
			case '`':
				if !inSingle && !inDouble {
					inBacktick = !inBacktick
				}
			case ';':
				if !inSingle && !inDouble && !inBacktick && !opened {
					return startIdx
				}
			case '{':
				if !inSingle && !inDouble && !inBacktick {
					depth++
					opened = true
				}
			case '}':
				if !inSingle && !inDouble && !inBacktick && opened {
					depth--
					if depth == 0 {
						return i
					}
				}
			}
		}
		if !opened && i > startIdx+2 {
			return startIdx
		}
	}
	return startIdx
}
