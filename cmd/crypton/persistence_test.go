package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDurableAtomicWriteAndBackupRecovery(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "state.json")

	v1 := []byte(`{"version":1,"threads":[{"id":"t1"}]}`)
	v2 := []byte(`{"version":2,"threads":[{"id":"t1"},{"id":"t2"}]}`)
	if err := atomicWriteJSONDurable(target, v1); err != nil {
		t.Fatalf("v1 write failed: %v", err)
	}
	if err := atomicWriteJSONDurable(target, v2); err != nil {
		t.Fatalf("v2 write failed: %v", err)
	}
	if err := atomicWriteJSONDurable(target, []byte(`{not-valid-json`)); err == nil {
		t.Fatalf("expected invalid JSON write to be rejected")
	}

	// Verify .bak captured v1 and current file holds v2.
	cur, recov, err := readJSONWithBackupFallback(target)
	if err != nil || recov || !strings.Contains(string(cur), `"version":2`) {
		t.Fatalf("expected v2 direct read, got recov=%v err=%v body=%s", recov, err, string(cur))
	}

	// Simulate abrupt power-loss truncation corrupting state.json on disk.
	if err := os.WriteFile(target, []byte(`{"version":2,"threads":[{"id":`), 0o600); err != nil {
		t.Fatal(err)
	}
	recoveredRaw, recov, err := readJSONWithBackupFallback(target)
	if err != nil || !recov || !strings.Contains(string(recoveredRaw), `"version":1`) {
		t.Fatalf("expected transparent backup recovery to v1, got recov=%v err=%v body=%s", recov, err, string(recoveredRaw))
	}
}

