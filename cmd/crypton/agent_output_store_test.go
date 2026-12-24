package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestToolOutputStoreSpillPaginateAndQuery(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "spills")
	store := newToolOutputStore(dir)
	defer store.cleanup()

	var sb strings.Builder
	for i := 1; i <= 250; i++ {
		if i == 137 {
			sb.WriteString("FAIL: TestCriticalParser expected 42 got 0\n")
		} else {
			fmt.Fprintf(&sb, "ok package/subpkg/test_%03d 0.001s\n", i)
		}
	}
	id, totalBytes, totalLines, err := store.store("run_command", sb.String())
	if err != nil {
		t.Fatalf("store failed: %v", err)
	}
	if !isValidOutputID(id) {
		t.Fatalf("unexpected output id format: %q", id)
	}
	if totalBytes != sb.Len() || totalLines < 250 {
		t.Fatalf("unexpected metadata: bytes=%d lines=%d", totalBytes, totalLines)
	}

	// Query middle line that would have been omitted by head+tail trim.
	res, summary, err := store.read(id, 0, 20, "TestCriticalParser")
	if err != nil {
		t.Fatalf("query read failed: %v", err)
	}
	if !strings.Contains(res, "L137: FAIL: TestCriticalParser") {
		t.Fatalf("expected matching line L137, got:\n%s", res)
	}
	if summary != "1 match(es)" {
		t.Fatalf("unexpected summary: %q", summary)
	}

	// Paginated line slice.
	page, pSummary, err := store.read(id, 135, 5, "")
	if err != nil {
		t.Fatalf("page read failed: %v", err)
	}
	if !strings.Contains(page, "137: FAIL: TestCriticalParser") || pSummary != "Lines 135-139" {
		t.Fatalf("unexpected page (%q):\n%s", pSummary, page)
	}
}

func TestToolOutputStoreEvictsOldestAndRejectsTraversal(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "evict")
	store := newToolOutputStore(dir)
	store.maxFiles = 2
	defer store.cleanup()

	id1, _, _, err := store.store("run_command", "first")
	if err != nil {
		t.Fatal(err)
	}
	id2, _, _, err := store.store("run_command", "second")
	if err != nil {
		t.Fatal(err)
	}
	id3, _, _, err := store.store("run_command", "third")
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := store.read(id1, 1, 10, ""); err == nil {
		t.Fatalf("expected evicted %s to fail", id1)
	}
	if _, err := os.Stat(filepath.Join(dir, id1+".txt")); !os.IsNotExist(err) {
		t.Fatalf("expected evicted file %s to be deleted from disk", id1)
	}
	if _, _, err := store.read(id2, 1, 10, ""); err != nil {
		t.Fatalf("expected %s to remain readable: %v", id2, err)
	}
	if _, _, err := store.read(id3, 1, 10, ""); err != nil {
		t.Fatalf("expected %s to remain readable: %v", id3, err)
	}
	if _, _, err := store.read("../secret", 1, 10, ""); err == nil {
		t.Fatal("expected path traversal ID to be rejected")
	}
}
