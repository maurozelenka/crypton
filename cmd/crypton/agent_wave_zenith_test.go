package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newLocalTestReq(method, target string, body any) *http.Request {
	var r bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&r).Encode(body)
	}
	req := httptest.NewRequest(method, target, &r)
	req.Host = "127.0.0.1:3005"
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Content-Type", "application/json")
	return req
}

func TestLiveSteerBusPushDrainAndHTTP(t *testing.T) {
	defaultSteerBus.clear("t-steer", "turn-1")
	srv := &Server{}

	req := newLocalTestReq(http.MethodPost, "/api/agent/steer", map[string]any{
		"threadId": "t-steer",
		"turnId":   "turn-1",
		"message":  "Focus on unit tests instead of refactoring",
	})
	rec := httptest.NewRecorder()
	srv.handleAgentSteer(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	peekReq := newLocalTestReq(http.MethodGet, "/api/agent/steer?threadId=t-steer&turnId=turn-1", nil)
	peekRec := httptest.NewRecorder()
	srv.handleAgentSteer(peekRec, peekReq)
	var peekResp struct {
		OK    bool            `json:"ok"`
		Items []liveSteerItem `json:"items"`
	}
	if err := json.Unmarshal(peekRec.Body.Bytes(), &peekResp); err != nil || len(peekResp.Items) != 1 {
		t.Fatalf("expected 1 peeked steer item, got %s", peekRec.Body.String())
	}

	drained := defaultSteerBus.drain("t-steer", "turn-1")
	if len(drained) != 1 || !strings.Contains(drained[0].Message, "unit tests") {
		t.Fatalf("unexpected drained items: %+v", drained)
	}
	if again := defaultSteerBus.drain("t-steer", "turn-1"); len(again) != 0 {
		t.Fatalf("expected empty queue after drain, got %d", len(again))
	}

	// Test thread-level match when turnId is empty on push
	defaultSteerBus.push("t-steer", "", "Keep it concise")
	byThread := defaultSteerBus.drain("t-steer", "turn-2")
	if len(byThread) != 1 || byThread[0].Message != "Keep it concise" {
		t.Fatalf("expected thread-scoped steer to match turn-2, got %+v", byThread)
	}
}

func TestBrowserHandoffBrokerWaitResolveCancelAndHTTP(t *testing.T) {
	srv := &Server{}
	h := defaultBrowserHandoff.create("turn-h1", "t-h1", "https://example.com/login", "Login required", "Sign in and click Resume.")
	listReq := newLocalTestReq(http.MethodGet, "/api/agent/browser-handoff", nil)
	listRec := httptest.NewRecorder()
	srv.handleAgentBrowserHandoffList(listRec, listReq)
	if !strings.Contains(listRec.Body.String(), h.ID) {
		t.Fatalf("expected pending handoff %s in list: %s", h.ID, listRec.Body.String())
	}

	doneCh := make(chan browserHandoffDecision, 1)
	errCh := make(chan error, 1)
	go func() {
		dec, err := defaultBrowserHandoff.wait(context.Background(), h)
		if err != nil {
			errCh <- err
			return
		}
		doneCh <- dec
	}()

	time.Sleep(20 * time.Millisecond)
	resReq := newLocalTestReq(http.MethodPost, "/api/agent/browser-handoff/resolve", map[string]any{
		"id":     h.ID,
		"action": "resume",
		"note":   "Signed in with SSO",
	})
	resRec := httptest.NewRecorder()
	srv.handleAgentBrowserHandoffResolve(resRec, resReq)
	if resRec.Code != http.StatusOK {
		t.Fatalf("expected 200 resolving handoff, got %d: %s", resRec.Code, resRec.Body.String())
	}

	select {
	case dec := <-doneCh:
		if dec.Action != "resume" || dec.Note != "Signed in with SSO" {
			t.Fatalf("unexpected handoff decision: %+v", dec)
		}
	case err := <-errCh:
		t.Fatalf("handoff wait error: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for handoff resolve")
	}

	// Cancel path
	h2 := defaultBrowserHandoff.create("turn-h2", "t-h1", "https://example.com/2fa", "2FA", "Skip")
	if !defaultBrowserHandoff.resolve(h2.ID, browserHandoffDecision{Action: "cancel", Note: "No token"}) {
		t.Fatalf("expected cancel resolve true")
	}
	dec2, err := defaultBrowserHandoff.wait(context.Background(), h2)
	if err != nil || dec2.Action != "cancel" {
		t.Fatalf("expected cancel decision, got %+v err=%v", dec2, err)
	}
}

func TestGoalEnginePersistenceJudgeAndAutoContinueHTTP(t *testing.T) {
	ws := t.TempDir()
	srv := &Server{}

	createReq := newLocalTestReq(http.MethodPost, "/api/agent/goals", map[string]any{
		"workspace":        ws,
		"threadId":         "t-goal",
		"title":            "Implement caching layer",
		"criteria":         []string{"cache module created", "unit tests pass"},
		"maxAutoContinues": 2,
	})
	createRec := httptest.NewRecorder()
	srv.handleAgentGoals(createRec, createReq)
	if createRec.Code != http.StatusOK {
		t.Fatalf("expected 200 creating goal, got %d: %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		OK   bool      `json:"ok"`
		Goal agentGoal `json:"goal"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil || created.Goal.ID == "" {
		t.Fatalf("invalid create goal response: %s", createRec.Body.String())
	}

	// First eval: incomplete -> shouldContinue=true
	ev1Req := newLocalTestReq(http.MethodPost, "/api/agent/goals/evaluate", map[string]any{
		"id":           created.Goal.ID,
		"workspace":    ws,
		"threadId":     "t-goal",
		"latestOutput": "Created cache module skeleton; cannot proceed yet because tests are still missing.",
	})
	ev1Rec := httptest.NewRecorder()
	srv.handleAgentGoalsEvaluate(ev1Rec, ev1Req)
	var ev1 struct {
		Goal           agentGoal   `json:"goal"`
		Verdict        goalVerdict `json:"verdict"`
		ShouldContinue bool        `json:"shouldContinue"`
		NextPrompt     string      `json:"nextPrompt"`
	}
	if err := json.Unmarshal(ev1Rec.Body.Bytes(), &ev1); err != nil {
		t.Fatalf("decode ev1: %v", err)
	}
	if ev1.Verdict.Achieved || !ev1.ShouldContinue || ev1.NextPrompt == "" {
		t.Fatalf("expected incomplete + shouldContinue, got %+v", ev1)
	}

	// Second eval: complete -> achieved=true, shouldContinue=false
	ev2Req := newLocalTestReq(http.MethodPost, "/api/agent/goals/evaluate", map[string]any{
		"id":           created.Goal.ID,
		"workspace":    ws,
		"threadId":     "t-goal",
		"latestOutput": "The cache module created successfully and all unit tests pass.",
	})
	ev2Rec := httptest.NewRecorder()
	srv.handleAgentGoalsEvaluate(ev2Rec, ev2Req)
	var ev2 struct {
		Goal           agentGoal   `json:"goal"`
		Verdict        goalVerdict `json:"verdict"`
		ShouldContinue bool        `json:"shouldContinue"`
	}
	if err := json.Unmarshal(ev2Rec.Body.Bytes(), &ev2); err != nil {
		t.Fatalf("decode ev2: %v", err)
	}
	if !ev2.Verdict.Achieved || ev2.ShouldContinue || ev2.Goal.Status != "achieved" {
		t.Fatalf("expected achieved goal, got %+v", ev2)
	}

	// Delete check
	delReq := newLocalTestReq(http.MethodDelete, "/api/agent/goals?workspace="+url.QueryEscape(ws)+"&id="+url.QueryEscape(created.Goal.ID), nil)
	delRec := httptest.NewRecorder()
	srv.handleAgentGoals(delRec, delReq)
	if delRec.Code != http.StatusOK || !strings.Contains(delRec.Body.String(), `"ok":true`) {
		t.Fatalf("expected delete ok, got %s", delRec.Body.String())
	}
}

func makeTinyPNGBase64(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestAuxVisionMetadataFallbackCachingAndTextModelAdaptation(t *testing.T) {
	if !modelSupportsVision("openai", "gpt-4o") {
		t.Fatalf("expected gpt-4o to support vision")
	}
	if !modelSupportsVision("ollama", "qwen2.5vl:7b") {
		t.Fatalf("expected qwen2.5vl to support vision")
	}
	if modelSupportsVision("ollama", "deepseek-r1:14b") {
		t.Fatalf("expected deepseek-r1 to be text-only")
	}
	if !isVisionUnsupportedError("400 Bad Request: model does not support image inputs") {
		t.Fatalf("expected vision unsupported error detection")
	}

	pngB64 := makeTinyPNGBase64(t, 12, 8)
	format, w, h, byteLen, err := inspectImageHeaderMetadata(pngB64)
	if err != nil || format != "png" || w != 12 || h != 8 || byteLen == 0 {
		t.Fatalf("unexpected image metadata: fmt=%s w=%d h=%d bytes=%d err=%v", format, w, h, byteLen, err)
	}

	prevCfg := defaultAuxVision.getConfig()
	prevPath := defaultAuxVision.configPath
	defaultAuxVision.configPath = filepath.Join(t.TempDir(), "aux_vision.json")
	defer func() {
		defaultAuxVision.configPath = prevPath
		_ = defaultAuxVision.setConfig(prevCfg)
	}()

	// Mock OpenAI-compatible aux vision endpoint
	mockCalls := 0
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mockCalls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Red pixel test image 12x8"}}]}`))
	}))
	defer mockSrv.Close()

	_ = defaultAuxVision.setConfig(auxVisionConfig{
		Enabled:          true,
		Provider:         "openai",
		Model:            "mock-vision",
		BaseURL:          mockSrv.URL,
		AutoDetectOllama: false,
	})

	convo := []agentMessage{
		{Role: "user", Content: "What is in this screenshot?", Images: []string{pngB64}},
	}
	adapted, n := adaptConvoImagesForTextModel(context.Background(), mockSrv.Client(), "ollama", "qwen3-coder:30b", convo)
	if n != 1 || len(adapted[0].Images) != 0 || !strings.Contains(adapted[0].Content, "Red pixel test image 12x8") {
		t.Fatalf("expected adapted message with aux vision description, got n=%d msg=%+v", n, adapted[0])
	}

	// Second call hits SHA-256 cache
	desc, used := describeImageWithAuxVision(context.Background(), mockSrv.Client(), defaultAuxVision.getConfig(), pngB64, "")
	if used != "cache" || !strings.Contains(desc, "Red pixel test image 12x8") || mockCalls != 1 {
		t.Fatalf("expected cache hit with mockCalls=1, got used=%s mockCalls=%d desc=%q", used, mockCalls, desc)
	}

	// Unreachable aux endpoint falls back cleanly to header metadata
	_ = defaultAuxVision.setConfig(auxVisionConfig{
		Enabled:          true,
		Provider:         "openai",
		Model:            "offline-vision",
		BaseURL:          "http://127.0.0.1:1",
		AutoDetectOllama: false,
	})
	fbDesc, fbModel := describeImageWithAuxVision(context.Background(), &http.Client{Timeout: 200 * time.Millisecond}, defaultAuxVision.getConfig(), pngB64, "unique-fallback-hint")
	if fbModel != "metadata-fallback" || !strings.Contains(fbDesc, "12x8 px") {
		t.Fatalf("expected metadata fallback, got model=%s desc=%q", fbModel, fbDesc)
	}
}

