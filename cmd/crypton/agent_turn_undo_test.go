package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestTurnRollbackRestoresModifiedAndDeletesCreatedFiles(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "main.go")
	if err := os.WriteFile(existing, []byte("package main\n// original\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var store turnRollbackStore
	// Edit existing file twice in the same turn.
	p1, err := proposeFile(dir, "edit_file", map[string]any{
		"path":     "main.go",
		"old_text": "// original",
		"new_text": "// edit 1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := p1.commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	store.record("turn-42", *p1)

	p2, err := proposeFile(dir, "edit_file", map[string]any{
		"path":     "main.go",
		"old_text": "// edit 1",
		"new_text": "// edit 2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := p2.commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	store.record("turn-42", *p2)

	// Create a brand new file in the same turn.
	p3, err := proposeFile(dir, "write_file", map[string]any{
		"path":    "extra.go",
		"content": "package main\n// new file\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := p3.commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	store.record("turn-42", *p3)

	restored, err := store.rollback(context.Background(), "turn-42", dir)
	if err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
	if len(restored) != 2 {
		t.Fatalf("expected 2 rolled-back files, got %v", restored)
	}
	got, err := os.ReadFile(existing)
	if err != nil || string(got) != "package main\n// original\n" {
		t.Fatalf("expected original content restored, got %q (err=%v)", string(got), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "extra.go")); !os.IsNotExist(err) {
		t.Fatalf("expected newly created extra.go to be removed on rollback")
	}
}
