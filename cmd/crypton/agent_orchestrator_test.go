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

func TestRedBlueAdversarialBuilderBreakerHardeningLoop(t *testing.T) {
	var mu sync.Mutex
	redCalls := 0
	mock := newMockOpenAISSEServer(t, func(model, prompt string) (int, string) {
		if strings.Contains(prompt, "adversarial QA & reliability breaker") {
			mu.Lock()
			redCalls++
			n := redCalls
			mu.Unlock()
			if n == 1 {
				return 200, "BREAKS_FOUND: 2\n1. Nil slice panic.\n2. Missing context cancel check."
			}
			return 200, "HARDENED: PASS\nAll breaks mitigated."
		}
		if strings.Contains(prompt, "Harden your previous solution") {
			return 200, "Hardened Blue solution with nil guard and context check."
		}
		return 200, "Initial Blue solution."
	})

	srv := newTestOrchestratorServer()
	payload := orchestratorRequest{
		Mode:      "red_blue",
		Prompt:    "Implement retry helper",
		MaxRounds: 3,
		Workers: []orchestratorModelSpec{
			{ID: "blue", Label: "Builder", Provider: "openai", Model: "blue-m", BaseURL: mock.URL},
		},
		Reviewer: &orchestratorModelSpec{
			ID: "red", Label: "Breaker", Provider: "openai", Model: "red-m", BaseURL: mock.URL,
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
	var gotHardening bool
	for _, ev := range events {
		if ev["orchestrator_event"] == "hardening" {
			gotHardening = true
			h, _ := ev["hardening"].(map[string]any)
			if h == nil || h["hardened"] != true {
				t.Fatalf("expected hardened=true, got %+v", h)
			}
			if caught, _ := h["attacksCaught"].(float64); caught < 2 {
				t.Fatalf("expected attacksCaught >= 2, got %v", caught)
			}
			if rounds, _ := h["rounds"].(float64); rounds != 2 {
				t.Fatalf("expected 2 rounds, got %v", rounds)
			}
		}
	}
	if !gotHardening {
		t.Fatalf("expected hardening SSE event")
	}
}

func TestSpecSwarmContractFirstDisjointExecution(t *testing.T) {
	mock := newMockOpenAISSEServer(t, func(model, prompt string) (int, string) {
		if strings.Contains(prompt, "Freeze a clean shared contract") {
			return 200, `{"contract":"type Health struct{ OK bool }","tasks":[{"title":"Handler","role":"backend","files":["handler.go"],"prompt":"Write handler"},{"title":"Tests","role":"tester","files":["handler_test.go"],"prompt":"Write tests"}]}`
		}
		if strings.Contains(prompt, "Verify whether the worker outputs below satisfy") {
			return 200, "CONTRACT: PASS\nAll disjoint slices match the frozen contract."
		}
		if strings.Contains(prompt, "handler.go") {
			return 200, "Implemented handler.go matching Health contract."
		}
		return 200, "Implemented handler_test.go matching Health contract."
	})

	srv := newTestOrchestratorServer()
	payload := orchestratorRequest{
		Mode:   "spec_swarm",
		Prompt: "Add health endpoint with tests",
		Coordinator: &orchestratorModelSpec{
			ID: "arch", Label: "Architect", Provider: "openai", Model: "arch-m", BaseURL: mock.URL,
		},
		Workers: []orchestratorModelSpec{
			{ID: "w1", Label: "Backend", Provider: "openai", Model: "w1-m", BaseURL: mock.URL},
			{ID: "w2", Label: "Tester", Provider: "openai", Model: "w2-m", BaseURL: mock.URL},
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
	var gotContract bool
	for _, ev := range parseSSEEvents(t, rec.Body.String()) {
		if ev["orchestrator_event"] == "contract" {
			gotContract = true
			c, _ := ev["contract"].(map[string]any)
			if c == nil || c["contractPassed"] != true {
				t.Fatalf("expected contractPassed=true, got %+v", c)
			}
			if conflicts, _ := c["conflictCount"].(float64); conflicts != 0 {
				t.Fatalf("expected 0 conflicts, got %v", conflicts)
			}
		}
	}
	if !gotContract {
		t.Fatalf("expected contract SSE event")
	}
}

func TestPipelineModeCombinesCouncilAndRedBlueStages(t *testing.T) {
	sawStage1Out := false
	var mu sync.Mutex
	mock := newMockOpenAISSEServer(t, func(model, prompt string) (int, string) {
		if strings.Contains(prompt, "impartial peer judge") {
			return 200, `{"scores":{"Candidate A":9,"Candidate B":8},"agreements":["Atomic writes"],"conflicts":[]}`
		}
		if strings.Contains(prompt, "Synthesize the final answer using the blind council outputs") {
			return 200, "COUNCIL_STAGE_OUTPUT: atomic rename protocol."
		}
		if strings.Contains(prompt, "COUNCIL_STAGE_OUTPUT") {
			mu.Lock()
			sawStage1Out = true
			mu.Unlock()
		}
		if strings.Contains(prompt, "adversarial QA & reliability breaker") {
			return 200, "HARDENED: PASS\nVerified atomic write design."
		}
		return 200, "Draft response from " + model
	})

	srv := newTestOrchestratorServer()
	payload := orchestratorRequest{
		Mode:      "pipeline",
		Prompt:    "Design crash-safe config writer",
		MaxRounds: 2,
		Stages: []orchestratorStageSpec{
			{Mode: "council", Label: "Blind Council"},
			{Mode: "red_blue", Label: "Red/Blue Harden"},
		},
		Coordinator: &orchestratorModelSpec{
			ID: "coord", Label: "Coord", Provider: "openai", Model: "coord-m", BaseURL: mock.URL,
		},
		Workers: []orchestratorModelSpec{
			{ID: "w1", Label: "Model A", Provider: "openai", Model: "m-a", BaseURL: mock.URL},
			{ID: "w2", Label: "Model B", Provider: "openai", Model: "m-b", BaseURL: mock.URL},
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
	var doneStages []any
	var status string
	for _, ev := range parseSSEEvents(t, rec.Body.String()) {
		if ev["orchestrator_event"] == "completed" {
			run, _ := ev["run"].(map[string]any)
			status, _ = run["status"].(string)
			doneStages, _ = run["stages"].([]any)
		}
	}
	if status != "completed" {
		t.Fatalf("expected completed pipeline, got %q", status)
	}
	if len(doneStages) != 2 {
		t.Fatalf("expected 2 stages, got %d", len(doneStages))
	}
	for i, sObj := range doneStages {
		st, _ := sObj.(map[string]any)
		if st["status"] != "done" {
			t.Fatalf("expected stage %d done, got %+v", i, st)
		}
	}
	if !sawStage1Out {
		t.Fatalf("expected stage 2 prompt to include stage 1 output")
	}
}

func TestAutoTopologyMetaRouterSelectsOptimalModes(t *testing.T) {
	srv := newTestOrchestratorServer()
	cases := []struct {
		prompt string
		isGit  bool
		want   string
	}{
		{"Compara la arquitectura de cache vs colas y sus trade-offs", false, "council"},
		{"Arregla el bug donde falla el test de login", false, "autopilot"},
		{"Audit concurrency race condition and harden edge cases", false, "red_blue"},
		{"Diseña la arquitectura de auth y endurece la seguridad contra ataques", false, "pipeline"},
		{"Implementa un nuevo endpoint con tests en varios archivos", true, "spec_swarm"},
	}
	for _, tc := range cases {
		dec := chooseOptimalTopology(tc.prompt, 2, tc.isGit)
		if dec.ChosenMode != tc.want {
			t.Fatalf("prompt %q: expected %q, got %q (reason=%s)", tc.prompt, tc.want, dec.ChosenMode, dec.Reason)
		}
	}

	// Verify HTTP /recommend endpoint
	recBody, _ := json.Marshal(map[string]any{"prompt": "Compara arquitectura monolith vs microservices", "workerCount": 3})
	recReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/orchestrate/recommend", bytes.NewReader(recBody))
	recReq.RemoteAddr = "127.0.0.1:54321"
	recResp := httptest.NewRecorder()
	srv.handleAgentOrchestrateRecommend(recResp, recReq)
	if recResp.Code != http.StatusOK || !strings.Contains(recResp.Body.String(), `"chosenMode":"council"`) {
		t.Fatalf("expected council recommendation, got %d: %s", recResp.Code, recResp.Body.String())
	}

	// Verify mode="auto" emits routing_decision event end-to-end
	mock := newMockOpenAISSEServer(t, func(model, prompt string) (int, string) {
		return 200, "AUTO_DONE"
	})
	autoPayload, _ := json.Marshal(orchestratorRequest{
		Mode:   "auto",
		Prompt: "Fix the failing unit test timeout bug",
		Workers: []orchestratorModelSpec{
			{ID: "w1", Label: "Worker", Provider: "openai", Model: "m1", BaseURL: mock.URL},
		},
	})
	autoReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/orchestrate", bytes.NewReader(autoPayload))
	autoReq.RemoteAddr = "127.0.0.1:54321"
	autoResp := httptest.NewRecorder()
	srv.handleAgentOrchestrate(autoResp, autoReq)
	if autoResp.Code != http.StatusOK || !strings.Contains(autoResp.Body.String(), `"orchestrator_event":"routing_decision"`) {
		t.Fatalf("expected routing_decision event, got %d: %s", autoResp.Code, autoResp.Body.String())
	}
	if !strings.Contains(autoResp.Body.String(), `"chosenMode":"autopilot"`) {
		t.Fatalf("expected auto router to pick autopilot for bugfix")
	}
}

func TestMidFlightSteeringInjectsIntoSubsequentStage(t *testing.T) {
	srv := newTestOrchestratorServer()
	runID := "steer-unit-1"
	var hooked orchestratorBoardMessage
	defaultOrchestrator.create(orchestratorRunRecord{
		RunID:  runID,
		Mode:   "pipeline",
		Status: "running",
	}, nil)
	defaultOrchestrator.setSteerHook(runID, func(m orchestratorBoardMessage) {
		hooked = m
	})

	steerBody, _ := json.Marshal(map[string]string{
		"runId":   runID,
		"message": "Use strict error wrapping without panic",
	})
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/orchestrate/steer", bytes.NewReader(steerBody))
	req.RemoteAddr = "127.0.0.1:54321"
	rec := httptest.NewRecorder()
	srv.handleAgentOrchestrateSteer(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on steer, got %d: %s", rec.Code, rec.Body.String())
	}
	if hooked.Kind != "steer" || !strings.Contains(hooked.Content, "strict error wrapping") {
		t.Fatalf("expected steer hook callback, got %+v", hooked)
	}
	suffix := defaultOrchestrator.steeringPromptSuffix(runID)
	if !strings.Contains(suffix, "[LIVE USER STEERING DIRECTIVE]") || !strings.Contains(suffix, "strict error wrapping") {
		t.Fatalf("expected steering suffix, got %q", suffix)
	}
}

func TestLeaderboardRecordsRunsAndForkRerunsSingleWorker(t *testing.T) {
	mock := newMockOpenAISSEServer(t, func(model, prompt string) (int, string) {
		return 200, "FORK_OUTPUT from " + model
	})
	srv := newTestOrchestratorServer()
	ws := t.TempDir()
	runID := "lb-fork-1"
	recObj := orchestratorRunRecord{
		RunID:         runID,
		Mode:          "race",
		Prompt:        "Build cache",
		WorkspacePath: ws,
		Status:        "completed",
		Workers: []orchestratorWorkerOutcome{
			{WorkerID: "w1", Model: orchestratorModelSpec{Provider: "openai", Model: "winner-m", Label: "WinnerM"}, Status: "done", Winner: true, DurationMs: 120, TaskPrompt: "Build LRU cache"},
			{WorkerID: "w2", Model: orchestratorModelSpec{Provider: "openai", Model: "runner-m", Label: "RunnerM"}, Status: "done", DurationMs: 250, TaskPrompt: "Build LRU cache"},
		},
	}
	defaultOrchestrator.create(recObj, nil)
	defaultLeaderboard.recordRun(recObj, ws)

	lbReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3005/api/agent/orchestrate/leaderboard?workspace="+ws, nil)
	lbReq.RemoteAddr = "127.0.0.1:54321"
	lbRec := httptest.NewRecorder()
	srv.handleAgentOrchestrateLeaderboard(lbRec, lbReq)
	if lbRec.Code != http.StatusOK || !strings.Contains(lbRec.Body.String(), "winner-m") {
		t.Fatalf("expected winner-m in leaderboard, got %d: %s", lbRec.Code, lbRec.Body.String())
	}

	forkBody, _ := json.Marshal(map[string]any{
		"runId":    runID,
		"workerId": "w2",
		"model":    orchestratorModelSpec{Provider: "openai", Model: "fork-model", Label: "ForkModel", BaseURL: mock.URL},
	})
	forkReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/orchestrate/fork", bytes.NewReader(forkBody))
	forkReq.RemoteAddr = "127.0.0.1:54321"
	forkRec := httptest.NewRecorder()
	srv.handleAgentOrchestrateFork(forkRec, forkReq)
	if forkRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on fork, got %d: %s", forkRec.Code, forkRec.Body.String())
	}
	if !strings.Contains(forkRec.Body.String(), "FORK_OUTPUT from fork-model") {
		t.Fatalf("expected fork output, got: %s", forkRec.Body.String())
	}
	updated, ok := defaultOrchestrator.get(runID)
	if !ok || len(updated.Workers) != 3 {
		t.Fatalf("expected 3 workers after fork, got %d", len(updated.Workers))
	}
}
