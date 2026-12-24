package main

import (
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
)

// quickVerifyEditedContent runs ultra-fast, in-process syntax checks on newly written
// source files so the coding agent can self-heal syntax errors on the very next step
// without waiting for a full build cycle.
func quickVerifyEditedContent(relPath string, content []byte) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(relPath)))
	switch ext {
	case ".json":
		if !json.Valid(content) {
			var sink any
			if err := json.Unmarshal(content, &sink); err != nil {
				return fmt.Sprintf("invalid JSON syntax in %s: %v", relPath, err)
			}
			return fmt.Sprintf("invalid JSON syntax in %s", relPath)
		}
	case ".go":
		fset := token.NewFileSet()
		if _, err := parser.ParseFile(fset, relPath, content, parser.AllErrors); err != nil {
			return fmt.Sprintf("Go syntax error in %s: %v", relPath, err)
		}
	case ".ts", ".tsx", ".js", ".jsx", ".css":
		if errMsg := checkBalancedDelimiters(string(content), ext == ".css"); errMsg != "" {
			return fmt.Sprintf("syntax error in %s: %s", relPath, errMsg)
		}
	}
	return ""
}

func isASCIILetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func canStartJSRegex(prevSig byte) bool {
	switch prevSig {
	case 0, '=', '(', '[', ',', ':', ';', '!', '&', '|', '?', '{', '}', '~', '^', '+', '-', '*', '\n':
		return true
	default:
		return false
	}
}

// checkBalancedDelimiters scans JS/TS/CSS ignoring strings, regex literals, JSX
// contractions, and comments to catch unmatched braces, brackets, or parentheses
// in <0.5ms without spawning a subprocess.
func checkBalancedDelimiters(src string, cssOnly bool) string {
	type openTok struct {
		ch   byte
		line int
	}
	var stack []openTok
	line := 1
	n := len(src)
	inLineComment := false
	inBlockComment := false
	inRegex := false
	inRegexClass := false
	var quote byte
	escaped := false
	var prevSig byte

	for i := 0; i < n; i++ {
		c := src[i]
		if c == '\n' {
			line++
			inLineComment = false
			inRegex = false
			inRegexClass = false
			if (quote == '\'' || quote == '"') && !escaped {
				quote = 0
			}
			escaped = false
			if prevSig != ')' && prevSig != ']' && prevSig != '}' {
				prevSig = '\n'
			}
			continue
		}
		if inLineComment {
			continue
		}
		if inBlockComment {
			if c == '*' && i+1 < n && src[i+1] == '/' {
				inBlockComment = false
				i++
			}
			continue
		}
		if inRegex {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '[' {
				inRegexClass = true
				continue
			}
			if c == ']' && inRegexClass {
				inRegexClass = false
				continue
			}
			if c == '/' && !inRegexClass {
				inRegex = false
				prevSig = '/'
			}
			continue
		}
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == quote {
				quote = 0
				prevSig = c
			}
			continue
		}
		if c == '/' && i+1 < n {
			if !cssOnly && src[i+1] == '/' {
				inLineComment = true
				i++
				continue
			}
			if src[i+1] == '*' {
				inBlockComment = true
				i++
				continue
			}
			if !cssOnly && canStartJSRegex(prevSig) {
				inRegex = true
				inRegexClass = false
				escaped = false
				continue
			}
		}
		if c == '"' || (!cssOnly && c == '`') {
			quote = c
			continue
		}
		if c == '\'' {
			// Skip English/JSX text contractions like "Don't" or "user's".
			if !cssOnly && i > 0 && isASCIILetter(src[i-1]) {
				continue
			}
			quote = c
			continue
		}
		switch c {
		case '{', '[', '(':
			stack = append(stack, openTok{ch: c, line: line})
		case '}', ']', ')':
			if len(stack) == 0 {
				return fmt.Sprintf("unexpected closing '%c' at line %d", c, line)
			}
			top := stack[len(stack)-1]
			expected := byte('}')
			if top.ch == '[' {
				expected = ']'
			} else if top.ch == '(' {
				expected = ')'
			}
			if c != expected {
				return fmt.Sprintf("mismatched '%c' at line %d (expected '%c' for '%c' opened at line %d)", c, line, expected, top.ch, top.line)
			}
			stack = stack[:len(stack)-1]
		}
		if c != ' ' && c != '\t' && c != '\r' {
			prevSig = c
		}
	}
	if len(stack) > 0 {
		top := stack[len(stack)-1]
		return fmt.Sprintf("unclosed '%c' opened at line %d", top.ch, top.line)
	}
	return ""
}
