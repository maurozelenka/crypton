package main

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

var reANSIEscape = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)

func stripANSIEscapes(s string) string {
	if !strings.ContainsRune(s, '\x1b') {
		return s
	}
	return reANSIEscape.ReplaceAllString(s, "")
}

type liveOutput struct {
	mu        sync.Mutex
	capture   *terminalOutput
	emit      func(string)
	carry     []byte
	remaining int
	onChunk   func()
}

func (out *liveOutput) Write(p []byte) (int, error) {
	if out.onChunk != nil {
		out.onChunk()
	}
	out.mu.Lock()
	defer out.mu.Unlock()
	// Always feed the bounded head+tail summary buffer even after live SSE chunk
	// streaming reaches its display cap, so trailing build/test errors are never lost.
	if out.capture != nil && len(p) > 0 {
		_, _ = out.capture.Write(p)
	}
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
	if cut > 0 && out.emit != nil {
		out.emit(string(chunk[:cut]))
	}
	out.carry = append([]byte(nil), chunk[cut:]...)
	if out.remaining == 0 && out.emit != nil {
		out.emit("\n[Live output limit reached]\n")
	}
	return len(p), nil
}

func (out *liveOutput) flushCarry() {
	out.mu.Lock()
	defer out.mu.Unlock()
	if len(out.carry) > 0 {
		if out.emit != nil {
			out.emit(string(out.carry))
		}
		out.carry = nil
	}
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
	return runLiveCommandWithTimeouts(ctx, root, command, 5*time.Minute, 60*time.Second, emit)
}

func runLiveCommandWithTimeouts(
	ctx context.Context,
	root, command string,
	totalTimeout, idleTimeout time.Duration,
	emit func(string),
) (string, string) {
	absRoot, err := safeWorkspacePath(root, "")
	if err != nil {
		return "Error: " + err.Error(), "Invalid workspace"
	}
	if strings.TrimSpace(command) == "" {
		return "Error: empty command", "Empty command"
	}
	if totalTimeout <= 0 {
		totalTimeout = 5 * time.Minute
	}
	runCtx, cancel := context.WithTimeout(ctx, totalTimeout)
	defer cancel()

	var idleTimedOut atomic.Bool
	var lastActivity atomic.Int64
	lastActivity.Store(time.Now().UnixNano())

	doneWatch := make(chan struct{})
	defer close(doneWatch)
	if idleTimeout > 0 {
		poll := idleTimeout / 4
		if poll < 50*time.Millisecond {
			poll = 50 * time.Millisecond
		}
		if poll > time.Second {
			poll = time.Second
		}
		go func() {
			ticker := time.NewTicker(poll)
			defer ticker.Stop()
			for {
				select {
				case <-doneWatch:
					return
				case <-runCtx.Done():
					return
				case now := <-ticker.C:
					last := time.Unix(0, lastActivity.Load())
					if now.Sub(last) >= idleTimeout {
						idleTimedOut.Store(true)
						cancel()
						return
					}
				}
			}
		}()
	}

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
	stream := liveOutput{
		capture:   &summary,
		remaining: 256 << 10,
		onChunk: func() {
			lastActivity.Store(time.Now().UnixNano())
		},
		emit: emit,
	}
	cmd.Stdout = &stream
	cmd.Stderr = &stream
	err = cmd.Run()
	stream.flushCarry()

	output := stripANSIEscapes(summary.String())
	if idleTimedOut.Load() {
		return fmt.Sprintf("Command stopped: no output for %s (possible interactive prompt or hung process).\n%s", idleTimeout, output), "Idle timeout"
	}
	if runCtx.Err() != nil {
		return "Command stopped: " + runCtx.Err().Error() + "\n" + output, "Stopped"
	}
	if err != nil {
		status := err.Error()
		if cmd.ProcessState != nil {
			status = fmt.Sprintf("Exit %d", cmd.ProcessState.ExitCode())
		} else if emit != nil {
			emit(status)
		}
		return fmt.Sprintf("Exit error: %v\nOutput:\n%s", err, output), status
	}
	if strings.TrimSpace(output) == "" {
		output = "(Command exited with code 0, no output)"
	}
	return output, "Exit 0"
}
