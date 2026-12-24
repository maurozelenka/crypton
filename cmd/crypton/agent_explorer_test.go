package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExploreCodebaseRanksMatchesAndSkipsIgnoredDirs(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel, content string) {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("src/auth/token_refresh.go", "package auth\nfunc RefreshOAuthToken() error {\n\treturn nil\n}\n")
	mustWrite("src/ui/button.tsx", "export function Button() { return <button>Click</button>; }\n")
	mustWrite("node_modules/fake/token_refresh.js", "function RefreshOAuthToken() {}\n")

	out, summary := exploreCodebase(context.Background(), dir, "RefreshOAuthToken auth", 5)
	if !strings.Contains(out, "src/auth/token_refresh.go") {
		t.Fatalf("expected token_refresh.go in explorer output, got:\n%s", out)
	}
	if strings.Contains(out, "node_modules") {
		t.Fatalf("expected node_modules to be skipped, got:\n%s", out)
	}
	if !strings.Contains(out, "L2:") {
		t.Fatalf("expected line-numbered snippet, got:\n%s", out)
	}
	if !strings.Contains(summary, "relevant files") {
		t.Fatalf("unexpected summary: %q", summary)
	}
}

func TestCLISessionStorePersistsAndReloads(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "cli_sessions.json")
	s1 := newCLISessionStore(storePath)
	s1.maxSize = 2

	s1.put("claude-cli", "thread-1", "/repo/a", "sess-aaa")
	s1.put("codex-cli", "thread-2", "/repo/b", "thr-bbb")

	// Reload from disk in a fresh store instance.
	s2 := newCLISessionStore(storePath)
	if got := s2.get("claude-cli", "thread-1"); got != "sess-aaa" {
		t.Fatalf("expected persisted claude session sess-aaa, got %q", got)
	}
	if got := s2.get("codex-cli", "thread-2"); got != "thr-bbb" {
		t.Fatalf("expected persisted codex session thr-bbb, got %q", got)
	}
}
