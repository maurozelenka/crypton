package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestLSPDaemonPoolPersistentLifecycleAndQueries(t *testing.T) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	defer c2sR.Close()
	defer s2cW.Close()

	initCount := 0
	didOpenCount := 0
	didChangeCount := 0

	go func() {
		reader := bufio.NewReader(c2sR)
		for {
			raw, err := readLSPMessage(reader)
			if err != nil {
				return
			}
			var env struct {
				ID     int             `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if json.Unmarshal(raw, &env) != nil {
				continue
			}
			switch env.Method {
			case "initialize":
				initCount++
				_ = writeLSPMessage(s2cW, map[string]any{"jsonrpc": "2.0", "id": env.ID, "result": map[string]any{"capabilities": map[string]any{}}})
			case "textDocument/didOpen":
				didOpenCount++
				var p struct {
					TextDocument struct {
						URI string `json:"uri"`
					} `json:"textDocument"`
				}
				_ = json.Unmarshal(env.Params, &p)
				_ = writeLSPMessage(s2cW, map[string]any{
					"jsonrpc": "2.0",
					"method":  "textDocument/publishDiagnostics",
					"params": map[string]any{
						"uri": p.TextDocument.URI,
						"diagnostics": []map[string]any{{
							"range":    map[string]any{"start": map[string]any{"line": 1, "character": 0}},
							"severity": 1,
							"source":   "mock-lsp",
							"message":  "mock type error",
						}},
					},
				})
			case "textDocument/didChange":
				didChangeCount++
				var p struct {
					TextDocument struct {
						URI string `json:"uri"`
					} `json:"textDocument"`
				}
				_ = json.Unmarshal(env.Params, &p)
				_ = writeLSPMessage(s2cW, map[string]any{
					"jsonrpc": "2.0",
					"method":  "textDocument/publishDiagnostics",
					"params": map[string]any{
						"uri":         p.TextDocument.URI,
						"diagnostics": []map[string]any{},
					},
				})
			case "textDocument/definition":
				_ = writeLSPMessage(s2cW, map[string]any{"jsonrpc": "2.0", "id": env.ID, "result": map[string]any{"uri": "file:///main.go", "range": map[string]any{"start": map[string]any{"line": 4, "character": 2}}}})
			case "textDocument/hover":
				_ = writeLSPMessage(s2cW, map[string]any{"jsonrpc": "2.0", "id": env.ID, "result": map[string]any{"contents": "func Run() string"}})
			case "workspace/symbol":
				_ = writeLSPMessage(s2cW, map[string]any{"jsonrpc": "2.0", "id": env.ID, "result": []map[string]any{{"name": "Run"}}})
			case "exit":
				return
			}
		}
	}()

	dir := t.TempDir()
	fp := filepath.Join(dir, "main.go")
	_ = os.WriteFile(fp, []byte("package main\nfunc Run() string { return \"ok\" }\n"), 0o600)

	sess, err := newLSPDaemonSessionFromPipes("k", "mock-lsp", "go", dir, c2sW, s2cR, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.close()

	d1, err := sess.diagnosticsForFile(context.Background(), fp)
	if err != nil || len(d1) != 1 || d1[0].Message != "mock type error" {
		t.Fatalf("expected 1 mock diagnostic, got %+v err=%v", d1, err)
	}
	d2, err := sess.diagnosticsForFile(context.Background(), fp)
	if err != nil || len(d2) != 0 {
		t.Fatalf("expected 0 diagnostics on didChange reuse, got %+v err=%v", d2, err)
	}
	if initCount != 1 || didOpenCount != 1 || didChangeCount != 1 {
		t.Fatalf("expected persistent reuse init=1 open=1 change=1, got %d/%d/%d", initCount, didOpenCount, didChangeCount)
	}
	if defRaw, err := sess.definition(context.Background(), fp, 2, 6); err != nil || !strings.Contains(string(defRaw), "main.go") {
		t.Fatalf("definition failed: %s err=%v", string(defRaw), err)
	}
	if hovRaw, err := sess.hover(context.Background(), fp, 2, 6); err != nil || !strings.Contains(string(hovRaw), "func Run") {
		t.Fatalf("hover failed: %s err=%v", string(hovRaw), err)
	}
	if symRaw, err := sess.workspaceSymbols(context.Background(), "Run"); err != nil || !strings.Contains(string(symRaw), "Run") {
		t.Fatalf("workspaceSymbols failed: %s err=%v", string(symRaw), err)
	}
}

func TestCDPAXTreeLoadWaitAndMultimodalValidation(t *testing.T) {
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
			switch req.Method {
			case "Page.navigate":
				_ = conn.WriteJSON(map[string]any{"id": req.ID, "result": map[string]any{"frameId": "f1"}})
				_ = conn.WriteJSON(map[string]any{"method": "Page.loadEventFired", "params": map[string]any{}})
			case "Accessibility.getFullAXTree":
				_ = conn.WriteJSON(map[string]any{
					"id": req.ID,
					"result": map[string]any{
						"nodes": []map[string]any{
							{"ignored": false, "role": map[string]any{"value": "button"}, "name": map[string]any{"value": "Submit Order"}},
							{"ignored": true, "role": map[string]any{"value": "button"}, "name": map[string]any{"value": "Hidden"}},
							{"ignored": false, "role": map[string]any{"value": "generic"}, "name": map[string]any{"value": "Skip"}},
							{"ignored": false, "role": map[string]any{"value": "textbox"}, "name": map[string]any{"value": "Search"}, "value": map[string]any{"value": "hello"}},
						},
					},
				})
			case "Runtime.evaluate":
				_ = conn.WriteJSON(map[string]any{"id": req.ID, "result": map[string]any{"result": map[string]any{"value": map[string]any{"ok": true}}}})
			case "Page.captureScreenshot":
				pngB64 := base64.StdEncoding.EncodeToString([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A})
				_ = conn.WriteJSON(map[string]any{"id": req.ID, "result": map[string]any{"data": pngB64}})
			default:
				_ = conn.WriteJSON(map[string]any{"id": req.ID, "result": map[string]any{}})
			}
		}
	}))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	mgr := &browserAgentManager{}
	defer mgr.executeAction(context.Background(), browserActionRequest{Action: "close"})

	nav := mgr.executeAction(context.Background(), browserActionRequest{Action: "navigate", URL: "http://127.0.0.1:3005/", WSURL: wsURL})
	if !nav.OK {
		t.Fatalf("navigate failed: %s", nav.Error)
	}
	ax := mgr.executeAction(context.Background(), browserActionRequest{Action: "axtree", WSURL: wsURL})
	if !ax.OK || len(ax.AXTree) != 2 || ax.AXTree[0].Ref != "ax-1" || ax.AXTree[0].Name != "Submit Order" {
		t.Fatalf("unexpected AXTree: %+v", ax)
	}
	clk := mgr.executeAction(context.Background(), browserActionRequest{Action: "click_ax", Selector: "ax-1", WSURL: wsURL})
	if !clk.OK {
		t.Fatalf("click_ax failed: %s", clk.Error)
	}
	shot := mgr.executeAction(context.Background(), browserActionRequest{Action: "screenshot", WSURL: wsURL})
	if !shot.OK {
		t.Fatalf("screenshot failed: %s", shot.Error)
	}
	if clean, mime, err := validateToolImageBase64(shot.Screenshot); err != nil || clean == "" || mime != "image/png" {
		t.Fatalf("multimodal screenshot validation failed: mime=%s err=%v", mime, err)
	}
}

func TestRemoteSSHWorkspacePathGuardsAndPayloads(t *testing.T) {
	for _, bad := range []string{"../etc/passwd", "/abs/path", "dir/../../x", "a;rm -rf /", "ok\nbad"} {
		if err := validateRemoteRelPath(bad); err == nil {
			t.Fatalf("expected invalid remote path rejection: %q", bad)
		}
	}
	if _, err := buildRemoteWorkspaceCommand("/srv/app;id", "list", ""); err == nil {
		t.Fatalf("expected unsafe remote root rejection")
	}
	cmdRead, err := buildRemoteWorkspaceCommand("/srv/app", "read", "src/main.go")
	if err != nil || !strings.Contains(cmdRead, "/srv/app/src/main.go") {
		t.Fatalf("unexpected read cmd: %q err=%v", cmdRead, err)
	}
	cmdWrite, err := buildRemoteWorkspaceCommand("/srv/app", "write", "src/out.txt")
	if err != nil || !strings.Contains(cmdWrite, "base64 -d") {
		t.Fatalf("unexpected write cmd: %q err=%v", cmdWrite, err)
	}
}

func TestLocalSemanticEmbeddingRecallAndStateHygiene(t *testing.T) {
	ws := t.TempDir()
	_, _ = upsertWorkspaceMemoryFact(ws, memoryFact{
		Category: "architecture",
		Key:      "auth_jwt_rotation",
		Value:    "JWT signing keys rotate every 24 hours via DPAPI vault",
		Evidence: "vault.go",
	})
	_ = defaultReflexionStore.upsert(ws, reflexionLesson{
		Pattern: "sql injection",
		Mistake: "concatenated query string",
		FixRule: "Always use parameterized queries for PostgreSQL",
	})
	_ = os.WriteFile(filepath.Join(ws, "server.go"), []byte("package main\nfunc RotateSigningKey() {}\n"), 0o600)

	srv := &Server{}
	hits := srv.semanticSearchWorkspace(context.Background(), ws, "rotate JWT keys vault", 5)
	if len(hits) == 0 || !strings.Contains(strings.ToLower(hits[0].Title+hits[0].Text), "jwt") {
		t.Fatalf("expected JWT memory fact ranked first, got %+v", hits)
	}
	if _, err := os.Stat(semanticIndexPath(ws)); err != nil {
		t.Fatalf("expected persisted semantic index file: %v", err)
	}

	rep := runWorkspaceMaintenance(context.Background(), ws, false)
	if rep.SchemaVersion != 1 || rep.StampedFiles < 1 {
		t.Fatalf("unexpected maintenance report: %+v", rep)
	}
	metaRaw, err := os.ReadFile(filepath.Join(ws, ".crypton", "state_meta.json"))
	if err != nil || !strings.Contains(string(metaRaw), `"schemaVersion": 1`) {
		t.Fatalf("state_meta.json missing schemaVersion: %s err=%v", string(metaRaw), err)
	}
}

func TestTerminalSentinelExitCodeCapture(t *testing.T) {
	mgr := &agentTerminalManager{sessions: make(map[string]*agentTerminalSession)}
	defer mgr.closeAll()

	shellCmd := "sh"
	okCmd := "echo SENTINEL_OK"
	failCmd := "(exit 7)"
	if runtime.GOOS == "windows" {
		shellCmd = "powershell -NoProfile -NoExit -Command -"
		okCmd = "Write-Output 'SENTINEL_OK'"
		failCmd = "cmd /c exit 7"
	}

	info, err := mgr.start(context.Background(), t.TempDir(), shellCmd, "sentinel-test")
	if err != nil {
		t.Fatal(err)
	}
	// Give shell a tiny moment to initialize stdin.
	time.Sleep(150 * time.Millisecond)

	out0, ec0, err := mgr.runCommandWithSentinel(info.SessionID, okCmd, 8000)
	if err != nil || ec0 != 0 || !strings.Contains(out0, "SENTINEL_OK") {
		t.Fatalf("expected exit 0 with SENTINEL_OK, got ec=%d out=%q err=%v", ec0, out0, err)
	}
	_, ec1, err := mgr.runCommandWithSentinel(info.SessionID, failCmd, 8000)
	if err != nil || ec1 != 7 {
		t.Fatalf("expected exit 7, got ec=%d err=%v", ec1, err)
	}
}

func TestMultiLang16TaskBenchmarkPRDetectAndHunkDPOFlywheel(t *testing.T) {
	tasks := getOpenBenchTasks()
	if len(tasks) != 16 {
		t.Fatalf("expected 16 benchmark tasks, got %d", len(tasks))
	}
	byLang := map[string]int{}
	byID := map[string]openBenchTask{}
	for _, tk := range tasks {
		byLang[tk.Language]++
		byID[tk.ID] = tk
	}
	if byLang["go"] != 8 || byLang["js"] != 4 || byLang["python"] != 4 {
		t.Fatalf("unexpected task language counts: %+v", byLang)
	}

	// Verify 1 Go task
	goSol := "package bench\nfunc Dedupe(items []string) []string { seen := map[string]bool{}; out := []string{}; for _, x := range items { if !seen[x] { seen[x]=true; out=append(out,x) } }; return out }\n"
	if ok, out := runBenchTaskCheck(context.Background(), byID["slice-dedupe"], goSol); !ok {
		t.Fatalf("Go task failed: %s", out)
	}
	// Verify 1 Node/JS task
	jsSol := "export function chunk(arr, size) { if (size <= 0) throw new RangeError('bad'); const out = []; for (let i=0;i<arr.length;i+=size) out.push(arr.slice(i,i+size)); return out; }\n"
	if ok, out := runBenchTaskCheck(context.Background(), byID["js-debounce-queue"], jsSol); !ok {
		t.Fatalf("JS task failed: %s", out)
	}
	// Verify 1 Python task
	pySol := "def merge_intervals(intervals):\n    if not intervals: return []\n    s = sorted(intervals)\n    out = [list(s[0])]\n    for a, b in s[1:]:\n        if a <= out[-1][1]: out[-1][1] = max(out[-1][1], b)\n        else: out.append([a, b])\n    return out\n"
	if ok, out := runBenchTaskCheck(context.Background(), byID["py-interval-merge"], pySol); !ok {
		t.Fatalf("Python task failed: %s", out)
	}

	// Verify remote URL detection (GitHub/GitLab HTTPS + SSH)
	if p, r := parseGitRemoteURL("https://github.com/maurozelenka/crypton.git"); p != "github" || r != "maurozelenka/crypton" {
		t.Fatalf("github https parse failed: %s %s", p, r)
	}
	if p, r := parseGitRemoteURL("git@gitlab.com:acme/platform.git"); p != "gitlab" || r != "acme/platform" {
		t.Fatalf("gitlab ssh parse failed: %s %s", p, r)
	}

	// Verify hybrid cost report
	cost := estimateOrchestratorCostReport(orchestratorRunRecord{
		Workers: []orchestratorWorkerOutcome{
			{Model: orchestratorModelSpec{Provider: "ollama", Model: "qwen3"}},
			{Model: orchestratorModelSpec{Provider: "native", Model: "muse"}},
			{Model: orchestratorModelSpec{Provider: "openai", Model: "gpt-4o"}},
		},
	}, 0.05)
	if cost.LocalCalls != 2 || cost.CloudCalls != 1 || !cost.WithinBudget {
		t.Fatalf("unexpected cost report: %+v", cost)
	}

	// Verify partial hunk review records redacted DPO trajectory
	repo := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s (%v)", args, string(out), err)
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.email", "test@crypton.local")
	runGit("config", "user.name", "Crypton Test")
	_ = os.WriteFile(filepath.Join(repo, "a.txt"), []byte("line1\n"), 0o600)
	_ = os.WriteFile(filepath.Join(repo, "b.txt"), []byte("line2\n"), 0o600)
	runGit("add", ".")
	runGit("commit", "-m", "init")

	patch := `diff --git a/a.txt b/a.txt
--- a/a.txt
+++ b/a.txt
@@ -1 +1 @@
-line1
+line1-accepted
diff --git a/b.txt b/b.txt
--- a/b.txt
+++ b/b.txt
@@ -1 +1 @@
-line2
+sk-1234567890abcdefghijklmnop
`
	_, hunks := parseUnifiedDiffHunks(patch)
	if len(hunks) != 2 {
		t.Fatalf("expected 2 hunks, got %d", len(hunks))
	}
	srv := &Server{}
	body, _ := json.Marshal(map[string]any{
		"workspace":   repo,
		"patch":       patch,
		"acceptedIds": []string{hunks[0].ID},
	})
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/diff/apply-hunks", strings.NewReader(string(body)))
	req.Host = "127.0.0.1:3005"
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	srv.handleAgentDiffApplyHunks(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"dpoRecorded":true`) {
		t.Fatalf("expected partial hunk DPO recording, got %d %s", rec.Code, rec.Body.String())
	}
	recs := defaultTrajectoryStore.list(repo)
	if len(recs) == 0 || !strings.Contains(recs[0].RejectedOutput, "[REDACTED_API_KEY]") {
		t.Fatalf("expected redacted rejected DPO record, got %+v", recs)
	}
}

func TestHeadlessServerEndToEndSurpassFlow(t *testing.T) {
	ws := t.TempDir()
	srv := &Server{}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/agent/workflows", srv.handleAgentWorkflows)
	mux.HandleFunc("/api/agent/workflows/run", srv.handleAgentWorkflowsRun)
	mux.HandleFunc("/api/agent/semantic-search", srv.handleAgentSemanticSearch)
	mux.HandleFunc("/api/agent/maintenance/hygiene", srv.handleAgentMaintenanceHygiene)
	mux.HandleFunc("/api/mobile/pair", srv.handleMobilePair)
	mux.HandleFunc("/api/mobile/token", srv.handleMobileToken)
	mux.HandleFunc("/api/mobile/questions", srv.handleMobileQuestions)
	mux.HandleFunc("/api/mobile/status", srv.handleMobileStatus)
	mux.HandleFunc("/mobile", srv.handleMobileDashboard)

	doReq := func(method, target, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:3005"+target, strings.NewReader(body))
		r.Host = "127.0.0.1:3005"
		r.RemoteAddr = "127.0.0.1:50000"
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}

	wfBody, _ := json.Marshal(map[string]any{
		"workspace": ws,
		"workflow":  map[string]any{"name": "smoke", "steps": []map[string]any{{"name": "echo", "kind": "shell", "command": "echo OK_WF"}}},
	})
	if rec := doReq(http.MethodPost, "/api/agent/workflows", string(wfBody)); rec.Code != http.StatusOK {
		t.Fatalf("save workflow failed: %d %s", rec.Code, rec.Body.String())
	}
	runBody, _ := json.Marshal(map[string]any{"workspace": ws, "name": "smoke"})
	if rec := doReq(http.MethodPost, "/api/agent/workflows/run", string(runBody)); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "OK_WF") {
		t.Fatalf("run workflow failed: %d %s", rec.Code, rec.Body.String())
	}

	if rec := doReq(http.MethodPost, "/api/agent/maintenance/hygiene", `{"workspace":"`+strings.ReplaceAll(ws, `\`, `\\`)+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("hygiene failed: %d %s", rec.Code, rec.Body.String())
	}

	pairRec := doReq(http.MethodPost, "/api/mobile/pair", "")
	if pairRec.Code != http.StatusOK {
		t.Fatalf("mobile pair failed: %d", pairRec.Code)
	}
	var pr struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(pairRec.Body.Bytes(), &pr)
	tokRec := doReq(http.MethodPost, "/api/mobile/token", `{"code":"`+pr.Code+`","deviceId":"phone1"}`)
	if tokRec.Code != http.StatusOK {
		t.Fatalf("mobile token failed: %d %s", tokRec.Code, tokRec.Body.String())
	}
	q := defaultAskUserBroker.create("turn-e2e", "Approve deploy?", []string{"Yes", "No"}, false)
	defer defaultAskUserBroker.answer(q.ID, "Yes")
	qsRec := doReq(http.MethodGet, "/api/mobile/questions", "")
	if qsRec.Code != http.StatusOK || !strings.Contains(qsRec.Body.String(), "Approve deploy?") {
		t.Fatalf("mobile questions failed: %d %s", qsRec.Code, qsRec.Body.String())
	}
	mobHTML := doReq(http.MethodGet, "/mobile", "")
	if mobHTML.Code != http.StatusOK || !strings.Contains(mobHTML.Body.String(), "Crypton Mobile") {
		t.Fatalf("/mobile dashboard failed: %d", mobHTML.Code)
	}
}
