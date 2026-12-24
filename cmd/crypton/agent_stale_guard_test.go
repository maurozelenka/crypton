package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTurnFileTrackerBlocksExternalModification(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.go")
	if err := os.WriteFile(path, []byte("package app\n\nfunc V() int { return 1 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	tracker := newTurnFileTracker()
	// Unread file is allowed (no stale read snapshot yet).
	if err := tracker.checkBeforeMutate(path, "app.go"); err != nil {
		t.Fatalf("expected unread file to pass guard, got: %v", err)
	}

	tracker.recordPath(dir, "app.go")
	if err := tracker.checkBeforeMutate(path, "app.go"); err != nil {
		t.Fatalf("expected unchanged read file to pass guard, got: %v", err)
	}

	// Simulate external modification changing size and mtime.
	time.Sleep(15 * time.Millisecond)
	if err := os.WriteFile(path, []byte("package app\n\n// edited externally\nfunc V() int { return 2 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := tracker.checkBeforeMutate(path, "app.go")
	if err == nil || !strings.Contains(err.Error(), "changed on disk since you last read it") {
		t.Fatalf("expected stale-read conflict error, got: %v", err)
	}

	// Re-reading refreshes the tracked stamp and allows subsequent edits.
	tracker.recordPath(dir, "app.go")
	if err := tracker.checkBeforeMutate(path, "app.go"); err != nil {
		t.Fatalf("expected re-read file to pass guard again, got: %v", err)
	}

	// Deleting the file externally should also be caught.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	err = tracker.checkBeforeMutate(path, "app.go")
	if err == nil || !strings.Contains(err.Error(), "deleted externally") {
		t.Fatalf("expected external deletion error, got: %v", err)
	}
}
