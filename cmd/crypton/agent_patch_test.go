package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPatchFilesTransactionalSuccessAndFailure(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "a.go")
	f2 := filepath.Join(dir, "b.go")
	_ = os.WriteFile(f1, []byte("package main\nfunc OldName() {}\n"), 0o644)
	_ = os.WriteFile(f2, []byte("package main\nfunc call() {\n\tOldName()\n}\n"), 0o644)

	// Invalid second change must reject the entire bundle before touching disk.
	_, err := proposePatchFiles(dir, map[string]any{
		"changes": []any{
			map[string]any{"path": "a.go", "old_text": "OldName", "new_text": "NewName"},
			map[string]any{"path": "b.go", "old_text": "DOES_NOT_EXIST", "new_text": "NewName"},
		},
	})
	if err == nil {
		t.Fatal("expected bundle with missing target to fail validation")
	}

	// Valid multi-file bundle with fuzzy indent in b.go.
	bundle, err := proposePatchFiles(dir, map[string]any{
		"changes": []any{
			map[string]any{"path": "a.go", "old_text": "func OldName() {}", "new_text": "func NewName() {}"},
			map[string]any{"path": "b.go", "old_text": "func call() {\n    OldName()\n}", "new_text": "func call() {\n    NewName()\n}"},
		},
	})
	if err != nil {
		t.Fatalf("proposePatchFiles failed: %v", err)
	}
	diff, err := bundle.preview()
	if err != nil || !strings.Contains(diff, "--- a.go") || !strings.Contains(diff, "--- b.go") {
		t.Fatalf("unexpected bundle preview: err=%v diff=%q", err, diff)
	}
	if err := bundle.commit(context.Background()); err != nil {
		t.Fatalf("commit failed: %v", err)
	}
	b1, _ := os.ReadFile(f1)
	b2, _ := os.ReadFile(f2)
	if !strings.Contains(string(b1), "func NewName()") || !strings.Contains(string(b2), "\tNewName()") {
		t.Fatalf("unexpected files after commit:\na.go=%q\nb.go=%q", string(b1), string(b2))
	}
}

func TestParsePlanStepsAndDigest(t *testing.T) {
	steps, err := parsePlanSteps(map[string]any{
		"steps": []any{
			map[string]any{"title": "Inspect parser", "status": "done"},
			map[string]any{"title": "Fix bug", "status": "in_progress"},
			map[string]any{"title": "Add test", "status": "unknown"},
		},
	})
	if err != nil || len(steps) != 3 {
		t.Fatalf("expected 3 steps, err=%v steps=%+v", err, steps)
	}
	if steps[2].Status != "pending" {
		t.Fatalf("expected invalid status normalized to pending, got %q", steps[2].Status)
	}
	digest := formatPlanDigest(steps)
	if !strings.Contains(digest, "[done] Inspect parser") || !strings.Contains(digest, "[in_progress] Fix bug") {
		t.Fatalf("unexpected plan digest: %q", digest)
	}
}
