package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

type doctorCheckItem struct {
	Name        string `json:"name"`
	Installed   bool   `json:"installed"`
	Path        string `json:"path,omitempty"`
	Optional    bool   `json:"optional,omitempty"`
	InstallHint string `json:"installHint,omitempty"`
}

func buildDoctorReport() map[string]any {
	totalGB, freeGB := detectMemoryGB()
	gpuName, vramGB := detectGPU()
	checkBin := func(name string, optional bool, hint string) doctorCheckItem {
		p, err := exec.LookPath(name)
		return doctorCheckItem{Name: name, Installed: err == nil, Path: p, Optional: optional, InstallHint: hint}
	}
	browserBin := findHeadlessBrowserBinary()
	checks := []doctorCheckItem{
		checkBin("git", false, "winget install Git.Git"),
		checkBin("go", false, "winget install GoLang.Go"),
		checkBin("node", false, "winget install OpenJS.NodeJS.LTS"),
		checkBin("python", true, "winget install Python.Python.3.12"),
		checkBin("ssh", true, "Add-WindowsCapability -Online -Name OpenSSH.Client~~~~0.0.1.0"),
		checkBin("ollama", true, "winget install Ollama.Ollama"),
		checkBin("gopls", true, "go install golang.org/x/tools/gopls@latest"),
		checkBin("typescript-language-server", true, "npm i -g typescript-language-server typescript"),
		checkBin("pyright-langserver", true, "npm i -g pyright"),
		{Name: "headless-browser", Installed: browserBin != "", Path: browserBin, Optional: true, InstallHint: "Install Microsoft Edge or Google Chrome"},
	}
	byName := map[string]bool{}
	for _, c := range checks {
		byName[c.Name] = c.Installed
	}
	return map[string]any{
		"os":            runtime.GOOS + "/" + runtime.GOARCH,
		"ramTotalGB":    totalGB,
		"ramFreeGB":     freeGB,
		"gpu":           gpuName,
		"vramTotalGB":   vramGB,
		"vramFreeGB":    detectFreeVRAMGB(),
		"secretBackend": platformSecretBackend(),
		"gitInstalled":  byName["git"],
		"goInstalled":   byName["go"],
		"nodeInstalled": byName["node"],
		"cliProviders":  len(cliProviderCatalog()),
		"checks":        checks,
	}
}

func (s *Server) handleSystemDoctor(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	sendJSON(w, http.StatusOK, buildDoctorReport())
}

// maybeRunCLISubcommand handles headless CLI commands before starting the GUI server.
// Returns (handled, exitCode).
func maybeRunCLISubcommand(args []string) (bool, int) {
	if len(args) == 0 {
		return false, 0
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "up":
		return false, 0
	case "doctor":
		b, _ := json.MarshalIndent(buildDoctorReport(), "", "  ")
		fmt.Println(string(b))
		return true, 0
	case "workflow":
		cwd, _ := os.Getwd()
		if len(args) >= 2 && args[1] == "run" && len(args) >= 3 {
			name := args[2]
			for _, wf := range listDeclarativeWorkflows(cwd) {
				if strings.EqualFold(wf.Name, name) {
					res, ok := runDeclarativeWorkflow(context.Background(), cwd, wf)
					b, _ := json.MarshalIndent(map[string]any{"ok": ok, "results": res}, "", "  ")
					fmt.Println(string(b))
					if ok {
						return true, 0
					}
					return true, 1
				}
			}
			fmt.Fprintf(os.Stderr, "workflow %q not found\n", name)
			return true, 1
		}
		b, _ := json.MarshalIndent(listDeclarativeWorkflows(cwd), "", "  ")
		fmt.Println(string(b))
		return true, 0
	case "thread":
		if len(args) >= 3 && args[1] == "search" {
			q := strings.Join(args[2:], " ")
			p, err := cryptonStatePath()
			if err != nil {
				fmt.Println("[]")
				return true, 0
			}
			raw, _, err := readJSONWithBackupFallback(p)
			if err != nil {
				fmt.Println("[]")
				return true, 0
			}
			b, _ := json.MarshalIndent(searchThreadsFromJSON(raw, q, 20), "", "  ")
			fmt.Println(string(b))
			return true, 0
		}
		fmt.Fprintln(os.Stderr, "usage: crypton thread search <query>")
		return true, 1
	case "usage":
		b, _ := json.MarshalIndent(defaultObservability.metricsSnapshot(), "", "  ")
		fmt.Println(string(b))
		return true, 0
	case "trace":
		b, _ := json.MarshalIndent(defaultObservability.tracesSnapshot(25), "", "  ")
		fmt.Println(string(b))
		return true, 0
	default:
		return false, 0
	}
}
