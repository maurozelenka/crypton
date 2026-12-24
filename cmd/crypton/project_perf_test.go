package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParallelIndexScanAndSearchRespectGitignoreAndSkipBinaries(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel, body string) {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite(".gitignore", "ignored_dir/\n*.log\n")
	mustWrite("alpha.go", "package main\nfunc AlphaHandler() {}\n")
	mustWrite("beta.go", "package main\nfunc BetaHandler() {}\n")
	mustWrite("ignored_dir/skip.go", "package main\nfunc IgnoredHandler() {}\n")
	mustWrite("app.log", "AlphaHandler should be ignored\n")
	mustWrite("logo.png", "AlphaHandler binary fake bytes\x00\x01\x02")

	var cache indexCache
	idx, err := cache.scan(context.Background(), dir, true)
	if err != nil {
		t.Fatalf("index scan failed: %v", err)
	}
	if len(idx.Symbols) != 2 || idx.Symbols[0].Name != "AlphaHandler" || idx.Symbols[1].Name != "BetaHandler" {
		t.Fatalf("expected sorted [AlphaHandler, BetaHandler], got %+v", idx.Symbols)
	}

	out, _ := workspaceSearchFilesFiltered(dir, "AlphaHandler", "", false)
	if !strings.Contains(out, "alpha.go:2:") {
		t.Fatalf("expected alpha.go hit, got:\n%s", out)
	}
	if strings.Contains(out, "app.log") || strings.Contains(out, "logo.png") || strings.Contains(out, "ignored_dir") {
		t.Fatalf("expected ignored/binary files to be skipped, got:\n%s", out)
	}
}

func TestCLISessionStoreDeleteRemovesPersistedEntry(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "cli_sessions.json")
	s := newCLISessionStore(storePath)
	s.put("claude-cli", "t-del", "/repo", "sess-dead")
	if got := s.get("claude-cli", "t-del"); got != "sess-dead" {
		t.Fatalf("expected sess-dead, got %q", got)
	}
	s.delete("claude-cli", "t-del")
	s2 := newCLISessionStore(storePath)
	if got := s2.get("claude-cli", "t-del"); got != "" {
		t.Fatalf("expected deleted session to be gone on reload, got %q", got)
	}
}
