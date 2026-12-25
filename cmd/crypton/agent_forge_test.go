package main

import (
	"bytes"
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

func TestUniversalOpenModelToolCallParserAllFormats(t *testing.T) {
	allowed := map[string]bool{"read_file": true, "search_files": true}

	cases := []struct {
		name      string
		input     string
		wantFmt   string
		wantTool  string
		wantParam string
		wantVal   string
	}{
		{
			name:      "xml_json",
			input:     "Let me inspect.\n<tool_call>{\"name\":\"read_file\",\"arguments\":{\"path\":\"main.go\"}}</tool_call>",
			wantFmt:   "xml_json",
			wantTool:  "read_file",
			wantParam: "path",
			wantVal:   "main.go",
		},
		{
			name:      "xml_params",
			input:     "<function=read_file><parameter=path>\napp.ts\n</parameter><parameter=limit>25</parameter></function>",
			wantFmt:   "xml_params",
			wantTool:  "read_file",
			wantParam: "path",
			wantVal:   "app.ts",
		},
		{
			name:      "mistral",
			input:     `[TOOL_CALLS] [{"name":"search_files","arguments":{"query":"TODO"}}]`,
			wantFmt:   "mistral",
			wantTool:  "search_files",
			wantParam: "query",
			wantVal:   "TODO",
		},
		{
			name:      "llama_python_tag",
			input:     `<|python_tag|>{"name":"read_file","arguments":{"path":"go.mod"}}`,
			wantFmt:   "llama",
			wantTool:  "read_file",
			wantParam: "path",
			wantVal:   "go.mod",
		},
		{
			name:      "deepseek_unicode",
			input:     "<｜tool▁call▁begin｜>function\n{\"name\":\"search_files\",\"arguments\":{\"query\":\"init\"}}\n<｜tool▁call▁end｜>",
			wantFmt:   "deepseek",
			wantTool:  "search_files",
			wantParam: "query",
			wantVal:   "init",
		},
		{
			name:      "fenced_json_allowed",
			input:     "```tool_call\n{\"name\":\"read_file\",\"arguments\":{\"path\":\"README.md\"}}\n```",
			wantFmt:   "fenced_json",
			wantTool:  "read_file",
			wantParam: "path",
			wantVal:   "README.md",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cleaned, calls, format := parseUniversalOpenModelToolCalls(tc.input, allowed, 1)
			if format != tc.wantFmt {
				t.Fatalf("format = %q, want %q", format, tc.wantFmt)
			}
			if len(calls) != 1 {
				t.Fatalf("len(calls) = %d, want 1", len(calls))
			}
			if calls[0].Function.Name != tc.wantTool {
				t.Fatalf("tool = %q, want %q", calls[0].Function.Name, tc.wantTool)
			}
			if got := fmt.Sprint(calls[0].Function.Arguments[tc.wantParam]); got != tc.wantVal {
				t.Fatalf("arg %s = %q, want %q", tc.wantParam, got, tc.wantVal)
			}
			if strings.Contains(cleaned, "<tool_call>") || strings.Contains(cleaned, "[TOOL_CALLS]") || strings.Contains(cleaned, "<|python_tag|>") {
				t.Fatalf("markup leaked into cleaned output: %q", cleaned)
			}
		})
	}

	// Disallowed tools and ordinary JSON code blocks must be ignored.
	_, blocked, _ := parseUniversalOpenModelToolCalls(`<tool_call>{"name":"delete_everything","arguments":{}}</tool_call>`, allowed, 1)
	if len(blocked) != 0 {
		t.Fatalf("disallowed tool should be rejected, got %+v", blocked)
	}
	_, normalJSON, _ := parseUniversalOpenModelToolCalls("```json\n{\"hello\":\"world\"}\n```", allowed, 1)
	if len(normalJSON) != 0 {
		t.Fatalf("ordinary JSON block should not trigger tool call, got %+v", normalJSON)
	}
}

func TestAutoVerifyFallbackAndRewardScorer(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "go.mod"), []byte("module example.com/test\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cmd := selectAutoVerifyCommand(ws, nil); cmd != "" {
		t.Fatalf("expected original selectAutoVerifyCommand to stay empty on nil files, got %q", cmd)
	}
	if cmd := selectAutoVerifyCommandForWorkspace(ws, nil); cmd != "go test ./..." {
		t.Fatalf("expected fallback 'go test ./...', got %q", cmd)
	}

	passed := true
	failed := false
	good := orchestratorWorkerOutcome{
		Status:       "done",
		Output:       "<think>checking</think>Implemented clean handler with proper validation and tests.",
		VerifyPassed: &passed,
		ToolCalls:    3,
	}
	bad := orchestratorWorkerOutcome{
		Status:       "done",
		Output:       "Added key sk-abcdefghijklmnopqrstuvwxyz123456\n// TODO stub\n// TODO stub\n// FIXME stub",
		VerifyPassed: &failed,
		ToolCalls:    0,
		DiffPatch:    "diff --git a/a.go b/a.go\n+++ b/a.go\n+<<<<<<< HEAD\n+sk-abcdefghijklmnopqrstuvwxyz123456\n",
	}
	goodScore := scoreCandidateOutcome(context.Background(), "", good)
	badScore := scoreCandidateOutcome(context.Background(), "", bad)
	if goodScore.Total <= badScore.Total || goodScore.Total < 75 {
		t.Fatalf("expected goodScore (%d, %v) >> badScore (%d, %v)", goodScore.Total, goodScore.Notes, badScore.Total, badScore.Notes)
	}
	if badScore.StaticPoints != 0 {
		t.Fatalf("expected conflict markers to zero static points, got %d", badScore.StaticPoints)
	}
}

