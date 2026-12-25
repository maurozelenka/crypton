package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

func buildDoctorReport() map[string]any {
	totalGB, freeGB := detectMemoryGB()
	gpuName, vramGB := detectGPU()
	_, gitErr := exec.LookPath("git")
	_, goErr := exec.LookPath("go")
	_, nodeErr := exec.LookPath("node")
	return map[string]any{
		"os":            runtime.GOOS + "/" + runtime.GOARCH,
		"ramTotalGB":    totalGB,
		"ramFreeGB":     freeGB,
		"gpu":           gpuName,
		"vramTotalGB":   vramGB,
		"vramFreeGB":    detectFreeVRAMGB(),
		"secretBackend": platformSecretBackend(),
		"gitInstalled":  gitErr == nil,
		"goInstalled":   goErr == nil,
		"nodeInstalled": nodeErr == nil,
		"cliProviders":  len(cliProviderCatalog()),
	}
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
