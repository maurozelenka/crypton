package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSelectAutoVerifyCommand(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n\ngo 1.24\n"), 0o644)
	clientDir := filepath.Join(dir, "client")
	_ = os.MkdirAll(clientDir, 0o755)
	_ = os.WriteFile(filepath.Join(clientDir, "package.json"), []byte(`{"scripts":{"build":"vite build"}}`), 0o644)

	if got := selectAutoVerifyCommand(dir, []string{"cmd/app/main.go"}); got != "go test ./..." {
		t.Fatalf("expected go test ./..., got %q", got)
	}
	if got := selectAutoVerifyCommand(dir, []string{"client/src/App.tsx"}); got != "npm --prefix client run build" {
		t.Fatalf("expected npm --prefix client run build, got %q", got)
	}
	if got := selectAutoVerifyCommand(dir, []string{"README.md"}); got != "" {
		t.Fatalf("expected no verify command for docs-only edit, got %q", got)
	}
}

func TestAutoCompactPreservesUserNotesAndErrors(t *testing.T) {
	longText := strings.Repeat("verbose context ", 250)
	convo := []agentMessage{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "initial goal"},
		{
			Role:      "assistant",
			Content:   longText,
			ToolCalls: []ollamaToolReq{makeTestToolCall("e1", "edit_file", map[string]any{"path": "server.go"})},
		},
		{Role: "tool", ToolCallID: "e1", Content: "Error: undefined symbol handleAuth"},
		{Role: "user", Content: "please keep backwards compatibility with v1"},
		{Role: "assistant", Content: longText},
		{Role: "user", Content: "step 5"},
		{Role: "assistant", Content: "step 6"},
		{Role: "user", Content: "step 7"},
		{Role: "assistant", Content: "step 8"},
		{Role: "user", Content: "step 9"},
		{Role: "assistant", Content: "step 10"},
		{Role: "user", Content: "latest"},
	}

	out, stats := pruneAndCompactAgentConvo(convo, 2048)
	if stats.CompactedMessages == 0 {
		t.Fatal("expected middle messages to be compacted")
	}
	digest := out[2].Content
	if !strings.Contains(digest, "server.go") {
		t.Fatalf("expected modified file in digest: %q", digest)
	}
	if !strings.Contains(digest, "backwards compatibility with v1") {
		t.Fatalf("expected mid-conversation user note preserved in digest: %q", digest)
	}
	if !strings.Contains(digest, "undefined symbol handleAuth") {
		t.Fatalf("expected latest error preserved in digest: %q", digest)
	}
}
