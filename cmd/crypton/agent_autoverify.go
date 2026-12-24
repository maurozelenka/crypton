package main

import (
	"path/filepath"
	"strings"
)

// selectAutoVerifyCommand picks the fastest, most relevant build/test command for
// the set of files modified in an agent turn. Returns "" if no safe command applies.
func selectAutoVerifyCommand(root string, modifiedFiles []string) string {
	if strings.TrimSpace(root) == "" || len(modifiedFiles) == 0 {
		return ""
	}
	hasGo := false
	hasRust := false
	hasPy := false
	hasRootJS := false
	clientSub := ""

	for _, f := range modifiedFiles {
		norm := filepath.ToSlash(strings.TrimSpace(f))
		ext := strings.ToLower(filepath.Ext(norm))
		switch ext {
		case ".go":
			hasGo = true
		case ".rs":
			hasRust = true
		case ".py":
			hasPy = true
		case ".ts", ".tsx", ".js", ".jsx", ".css", ".vue", ".svelte":
			for _, sub := range []string{"client", "web", "frontend"} {
				if strings.HasPrefix(norm, sub+"/") {
					clientSub = sub
					break
				}
			}
			if clientSub == "" {
				hasRootJS = true
			}
		}
	}

	if hasGo && fileExists(filepath.Join(root, "go.mod")) {
		return "go test ./..."
	}
	if clientSub != "" {
		subDir := filepath.Join(root, clientSub)
		if fileExists(filepath.Join(subDir, "package.json")) {
			mgr := detectNodeManager(subDir)
			scripts := readPkgScripts(filepath.Join(subDir, "package.json"))
			if scripts != nil {
				if scripts["build"] != "" {
					if mgr == "npm" {
						return "npm --prefix " + clientSub + " run build"
					}
					return mgr + " --dir " + clientSub + " run build"
				}
				if scripts["test"] != "" {
					if mgr == "npm" {
						return "npm --prefix " + clientSub + " test"
					}
					return mgr + " --dir " + clientSub + " test"
				}
			}
		}
	}
	if hasRootJS && fileExists(filepath.Join(root, "package.json")) {
		mgr := detectNodeManager(root)
		scripts := readPkgScripts(filepath.Join(root, "package.json"))
		if scripts != nil {
			if scripts["test"] != "" {
				if mgr == "npm" {
					return "npm test"
				}
				return mgr + " run test"
			}
			if scripts["build"] != "" {
				return mgr + " run build"
			}
		}
	}
	if hasRust && fileExists(filepath.Join(root, "Cargo.toml")) {
		return "cargo check"
	}
	if hasPy && (fileExists(filepath.Join(root, "pytest.ini")) || fileExists(filepath.Join(root, "pyproject.toml"))) {
		return "pytest -q"
	}
	return ""
}
