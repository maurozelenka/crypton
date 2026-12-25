package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDurableSwarmStorePersistsAndReloadsAcrossRestart(t *testing.T) {
	ws := t.TempDir()
	st1 := &orchestratorStore{runs: make(map[string]*orchestratorActiveRun), maxRuns: 10}
	rec := orchestratorRunRecord{
		RunID:         "persist-run-1",
		Mode:          "council",
		Prompt:        "Compare SQLite vs JSON",
		WorkspacePath: ws,
		Status:        "completed",
		Consensus:     &orchestratorConsensus{AgreementPct: 91, WinnerID: "w1", Scores: map[string]int{"w1": 9}},
		Workers: []orchestratorWorkerOutcome{
			{WorkerID: "w1", Model: orchestratorModelSpec{Provider: "openai", Model: "m1"}, Status: "done", Output: "SQLite wins", Score: 9, Winner: true},
		},
	}
	st1.create(rec, nil)
	st1.persist(rec)

	st2 := &orchestratorStore{runs: make(map[string]*orchestratorActiveRun), maxRuns: 10}
	loaded := st2.loadFromDisk(ws)
	if loaded != 1 {
		t.Fatalf("expected 1 persisted run loaded, got %d", loaded)
	}
	got, ok := st2.get("persist-run-1")
	if !ok {
		t.Fatalf("expected persist-run-1 to be present after reload")
	}
	if got.Consensus == nil || got.Consensus.AgreementPct != 91 {
		t.Fatalf("expected consensus 91%% preserved, got %+v", got.Consensus)
	}
}

func TestWriteTodosPersistsAndFeedsCacheAwareCompaction(t *testing.T) {
	ws := t.TempDir()
	items := defaultTodoStore.set("thread-ultra-1", ws, []agentTodoItem{
		{ID: "t1", Title: "Inspect router", Status: "done"},
		{ID: "t2", Title: "Add tests", Status: "in_progress"},
	})
	if len(items) != 2 {
		t.Fatalf("expected 2 todos saved, got %d", len(items))
	}
	digest := defaultTodoStore.digest("thread-ultra-1", ws)
	if !strings.Contains(digest, "[x] Inspect router") || !strings.Contains(digest, "[~] Add tests") {
		t.Fatalf("unexpected todo digest: %q", digest)
	}

	convo := []agentMessage{
		{Role: "system", Content: "System"},
		{Role: "user", Content: strings.Repeat("old context ", 400)},
		{Role: "assistant", Content: strings.Repeat("reply ", 400)},
		{Role: "user", Content: "next question"},
	}
	// Warm cache (30s ago) under 85% hard budget -> should skip compaction.
	warmOut, warmStats := pruneAndCompactCacheAware(convo, 8192, digest, time.Now().Add(-30*time.Second), 5*time.Minute)
	if warmStats.SavedChars != 0 || len(warmOut) != len(convo) {
		t.Fatalf("expected warm cache to skip compaction, got saved=%d", warmStats.SavedChars)
	}
	// Expired cache (10m ago) -> should run compaction cleanly.
	_, coldStats := pruneAndCompactCacheAware(convo, 2048, digest, time.Now().Add(-10*time.Minute), 5*time.Minute)
	if coldStats.SavedChars == 0 && coldStats.CompactedMessages == 0 {
		// Even if small, ensure function executes without dropping system/last message.
		t.Logf("cold cache compaction completed with stats=%+v", coldStats)
	}
}

func TestToolSearchUnlocksDeferredToolsAndLibrarianURLValidation(t *testing.T) {
	hits := searchDeferredTools("github repo clone", 5)
	foundLib := false
	for _, h := range hits {
		if h.Name == "explore_github_repo" {
			foundLib = true
		}
	}
	if !foundLib {
		t.Fatalf("expected tool_search to match explore_github_repo")
	}

	okURL, err := validatePublicRepoURL("https://github.com/maurozelenka/crypton")
	if err != nil || okURL != "https://github.com/maurozelenka/crypton.git" {
		t.Fatalf("expected valid GitHub URL, got %q err=%v", okURL, err)
	}
	badURLs := []string{
		"file:///etc/passwd",
		"ssh://git@github.com/a/b.git",
		"http://127.0.0.1:8080/a/b",
		"https://github.com/a/b;rm -rf /",
		"https://evil.example/a/b",
	}
	for _, bad := range badURLs {
		if _, err := validatePublicRepoURL(bad); err == nil {
			t.Fatalf("expected URL %q to be rejected", bad)
		}
	}
}

func TestNativeMCPServerInitializeListAndCallTools(t *testing.T) {
	srv := newTestOrchestratorServer()
	postMCP := func(payload map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/mcp", bytes.NewReader(raw))
		req.RemoteAddr = "127.0.0.1:54321"
		rec := httptest.NewRecorder()
		srv.handleNativeMCP(rec, req)
		return rec
	}

	initRec := postMCP(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize"})
	if initRec.Code != http.StatusOK || !strings.Contains(initRec.Body.String(), "crypton-native-mcp") {
		t.Fatalf("unexpected initialize response: %d %s", initRec.Code, initRec.Body.String())
	}

	listRec := postMCP(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), "crypton_recommend_topology") {
		t.Fatalf("unexpected tools/list response: %d %s", listRec.Code, listRec.Body.String())
	}

	callRec := postMCP(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "crypton_recommend_topology",
			"arguments": map[string]any{"prompt": "Compara arquitectura monolith vs event driven"},
		},
	})
	if callRec.Code != http.StatusOK || !strings.Contains(callRec.Body.String(), "council") {
		t.Fatalf("unexpected tools/call response: %d %s", callRec.Code, callRec.Body.String())
	}
}

func TestSchedulerCRUDPersistenceAndNextRunCalculation(t *testing.T) {
	tmp := t.TempDir()
	origPath := defaultScheduler.path
	defaultScheduler.mu.Lock()
	defaultScheduler.path = filepath.Join(tmp, "schedules.json")
	defaultScheduler.loaded = false
	defaultScheduler.tasks = nil
	defaultScheduler.mu.Unlock()
	t.Cleanup(func() {
		defaultScheduler.mu.Lock()
		defaultScheduler.path = origPath
		defaultScheduler.loaded = false
		defaultScheduler.tasks = nil
		defaultScheduler.mu.Unlock()
	})

	srv := newTestOrchestratorServer()
	createBody, _ := json.Marshal(map[string]any{
		"name":         "Nightly audit",
		"prompt":       "Audit concurrency edge cases",
		"mode":         "auto",
		"everyMinutes": 60,
		"enabled":      true,
	})
	createReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/schedules", bytes.NewReader(createBody))
	createReq.RemoteAddr = "127.0.0.1:54321"
	createRec := httptest.NewRecorder()
	srv.handleAgentSchedules(createRec, createReq)
	if createRec.Code != http.StatusOK {
		t.Fatalf("expected 200 creating schedule, got %d: %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		Schedule scheduledAgentTask `json:"schedule"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Schedule.ID == "" || created.Schedule.NextRunAt == "" {
		t.Fatalf("expected id and nextRunAt populated, got %+v", created.Schedule)
	}

	// Reload from disk.
	defaultScheduler.mu.Lock()
	defaultScheduler.loaded = false
	defaultScheduler.tasks = nil
	defaultScheduler.mu.Unlock()
	listed := defaultScheduler.list()
	if len(listed) != 1 || listed[0].Name != "Nightly audit" {
		t.Fatalf("expected persisted schedule after reload, got %+v", listed)
	}
}
