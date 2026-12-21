//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/UserExistsError/conpty"
)

type windowsPTY struct {
	cpty *conpty.ConPty
}

func (w *windowsPTY) Read(p []byte) (int, error)       { return w.cpty.Read(p) }
func (w *windowsPTY) Write(p []byte) (int, error)      { return w.cpty.Write(p) }
func (w *windowsPTY) Resize(cols, rows int) error      { return w.cpty.Resize(cols, rows) }
func (w *windowsPTY) Close() error                     { return w.cpty.Close() }

func availableShells() []shellInfo {
	var shells []shellInfo
	if p, err := exec.LookPath("pwsh.exe"); err == nil && p != "" {
		shells = append(shells, shellInfo{ID: "powershell", Label: "PowerShell 7", Path: p})
	} else if p, err := exec.LookPath("powershell.exe"); err == nil && p != "" {
		shells = append(shells, shellInfo{ID: "powershell", Label: "PowerShell", Path: p})
	} else {
		fallback := filepath.Join(os.Getenv("WINDIR"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		if _, err := os.Stat(fallback); err == nil {
			shells = append(shells, shellInfo{ID: "powershell", Label: "PowerShell", Path: fallback})
		}
	}
	if p, err := exec.LookPath("cmd.exe"); err == nil && p != "" {
		shells = append(shells, shellInfo{ID: "cmd", Label: "CMD", Path: p})
	}
	if p, err := exec.LookPath("bash.exe"); err == nil && p != "" {
		shells = append(shells, shellInfo{ID: "bash", Label: "Bash", Path: p})
	} else {
		gitBash := filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "bash.exe")
		if _, err := os.Stat(gitBash); err == nil {
			shells = append(shells, shellInfo{ID: "bash", Label: "Git Bash", Path: gitBash})
		}
	}
	return shells
}

func startPTY(shellID, cwd string, cols, rows int) (ptySession, error) {
	cols = clampInt(cols, 20, 400, 100)
	rows = clampInt(rows, 5, 120, 28)

	var cmdLine string
	switch strings.ToLower(strings.TrimSpace(shellID)) {
	case "", "powershell", "pwsh":
		if p, err := exec.LookPath("pwsh.exe"); err == nil && p != "" {
			cmdLine = `"` + p + `" -NoLogo`
		} else if p, err := exec.LookPath("powershell.exe"); err == nil && p != "" {
			cmdLine = `"` + p + `" -NoLogo`
		} else {
			cmdLine = "powershell.exe -NoLogo"
		}
	case "cmd":
		cmdLine = "cmd.exe"
	case "bash":
		if p, err := exec.LookPath("bash.exe"); err == nil && p != "" {
			cmdLine = `"` + p + `"`
		} else {
			gitBash := filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "bash.exe")
			if _, err := os.Stat(gitBash); err == nil {
				cmdLine = `"` + gitBash + `"`
			} else {
				return nil, fmt.Errorf("bash not found")
			}
		}
	default:
		return nil, fmt.Errorf("unsupported shell: %s", shellID)
	}

	dir := strings.TrimSpace(cwd)
	if dir != "" {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			dir = ""
		}
	}
	if dir == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			dir = home
		} else {
			dir, _ = os.Getwd()
		}
	}

	cpty, err := conpty.Start(
		cmdLine,
		conpty.ConPtyWorkDir(dir),
		conpty.ConPtyDimensions(cols, rows),
	)
	if err != nil {
		return nil, err
	}
	return &windowsPTY{cpty: cpty}, nil
}
