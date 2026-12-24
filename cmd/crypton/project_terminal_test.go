package main

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestTerminalOutputPreservesHeadAndTail(t *testing.T) {
	var out terminalOutput
	_, _ = out.Write([]byte("HEADER_MARKER\n"))
	_, _ = out.Write([]byte(strings.Repeat("middle log line\n", 1500)))
	_, _ = out.Write([]byte("FINAL_COMPILER_ERROR: undefined FooBar\n"))

	text := out.String()
	if !strings.Contains(text, "HEADER_MARKER") {
		t.Fatal("expected head marker to be preserved")
	}
	if !strings.Contains(text, "FINAL_COMPILER_ERROR: undefined FooBar") {
		t.Fatal("expected trailing error to be preserved")
	}
	if !strings.Contains(text, "bytes omitted") {
		t.Fatal("expected omitted bytes marker")
	}
}

func TestStripANSIEscapes(t *testing.T) {
	colored := "\x1b[31mERROR\x1b[0m: build \x1b[1;32mfailed\x1b[0m"
	got := stripANSIEscapes(colored)
	if got != "ERROR: build failed" {
		t.Fatalf("unexpected stripped text: %q", got)
	}
}

func TestRunLiveCommandIdleWatchdogStopsHungProcess(t *testing.T) {
	dir := t.TempDir()
	cmd := "sleep 5"
	if runtime.GOOS == "windows" {
		cmd = "Start-Sleep -Seconds 5"
	}
	start := time.Now()
	out, status := runLiveCommandWithTimeouts(context.Background(), dir, cmd, 10*time.Second, 450*time.Millisecond, nil)
	elapsed := time.Since(start)
	if status != "Idle timeout" {
		t.Fatalf("expected Idle timeout status, got %q (out=%q)", status, out)
	}
	if elapsed > 4*time.Second {
		t.Fatalf("watchdog took too long to kill hung command: %v", elapsed)
	}
}
