package main

import (
	"path/filepath"
	"testing"
)

func TestTurnJournalPersistsRecoversCrashedTurnsAndFilters(t *testing.T) {
	p := filepath.Join(t.TempDir(), "turn_journal.json")
	j1 := newTurnJournalStore(p)

	l1 := newTurnLedger()
	l1.recordTool("edit_file", map[string]any{"path": "a.go"}, "Applied")
	j1.begin("t-1", "thr-1", "/ws/alpha", "qwen3", "native", "fix parser bug")
	j1.updateStep("t-1", 2, l1)
	j1.finish("t-1", "completed", l1)

	// Simulate an interrupted turn (begun, never finished before crash).
	j1.begin("t-2", "thr-2", "/ws/beta", "qwen3", "native", "refactor auth")
	j1.updateStep("t-2", 3, l1)

	// Reload from disk in fresh instance.
	j2 := newTurnJournalStore(p)
	all := j2.list("", "", 10)
	if len(all) != 2 {
		t.Fatalf("expected 2 journal entries, got %d", len(all))
	}
	// Newest first: t-2 should be marked interrupted after reload.
	if all[0].TurnID != "t-2" || all[0].Status != "interrupted" || all[0].LastStep != 3 {
		t.Fatalf("expected crashed turn t-2 marked interrupted at step 3, got %+v", all[0])
	}
	if all[1].TurnID != "t-1" || all[1].Status != "completed" || len(all[1].FilesModified) != 1 {
		t.Fatalf("expected completed turn t-1 with 1 modified file, got %+v", all[1])
	}

	filtered := j2.list("/ws/alpha", "", 10)
	if len(filtered) != 1 || filtered[0].TurnID != "t-1" {
		t.Fatalf("expected workspace filter to return only t-1, got %+v", filtered)
	}
}
