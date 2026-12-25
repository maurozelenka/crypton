package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestMCTSTreeUCB1BackpropAndEarlyStop(t *testing.T) {
	t.Setenv("CRYPTON_DISABLE_DESKTOP_NOTIFY", "1")
	ws := t.TempDir()

	// Unvisited node always has max priority
	unvisited := &mctsNode{ID: "u", Visits: 0}
	if u := computeUCB1(unvisited, 5, 1.15); u < 1e8 {
		t.Fatalf("expected unvisited node UCB >= 1e8, got %f", u)
	}

	req := orchestratorRequest{
		Mode:        "mcts",
		Prompt:      "Implement safe divide helper",
		WorkspacePath: ws,
		Workers: []orchestratorModelSpec{
			{ID: "w1", Provider: "ollama", Model: "qwen3-coder:30b"},
			{ID: "w2", Provider: "ollama", Model: "deepseek-r1:14b"},
		},
	}

	callCount := 0
	passed := true
	failed := false
	runWorker := func(task orchestratorSubtask, spec orchestratorModelSpec, agentMode string, isolate bool, round int) orchestratorWorkerOutcome {
		callCount++
		if callCount == 1 {
			return orchestratorWorkerOutcome{
				WorkerID:     task.ID,
				Model:        spec,
				TaskTitle:    task.Title,
				Status:       "done",
				Output:       "Initial draft with failing edge case check.",
				VerifyPassed: &failed,
			}
		}
		return orchestratorWorkerOutcome{
			WorkerID:     task.ID,
			Model:        spec,
			TaskTitle:    task.Title,
			Status:       "done",
			Output:       "Complete safe divide implementation handling zero denominator cleanly with tests passing.",
			DiffSummary:  "+12 -1",
			ToolCalls:    3,
			VerifyPassed: &passed,
		}
	}

	var events []map[string]any
	synth, winnerID, errStr := executeMCTSMode(
		context.Background(), "mcts-test-run", ws, false, req, req.Prompt, "", 2,
		runWorker,
		func(orchestratorWorkerOutcome) {},
		func(from, role, kind, content string) {},
		func(ev map[string]any) { events = append(events, ev) },
		func(string) {},
	)
	if errStr != "" || winnerID == "" || !strings.Contains(synth, "MCTS Tree Search Summary") {
		t.Fatalf("unexpected mcts result: winner=%q err=%q synth=%q", winnerID, errStr, synth)
	}
	tree, ok := defaultMCTSTrees.get("mcts-test-run")
	if !ok || !tree.EarlyStopped || tree.BestNodeID != winnerID {
		t.Fatalf("expected early-stopped tree with best=%s, got ok=%v tree=%+v", winnerID, ok, tree)
	}

	srv := &Server{}
	hReq := newLocalTestReq(http.MethodGet, "/api/agent/mcts/tree?runId=mcts-test-run", nil)
	hRec := httptest.NewRecorder()
	srv.handleAgentMCTSTree(hRec, hReq)
	if hRec.Code != http.StatusOK || !strings.Contains(hRec.Body.String(), "mcts-test-run") {
		t.Fatalf("unexpected /api/agent/mcts/tree response: %d %s", hRec.Code, hRec.Body.String())
	}
}

func TestHybridRAGChunkingBM25VectorRRFAndCallerExpansion(t *testing.T) {
	ws := t.TempDir()
	_ = os.WriteFile(filepath.Join(ws, "billing.go"), []byte(`package app

import "fmt"

func ComputeInvoiceSubtotal(items []int) int {
	total := 0
	for _, x := range items { total += x }
	fmt.Println(total)
	return total
}
`), 0o644)
	_ = os.WriteFile(filepath.Join(ws, "checkout.go"), []byte(`package app

func HandleCheckoutRequest(items []int) int {
	return ComputeInvoiceSubtotal(items)
}
`), 0o644)
	_ = os.WriteFile(filepath.Join(ws, "logger.go"), []byte(`package app

func WriteAuditEvent(msg string) string {
	return msg
}
`), 0o644)

	res := searchHybridCodeRAG(context.Background(), ws, "invoice subtotal", 5, 500, true)
	if res.IndexedFiles != 3 || res.TotalChunks < 3 || len(res.Hits) == 0 {
		t.Fatalf("expected indexed chunks and hits, got %+v", res)
	}
	if res.Hits[0].Symbol != "ComputeInvoiceSubtotal" {
		t.Fatalf("expected ComputeInvoiceSubtotal top hit, got %+v", res.Hits[0])
	}
	foundCaller := false
	for _, h := range res.Hits {
		if strings.Contains(h.Via, "caller") && h.Symbol == "HandleCheckoutRequest" {
			foundCaller = true
		}
	}
	if !foundCaller {
		t.Fatalf("expected 1-hop caller HandleCheckoutRequest in hits: %+v", res.Hits)
	}
	if !strings.Contains(res.PackedContext, "billing.go") {
		t.Fatalf("expected packed context to include billing.go, got %q", res.PackedContext)
	}

	srv := &Server{}
	req := newLocalTestReq(http.MethodPost, "/api/agent/rag/search", map[string]any{
		"workspace":      ws,
		"query":          "invoice subtotal",
		"topK":           5,
		"maxTokens":      400,
		"includeCallers": true,
	})
	rec := httptest.NewRecorder()
	srv.handleAgentRAGSearch(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ComputeInvoiceSubtotal") {
		t.Fatalf("unexpected RAG HTTP response: %d %s", rec.Code, rec.Body.String())
	}
	defaultHybridRAGCache.invalidate(ws)
}

