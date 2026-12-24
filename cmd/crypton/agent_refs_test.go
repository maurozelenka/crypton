package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadMultipleFilesReadsBatchUnderBudget(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.go"), []byte("package main\nfunc Alpha() {}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "b.go"), []byte("package main\nfunc Beta() {}\n"), 0o644)

	out, summary := readMultipleFiles(dir, []string{"a.go", "b.go"}, 50)
	if !strings.Contains(out, "=== a.go ===") || !strings.Contains(out, "func Beta()") {
		t.Fatalf("expected both files in batch output, got:\n%s", out)
	}
	if summary != "Read 2/2 files" {
		t.Fatalf("unexpected summary: %q", summary)
	}
}

func TestFindSymbolReferencesWholeWordOnly(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.go"), []byte("package main\nfunc runLoop() {}\nfunc runLoopExtra() {}\nfunc main() { runLoop() }\n"), 0o644)

	out, summary := findSymbolReferences(context.Background(), dir, "runLoop", 20)
	if !strings.Contains(out, "a.go:2:") || !strings.Contains(out, "a.go:4:") {
		t.Fatalf("expected exact whole-word hits on lines 2 and 4, got:\n%s", out)
	}
	if strings.Contains(out, "runLoopExtra") {
		t.Fatalf("expected partial match runLoopExtra to be ignored, got:\n%s", out)
	}
	if summary != "2 references" {
		t.Fatalf("unexpected summary: %q", summary)
	}
}

func TestAgentStatsRingCapsAndRecords(t *testing.T) {
	ring := &agentStatsRing{cap: 2}
	for i := 0; i < 3; i++ {
		l := newTurnLedger()
		l.recordTool("edit_file", map[string]any{"path": "a.go"}, "Applied")
		ring.record("model-"+string(rune('a'+i)), "native", l)
	}
	snap := ring.snapshot()
	if len(snap) != 2 || snap[0].Model != "model-b" || snap[1].Model != "model-c" {
		t.Fatalf("expected ring to retain last 2 runs, got %+v", snap)
	}
}
