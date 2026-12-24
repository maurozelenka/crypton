package main

import (
	"strings"
	"testing"
)

func TestAgentLoopGuardBlocksRepeatedFailingCall(t *testing.T) {
	g := newAgentLoopGuard()
	args := `{"path":"missing.go"}`

	if _, blocked := g.checkBefore("edit_file", args); blocked {
		t.Fatal("first attempt should not be blocked")
	}
	if hint := g.recordResult("edit_file", args, "Error: file not found"); hint != "" {
		t.Fatalf("expected no hint on first failure, got %q", hint)
	}
	if _, blocked := g.checkBefore("edit_file", args); blocked {
		t.Fatal("second attempt should not be blocked yet")
	}
	hint := g.recordResult("edit_file", args, "Error: file not found")
	if !strings.Contains(hint, "failed twice") {
		t.Fatalf("expected second-failure hint, got %q", hint)
	}
	msg, blocked := g.checkBefore("edit_file", args)
	if !blocked || !strings.Contains(msg, "blocked repeated failing call") {
		t.Fatalf("expected third identical attempt to be blocked, blocked=%v msg=%q", blocked, msg)
	}
}

func TestAgentLoopGuardConsecutiveErrorStreakResetsOnSuccess(t *testing.T) {
	g := newAgentLoopGuard()
	for i := 0; i < 3; i++ {
		if h := g.recordResult("run_command", `{"command":"cmd`+string(rune('a'+i))+`"}`, "Error: exit 1"); h != "" {
			t.Fatalf("unexpected early hint at %d: %q", i, h)
		}
	}
	h4 := g.recordResult("run_command", `{"command":"cmdd"}`, "Error: exit 1")
	if !strings.Contains(h4, "4 consecutive tool errors") {
		t.Fatalf("expected consecutive error streak hint, got %q", h4)
	}
	// Success resets the streak.
	g.recordResult("read_file", `{"path":"ok.go"}`, "package main")
	if h := g.recordResult("run_command", `{"command":"cmde"}`, "Error: exit 1"); h != "" {
		t.Fatalf("expected streak to reset after success, got %q", h)
	}
}

func TestTurnLedgerTracksFilesToolsAndCompaction(t *testing.T) {
	l := newTurnLedger()
	if ev := l.summaryEvent(); ev != nil {
		t.Fatal("empty ledger should not emit summary")
	}
	l.recordTool("read_file", map[string]any{"path": "a.go"}, "package main")
	l.recordTool("edit_file", map[string]any{"path": "a.go"}, "Applied edit_file to a.go")
	l.recordTool("edit_file", map[string]any{"path": "a.go"}, "Applied edit_file to a.go")
	l.recordTool("write_file", map[string]any{"path": "b.go"}, "Error: permission denied")
	l.recordTool("run_command", map[string]any{"command": "go test ./..."}, "ok")
	l.recordCompaction(4200)

	ev := l.summaryEvent()
	if ev == nil {
		t.Fatal("expected summary event")
	}
	files, _ := ev["filesModified"].([]string)
	if len(files) != 1 || files[0] != "a.go" {
		t.Fatalf("expected deduplicated successful modified files [a.go], got %v", files)
	}
	if ev["toolsRun"] != 5 || ev["commandsRun"] != 1 || ev["failedTools"] != 1 || ev["compactedChars"] != 4200 {
		t.Fatalf("unexpected ledger stats: %+v", ev)
	}
}
