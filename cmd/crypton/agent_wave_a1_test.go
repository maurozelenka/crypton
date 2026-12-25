package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTruncatedWriteGuardBlocksCutOffAndAllowsValid(t *testing.T) {
	before := strings.Repeat("func line() { return }\n", 40)
	truncated := "package main\nfunc keep() {\n// ... rest of file unchanged\n"
	if blocked, reason := checkTruncatedWrite("main.go", before, truncated); !blocked {
		t.Fatalf("expected truncated overwrite to be blocked, reason=%q", reason)
	}
	if blocked, _ := checkTruncatedWrite("config.json", `{"ok":true}`, `{"broken":`); !blocked {
		t.Fatalf("expected invalid JSON write to be blocked")
	}
	validGo := "package main\nfunc hello() string {\n\treturn \"ok\"\n}\n"
	if blocked, reason := checkTruncatedWrite("hello.go", "", validGo); blocked {
		t.Fatalf("expected valid Go file to pass, got blocked: %s", reason)
	}
	unbalanced := "package main\nfunc a() {\nfunc b() {\nfunc c() {\nfunc d() {\nfunc e() {\n" + strings.Repeat("var x = 1\n", 10)
	if blocked, _ := checkTruncatedWrite("cut.go", "", unbalanced); !blocked {
		t.Fatalf("expected severely unbalanced brace write to be blocked")
	}
}

func TestFileEditLoopAndTodoClosureGuard(t *testing.T) {
	tracker := newFileEditLoopTracker()
	for i := 1; i <= 3; i++ {
		if _, block := tracker.recordEdit("src/app.ts", false); block {
			t.Fatalf("edit %d should not block", i)
		}
	}
	nudge, block := tracker.recordEdit("src/app.ts", false)
	if block || !strings.Contains(nudge, "Edit-loop guard") {
		t.Fatalf("expected nudge on 4th edit, got nudge=%q block=%v", nudge, block)
	}
	tracker.recordEdit("src/app.ts", false)
	if _, block6 := tracker.recordEdit("src/app.ts", false); !block6 {
		t.Fatalf("expected block on 6th consecutive edit")
	}
	tracker.reset("src/app.ts")
	if _, blockAfter := tracker.recordEdit("src/app.ts", false); blockAfter {
		t.Fatalf("expected reset to clear counter")
	}

	ws := t.TempDir()
	defaultTodoStore.set("th-a1", ws, []agentTodoItem{
		{ID: "1", Title: "Read files", Status: "done"},
		{ID: "2", Title: "Run tests", Status: "pending"},
	})
	openN, titles := defaultTodoStore.unfinishedCount("th-a1", ws)
	if openN != 1 || len(titles) != 1 {
		t.Fatalf("expected 1 unfinished todo, got %d (%v)", openN, titles)
	}
}

func TestDryRunProposalStoreStageDiffAndApply(t *testing.T) {
	ws := t.TempDir()
	filePath := filepath.Join(ws, "note.txt")
	if err := os.WriteFile(filePath, []byte("hello world\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sp, err := defaultProposalStore.stage(ws, "edit_file", map[string]any{
		"path":     "note.txt",
		"old_text": "hello world",
		"new_text": "hello crypton",
	})
	if err != nil {
		t.Fatalf("stage failed: %v", err)
	}
	if !strings.Contains(sp.UnifiedDiff, "+hello crypton") {
		t.Fatalf("expected diff preview, got %s", sp.UnifiedDiff)
	}
	// Disk MUST still be unchanged before apply
	raw, _ := os.ReadFile(filePath)
	if string(raw) != "hello world\n" {
		t.Fatalf("dry-run proposal touched disk: %q", string(raw))
	}

	srv := newTestOrchestratorServer()
	body, _ := json.Marshal(map[string]string{"workspace": ws, "id": sp.ID})
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/proposals/apply", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:54321"
	rec := httptest.NewRecorder()
	srv.handleAgentProposalsApply(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("apply failed: %d %s", rec.Code, rec.Body.String())
	}
	after, _ := os.ReadFile(filePath)
	if string(after) != "hello crypton\n" {
		t.Fatalf("expected applied content, got %q", string(after))
	}
}

func TestAskUserBrokerRoundTripAndTimeout(t *testing.T) {
	pq := defaultAskUserBroker.create("turn-1", "Which mode?", []string{"Fast", "Deep"}, true)
	go func() {
		time.Sleep(20 * time.Millisecond)
		defaultAskUserBroker.answer(pq.ID, "Deep")
	}()
	ans, err := defaultAskUserBroker.wait(context.Background(), pq)
	if err != nil || ans != "Deep" {
		t.Fatalf("expected 'Deep', got %q err=%v", ans, err)
	}

	shortBroker := &askUserBroker{pending: map[string]*pendingUserQuestion{}, timeout: 25 * time.Millisecond}
	pq2 := shortBroker.create("turn-2", "Timeout test", nil, true)
	if _, err := shortBroker.wait(context.Background(), pq2); err == nil {
		t.Fatalf("expected timeout error")
	}
}

func TestReadLibraryDocsLocalManifestResolution(t *testing.T) {
	ws := t.TempDir()
	pkgJSON := `{"dependencies":{"react":"^19.0.0"}}`
	if err := os.WriteFile(filepath.Join(ws, "package.json"), []byte(pkgJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	nm := filepath.Join(ws, "node_modules", "react")
	if err := os.MkdirAll(nm, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nm, "README.md"), []byte("# React 19\nLocal docs snippet"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := readLibraryDocs(context.Background(), ws, "react", "hooks", "", true)
	if err != nil {
		t.Fatalf("readLibraryDocs failed: %v", err)
	}
	if res.Version != "^19.0.0" || !strings.Contains(res.DocsExcerpt, "React 19") {
		t.Fatalf("unexpected doc result: %+v", res)
	}
}

func TestRepoFileHooksCRUDAndExecution(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "sample.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newTestOrchestratorServer()
	postBody, _ := json.Marshal(map[string]any{
		"workspace": ws,
		"hook": map[string]any{
			"name":    "Echo check",
			"glob":    "*.txt",
			"command": "echo HOOK_OK_{file}",
			"enabled": true,
		},
	})
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/hooks", bytes.NewReader(postBody))
	req.RemoteAddr = "127.0.0.1:54321"
	rec := httptest.NewRecorder()
	srv.handleAgentHooks(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST hook failed: %d %s", rec.Code, rec.Body.String())
	}
	results := runMatchingFileHooks(context.Background(), ws, "sample.txt")
	if len(results) != 1 || !results[0].Passed || !strings.Contains(results[0].Output, "HOOK_OK_sample.txt") {
		t.Fatalf("unexpected hook execution results: %+v", results)
	}
}
