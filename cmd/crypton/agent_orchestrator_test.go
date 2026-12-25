package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func newMockOpenAISSEServer(t *testing.T, handler func(model, prompt string) (int, string)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		prompt := ""
		for i := len(body.Messages) - 1; i >= 0; i-- {
			if body.Messages[i].Role == "user" {
				prompt = body.Messages[i].Content
				break
			}
		}
		code, reply := handler(body.Model, prompt)
		if code >= 400 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_, _ = fmt.Fprintf(w, `{"error":{"message":%q}}`, reply)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		chunk, _ := json.Marshal(map[string]any{
			"id":      "chatcmpl-test",
			"object":  "chat.completion.chunk",
			"choices": []map[string]any{{"index": 0, "delta": map[string]string{"content": reply}, "finish_reason": "stop"}},
		})
		_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func parseSSEEvents(t *testing.T, body string) []map[string]any {
	t.Helper()
	var events []map[string]any
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data: "))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var ev map[string]any
		if err := json.Unmarshal([]byte(payload), &ev); err == nil {
			events = append(events, ev)
		}
	}
	return events
}

func newTestOrchestratorServer() *Server {
	return &Server{
		httpClient: &http.Client{},
	}
}

func TestOrchestratorModeParallelPlanDispatchAndSynthesis(t *testing.T) {
	mock := newMockOpenAISSEServer(t, func(model, prompt string) (int, string) {
		switch {
		case strings.Contains(prompt, "Split this user request"):
			return 200, `[{"title":"API design","role":"architect","prompt":"Design the API endpoints"},{"title":"Tests","role":"tester","prompt":"List key unit tests"}]`
		case strings.Contains(prompt, "Synthesize the following parallel worker reports"):
			return 200, "SYNTHESIS_OK: Combined API design and tests."
		case strings.Contains(prompt, "API endpoints"):
			return 200, "WorkerA API spec ready"
		case strings.Contains(prompt, "unit tests"):
			return 200, "WorkerB test matrix ready"
		default:
			return 200, "OK from " + model
		}
	})

	srv := newTestOrchestratorServer()
	payload := orchestratorRequest{
		Mode:   "orchestrator",
		Prompt: "Build a healthcheck service",
		Coordinator: &orchestratorModelSpec{
			ID: "coord", Label: "Coordinator", Provider: "openai", Model: "coord-m", BaseURL: mock.URL,
		},
		Workers: []orchestratorModelSpec{
			{ID: "w1", Label: "Worker A", Provider: "openai", Model: "worker-a", BaseURL: mock.URL, Role: "architect"},
			{ID: "w2", Label: "Worker B", Provider: "openai", Model: "worker-b", BaseURL: mock.URL, Role: "tester"},
		},
	}
	raw, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/orchestrate", bytes.NewReader(raw))
	req.RemoteAddr = "127.0.0.1:54321"
	rec := httptest.NewRecorder()
	srv.handleAgentOrchestrate(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	events := parseSSEEvents(t, rec.Body.String())
	var gotPlan, gotCompleted bool
	var synth string
	for _, ev := range events {
		if ev["orchestrator_event"] == "plan" {
			gotPlan = true
		}
		if ev["orchestrator_event"] == "completed" {
			gotCompleted = true
			if run, ok := ev["run"].(map[string]any); ok {
				synth, _ = run["synthesis"].(string)
				if status, _ := run["status"].(string); status != "completed" {
					t.Fatalf("expected run status completed, got %q", status)
				}
			}
		}
	}
	if !gotPlan || !gotCompleted {
		t.Fatalf("expected plan and completed events, got %d events", len(events))
	}
	if !strings.Contains(synth, "SYNTHESIS_OK") {
		t.Fatalf("expected synthesis content, got %q", synth)
	}
}

func TestCrossReviewAuthorRevisePolishLoop(t *testing.T) {
	var mu sync.Mutex
	reviewCalls := 0
	mock := newMockOpenAISSEServer(t, func(model, prompt string) (int, string) {
		if strings.Contains(prompt, "VERDICT: APPROVE") {
			mu.Lock()
			reviewCalls++
			n := reviewCalls
			mu.Unlock()
			if n == 1 {
				return 200, "VERDICT: REVISE\nPlease add input validation."
			}
			return 200, "VERDICT: APPROVE\nLooks clean now."
		}
		if strings.Contains(prompt, "Revise your previous solution") {
			return 200, "Draft v2 with input validation."
		}
		return 200, "Draft v1 initial."
	})

	srv := newTestOrchestratorServer()
	payload := orchestratorRequest{
		Mode:      "cross_review",
		Prompt:    "Write a safe parser",
		MaxRounds: 3,
		Workers: []orchestratorModelSpec{
			{ID: "author", Label: "Author", Provider: "openai", Model: "author-m", BaseURL: mock.URL},
		},
		Reviewer: &orchestratorModelSpec{
			ID: "rev", Label: "Reviewer", Provider: "openai", Model: "rev-m", BaseURL: mock.URL,
		},
	}
	raw, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/orchestrate", bytes.NewReader(raw))
	req.RemoteAddr = "127.0.0.1:54321"
	rec := httptest.NewRecorder()
	srv.handleAgentOrchestrate(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if reviewCalls != 2 {
		t.Fatalf("expected 2 review calls (REVISE then APPROVE), got %d", reviewCalls)
	}
	if !strings.Contains(rec.Body.String(), "Draft v2 with input validation.") {
		t.Fatalf("expected polished v2 output in synthesis")
	}
	if !strings.Contains(rec.Body.String(), "APPROVE") {
		t.Fatalf("expected APPROVE verdict in output")
	}
}

func initTempGitRepoForSwarm(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %s (%v)", args, string(out), err)
		}
	}
	run("init")
	run("config", "user.email", "test@crypton.local")
	run("config", "user.name", "Crypton Test")
	if err := os.WriteFile(filepath.Join(dir, "app.txt"), []byte("hello world\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "app.txt")
	run("commit", "-m", "initial")
	return dir
}

func TestRaceModeIsolatedWorktreesAndApplyWinner(t *testing.T) {
	repo := initTempGitRepoForSwarm(t)
	srv := newTestOrchestratorServer()

	// Seed a real isolated worktree change and verify dry-run + apply + cleanup flow.
	wt, err := createIsolatedWorktree(context.Background(), repo, "sw-race-test-w1", "HEAD")
	if err != nil {
		t.Fatalf("createIsolatedWorktree failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt.Path, "app.txt"), []byte("hello swarm winner\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, patch, err := diffIsolatedWorktree(context.Background(), repo, wt.Name)
	if err != nil || strings.TrimSpace(patch) == "" {
		t.Fatalf("expected non-empty diff patch, err=%v", err)
	}

	runID := "race-unit-1"
	recObj := orchestratorRunRecord{
		RunID:         runID,
		Mode:          "race",
		Prompt:        "Update app.txt",
		WorkspacePath: repo,
		Status:        "completed",
		Workers: []orchestratorWorkerOutcome{
			{
				WorkerID:     "w1",
				Model:        orchestratorModelSpec{ID: "w1", Provider: "openai", Model: "m1"},
				Status:       "done",
				Output:       "Winner patch ready",
				WorktreeName: wt.Name,
				WorktreePath: wt.Path,
				DiffPatch:    patch,
				Winner:       true,
			},
		},
	}
	defaultOrchestrator.create(recObj, nil)

	// Verify /api/agent/orchestrate/runs returns our run.
	listReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3005/api/agent/orchestrate/runs?workspace="+repo, nil)
	listReq.RemoteAddr = "127.0.0.1:54321"
	listRec := httptest.NewRecorder()
	srv.handleAgentOrchestrateRuns(listRec, listReq)
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), runID) {
		t.Fatalf("expected run %s in runs endpoint, got %d: %s", runID, listRec.Code, listRec.Body.String())
	}

	// Apply winner patch with cleanup.
	applyBody, _ := json.Marshal(map[string]any{"runId": runID, "workerId": "w1", "cleanup": true})
	applyReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/orchestrate/apply", bytes.NewReader(applyBody))
	applyReq.RemoteAddr = "127.0.0.1:54321"
	applyRec := httptest.NewRecorder()
	srv.handleAgentOrchestrateApply(applyRec, applyReq)
	if applyRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on apply, got %d: %s", applyRec.Code, applyRec.Body.String())
	}
	got, err := os.ReadFile(filepath.Join(repo, "app.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != "hello swarm winner" {
		t.Fatalf("expected applied content 'hello swarm winner', got %q", string(got))
	}
	if _, statErr := os.Stat(wt.Path); statErr == nil {
		t.Fatalf("expected worktree %s to be cleaned up", wt.Path)
	}
}

func TestAutopilotFailoverAndPresetsEndpoint(t *testing.T) {
	mock := newMockOpenAISSEServer(t, func(model, prompt string) (int, string) {
		if model == "flaky-model" {
			return 429, "rate limit exceeded"
		}
		return 200, "Recovered cleanly by " + model
	})

	srv := newTestOrchestratorServer()
	payload := orchestratorRequest{
		Mode:      "autopilot",
		Prompt:    "Refactor helper safely",
		MaxRounds: 2,
		Workers: []orchestratorModelSpec{
			{ID: "p1", Label: "Flaky", Provider: "openai", Model: "flaky-model", BaseURL: mock.URL},
		},
		Fallbacks: []orchestratorModelSpec{
			{ID: "fb1", Label: "Healthy", Provider: "openai", Model: "healthy-model", BaseURL: mock.URL},
		},
	}
	raw, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/orchestrate", bytes.NewReader(raw))
	req.RemoteAddr = "127.0.0.1:54321"
	rec := httptest.NewRecorder()
	srv.handleAgentOrchestrate(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Recovered cleanly by healthy-model") {
		t.Fatalf("expected failover recovery output, got: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"kind":"failover"`) {
		t.Fatalf("expected failover board message")
	}

	presetReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3005/api/agent/orchestrate/presets", nil)
	presetReq.RemoteAddr = "127.0.0.1:54321"
	presetRec := httptest.NewRecorder()
	srv.handleAgentOrchestratePresets(presetRec, presetReq)
	if presetRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from presets, got %d", presetRec.Code)
	}
	for _, m := range []string{"single", "orchestrator", "cross_review", "race", "council", "autopilot"} {
		if !strings.Contains(presetRec.Body.String(), `"`+m+`"`) {
			t.Fatalf("expected mode %q in presets response", m)
		}
	}
}

func TestCouncilModeBlindJuryAndConsensusMatrix(t *testing.T) {
	mock := newMockOpenAISSEServer(t, func(model, prompt string) (int, string) {
		if strings.Contains(prompt, "impartial peer judge") {
			return 200, `{"scores":{"Candidate A":9,"Candidate B":7},"agreements":["Use parameterized queries"],"conflicts":["Strict vs permissive timeout"]}`
		}
		if strings.Contains(prompt, "Synthesize the final answer using the blind council outputs") {
			return 200, "COUNCIL_SYNTHESIS_OK: Parameterized queries adopted."
		}
		if model == "juror-a" {
			return 200, "Proposal A with strict timeout and parameterized queries."
		}
		return 200, "Proposal B with permissive timeout and parameterized queries."
	})

	srv := newTestOrchestratorServer()
	payload := orchestratorRequest{
		Mode:   "council",
		Prompt: "Harden SQL query handler",
		Coordinator: &orchestratorModelSpec{
			ID: "chair", Label: "Chair", Provider: "openai", Model: "chair-m", BaseURL: mock.URL,
		},
		Workers: []orchestratorModelSpec{
			{ID: "ja", Label: "Juror A", Provider: "openai", Model: "juror-a", BaseURL: mock.URL},
			{ID: "jb", Label: "Juror B", Provider: "openai", Model: "juror-b", BaseURL: mock.URL},
		},
	}
	raw, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/orchestrate", bytes.NewReader(raw))
	req.RemoteAddr = "127.0.0.1:54321"
	rec := httptest.NewRecorder()
	srv.handleAgentOrchestrate(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	events := parseSSEEvents(t, rec.Body.String())
	var gotConsensus bool
	var synth string
	for _, ev := range events {
		if ev["orchestrator_event"] == "consensus" {
			gotConsensus = true
			cons, _ := ev["consensus"].(map[string]any)
			if cons == nil {
				t.Fatalf("missing consensus payload")
			}
			if pct, _ := cons["agreementPct"].(float64); pct <= 0 || pct > 100 {
				t.Fatalf("unexpected agreementPct: %v", pct)
			}
			if winner, _ := cons["winnerId"].(string); winner != "ja" {
				t.Fatalf("expected juror ja to win with score 9, got %q", winner)
			}
		}
		if ev["orchestrator_event"] == "completed" {
			if run, ok := ev["run"].(map[string]any); ok {
				synth, _ = run["synthesis"].(string)
			}
		}
	}
	if !gotConsensus {
		t.Fatalf("expected consensus SSE event")
	}
	if !strings.Contains(synth, "COUNCIL_SYNTHESIS_OK") {
		t.Fatalf("expected council synthesis, got %q", synth)
	}
}

func TestOrchestratorCompareDetectsCrossWorkerDiffConflicts(t *testing.T) {
	srv := newTestOrchestratorServer()
	runID := "cmp-test-1"
	patchA := strings.Join([]string{
		"diff --git a/shared.go b/shared.go",
		"+++ b/shared.go",
		"@@ -1,2 +1,2 @@",
		"-old",
		"+newA",
		"diff --git a/onlyA.go b/onlyA.go",
		"+++ b/onlyA.go",
		"+lineA",
	}, "\n")
	patchB := strings.Join([]string{
		"diff --git a/shared.go b/shared.go",
		"+++ b/shared.go",
		"@@ -1,2 +1,2 @@",
		"-old",
		"+newB",
	}, "\n")

	defaultOrchestrator.create(orchestratorRunRecord{
		RunID:  runID,
		Mode:   "race",
		Status: "completed",
		Workers: []orchestratorWorkerOutcome{
			{WorkerID: "w1", Model: orchestratorModelSpec{Model: "model-a"}, DiffPatch: patchA},
			{WorkerID: "w2", Model: orchestratorModelSpec{Model: "model-b"}, DiffPatch: patchB},
		},
	}, nil)

	body, _ := json.Marshal(map[string]string{"runId": runID})
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/orchestrate/compare", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:54321"
	rec := httptest.NewRecorder()
	srv.handleAgentOrchestrateCompare(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var res struct {
		ConflictCount int `json:"conflictCount"`
		Files         []struct {
			Path     string `json:"path"`
			Conflict bool   `json:"conflict"`
			Workers  []any  `json:"workers"`
		} `json:"files"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if res.ConflictCount != 1 {
		t.Fatalf("expected exactly 1 conflict (shared.go), got %d (%+v)", res.ConflictCount, res.Files)
	}
	for _, f := range res.Files {
		if f.Path == "shared.go" && (!f.Conflict || len(f.Workers) != 2) {
			t.Fatalf("expected shared.go conflict with 2 workers, got %+v", f)
		}
		if f.Path == "onlyA.go" && f.Conflict {
			t.Fatalf("expected onlyA.go to have no conflict, got %+v", f)
		}
	}
}
