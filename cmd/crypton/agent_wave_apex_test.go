package main

import (
	"bufio"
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

	"github.com/gorilla/websocket"
)

func TestGoASTOutlineDiagnosticsAndLSPFraming(t *testing.T) {
	dir := t.TempDir()
	goodFile := filepath.Join(dir, "good.go")
	goodSrc := `package demo

type Service struct{}

func (s *Service) Run() string {
	return "ok"
}

func Helper() int {
	return 42
}
`
	if err := os.WriteFile(goodFile, []byte(goodSrc), 0o600); err != nil {
		t.Fatal(err)
	}
	syms, diags := extractGoASTOutlineAndDiagnostics(goodFile)
	if len(diags) != 0 {
		t.Fatalf("expected 0 AST diagnostics for valid Go, got %v", diags)
	}
	foundStruct, foundMethod, foundFunc := false, false, false
	for _, s := range syms {
		if s.Name == "Service" && s.Kind == "struct" && s.Exported {
			foundStruct = true
		}
		if s.Name == "Run" && s.Kind == "method" && s.Receiver == "*Service" {
			foundMethod = true
		}
		if s.Name == "Helper" && s.Kind == "func" && s.Exported {
			foundFunc = true
		}
	}
	if !foundStruct || !foundMethod || !foundFunc {
		t.Fatalf("missing expected AST symbols: %+v", syms)
	}

	badFile := filepath.Join(dir, "bad.go")
	if err := os.WriteFile(badFile, []byte("package demo\nfunc Broken( {\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, badDiags := extractGoASTOutlineAndDiagnostics(badFile)
	if len(badDiags) == 0 || badDiags[0].Severity != "error" {
		t.Fatalf("expected syntax error diagnostic for broken Go file, got %v", badDiags)
	}

	badJSON := filepath.Join(dir, "broken.json")
	if err := os.WriteFile(badJSON, []byte(`{"a":`), 0o600); err != nil {
		t.Fatal(err)
	}
	jDiags, jEng := diagnoseWorkspaceFile(context.Background(), dir, "broken.json")
	if jEng != "json" || len(jDiags) == 0 {
		t.Fatalf("expected json diagnostic, got eng=%s diags=%v", jEng, jDiags)
	}

	var buf bytes.Buffer
	msg := map[string]any{"jsonrpc": "2.0", "id": 7, "method": "initialize"}
	if err := writeLSPMessage(&buf, msg); err != nil {
		t.Fatal(err)
	}
	raw, err := readLSPMessage(bufio.NewReader(&buf))
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["method"] != "initialize" {
		t.Fatalf("unexpected LSP frame decoded: %v", decoded)
	}
}

func TestHeadlessBrowserCDPClientOverMockWebSocket(t *testing.T) {
	if err := validateBrowserTargetURL("http://127.0.0.1:3005"); err != nil {
		t.Fatalf("loopback http should be allowed: %v", err)
	}
	if err := validateBrowserTargetURL("https://example.com"); err != nil {
		t.Fatalf("https should be allowed: %v", err)
	}
	for _, blocked := range []string{"file:///etc/passwd", "javascript:alert(1)", "http://169.254.169.254/latest/meta-data", "data:text/html,hi"} {
		if err := validateBrowserTargetURL(blocked); err == nil {
			t.Fatalf("expected URL to be blocked: %s", blocked)
		}
	}

	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var req struct {
				ID     int    `json:"id"`
				Method string `json:"method"`
			}
			if json.Unmarshal(raw, &req) != nil {
				continue
			}
			if req.Method == "Page.navigate" {
				_ = conn.WriteJSON(map[string]any{
					"method": "Runtime.consoleAPICalled",
					"params": map[string]any{
						"type": "error",
						"args": []map[string]any{{"value": "mock boom"}},
					},
				})
				_ = conn.WriteJSON(map[string]any{"id": req.ID, "result": map[string]any{"frameId": "f1"}})
			} else if req.Method == "Runtime.evaluate" {
				_ = conn.WriteJSON(map[string]any{"id": req.ID, "result": map[string]any{"result": map[string]any{"value": 42}}})
			} else if req.Method == "Page.captureScreenshot" {
				_ = conn.WriteJSON(map[string]any{"id": req.ID, "result": map[string]any{"data": "iVBORw0KGgo="}})
			} else {
				_ = conn.WriteJSON(map[string]any{"id": req.ID, "result": map[string]any{}})
			}
		}
	}))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	mgr := &browserAgentManager{}
	defer mgr.executeAction(context.Background(), browserActionRequest{Action: "close"})

	nav := mgr.executeAction(context.Background(), browserActionRequest{Action: "navigate", URL: "http://127.0.0.1:3005/test", WSURL: wsURL})
	if !nav.OK {
		t.Fatalf("navigate failed: %s", nav.Error)
	}
	eval := mgr.executeAction(context.Background(), browserActionRequest{Action: "eval", Expression: "40+2", WSURL: wsURL})
	if !eval.OK || !strings.Contains(eval.Result, "42") {
		t.Fatalf("eval unexpected: %+v", eval)
	}
	shot := mgr.executeAction(context.Background(), browserActionRequest{Action: "screenshot", WSURL: wsURL})
	if !shot.OK || shot.Screenshot == "" {
		t.Fatalf("screenshot unexpected: %+v", shot)
	}
	logs := mgr.executeAction(context.Background(), browserActionRequest{Action: "console", WSURL: wsURL})
	if len(logs.ConsoleLogs) == 0 || !strings.Contains(logs.ConsoleLogs[0].Text, "mock boom") {
		t.Fatalf("expected captured console log, got %+v", logs.ConsoleLogs)
	}
}