func TestContextHygienePrunerAndDoomLoopDetector(t *testing.T) {
	big := strings.Repeat("LINE_OF_TOOL_OUTPUT_DATA\n", 180)
	spill := "\n[Full output (99999 bytes, 400 lines) saved as out_abcdef12. Call read_tool_output to inspect.]"
	convo := []agentMessage{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "go"},
		{Role: "tool", Content: big + spill},
		{Role: "tool", Content: big},
		{Role: "tool", Content: "recent-1-" + big},
		{Role: "tool", Content: "recent-2"},
		{Role: "tool", Content: "recent-3"},
		{Role: "tool", Content: "recent-4"},
	}
	pruned, nPruned, saved := pruneOldToolOutputsWithRetainedTail(convo, 2048, 4)
	if nPruned != 2 || saved <= 0 {
		t.Fatalf("expected 2 old tool outputs pruned with savings > 0, got n=%d saved=%d", nPruned, saved)
	}
	if !strings.Contains(pruned[2].Content, "saved as out_abcdef12") {
		t.Fatalf("expected spill notice preserved in pruned tool output: %q", pruned[2].Content)
	}
	if pruned[4].Content != convo[4].Content {
		t.Fatalf("expected retained tail tool message untouched")
	}

	// identical_repeat
	d1 := newDoomLoopDetector()
	var trig bool
	var pat string
	for i := 0; i < 3; i++ {
		trig, pat, _ = d1.record("read_file", "a.go", `{"path":"a.go"}`, "ok")
	}
	if !trig || pat != "identical_repeat" {
		t.Fatalf("expected identical_repeat, got trig=%v pat=%s", trig, pat)
	}

	// ping_pong
	d2 := newDoomLoopDetector()
	d2.record("read_file", "a.go", "1", "ok")
	d2.record("read_file", "b.go", "2", "ok")
	d2.record("read_file", "a.go", "1", "ok")
	trig, pat, _ = d2.record("read_file", "b.go", "2", "ok")
	if !trig || pat != "ping_pong" {
		t.Fatalf("expected ping_pong, got trig=%v pat=%s", trig, pat)
	}

	// error_storm
	d3 := newDoomLoopDetector()
	d3.record("run_command", "go test", "c1", "Error: fail 1")
	d3.record("run_command", "go test", "c2", "Error: fail 2")
	trig, pat, _ = d3.record("run_command", "go test", "c3", "Error: fail 3")
	if !trig || pat != "error_storm" {
		t.Fatalf("expected error_storm, got trig=%v pat=%s", trig, pat)
	}

	// Diagnostics HTTP endpoint
	defaultContextDiagnostics.update("t-diag", 72, 2, 1234, 1, "ping_pong", true)
	srv := &Server{}
	req := newLocalTestReq(http.MethodGet, "/api/agent/context/diagnostics?threadId=t-diag", nil)
	rec := httptest.NewRecorder()
	srv.handleAgentContextDiagnostics(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ping_pong") {
		t.Fatalf("unexpected diagnostics response: %s", rec.Body.String())
	}
}