func TestBestOfNEvolutionGen1FailToGen2PassAndDPOExport(t *testing.T) {
	ws := t.TempDir()
	var mu sync.Mutex
	seenSeeds := map[int]bool{}
	seenTemps := map[float64]bool{}

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model       string   `json:"model"`
			Temperature *float64 `json:"temperature"`
			Seed        *int     `json:"seed"`
			Messages    []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		if body.Seed != nil {
			seenSeeds[*body.Seed] = true
		}
		if body.Temperature != nil {
			seenTemps[*body.Temperature] = true
		}
		mu.Unlock()

		prompt := ""
		for i := len(body.Messages) - 1; i >= 0; i-- {
			if body.Messages[i].Role == "user" {
				prompt = body.Messages[i].Content
				break
			}
		}
		reply := "short"
		if strings.Contains(prompt, "EVOLUTIONARY GENERATION 2") {
			reply = "Evolved solution: fixed boundary condition, added unit tests, and kept changes minimal and clean."
		} else if body.Seed != nil && *body.Seed == 101 {
			reply = "TODO FIXME TODO sk-abcdefghijklmnopqrstuvwxyz123456"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		chunk, _ := json.Marshal(map[string]any{
			"id":      "chatcmpl-forge",
			"object":  "chat.completion.chunk",
			"choices": []map[string]any{{"index": 0, "delta": map[string]string{"content": reply}, "finish_reason": "stop"}},
		})
		_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
	}))
	defer mock.Close()

	srv := newTestOrchestratorServer()
	payload := orchestratorRequest{
		Mode:          "best_of_n",
		Prompt:        "Fix token boundary parser",
		WorkspacePath: ws,
		MaxRounds:     2,
		Workers: []orchestratorModelSpec{
			{ID: "open1", Label: "Qwen Open", Provider: "openai", Model: "qwen3-coder", BaseURL: mock.URL},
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
	var gotEvo bool
	var genCount float64
	var improved bool
	for _, ev := range events {
		if ev["orchestrator_event"] == "evolution" {
			gotEvo = true
			if evo, ok := ev["evolution"].(map[string]any); ok {
				genCount, _ = evo["generations"].(float64)
				improved, _ = evo["improvedByEvolution"].(bool)
			}
		}
	}
	if !gotEvo || genCount != 2 || !improved {
		t.Fatalf("expected Gen 2 evolutionary improvement, gotEvo=%v gen=%v improved=%v", gotEvo, genCount, improved)
	}
	if len(seenSeeds) < 4 || len(seenTemps) < 3 {
		t.Fatalf("expected diverse seeds/temps propagated, seeds=%v temps=%v", seenSeeds, seenTemps)
	}

	dpo := defaultTrajectoryStore.exportDPO(ws)
	if !strings.Contains(dpo, `"chosen"`) || !strings.Contains(dpo, `"rejected"`) {
		t.Fatalf("expected DPO JSONL pair, got: %s", dpo)
	}
	if strings.Contains(dpo, "sk-abcdefghijklmnopqrstuvwxyz123456") {
		t.Fatalf("expected secret redaction in trajectory export: %s", dpo)
	}

	expReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3005/api/agent/trajectories/export?format=dpo&workspace="+ws, nil)
	expReq.RemoteAddr = "127.0.0.1:54321"
	expRec := httptest.NewRecorder()
	srv.handleAgentTrajectoriesExport(expRec, expReq)
	if expRec.Code != http.StatusOK || !strings.Contains(expRec.Header().Get("Content-Disposition"), "crypton-dpo.jsonl") {
		t.Fatalf("unexpected export response: code=%d headers=%v", expRec.Code, expRec.Header())
	}
}

func TestAdaptiveCascadeShortCircuitsOnPassAndEscalatesOnFail(t *testing.T) {
	// 1. Short-circuit when Stage 1 passes quality gate
	fastGood := newMockOpenAISSEServer(t, func(model, prompt string) (int, string) {
		return 200, "Clean complete solution for request with clear implementation steps and boundary checks."
	})
	srv := newTestOrchestratorServer()
	p1, _ := json.Marshal(orchestratorRequest{
		Mode:   "cascade",
		Prompt: "Write a small helper",
		Workers: []orchestratorModelSpec{
			{ID: "fast", Label: "Fast Local", Provider: "openai", Model: "local-fast", BaseURL: fastGood.URL},
			{ID: "strong", Label: "Strong Cloud", Provider: "openai", Model: "cloud-strong", BaseURL: fastGood.URL},
		},
	})
	r1 := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/orchestrate", bytes.NewReader(p1))
	r1.RemoteAddr = "127.0.0.1:54321"
	w1 := httptest.NewRecorder()
	srv.handleAgentOrchestrate(w1, r1)
	var shortCircuited bool
	for _, ev := range parseSSEEvents(t, w1.Body.String()) {
		if ev["orchestrator_event"] == "evolution" {
			if evo, ok := ev["evolution"].(map[string]any); ok {
				shortCircuited, _ = evo["shortCircuited"].(bool)
			}
		}
	}
	if !shortCircuited {
		t.Fatalf("expected cascade to short-circuit on clean Stage 1 pass")
	}

	// 2. Escalate when Stage 1 fails
	ws := t.TempDir()
	calledEscalator := false
	mixed := newMockOpenAISSEServer(t, func(model, prompt string) (int, string) {
		if model == "local-fast" {
			return 500, "stage1 boom"
		}
		calledEscalator = true
		return 200, "Escalated solution fixed cleanly after Stage 1 failure trace analysis."
	})
	p2, _ := json.Marshal(orchestratorRequest{
		Mode:          "cascade",
		Prompt:        "Fix failing parser",
		WorkspacePath: ws,
		Workers: []orchestratorModelSpec{
			{ID: "fast", Label: "Fast Local", Provider: "openai", Model: "local-fast", BaseURL: mixed.URL},
			{ID: "strong", Label: "Strong Escalator", Provider: "openai", Model: "cloud-strong", BaseURL: mixed.URL},
		},
	})
	r2 := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/orchestrate", bytes.NewReader(p2))
	r2.RemoteAddr = "127.0.0.1:54321"
	w2 := httptest.NewRecorder()
	srv.handleAgentOrchestrate(w2, r2)
	var escalated bool
	for _, ev := range parseSSEEvents(t, w2.Body.String()) {
		if ev["orchestrator_event"] == "evolution" {
			if evo, ok := ev["evolution"].(map[string]any); ok {
				escalated, _ = evo["escalated"].(bool)
			}
		}
	}
	if !escalated || !calledEscalator {
		t.Fatalf("expected cascade escalation to distinct model, escalated=%v called=%v", escalated, calledEscalator)
	}
}

func TestReflexionStorePromptDigestAndHTTPCRUD(t *testing.T) {
	ws := t.TempDir()
	srv := newTestOrchestratorServer()

	body, _ := json.Marshal(map[string]any{
		"workspace": ws,
		"pattern":   "windows powershell chaining",
		"mistake":   "Using && operator in PowerShell 5.1",
		"fixRule":   "Use ; and check $LASTEXITCODE instead of &&.",
		"verifyCmd": "go test ./...",
		"tags":      []string{"powershell", "windows"},
	})
	postReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/reflexion", bytes.NewReader(body))
	postReq.RemoteAddr = "127.0.0.1:54321"
	postRec := httptest.NewRecorder()
	srv.handleAgentReflexion(postRec, postReq)
	if postRec.Code != http.StatusOK {
		t.Fatalf("POST reflexion failed: %d %s", postRec.Code, postRec.Body.String())
	}

	var saved struct {
		Lesson reflexionLesson `json:"lesson"`
	}
	_ = json.Unmarshal(postRec.Body.Bytes(), &saved)
	if saved.Lesson.ID == "" {
		t.Fatalf("expected lesson ID")
	}

	digest := renderReflexionLessonsPromptDigest(ws, "Run go test in PowerShell on Windows")
	if !strings.Contains(digest, "VERIFIED WORKSPACE LESSONS") || !strings.Contains(digest, "$LASTEXITCODE") {
		t.Fatalf("unexpected reflexion digest: %s", digest)
	}

	delReq := httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:3005/api/agent/reflexion?id="+saved.Lesson.ID+"&workspace="+ws, nil)
	delReq.RemoteAddr = "127.0.0.1:54321"
	delRec := httptest.NewRecorder()
	srv.handleAgentReflexion(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE reflexion failed: %d", delRec.Code)
	}
	if len(defaultReflexionStore.list(ws)) != 0 {
		t.Fatalf("expected empty reflexion store after delete")
	}
}

func TestMetaRouterRoutesToBestOfNAndCascade(t *testing.T) {
	d1 := chooseOptimalTopology("Haz best-of-n y explora soluciones con test-time compute", 3, true)
	if d1.ChosenMode != "best_of_n" {
		t.Fatalf("expected best_of_n, got %q (%s)", d1.ChosenMode, d1.Reason)
	}
	d2 := chooseOptimalTopology("Usa cascade local primero y escala si falla", 2, true)
	if d2.ChosenMode != "cascade" {
		t.Fatalf("expected cascade, got %q (%s)", d2.ChosenMode, d2.Reason)
	}
}
