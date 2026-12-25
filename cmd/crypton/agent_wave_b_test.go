package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDPAPISecretStoreEncryptDecryptAndMaskedHTTP(t *testing.T) {
	tmp := t.TempDir()
	store := &osSecretStore{
		path:    filepath.Join(tmp, "secrets.json"),
		entries: make(map[string]secretDiskEntry),
	}
	if err := store.set("OPENAI_KEY", "sk-supersecret123456789"); err != nil {
		t.Fatalf("secret set failed: %v", err)
	}
	rawDisk, _ := os.ReadFile(store.path)
	if strings.Contains(string(rawDisk), "sk-supersecret123456789") {
		t.Fatalf("plaintext secret leaked to disk!")
	}
	got, err := store.get("OPENAI_KEY")
	if err != nil || got != "sk-supersecret123456789" {
		t.Fatalf("decrypt mismatch: got=%q err=%v", got, err)
	}
	meta := store.listMeta()
	if len(meta) != 1 || strings.Contains(meta[0].Preview, "supersecret") {
		t.Fatalf("expected masked preview, got %+v", meta)
	}
}

func TestMCPGatewayHTTPMultiServerLifecycle(t *testing.T) {
	mockMCP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		if req.Method == "tools/list" {
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"echo","description":"Echo tool","inputSchema":{"type":"object"},"_meta":{"uiResource":"ui://echo"}}]}}`))
			return
		}
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"MCP_GW_OK"}]}}`))
	}))
	defer mockMCP.Close()

	gw := &mcpGateway{
		path:  filepath.Join(t.TempDir(), "mcp_servers.json"),
		tools: make(map[string][]mcpGatewayToolInfo),
		oauth: make(map[string]string),
	}
	saved := gw.upsertServer(mcpGatewayServer{Name: "TestHTTP", Transport: "http", URL: mockMCP.URL, ToolPolicy: "allow", Enabled: true})
	tools, err := gw.connect(context.Background(), saved.ID)
	if err != nil || len(tools) != 1 || tools[0].UIResource != "ui://echo" {
		t.Fatalf("gateway connect failed: tools=%+v err=%v", tools, err)
	}
	out, err := gw.callTool(context.Background(), saved.ID, "echo", map[string]any{"msg": "hi"})
	if err != nil || !strings.Contains(out, "MCP_GW_OK") {
		t.Fatalf("gateway call failed: out=%q err=%v", out, err)
	}
	state, challenge := gw.startOAuthPKCE(saved.ID)
	if state == "" || challenge == "" {
		t.Fatalf("expected PKCE state and challenge")
	}
}

func TestEventStoreOutboxIdempotentReceiptsAndCrashProjection(t *testing.T) {
	ws := t.TempDir()
	defaultEventStore.append(ws, "run-ev-1", "started", "", nil)
	defaultEventStore.append(ws, "run-ev-1", "step", "", map[string]any{"n": 1})
	defaultEventStore.append(ws, "run-ev-1", "outbox", "rcpt-a", nil)
	defaultEventStore.append(ws, "run-ev-1", "outbox", "rcpt-b", nil)
	_, inserted := defaultEventStore.append(ws, "run-ev-1", "receipt", "rcpt-a", nil)
	if !inserted {
		t.Fatalf("expected rcpt-a receipt recorded after outbox")
	}
	proj := defaultEventStore.rebuildProjection(ws, "run-ev-1")
	if proj.CompletedSteps != 1 || len(proj.PendingOutbox) != 1 || proj.PendingOutbox[0] != "rcpt-b" {
		t.Fatalf("expected 1 completed step and pending rcpt-b, got %+v", proj)
	}
	// Separate receipt test with unique key
	defaultEventStore.append(ws, "run-ev-2", "started", "", nil)
	defaultEventStore.append(ws, "run-ev-2", "receipt", "rcpt-uniq", nil)
	_, dup := defaultEventStore.append(ws, "run-ev-2", "receipt", "rcpt-uniq", nil)
	if dup {
		t.Fatalf("expected duplicate receipt skipped idempotently")
	}
}

func TestFullTextThreadSearchAndExternalSessionImporter(t *testing.T) {
	stateJSON := []byte(`{"threads":[
		{"id":"t1","title":"Go Router Optimization","messages":[{"role":"user","content":"Optimize SSE streaming latency in Go"}]},
		{"id":"t2","title":"Cooking Pasta","messages":[{"role":"user","content":"Boil water for 8 minutes"}]}
	]}`)
	hits := searchThreadsFromJSON(stateJSON, "SSE streaming Go", 5)
	if len(hits) == 0 || hits[0].ThreadID != "t1" {
		t.Fatalf("expected t1 top hit, got %+v", hits)
	}

	tmp := filepath.Join(t.TempDir(), "session.jsonl")
	_ = os.WriteFile(tmp, []byte("{\"role\":\"user\",\"content\":\"Check key sk-1234567890abcdefghijklmnop\"}\n{\"role\":\"assistant\",\"content\":\"Done\"}\n"), 0o644)
	title, msgs, err := parseExternalJSONLSession(tmp)
	if err != nil || len(msgs) != 2 || title == "" {
		t.Fatalf("import parse failed: title=%q msgs=%d err=%v", title, len(msgs), err)
	}
	if strings.Contains(msgs[0].Content, "sk-1234567890") {
		t.Fatalf("secret not redacted on import: %s", msgs[0].Content)
	}
}

func TestDeclarativeWorkflowsAndCLIDoctor(t *testing.T) {
	ws := t.TempDir()
	wf := declarativeWorkflow{
		Name:        "preflight",
		Description: "Quick repo check",
		Steps: []workflowStepSpec{
			{Name: "Echo", Kind: "shell", Command: "echo WF_B_OK"},
		},
	}
	if err := saveDeclarativeWorkflow(ws, wf); err != nil {
		t.Fatalf("save workflow failed: %v", err)
	}
	loaded := listDeclarativeWorkflows(ws)
	if len(loaded) != 1 || loaded[0].Name != "preflight" {
		t.Fatalf("unexpected workflows: %+v", loaded)
	}
	res, ok := runDeclarativeWorkflow(context.Background(), ws, loaded[0])
	if !ok || len(res) != 1 || !strings.Contains(res[0].Output, "WF_B_OK") {
		t.Fatalf("workflow run failed: ok=%v res=%+v", ok, res)
	}
	if handled, code := maybeRunCLISubcommand([]string{"doctor"}); !handled || code != 0 {
		t.Fatalf("cli doctor failed: handled=%v code=%d", handled, code)
	}
}

func TestObservabilityMetricsAndOTLPSpans(t *testing.T) {
	sp := defaultObservability.recordSpan("test.span", "internal", "OK", 42, map[string]any{"k": "v"})
	if sp.TraceID == "" || sp.SpanID == "" {
		t.Fatalf("expected trace/span IDs")
	}
	srv := newTestOrchestratorServer()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3005/api/observability/metrics", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	rec := httptest.NewRecorder()
	srv.handleObservabilityMetrics(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("goroutines")) {
		t.Fatalf("unexpected metrics response: %d %s", rec.Code, rec.Body.String())
	}
}