func TestDesktopNotifyGuardAndEndpoint(t *testing.T) {
	t.Setenv("CRYPTON_DISABLE_DESKTOP_NOTIFY", "1")
	clean := sanitizeNotifyText("Hello\nWorld\x00Test", 80)
	if clean != "Hello WorldTest" {
		t.Fatalf("unexpected sanitized text: %q", clean)
	}
	delivered, err := sendOSNotification(context.Background(), "Crypton", "Test notification")
	if err != nil || delivered {
		t.Fatalf("expected notify disabled safely, got delivered=%v err=%v", delivered, err)
	}
	srv := &Server{}
	req := newLocalTestReq(http.MethodPost, "/api/system/notify", map[string]any{
		"title": "Crypton",
		"body":  "Task done",
	})
	rec := httptest.NewRecorder()
	srv.handleSystemNotify(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("expected 200 ok from notify endpoint, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHybridSandboxConfigHealthAndLocalExec(t *testing.T) {
	ws := t.TempDir()
	srv := &Server{}

	saveReq := newLocalTestReq(http.MethodPost, "/api/agent/sandbox/config", map[string]any{
		"workspace": ws,
		"config": map[string]any{
			"mode":           "local",
			"dockerImage":    "alpine:3.20",
			"dockerNetwork":  "none",
			"dockerMemoryMb": 256,
		},
	})
	saveRec := httptest.NewRecorder()
	srv.handleAgentSandboxConfig(saveRec, saveReq)
	if saveRec.Code != http.StatusOK {
		t.Fatalf("expected 200 saving sandbox config, got %d: %s", saveRec.Code, saveRec.Body.String())
	}

	healthReq := newLocalTestReq(http.MethodGet, "/api/agent/sandbox/health?workspace="+url.QueryEscape(ws), nil)
	healthRec := httptest.NewRecorder()
	srv.handleAgentSandboxHealth(healthRec, healthReq)
	if healthRec.Code != http.StatusOK || !strings.Contains(healthRec.Body.String(), `"healthy":true`) {
		t.Fatalf("expected healthy local sandbox, got %s", healthRec.Body.String())
	}

	execReq := newLocalTestReq(http.MethodPost, "/api/agent/sandbox/exec", map[string]any{
		"workspace": ws,
		"command":   "echo SANDBOX_OK",
	})
	execRec := httptest.NewRecorder()
	srv.handleAgentSandboxExec(execRec, execReq)
	if execRec.Code != http.StatusOK || !strings.Contains(execRec.Body.String(), "SANDBOX_OK") {
		t.Fatalf("expected SANDBOX_OK from local sandbox exec, got %d: %s", execRec.Code, execRec.Body.String())
	}
}

func TestSavedLoginsOriginLockOutputRedactorAndAuthFetch(t *testing.T) {
	prevSecretPath := defaultSecretStore.path
	prevLoginPath := defaultSavedLogins.metaPath
	tmp := t.TempDir()
	defaultSecretStore.mu.Lock()
	defaultSecretStore.path = filepath.Join(tmp, "secrets.json")
	defaultSecretStore.loaded = true
	defaultSecretStore.entries = make(map[string]secretDiskEntry)
	defaultSecretStore.mu.Unlock()
	defaultSavedLogins.mu.Lock()
	defaultSavedLogins.metaPath = filepath.Join(tmp, "saved_logins.json")
	defaultSavedLogins.loaded = true
	defaultSavedLogins.profiles = nil
	defaultSavedLogins.secretCache = make(map[string]string)
	defaultSavedLogins.mu.Unlock()
	defer func() {
		defaultSecretStore.mu.Lock()
		defaultSecretStore.path = prevSecretPath
		defaultSecretStore.loaded = false
		defaultSecretStore.entries = make(map[string]secretDiskEntry)
		defaultSecretStore.mu.Unlock()
		defaultSavedLogins.mu.Lock()
		defaultSavedLogins.metaPath = prevLoginPath
		defaultSavedLogins.loaded = false
		defaultSavedLogins.profiles = nil
		defaultSavedLogins.secretCache = make(map[string]string)
		defaultSavedLogins.mu.Unlock()
	}()

	const rawSecret = "super_secret_token_987654"
	var sawAuth string
	mockAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		// Intentionally echo secret raw + url-encoded + base64 to verify redactor
		echo := "raw=" + rawSecret + " url=" + url.QueryEscape(rawSecret) + " b64=" + base64.StdEncoding.EncodeToString([]byte(rawSecret))
		_, _ = w.Write([]byte(echo))
	}))
	defer mockAPI.Close()

	srv := &Server{httpClient: mockAPI.Client()}
	createReq := newLocalTestReq(http.MethodPost, "/api/agent/saved-logins", map[string]any{
		"label":          "Local Test API",
		"allowedOrigins": []string{mockAPI.URL},
		"authType":       "bearer",
		"secret":         rawSecret,
	})
	createRec := httptest.NewRecorder()
	srv.handleAgentSavedLogins(createRec, createReq)
	if createRec.Code != http.StatusOK {
		t.Fatalf("expected 200 creating saved login, got %d: %s", createRec.Code, createRec.Body.String())
	}
	if strings.Contains(createRec.Body.String(), rawSecret) {
		t.Fatalf("raw secret must never be returned by API")
	}
	var created struct {
		Login savedLoginProfile `json:"login"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)

	// Origin lock blocks different origin
	if _, err := executeAuthenticatedFetch(context.Background(), mockAPI.Client(), created.Login.ID, "https://evil.example.com/steal", "GET", ""); err == nil {
		t.Fatalf("expected origin lock to block evil.example.com")
	}

	// Allowed origin succeeds and redacts all 3 secret encodings
	out, err := executeAuthenticatedFetch(context.Background(), mockAPI.Client(), created.Login.ID, mockAPI.URL+"/me", "GET", "")
	if err != nil {
		t.Fatalf("expected allowed origin fetch to succeed, got %v", err)
	}
	if sawAuth != "Bearer "+rawSecret {
		t.Fatalf("expected Bearer secret injected in RAM, got %q", sawAuth)
	}
	if strings.Contains(out, rawSecret) || strings.Contains(out, base64.StdEncoding.EncodeToString([]byte(rawSecret))) {
		t.Fatalf("expected secret completely redacted from response, got %q", out)
	}
	if strings.Count(out, "[REDACTED:SAVED_LOGIN]") < 2 {
		t.Fatalf("expected redaction markers in output, got %q", out)
	}
}