func TestPersistentNDJSONEventLogReplayAndCrashResumePrompt(t *testing.T) {
	dir := t.TempDir()
	origLog := defaultTurnEventLog
	defaultTurnEventLog = newTurnEventLogStore(filepath.Join(dir, "events"))
	defer func() { defaultTurnEventLog = origLog }()

	origJournal := defaultTurnJournal
	defaultTurnJournal = newTurnJournalStore(filepath.Join(dir, "journal.json"))
	defer func() { defaultTurnJournal = origJournal }()

	turnID := "turn-crash-abc123"
	defaultTurnJournal.begin(turnID, "th-1", dir, "qwen", "native", "Audit auth middleware and patch IDOR")
	ledger := newTurnLedger()
	ledger.recordModifiedPath("auth.go")
	defaultTurnJournal.updateStep(turnID, 3, ledger)

	defaultTurnEventLog.append(turnID, map[string]any{"agent_event": "role_active", "domain": "purple", "specialization": "attack-defend-loop"})
	defaultTurnEventLog.append(turnID, map[string]any{
		"agent_event": "plan_updated",
		"steps": []any{
			map[string]any{"title": "Audit routes", "status": "done"},
			map[string]any{"title": "Patch IDOR", "status": "in_progress"},
		},
	})
	defaultTurnEventLog.append(turnID, map[string]any{"agent_event": "tool_result", "tool": "security_scan", "target": "all", "failed": false})
	defaultTurnEventLog.append(turnID, map[string]any{"agent_event": "tool_result", "tool": "run_command", "target": "go test", "failed": true, "output": "FAIL TestAuth"})

	srv := &Server{}
	// Traversal turnId must be rejected.
	badReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3005/api/agent/replay?turnId=../secret", nil)
	badReq.RemoteAddr = "127.0.0.1:54321"
	badRec := httptest.NewRecorder()
	srv.handleAgentReplay(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid turnId, got %d", badRec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3005/api/agent/replay?turnId="+turnID, nil)
	req.RemoteAddr = "127.0.0.1:54321"
	rec := httptest.NewRecorder()
	srv.handleAgentReplay(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on replay, got %d: %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Events       []persistedTurnEvent `json:"events"`
		ResumePrompt string               `json:"resumePrompt"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Events) != 4 || !strings.Contains(payload.ResumePrompt, "Audit auth middleware") ||
		!strings.Contains(payload.ResumePrompt, "Patch IDOR") || !strings.Contains(payload.ResumePrompt, "FAIL TestAuth") {
		t.Fatalf("unexpected replay payload: events=%d prompt=%s", len(payload.Events), payload.ResumePrompt)
	}
}

func TestPersistentWorkspaceMemoryUpsertRecallAndHTTP(t *testing.T) {
	ws := t.TempDir()
	f1, err := upsertWorkspaceMemoryFact(ws, memoryFact{
		Category: "security_decision",
		Key:      "auth-boundary",
		Value:    "All /api routes require localRequest(r) loopback check.",
		Evidence: "cmd/crypton/main.go:792",
	})
	if err != nil || !strings.HasPrefix(f1.ID, "MEM-") {
		t.Fatalf("upsert failed: f=%+v err=%v", f1, err)
	}
	// Upsert same key+category updates in place rather than duplicating.
	f2, err := upsertWorkspaceMemoryFact(ws, memoryFact{
		Category: "security_decision",
		Key:      "auth-boundary",
		Value:    "All /api routes enforce loopback-only unless --allow-lan is enabled.",
	})
	if err != nil || f2.ID != f1.ID {
		t.Fatalf("expected in-place upsert keeping ID %s, got %+v (err=%v)", f1.ID, f2, err)
	}

	out, sum := recallWorkspaceMemoryText(ws, "loopback", "security_decision")
	if !strings.Contains(out, f1.ID) || !strings.Contains(sum, "1 fact") {
		t.Fatalf("recall failed: sum=%s out=%s", sum, out)
	}
	digest := renderWorkspaceMemoryPromptDigest(ws)
	if !strings.Contains(digest, "auth-boundary") {
		t.Fatalf("expected digest to include auth-boundary, got: %s", digest)
	}

	srv := &Server{}
	postBody, _ := json.Marshal(map[string]string{
		"workspace": ws, "category": "environment", "key": "lab-port", "value": "Juice Shop runs on 127.0.0.1:3000",
	})
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/memory", bytes.NewReader(postBody))
	req.RemoteAddr = "127.0.0.1:54321"
	rec := httptest.NewRecorder()
	srv.handleAgentMemory(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "lab-port") {
		t.Fatalf("POST /api/agent/memory failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	delReq := httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:3005/api/agent/memory?workspace="+ws+"&id="+f1.ID, nil)
	delReq.RemoteAddr = "127.0.0.1:54321"
	delRec := httptest.NewRecorder()
	srv.handleAgentMemory(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/agent/memory failed: code=%d body=%s", delRec.Code, delRec.Body.String())
	}
	if len(loadWorkspaceMemoryFacts(ws)) != 1 {
		t.Fatalf("expected 1 remaining fact after delete")
	}
}

func TestStagedPreCommitSecretGuardAndCheckpointDiff(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	ws := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = ws
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@crypton.local")
	runGit("config", "user.name", "Crypton Test")

	cleanFile := filepath.Join(ws, "app.go")
	_ = os.WriteFile(cleanFile, []byte("package main\nfunc main() {}\n"), 0o600)
	runGit("add", "app.go")
	runGit("commit", "-m", "init")

	// Capture checkpoint, modify app.go, verify checkpoint diff returns exact patch.
	cpRef, err := captureGitCheckpoint(context.Background(), ws, "turn-diff-1")
	if err != nil || cpRef == "" {
		t.Fatalf("captureGitCheckpoint failed: ref=%q err=%v", cpRef, err)
	}
	_ = os.WriteFile(cleanFile, []byte("package main\nfunc main() { println(\"patched\") }\n"), 0o600)
	numstat, patch, err := queryCheckpointDiff(context.Background(), ws, cpRef)
	if err != nil || !strings.Contains(numstat, "app.go") || !strings.Contains(patch, "patched") {
		t.Fatalf("queryCheckpointDiff failed: err=%v numstat=%q patch=%q", err, numstat, patch)
	}

	// Stage a clean file -> safeToCommit == true.
	runGit("add", "app.go")
	repClean, err := runStagedPreCommitGuard(context.Background(), ws)
	if err != nil || !repClean.SafeToCommit {
		t.Fatalf("expected clean staged diff to be safe: err=%v rep=%+v", err, repClean)
	}

	// Stage a secret leak -> safeToCommit == false with redacted snippet!
	secretFile := filepath.Join(ws, "config.js")
	_ = os.WriteFile(secretFile, []byte("export const KEY = \"AKIA5544332211009988\";\n"), 0o600)
	runGit("add", "config.js")
	repLeak, err := runStagedPreCommitGuard(context.Background(), ws)
	if err != nil || repLeak.SafeToCommit || len(repLeak.Hits) == 0 || strings.Contains(repLeak.Hits[0].Snippet, "AKIA5544332211009988") {
		t.Fatalf("expected pre-commit guard to block secret leak & redact snippet: err=%v rep=%+v", err, repLeak)
	}
}
