package main

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"
)

type liveOutput struct {
	emit      func(string)
	carry     []byte
	remaining int
}

func (out *liveOutput) Write(p []byte) (int, error) {
	if out.remaining <= 0 {
		return len(p), nil
	}
	n := min(len(p), out.remaining)
	out.remaining -= n
	chunk := append(out.carry, p[:n]...)
	cut := len(chunk)
	for i := len(chunk) - 1; i >= 0 && i >= len(chunk)-utf8.UTFMax; i-- {
		if utf8.RuneStart(chunk[i]) {
			if !utf8.FullRune(chunk[i:]) {
				cut = i
			}
			break
		}
	}
	if cut > 0 {
		out.emit(string(chunk[:cut]))
	}
	out.carry = append([]byte(nil), chunk[cut:]...)
	if out.remaining == 0 {
		out.emit("\n[Live output limit reached]\n")
	}
	return len(p), nil
}

func streamTerminal(w http.ResponseWriter, r *http.Request, b projectRequest) {
	if b.Action != "run" || strings.TrimSpace(b.Value) == "" {
		sendJSON(w, 400, map[string]string{"error": "Enter a command"})
		return
	}
	setSSEHeaders(w)
	f, _ := w.(http.Flusher)
	if f != nil {
		f.Flush()
	}
	_, status := runLiveCommand(r.Context(), b.Root, b.Value, func(chunk string) {
		emitSSE(w, f, map[string]string{"output": chunk})
	})
	emitSSE(w, f, map[string]any{"done": true, "summary": status})
}

func runLiveCommand(ctx context.Context, root, command string, emit func(string)) (string, string) {
	absRoot, err := safeWorkspacePath(root, "")
	if err != nil {
		return "Error: " + err.Error(), "Invalid workspace"
	}
	if strings.TrimSpace(command) == "" {
		return "Error: empty command", "Empty command"
	}
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(runCtx, "powershell", "-NoProfile", "-NonInteractive", "-Command", "[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false); "+command)
	} else {
		cmd = exec.CommandContext(runCtx, "sh", "-c", command)
	}
	cmd.Dir = absRoot
	cmd.WaitDelay = 2 * time.Second
	hideCmdWindow(cmd)
	configureTerminal(cmd)
	var summary terminalOutput
	stream := liveOutput{remaining: 256 << 10, emit: func(s string) { summary.Write([]byte(s)); emit(s) }}
	cmd.Stdout = &stream
	cmd.Stderr = &stream
	err = cmd.Run()
	if len(stream.carry) > 0 {
		stream.emit(string(stream.carry))
	}
	output := summary.buf.String()
	if summary.truncated {
		output += "\n... [output truncated]"
	}
	if runCtx.Err() != nil {
		return "Command stopped: " + runCtx.Err().Error() + "\n" + output, "Stopped"
	}
	if err != nil {
		status := err.Error()
		if cmd.ProcessState != nil {
			status = fmt.Sprintf("Exit %d", cmd.ProcessState.ExitCode())
		} else {
			emit(status)
		}
		return fmt.Sprintf("Exit error: %v\nOutput:\n%s", err, output), status
	}
	if strings.TrimSpace(output) == "" {
		output = "(Command exited with code 0, no output)"
	}
	return output, "Exit 0"
}