func TestUnattendedSchedulerLiveExecutionAndReportPersistence(t *testing.T) {
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		chunk, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{
				"delta":         map[string]any{"role": "assistant", "content": "Scheduled live check completed cleanly."},
				"finish_reason": "stop",
			}},
		})
		_, _ = w.Write([]byte("data: " + string(chunk) + "\n\ndata: [DONE]\n\n"))
	}))
	defer mockLLM.Close()

	dir := t.TempDir()
	store := &agentSchedulerStore{
		path:    filepath.Join(dir, "schedules.json"),
		running: make(map[string]bool),
	}
	tk := store.upsert(scheduledAgentTask{
		Name:            "Nightly Summary",
		WorkspacePath:   dir,
		Prompt:          "Summarize repo state.",
		Mode:            "plan",
		EveryMinutes:    60,
		Enabled:         true,
		ExecuteLive:     true,
		MaxDurationSecs: 20,
		Model: &orchestratorModelSpec{
			Provider: "openai",
			Model:    "gpt-test",
			BaseURL:  mockLLM.URL,
			APIKey:   "test-key",
		},
	})
	srv := &Server{httpClient: mockLLM.Client()}
	status, summary, reportPath := store.executeScheduledTask(context.Background(), srv, tk)
	if status != "completed" {
		t.Fatalf("expected completed live run, got %s (%s)", status, summary)
	}
	if reportPath == "" {
		t.Fatalf("expected reportPath to be saved")
	}
	raw, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("failed reading report: %v", err)
	}
	if !strings.Contains(string(raw), "Scheduled live check completed cleanly.") {
		t.Fatalf("unexpected report content: %s", string(raw))
	}
	updated, ok := store.markTriggered(tk.ID, status, summary, reportPath)
	if !ok || updated.RunCount != 1 || updated.LastReportPath != reportPath {
		t.Fatalf("markTriggered state unexpected: %+v ok=%v", updated, ok)
	}
}

func TestRemoteSSHHostValidationRegistryAndEndpoint(t *testing.T) {
	if err := validateRemoteHostSpec(remoteHostSpec{Host: "gpu-box.local", User: "ubuntu", Port: 22}); err != nil {
		t.Fatalf("valid SSH spec rejected: %v", err)
	}
	for _, bad := range []remoteHostSpec{
		{Host: "bad host;rm -rf /", User: "ubuntu", Port: 22},
		{Host: "-oProxyCommand=x", User: "ubuntu", Port: 22},
		{Host: "ok.local", User: "bad user", Port: 22},
		{Host: "ok.local", User: "ubuntu", Port: 99999},
	} {
		if err := validateRemoteHostSpec(bad); err == nil {
			t.Fatalf("expected invalid SSH spec to be rejected: %+v", bad)
		}
	}

	orig := defaultRemoteHosts
	defaultRemoteHosts = &remoteHostStore{
		path:    filepath.Join(t.TempDir(), "remote_hosts.json"),
		tunnels: make(map[string]*exec.Cmd),
	}
	defer func() { defaultRemoteHosts = orig }()

	srv := &Server{}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/remote/hosts", strings.NewReader(`{"label":"H100","host":"gpu01.internal","user":"ml","port":2222,"remotePort":11434}`))
	req.Host = "127.0.0.1:3005"
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	srv.handleRemoteHosts(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/remote/hosts failed: %d %s", rec.Code, rec.Body.String())
	}

	listReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3005/api/remote/hosts", nil)
	listReq.Host = "127.0.0.1:3005"
	listReq.RemoteAddr = "127.0.0.1:50000"
	listRec := httptest.NewRecorder()
	srv.handleRemoteHosts(listRec, listReq)
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), "gpu01.internal") {
		t.Fatalf("GET /api/remote/hosts unexpected: %d %s", listRec.Code, listRec.Body.String())
	}
}

