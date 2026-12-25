package main

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInlineSubagentAndProgrammaticPipelines(t *testing.T) {
	ctxDigest := buildInlineParentContext([]agentMessage{
		{Role: "user", Content: "Fix the auth middleware"},
		{Role: "assistant", Content: "Checking auth.go now"},
	}, "- [in_progress] Add token validation")
	if !strings.Contains(ctxDigest, "Add token validation") || !strings.Contains(ctxDigest, "auth.go") {
		t.Fatalf("unexpected inline parent context: %s", ctxDigest)
	}

	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "go.mod"), []byte("module ex\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "go.sum"), []byte("mod v1 h1:abc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pre, err := runProgrammaticWorkflow(context.Background(), ws, "repo_preflight", "")
	if err != nil || !strings.Contains(pre, "go.mod") {
		t.Fatalf("repo_preflight failed: %v %s", err, pre)
	}
	deps, err := runProgrammaticWorkflow(context.Background(), ws, "dependency_health", "")
	if err != nil || !strings.Contains(deps, "go.sum") {
		t.Fatalf("dependency_health failed: %v %s", err, deps)
	}
}

func TestPersistentAgentTerminalStartReadSendAndStop(t *testing.T) {
	info, err := defaultAgentTerminals.start(context.Background(), t.TempDir(), "echo TERM_A2_READY", "test-term")
	if err != nil {
		t.Fatalf("terminal start failed: %v", err)
	}
	defer defaultAgentTerminals.close(info.SessionID)
	out, _, _, err := defaultAgentTerminals.read(info.SessionID, 2500)
	if err != nil || !strings.Contains(out, "TERM_A2_READY") {
		t.Fatalf("expected TERM_A2_READY, got %q err=%v", out, err)
	}
}

func TestBackgroundCompactionPrecomputesAndConsumes(t *testing.T) {
	msgs := []agentMessage{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: strings.Repeat("old context ", 400)},
		{Role: "assistant", Content: "ok"},
		{Role: "user", Content: "latest task"},
	}
	defaultBgCompactor.schedule("th-bg-1", msgs, 4096, "plan: keep tests green")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if snap, ok := defaultBgCompactor.status("th-bg-1"); ok && snap.Ready {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	compacted, ok := defaultBgCompactor.consume("th-bg-1", len(msgs))
	if !ok || len(compacted) == 0 {
		t.Fatalf("expected ready background compaction snapshot")
	}
}

func TestCleanCrossProviderContextHandoff(t *testing.T) {
	pkg := buildCleanModelHandoff(handoffRequest{
		FromProvider: "openai",
		ToProvider:   "native",
		ToModel:      "qwen3-local",
		TargetNumCtx: 8192,
		Messages: []agentMessage{
			{Role: "user", Content: "Read main.go"},
			{Role: "assistant", Content: "<think>secret thought</think>Calling tool", ToolCalls: []ollamaToolReq{{ID: "orig_1"}}},
			{Role: "tool", ToolCallID: "orig_1", Content: "package main"},
		},
	})
	if pkg.FoldedToolTurns < 2 {
		t.Fatalf("expected incompatible tool turns folded, got %d", pkg.FoldedToolTurns)
	}
	for _, m := range pkg.Messages {
		if strings.Contains(m.Content, "<think>") {
			t.Fatalf("thinking block leaked in handoff: %s", m.Content)
		}
	}
	srv := newTestOrchestratorServer()
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/handoff", strings.NewReader(`{"fromProvider":"ollama","toProvider":"native","toModel":"q","messages":[{"role":"user","content":"hi"}]}`))
	req.RemoteAddr = "127.0.0.1:54321"
	rec := httptest.NewRecorder()
	srv.handleAgentHandoff(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handoff endpoint failed: %d", rec.Code)
	}
}

func TestMultimodalToolImagesAndRenderUIValidation(t *testing.T) {
	tinyPNG := base64.StdEncoding.EncodeToString([]byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a})
	b64, mime, err := validateToolImageBase64("data:image/png;base64," + tinyPNG)
	if err != nil || mime != "image/png" || b64 != tinyPNG {
		t.Fatalf("expected valid PNG, got mime=%q err=%v", mime, err)
	}
	if _, _, err := validateToolImageBase64("data:text/html;base64,PGgxPkZhaWw8L2gxPg=="); err == nil {
		t.Fatalf("expected non-image mime rejected")
	}
	if err := validateRenderUIArgs("metrics", "Stats", map[string]any{"items": []any{}}); err != nil {
		t.Fatalf("expected valid render_ui args, got %v", err)
	}
	if err := validateRenderUIArgs("raw_html", "Bad", map[string]any{}); err == nil {
		t.Fatalf("expected unsupported widget kind rejected")
	}
}