func TestClaimVerifierDetectsPhantomFilesUnverifiedPassAndHonestTurns(t *testing.T) {
	ws := t.TempDir()
	_ = os.WriteFile(filepath.Join(ws, "real_service.go"), []byte("package app\n"), 0o644)

	// Phantom file + unrecorded edit + unverified pass claim
	emptyLedger := newTurnLedger()
	bad := verifyResponseClaims(ws, "I edited `nonexistent_magic.go` and all tests pass.", emptyLedger)
	if bad.Verified || bad.Score >= 75 || len(bad.Issues) < 2 {
		t.Fatalf("expected unverified report catching phantom + unverified pass, got %+v", bad)
	}

	// Honest verified turn
	goodLedger := newTurnLedger()
	goodLedger.recordModifiedPath("real_service.go")
	goodLedger.recordTool("run_command", map[string]any{"command": "go test ./..."}, "ok")
	good := verifyResponseClaims(ws, "I updated `real_service.go` and all tests pass.", goodLedger)
	if !good.Verified || good.Score != 100 || len(good.Issues) != 0 {
		t.Fatalf("expected verified honest report, got %+v", good)
	}
}

func TestAdaptiveBanditRouterLearningPrivacyGateAndFeedbackHTTP(t *testing.T) {
	prevPath := defaultBanditRouter.path
	prevArms := defaultBanditRouter.arms
	defaultBanditRouter.mu.Lock()
	defaultBanditRouter.path = filepath.Join(t.TempDir(), "model_bandit.json")
	defaultBanditRouter.loaded = true
	defaultBanditRouter.arms = map[string]banditArmStats{}
	defaultBanditRouter.mu.Unlock()
	defer func() {
		defaultBanditRouter.mu.Lock()
		defaultBanditRouter.path = prevPath
		defaultBanditRouter.loaded = true
		defaultBanditRouter.arms = prevArms
		defaultBanditRouter.mu.Unlock()
	}()

	candidates := []banditCandidate{
		{Provider: "openai", Model: "cloud-a", Label: "Cloud A", IsLocal: false, EstCostUSD: 0.04},
		{Provider: "ollama", Model: "local-coder", Label: "Local Coder", IsLocal: true, EstCostUSD: 0},
	}

	// Train cloud-a to win on ts_frontend
	for i := 0; i < 4; i++ {
		defaultBanditRouter.recordOutcome("openai", "cloud-a", "ts_frontend", true, 92, 500, 0.02)
		defaultBanditRouter.recordOutcome("ollama", "local-coder", "ts_frontend", false, 30, 800, 0)
	}
	dec := defaultBanditRouter.recommend("build a React TSX component with CSS", candidates, false, 0)
	if dec.Category != "ts_frontend" || dec.Recommended.Model != "cloud-a" {
		t.Fatalf("expected bandit to pick cloud-a for ts_frontend, got %+v", dec)
	}

	// Privacy gate on sensitive prompt forces local model
	privDec := defaultBanditRouter.recommend("check why password=mysecret123 in .env failed in React component", candidates, false, 0)
	if !privDec.Sensitive || !privDec.Recommended.IsLocal {
		t.Fatalf("expected privacy gate to prefer local model, got %+v", privDec)
	}

	// HTTP feedback endpoint
	srv := &Server{}
	fbReq := newLocalTestReq(http.MethodPost, "/api/agent/bandit/feedback", map[string]any{
		"provider": "ollama",
		"model":    "local-coder",
		"prompt":   "fix go test goroutine leak",
		"up":       true,
	})
	fbRec := httptest.NewRecorder()
	srv.handleAgentBanditFeedback(fbRec, fbReq)
	if fbRec.Code != http.StatusOK || !strings.Contains(fbRec.Body.String(), `"userUps":1`) {
		t.Fatalf("unexpected feedback response: %d %s", fbRec.Code, fbRec.Body.String())
	}
}

