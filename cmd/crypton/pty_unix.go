//go:build !windows

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

type pipePTY struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
}

func (p *pipePTY) Read(buf []byte) (int, error)  { return p.stdout.Read(buf) }
func (p *pipePTY) Write(buf []byte) (int, error) { return p.stdin.Write(buf) }
func (p *pipePTY) Resize(_, _ int) error         { return nil }
func (p *pipePTY) Close() error {
	_ = p.stdin.Close()
	_ = p.stdout.Close()
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
		_, _ = p.cmd.Process.Wait()
	}
	return nil
}

func availableShells() []shellInfo {
	var shells []shellInfo
	if p, err := exec.LookPath("bash"); err == nil && p != "" {
		shells = append(shells, shellInfo{ID: "bash", Label: "Bash", Path: p})
	}
	if p, err := exec.LookPath("sh"); err == nil && p != "" {
		shells = append(shells, shellInfo{ID: "sh", Label: "sh", Path: p})
	}
	return shells
}

func startPTY(shellID, cwd string, _, _ int) (ptySession, error) {
	var bin string
	switch strings.ToLower(strings.TrimSpace(shellID)) {
	case "", "bash":
		bin = findCLIBinary("bash", "sh")
	case "sh":
		bin = findCLIBinary("sh")
	default:
		bin = findCLIBinary("bash", "sh")
	}
	if bin == "" {
		return nil, fmt.Errorf("no shell found")
	}
	cmd := exec.Command(bin)
	if dir := strings.TrimSpace(cwd); dir != "" {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			cmd.Dir = dir
		}
	}
	if cmd.Dir == "" {
		cmd.Dir, _ = os.UserHomeDir()
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return nil, err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		stdin.Close()
		stdout.Close()
		return nil, err
	}
	return &pipePTY{cmd: cmd, stdin: stdin, stdout: stdout}, nil
}
