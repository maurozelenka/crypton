package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadWorkspaceRulesPriorityAndCap(t *testing.T) {
	dir := t.TempDir()
	if got := loadWorkspaceRules(dir); got != "" {
		t.Fatalf("expected empty rules on empty dir, got %q", got)
	}

	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("Always run go test ./... after edits."), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".cryptonrules"), []byte("Prefer small focused commits."), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("Third file should not exceed 2-file cap."), 0o600); err != nil {
		t.Fatal(err)
	}

	got := loadWorkspaceRules(dir)
	if !strings.Contains(got, "--- .cryptonrules ---") || !strings.Contains(got, "Prefer small focused commits.") {
		t.Fatalf("expected .cryptonrules first, got:\n%s", got)
	}
	if !strings.Contains(got, "--- AGENTS.md ---") || !strings.Contains(got, "Always run go test") {
		t.Fatalf("expected AGENTS.md included, got:\n%s", got)
	}
	if strings.Contains(got, "CLAUDE.md") {
		t.Fatalf("expected at most 2 rule files loaded, got:\n%s", got)
	}
}

func TestRenderBudgetedFileTreePreventsAssetFlooding(t *testing.T) {
	var files []string
	// 120 alphabetical asset files under assets/ that would drown out a naive slice[:80].
	for i := 0; i < 120; i++ {
		files = append(files, fmt.Sprintf("assets/icons/icon_%03d.png", i))
	}
	files = append(files,
		"go.mod",
		"README.md",
		"cmd/crypton/main.go",
		"cmd/crypton/agent.go",
		"src/app/App.tsx",
		"src/app/index.ts",
	)

	tree := renderBudgetedFileTree(files, 1800)
	if len(tree) > 1800 {
		t.Fatalf("expected tree within 1800-char budget, got %d chars", len(tree))
	}
	for _, want := range []string{"go.mod", "cmd/crypton/: agent.go, main.go", "src/app/: App.tsx, index.ts", "(120 assets)"} {
		if !strings.Contains(tree, want) {
			t.Fatalf("expected %q in budgeted tree, got:\n%s", want, tree)
		}
	}
}
