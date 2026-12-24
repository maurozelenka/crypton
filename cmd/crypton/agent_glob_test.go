package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMatchGlobPatternGlobstarAndBraces(t *testing.T) {
	cases := []struct {
		pattern string
		path    string
		want    bool
	}{
		{"**/*.go", "cmd/crypton/agent.go", true},
		{"**/*.go", "main.go", true},
		{"**/*.{ts,tsx}", "client/src/App.tsx", true},
		{"**/*.{ts,tsx}", "client/src/main.ts", true},
		{"**/*.{ts,tsx}", "client/src/style.css", false},
		{"cmd/**/agent_*.go", "cmd/crypton/agent_glob.go", true},
		{"cmd/**/agent_*.go", "cmd/crypton/main.go", false},
		{"*.test.mjs", "client/tests/security.test.mjs", true},
		{"src/*/index.ts", "src/core/index.ts", true},
		{"src/*/index.ts", "src/a/b/index.ts", false},
	}
	for _, tc := range cases {
		if got := matchGlobPattern(tc.pattern, tc.path); got != tc.want {
			t.Fatalf("matchGlobPattern(%q, %q) = %v, want %v", tc.pattern, tc.path, got, tc.want)
		}
	}
}

func TestWorkspaceGlobFilesRespectsGitignoreAndSubdir(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("ignored/\n*.tmp.go\n"), 0o600)
	_ = os.MkdirAll(filepath.Join(dir, "cmd", "app"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "ignored"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "web"), 0o755)

	_ = os.WriteFile(filepath.Join(dir, "cmd", "app", "server.go"), []byte("package app\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "cmd", "app", "gen.tmp.go"), []byte("package app\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "ignored", "secret.go"), []byte("package ig\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "web", "App.tsx"), []byte("export {}\n"), 0o600)

	out, summary := workspaceGlobFiles(context.Background(), dir, "**/*.{go,tsx}", "", 50)
	if summary != "2 file(s)" {
		t.Fatalf("expected 2 file(s), got %q:\n%s", summary, out)
	}
	if !strings.Contains(out, "cmd/app/server.go") || !strings.Contains(out, "web/App.tsx") {
		t.Fatalf("missing expected matched files:\n%s", out)
	}
	if strings.Contains(out, "ignored") || strings.Contains(out, "gen.tmp.go") {
		t.Fatalf("expected gitignored files to be excluded:\n%s", out)
	}

	subOut, subSum := workspaceGlobFiles(context.Background(), dir, "*.go", "cmd", 50)
	if subSum != "1 file(s)" || strings.TrimSpace(subOut) != "cmd/app/server.go" {
		t.Fatalf("unexpected subdir glob result (%q):\n%s", subSum, subOut)
	}
}

func TestProjectIndexRelevantSplitsCamelCaseAndDeduplicatesTerms(t *testing.T) {
	idx := projectIndex{
		Files: []string{"cmd/crypton/agent.go", "cmd/crypton/storage.go"},
		Symbols: []symbol{
			{Name: "handleAgentApprove", Path: "cmd/crypton/agent.go", Line: 26, Kind: "func"},
			{Name: "handleState", Path: "cmd/crypton/storage.go", Line: 26, Kind: "func"},
		},
	}
	// Query using separated words should match camelCase symbol handleAgentApprove strongly.
	res := idx.relevant("fix approve in handleAgentApprove approve approve", 5)
	lines := strings.Split(strings.TrimSpace(res), "\n")
	if len(lines) == 0 || !strings.Contains(lines[0], "handleAgentApprove") {
		t.Fatalf("expected handleAgentApprove ranked first, got:\n%s", res)
	}
}
