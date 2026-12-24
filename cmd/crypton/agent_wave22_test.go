package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentStatsRingPerToolBreakdown(t *testing.T) {
	ring := &agentStatsRing{cap: 10, toolTotals: make(map[string]toolMetric)}
	l := newTurnLedger()
	l.recordToolTimed("read_file", map[string]any{"path": "a.go"}, "ok", 10)
	l.recordToolTimed("read_file", map[string]any{"path": "b.go"}, "ok", 30)
	l.recordToolTimed("edit_file", map[string]any{"path": "a.go"}, "Error: old_text not found", 12)
	ring.record("qwen3", "native", l)

	tools := ring.toolBreakdown()
	rf := tools["read_file"]
	if rf.Calls != 2 || rf.Errors != 0 || rf.AvgMs != 20 {
		t.Fatalf("unexpected read_file metrics: %+v", rf)
	}
	ef := tools["edit_file"]
	if ef.Calls != 1 || ef.Errors != 1 || ef.AvgMs != 12 {
		t.Fatalf("unexpected edit_file metrics: %+v", ef)
	}
}

func TestNearestLineHintTokenOverlapAndPatchFilesHint(t *testing.T) {
	dir := t.TempDir()
	src := "package main\n\nfunc unrelated() {}\n\nfunc calculateInvoiceDiscount(total float64, rate float64) float64 {\n\treturn total * rate\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "billing.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}

	// Typo on line 1 (rate int instead of float64) should still guide to line 5 via token overlap!
	_, err := proposePatchFiles(dir, map[string]any{
		"changes": []any{
			map[string]any{
				"path":     "billing.go",
				"old_text": "func calculateInvoiceDiscount(total float64, rate int) float64 {\n\treturn total * 0.5\n}",
				"new_text": "func calculateInvoiceDiscount(total float64, rate float64) float64 {\n\treturn total * 0.9\n}",
			},
		},
	})
	if err == nil {
		t.Fatal("expected mismatch error")
	}
	if !strings.Contains(err.Error(), "line 5") {
		t.Fatalf("expected token-overlap hint pointing to line 5, got: %v", err)
	}
}
