package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompactionPreservesActivePlanAndPatchFiles(t *testing.T) {
	bigRead := strings.Repeat("func alpha() {}\n", 260)
	convo := []agentMessage{
		{Role: "system", Content: "You are Crypton Agent."},
		{Role: "user", Content: "Refactor auth and billing"},
		{
			Role: "assistant",
			ToolCalls: []ollamaToolReq{{
				ID: "c1",
				Function: struct {
					Name      string         `json:"name"`
					Arguments map[string]any `json:"arguments"`
				}{Name: "read_file", Arguments: map[string]any{"path": "auth.go"}},
			}},
		},
		{Role: "tool", ToolCallID: "c1", Content: bigRead},
		{
			Role: "assistant",
			ToolCalls: []ollamaToolReq{{
				ID: "c2",
				Function: struct {
					Name      string         `json:"name"`
					Arguments map[string]any `json:"arguments"`
				}{
					Name: "patch_files",
					Arguments: map[string]any{
						"changes": []any{
							map[string]any{"path": "auth.go", "old_text": "a", "new_text": "b"},
							map[string]any{"path": "billing.go", "old_text": "c", "new_text": "d"},
						},
					},
				},
			}},
		},
		{Role: "tool", ToolCallID: "c2", Content: "Applied patch_files to 2 file(s)."},
		{Role: "user", Content: "Also keep compatibility with v1 tokens."},
		{Role: "assistant", Content: strings.Repeat("working note ", 600)},
		{Role: "assistant", Content: "Recent step 1"},
		{Role: "user", Content: "Recent step 2"},
		{Role: "assistant", Content: "Recent step 3"},
		{Role: "user", Content: "Recent step 4"},
		{Role: "assistant", Content: "Recent step 5"},
		{Role: "user", Content: "Recent step 6"},
	}

	plan := formatPlanDigest([]planStep{
		{Title: "Update auth", Status: "done"},
		{Title: "Run unit tests", Status: "in_progress"},
	})
	compacted, stats := pruneAndCompactAgentConvoWithPlan(convo, 2048, plan)
	if stats.CompactedMessages == 0 {
		t.Fatalf("expected Pass 3 compaction to trigger, stats=%+v", stats)
	}
	digest := compacted[2].Content
	for _, want := range []string{
		"Active plan: [done] Update auth | [in_progress] Run unit tests",
		"Files modified: auth.go, billing.go",
		"Earlier user instructions: Also keep compatibility with v1 tokens.",
	} {
		if !strings.Contains(digest, want) {
			t.Fatalf("expected %q in compaction digest, got:\n%s", want, digest)
		}
	}

	// Deterministic output check (critical for prompt/KV-cache prefix stability).
	compacted2, _ := pruneAndCompactAgentConvoWithPlan(convo, 2048, plan)
	if compacted2[2].Content != digest {
		t.Fatalf("expected deterministic compaction digest across runs")
	}
}

func TestNativeEnginePullLockDeduplicatesSameModel(t *testing.T) {
	eng := &NativeEngine{}
	release1, ok := eng.acquirePullLock("llama3.gguf")
	if !ok {
		t.Fatal("expected first lock acquisition to succeed")
	}
	if _, ok2 := eng.acquirePullLock("llama3.gguf"); ok2 {
		t.Fatal("expected duplicate concurrent pull for same model to be rejected")
	}
	releaseOther, okOther := eng.acquirePullLock("qwen.gguf")
	if !okOther {
		t.Fatal("expected independent model pull to succeed concurrently")
	}
	releaseOther()
	release1()

	releaseAfter, okAfter := eng.acquirePullLock("llama3.gguf")
	if !okAfter {
		t.Fatal("expected pull lock to be acquirable again after release")
	}
	releaseAfter()
}

func TestGitLogToolAndPathTraversalHardening(t *testing.T) {
	dir := t.TempDir()
	// Reject path traversal before invoking git.
	txt, sum, _ := executeAgentTool(context.Background(), dir, "git_log", map[string]any{"path": "../outside.go"})
	if !strings.HasPrefix(txt, "Error:") || sum != "Invalid path" {
		t.Fatalf("expected Invalid path error for traversal, got %q (%q)", txt, sum)
	}
	txtDiff, sumDiff, _ := executeAgentTool(context.Background(), dir, "git_diff", map[string]any{"path": "../outside.go"})
	if !strings.HasPrefix(txtDiff, "Error:") || sumDiff != "Invalid path" {
		t.Fatalf("expected Invalid path error for git_diff traversal, got %q (%q)", txtDiff, sumDiff)
	}

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary unavailable")
	}
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@crypton.local")
	runGit("config", "user.name", "Crypton Test")
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("add", "main.go")
	runGit("commit", "-m", "initial commit")

	out, summary, _ := executeAgentTool(context.Background(), dir, "git_log", map[string]any{"path": "main.go", "limit": float64(5)})
	if !strings.Contains(out, "initial commit") || summary != "1 commit(s)" {
		t.Fatalf("unexpected git_log output (%q):\n%s", summary, out)
	}
}
