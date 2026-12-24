package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func readPkgScripts(pkgPath string) map[string]string {
	raw, err := os.ReadFile(pkgPath)
	if err != nil || len(raw) > 256*1024 {
		return nil
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(raw, &pkg) != nil {
		return nil
	}
	return pkg.Scripts
}

func detectNodeManager(dir string) string {
	switch {
	case fileExists(filepath.Join(dir, "bun.lockb")) || fileExists(filepath.Join(dir, "bun.lock")):
		return "bun"
	case fileExists(filepath.Join(dir, "pnpm-lock.yaml")):
		return "pnpm"
	case fileExists(filepath.Join(dir, "yarn.lock")):
		return "yarn"
	default:
		return "npm"
	}
}

// detectProjectToolchain inspects the workspace root (and common client/frontend subdir)
// in <2ms without running subprocesses, returning a concise verification hint for the agent.
func detectProjectToolchain(root string) string {
	if strings.TrimSpace(root) == "" {
		return ""
	}
	var hints []string

	if fileExists(filepath.Join(root, "go.mod")) {
		hints = append(hints, "Go (go test ./..., go build ./...)")
	}
	if fileExists(filepath.Join(root, "Cargo.toml")) {
		hints = append(hints, "Rust (cargo test, cargo check)")
	}
	if fileExists(filepath.Join(root, "pyproject.toml")) || fileExists(filepath.Join(root, "pytest.ini")) || fileExists(filepath.Join(root, "requirements.txt")) {
		hints = append(hints, "Python (pytest)")
	}

	inspectNode := func(dir, label string) {
		pkgPath := filepath.Join(dir, "package.json")
		if !fileExists(pkgPath) {
			return
		}
		mgr := detectNodeManager(dir)
		scripts := readPkgScripts(pkgPath)
		var cmds []string
		for _, s := range []string{"test", "build", "typecheck", "lint"} {
			if scripts != nil && scripts[s] != "" {
				if s == "test" && mgr == "npm" {
					cmds = append(cmds, "npm test")
				} else {
					cmds = append(cmds, mgr+" run "+s)
				}
			}
		}
		if len(cmds) > 0 {
			hints = append(hints, label+" ("+strings.Join(cmds, ", ")+")")
		} else {
			hints = append(hints, label+" ("+mgr+")")
		}
	}

	inspectNode(root, "Node")
	for _, sub := range []string{"client", "web", "frontend"} {
		inspectNode(filepath.Join(root, sub), "Node/"+sub)
	}

	if len(hints) == 0 {
		return ""
	}
	return "Detected project toolchain: " + strings.Join(hints, " | ")
}
