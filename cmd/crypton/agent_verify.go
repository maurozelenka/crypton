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
	}
	return ""
}
