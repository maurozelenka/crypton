package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPageRankRepoMapRanksHubFileHighest(t *testing.T) {
	ws := t.TempDir()
	_ = os.WriteFile(filepath.Join(ws, "core.go"), []byte("package app\nfunc CoreAuthEngine() string { return \"ok\" }\n"), 0o600)
	_ = os.WriteFile(filepath.Join(ws, "api.go"), []byte("package app\nfunc HandleAPI() string { return CoreAuthEngine() }\n"), 0o600)
	_ = os.WriteFile(filepath.Join(ws, "worker.go"), []byte("package app\nfunc RunWorker() string { return CoreAuthEngine() }\n"), 0o600)
	_ = os.WriteFile(filepath.Join(ws, "cli.go"), []byte("package app\nfunc RunCLI() string { return CoreAuthEngine() }\n"), 0o600)
	_ = os.WriteFile(filepath.Join(ws, "misc.go"), []byte("package app\nfunc UnusedHelper() {}\n"), 0o600)

	srv := &Server{}
	entries, err := srv.computeRankedRepoMap(context.Background(), ws, "auth engine", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 4 {
		t.Fatalf("expected >=4 entries, got %d", len(entries))
	}
	if entries[0].File != "core.go" || entries[0].InDeg < 3 {
		t.Fatalf("expected core.go hub ranked first with inDeg>=3, got %+v", entries[0])
	}
	rendered := srv.renderRankedRepoMap(context.Background(), ws, "auth", 1000)
	if !strings.Contains(rendered, "core.go") || !strings.Contains(rendered, "CoreAuthEngine") {
		t.Fatalf("rendered repomap missing hub details: %s", rendered)
	}
}

func TestOrchestratorTDDRedGreenRefactorLoop(t *testing.T) {
	ws := t.TempDir()
	req := orchestratorRequest{
		Mode: "tdd",
		Workers: []orchestratorModelSpec{
			{Provider: "ollama", Model: "tester-model"},
			{Provider: "ollama", Model: "coder-model"},
		},
		Reviewer: &orchestratorModelSpec{Provider: "openai", Model: "reviewer-model"},
	}

	var boardEvents []string
	var workers []orchestratorWorkerOutcome
	callNum := 0
	runOne := func(task orchestratorSubtask, spec orchestratorModelSpec, agentMode string, isolate bool, round int) orchestratorWorkerOutcome {
		callNum++
		out := orchestratorWorkerOutcome{
			WorkerID:  task.ID,
			Model:     spec,
			Role:      task.Role,
			TaskTitle: task.Title,
			Status:    "done",
			Output:    "step output " + task.ID,
		}
		var pass bool
		switch {
		case strings.Contains(task.ID, "red"):
			pass = false
			out.VerifyOutput = "--- FAIL: TestFeature"
		case strings.Contains(task.ID, "green"):
			pass = true
			out.VerifyCmd = "go test ./..."
		case strings.Contains(task.ID, "refactor"):
			// Simulate regression during refactor so GREEN winner is preserved!
			pass = false
			out.VerifyOutput = "--- FAIL: TestRegression"
		}
		out.VerifyPassed = &pass
		return out
	}

	synth, winnerID, errStr := executeTDDMode(
		context.Background(), "run-tdd-1", ws, false, req, "Implement feature X", "s0-", 2,
		runOne,
		func(w orchestratorWorkerOutcome) { workers = append(workers, w) },
		func(from, role, kind, content string) { boardEvents = append(boardEvents, content) },
		func(map[string]any) {},
		func(string) {},
	)
	if errStr != "" || callNum != 3 {
		t.Fatalf("expected 3 TDD calls with no error, got calls=%d err=%q", callNum, errStr)
	}
	if winnerID != "s0-tdd-green-r1" {
		t.Fatalf("expected refactor regression to preserve green winner, got %q", winnerID)
	}
	if !strings.Contains(synth, "RED verified:** `true`") || !strings.Contains(synth, "GREEN passed:** `true`") {
		t.Fatalf("unexpected TDD summary: %s", synth)
	}
	joinedBoard := strings.Join(boardEvents, "\n")
	if !strings.Contains(joinedBoard, "keeping verified GREEN solution") {
		t.Fatalf("expected rollback message on board, got: %s", joinedBoard)
	}
}

func TestHunkReviewNotesGenerateRevisionPromptAndReflexionLesson(t *testing.T) {
	ws := t.TempDir()
	patch := `diff --git a/auth.go b/auth.go
--- a/auth.go
+++ b/auth.go
@@ -1 +1 @@
-return nil
+return errors.New("bad token")
`
	_, hunks := parseUnifiedDiffHunks(patch)
	if len(hunks) != 1 {
		t.Fatalf("expected 1 hunk, got %d", len(hunks))
	}
	prompt, lessons := buildRevisionPromptFromReviewNotes(
		ws,
		patch,
		map[string]string{hunks[0].ID: "Use sentinel error ErrInvalidToken instead of ad-hoc errors.New"},
		[]string{hunks[0].ID},
	)
	if lessons != 1 || !strings.Contains(prompt, "ErrInvalidToken") || !strings.Contains(prompt, "REJECTED") {
		t.Fatalf("unexpected revision prompt/lessons: lessons=%d prompt=%s", lessons, prompt)
	}
	stored := defaultReflexionStore.list(ws)
	if len(stored) == 0 || !strings.Contains(stored[0].FixRule, "ErrInvalidToken") {
		t.Fatalf("expected review feedback stored in reflexion store, got %+v", stored)
	}
}

func TestPreflightShadowVerifierDetectsSyntaxAndSecretsInParallel(t *testing.T) {
	ws := t.TempDir()
	_ = os.WriteFile(filepath.Join(ws, "broken.go"), []byte("package demo\nfunc Oops( {\n"), 0o600)
	_ = os.WriteFile(filepath.Join(ws, "leak.txt"), []byte("token=sk-1234567890abcdefghijklmnop\n"), 0o600)

	rep := runPreflightVerification(context.Background(), ws, []string{"broken.go", "leak.txt"})
	if rep.OK {
		t.Fatalf("expected preflight OK=false when syntax error & secret exist")
	}
	if rep.DiagnosticCount == 0 {
		t.Fatalf("expected AST diagnostic count > 0, got %+v", rep)
	}
	if rep.SecretHits == 0 {
		t.Fatalf("expected secret hits > 0, got %+v", rep)
	}
}

func TestLeaderboardSmartTeamRecommenderPrefersLocalWorkers(t *testing.T) {
	ws := t.TempDir()
	ready := []orchestratorModelSpec{
		{Provider: "openai", Model: "gpt-4o", Label: "GPT-4o"},
		{Provider: "ollama", Model: "qwen3-coder:32b", Label: "Qwen3 32B"},
		{Provider: "native", Model: "muse-30b", Label: "Muse 30B"},
	}
	rec := recommendOptimalTeam("Write TDD tests first for auth module", ws, ready, true)
	if rec.Routing.ChosenMode != "tdd" {
		t.Fatalf("expected TDD routing, got %+v", rec.Routing)
	}
	if rec.Coordinator.Provider != "openai" {
		t.Fatalf("expected cloud coordinator GPT-4o, got %+v", rec.Coordinator)
	}
	if rec.EstimatedLocalPct != 100 || len(rec.Workers) != 2 {
		t.Fatalf("expected 100%% local open-weight workers (2), got %+v", rec)
	}
}

func TestDoctorReportAndSystemDoctorEndpoint(t *testing.T) {
	srv := &Server{}
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3005/api/system/doctor", nil)
	req.Host = "127.0.0.1:3005"
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	srv.handleSystemDoctor(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/system/doctor failed: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Checks []doctorCheckItem `json:"checks"`
		OS     string            `json:"os"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.OS == "" || len(body.Checks) < 8 {
		t.Fatalf("unexpected doctor payload: %+v", body)
	}
}