func TestPRWorkflowBranchPatchAndGitHubReviewComments(t *testing.T) {
	if err := validatePRBranchName("feat/swarm-fix-1"); err != nil {
		t.Fatalf("valid branch rejected: %v", err)
	}
	for _, bad := range []string{"../escape", "-flag", "feat..bad", "bad branch", "/leading"} {
		if err := validatePRBranchName(bad); err == nil {
			t.Fatalf("expected invalid branch rejection: %q", bad)
		}
	}

	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %s (%v)", args, string(out), err)
		}
	}
	run("init", "-b", "main")
	run("config", "user.email", "test@crypton.local")
	run("config", "user.name", "Crypton Test")
	fPath := filepath.Join(repo, "app.txt")
	if err := os.WriteFile(fPath, []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "app.txt")
	run("commit", "-m", "init")

	patch := `diff --git a/app.txt b/app.txt
--- a/app.txt
+++ b/app.txt
@@ -1 +1 @@
-hello
+hello crypton
`
	sha, err := createPRBranchAndCommit(context.Background(), repo, "feat/apex-test", "feat: update app", patch, false)
	if err != nil || sha == "" {
		t.Fatalf("createPRBranchAndCommit failed: sha=%q err=%v", sha, err)
	}
	got, _ := os.ReadFile(fPath)
	if strings.TrimSpace(string(got)) != "hello crypton" {
		t.Fatalf("expected patched content, got %q", string(got))
	}

	mockGH := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/pulls") {
			_ = json.NewEncoder(w).Encode(map[string]any{"html_url": "https://github.com/acme/demo/pull/42"})
			return
		}
		if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/pulls/42/comments") {
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"id":       101,
				"path":     "app.txt",
				"line":     1,
				"body":     "Please add a trailing period.",
				"html_url": "https://github.com/acme/demo/pull/42#discussion_r101",
				"user":     map[string]any{"login": "reviewer1"},
			}})
			return
		}
		http.NotFound(w, r)
	}))
	defer mockGH.Close()

	prURL, err := createRemotePullRequest(context.Background(), prCreateRequest{
		Provider: "github",
		Repo:     "acme/demo",
		Branch:   "feat/apex-test",
		Base:     "main",
		Title:    "Apex test PR",
		Body:     "Automated PR body",
		BaseURL:  mockGH.URL,
	})
	if err != nil || !strings.Contains(prURL, "/pull/42") {
		t.Fatalf("createRemotePullRequest unexpected: url=%q err=%v", prURL, err)
	}
	comments, prompt, err := fetchPRReviewComments(context.Background(), "acme/demo", 42, mockGH.URL, "")
	if err != nil || len(comments) != 1 || !strings.Contains(prompt, "trailing period") {
		t.Fatalf("fetchPRReviewComments unexpected: len=%d prompt=%q err=%v", len(comments), prompt, err)
	}
}

func TestOpenModelFamilyProfilesAndExecutableCodingBenchmark(t *testing.T) {
	if p := getOpenModelFamilyProfile("qwen3-coder:32b"); p.Family != "qwen" {
		t.Fatalf("expected qwen profile, got %+v", p)
	}
	if p := getOpenModelFamilyProfile("deepseek-r1:70b"); p.Family != "deepseek" {
		t.Fatalf("expected deepseek profile, got %+v", p)
	}
	if p := getOpenModelFamilyProfile("Muse-Glimmer-1.5-30B"); p.Family != "llama" {
		t.Fatalf("expected llama profile for muse, got %+v", p)
	}
	if p := getOpenModelFamilyProfile("glm-4.5"); p.Family != "glm" {
		t.Fatalf("expected glm profile, got %+v", p)
	}
	if p := getOpenModelFamilyProfile("devstral-small"); p.Family != "mistral" {
		t.Fatalf("expected mistral profile, got %+v", p)
	}
	if p := getOpenModelFamilyProfile("gemma-3-27b"); p.Family != "gemma" {
		t.Fatalf("expected gemma profile, got %+v", p)
	}

	tasks := getOpenBenchTasks()
	if len(tasks) < 3 {
		t.Fatalf("expected at least 3 coding benchmark tasks, got %d", len(tasks))
	}
	solution := "```go\npackage bench\n\nfunc Dedupe(items []string) []string {\n\tseen := map[string]bool{}\n\tout := make([]string, 0, len(items))\n\tfor _, it := range items {\n\t\tif !seen[it] {\n\t\t\tseen[it] = true\n\t\t\tout = append(out, it)\n\t\t}\n\t}\n\treturn out\n}\n```"
	ok, out := runGoBenchTaskCheck(context.Background(), tasks[0], extractGoSource(solution))
	if !ok {
		t.Fatalf("expected reference Dedupe solution to pass go test, got: %s", out)
	}
	badOk, _ := runGoBenchTaskCheck(context.Background(), tasks[0], tasks[0].StarterGo)
	if badOk {
		t.Fatalf("expected starter stub to fail go test")
	}
}