func TestTimeTravelInspectForkStepAndEngineSelfTest12of12(t *testing.T) {
	t.Setenv("CRYPTON_DISABLE_DESKTOP_NOTIFY", "1")
	prevLog := defaultTurnEventLog
	tmp := t.TempDir()
	defaultTurnEventLog = newTurnEventLogStore(filepath.Join(tmp, "events"))
	defer func() { defaultTurnEventLog = prevLog }()

	defaultTurnEventLog.append("tt-demo-1", map[string]any{"agent_event": "tool_result", "tool": "read_file", "target": "a.go", "durationMs": float64(12)})
	defaultTurnEventLog.append("tt-demo-1", map[string]any{"agent_event": "tool_result", "tool": "edit_file", "target": "a.go", "durationMs": float64(25)})
	defaultTurnEventLog.append("tt-demo-1", map[string]any{"agent_event": "claim_verification", "score": float64(98), "verified": true})

	view, err := inspectTurnTimeTravel("tt-demo-1")
	if err != nil || len(view.Steps) != 3 || view.ClaimScore == nil || *view.ClaimScore != 98 {
		t.Fatalf("unexpected time travel view: %+v err=%v", view, err)
	}

	fork, ferr := forkTurnFromStep("tt-demo-1", 2)
	if ferr != nil || !strings.Contains(fork["forkPrompt"].(string), "a.go") {
		t.Fatalf("unexpected fork result: %+v err=%v", fork, ferr)
	}

	// Run 12/12 engine self-test
	srv := &Server{}
	req := newLocalTestReq(http.MethodGet, "/api/agent/engine/selftest", nil)
	rec := httptest.NewRecorder()
	srv.handleAgentEngineSelfTest(rec, req)
	var payload struct {
		OK     bool                 `json:"ok"`
		Report engineSelfTestReport `json:"report"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode selftest: %v", err)
	}
	if !payload.OK || !payload.Report.AllGreen || payload.Report.Total != 12 || payload.Report.Passed != 12 {
		t.Fatalf("expected 12/12 green self-test, got %+v", payload.Report)
	}
}

func TestWaveSingularityConcurrencyStress(t *testing.T) {
	t.Setenv("CRYPTON_DISABLE_DESKTOP_NOTIFY", "1")
	tmp := t.TempDir()
	ws := filepath.Join(tmp, "ws")
	_ = os.MkdirAll(ws, 0o755)
	_ = os.WriteFile(filepath.Join(ws, "core.go"), []byte("package core\nfunc AlphaWork(n int) int { return n + 1 }\n"), 0o644)

	br := &banditRouterStore{path: filepath.Join(tmp, "bandit.json"), arms: map[string]banditArmStats{}}
	sl := &savedLoginsStore{secretCache: map[string]string{"s1": "secret_stress_token_abc123"}}
	sb := &liveSteerBus{}
	gs := &goalStore{inMem: map[string][]agentGoal{}}
	cd := &contextDiagnosticsStore{entries: map[string]contextDiagnosticsSnapshot{}}

	var wg sync.WaitGroup
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			tid := fmt.Sprintf("stress-%d", id%4)
			sb.push(tid, fmt.Sprintf("run-%d", id), "steer message")
			_ = sb.drain(tid, fmt.Sprintf("run-%d", id))
			_ = sl.redactText("leak secret_stress_token_abc123 end")
			br.recordOutcome("ollama", "m1", "go_backend", id%2 == 0, 80, 100, 0)
			_ = br.stats()
			_, _ = gs.upsert(agentGoal{ThreadID: tid, Title: fmt.Sprintf("g-%d", id)})
			cd.update(tid, 50, 1, 100, 0, "", false)
			_ = searchHybridCodeRAG(context.Background(), ws, "AlphaWork", 4, 200, true)
		}(i)
	}
	wg.Wait()
	defaultHybridRAGCache.invalidate(ws)
}
