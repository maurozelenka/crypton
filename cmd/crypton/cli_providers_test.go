package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBuildCLIConversationPrompt(t *testing.T) {
	msgs := []incomingMessage{
		{Role: "user", Content: "Hello"},
		{Role: "assistant", Content: "Hi there"},
		{Role: "user", Content: "Explain this code"},
	}
	got := buildCLIConversationPrompt("Be concise.", msgs)
	if !strings.Contains(got, "Instructions:\nBe concise.") {
		t.Fatalf("missing system instructions in prompt: %q", got)
	}
	if !strings.Contains(got, "Conversation context:\nUser:\nHello") {
		t.Fatalf("missing earlier user turn in prompt: %q", got)
	}
	if !strings.Contains(got, "Assistant:\nHi there") {
		t.Fatalf("missing assistant turn in prompt: %q", got)
	}
	if !strings.Contains(got, "Latest user request:\nExplain this code") {
		t.Fatalf("missing latest user turn in prompt: %q", got)
	}
}

func TestParseCLIStreamLine(t *testing.T) {
	c, th, evt, done := parseCLIStreamLine("claude-cli", `{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"hmm"},{"type":"text","text":"ok"}]}}`)
	if c != "ok" || th != "hmm" || evt != nil || done {
		t.Fatalf("claude assistant parse mismatch: c=%q th=%q evt=%v done=%v", c, th, evt, done)
	}

	c, th, evt, done = parseCLIStreamLine("claude-cli", `{"type":"content_block_delta","delta":{"type":"text_delta","text":"hi"}}`)
	if c != "hi" || th != "" || evt != nil || done {
		t.Fatalf("claude delta parse mismatch: c=%q", c)
	}

	c, th, evt, done = parseCLIStreamLine("claude-cli", `{"type":"result"}`)
	if !done || c != "" || th != "" || evt != nil {
		t.Fatalf("claude result parse mismatch: done=%v", done)
	}

	c, th, evt, done = parseCLIStreamLine("codex-cli", `{"type":"item.completed","item":{"id":"1","type":"agent_message","text":"done text"}}`)
	if c != "done text" || th != "" || evt != nil || done {
		t.Fatalf("codex agent_message mismatch: c=%q", c)
	}

	c, th, evt, done = parseCLIStreamLine("codex-cli", `{"type":"item.completed","item":{"id":"2","type":"command_execution","command":"ls","aggregated_output":"a.go","exit_code":0}}`)
	if evt == nil || evt["agent_event"] != "tool_result" || evt["tool"] != "run_command" {
		t.Fatalf("codex command_execution mismatch: evt=%v", evt)
	}

	c, th, evt, done = parseCLIStreamLine("codex-cli", `{"type":"turn.completed"}`)
	if !done {
		t.Fatalf("codex turn.completed should set done")
	}

	c, th, evt, done = parseCLIStreamLine("gemini-cli", `{"type":"thought","thought":"plan"}`)
	if th != "plan" {
		t.Fatalf("gemini thought mismatch: th=%q", th)
	}

	c, th, evt, done = parseCLIStreamLine("gemini-cli", `{"type":"message","role":"assistant","content":"reply"}`)
	if c != "reply" {
		t.Fatalf("gemini message mismatch: c=%q", c)
	}

	c, th, evt, done = parseCLIStreamLine("claude-cli", `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"partial"}}}`)
	if c != "partial" || th != "" || evt != nil || done {
		t.Fatalf("claude stream_event text_delta mismatch: c=%q", c)
	}

	c, th, evt, done = parseCLIStreamLine("claude-cli", `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"deep"}}}`)
	if c != "" || th != "deep" || evt != nil || done {
		t.Fatalf("claude stream_event thinking_delta mismatch: th=%q", th)
	}

	if sid := extractCLISessionID("claude-cli", `{"type":"system","session_id":"sess-123"}`); sid != "sess-123" {
		t.Fatalf("expected claude session_id sess-123, got %q", sid)
	}
	if tid := extractCLISessionID("codex-cli", `{"type":"thread.started","thread_id":"thr-456"}`); tid != "thr-456" {
		t.Fatalf("expected codex thread_id thr-456, got %q", tid)
	}

	c, _, _, done = parseCLIStreamLine("claude-cli", "plain fallback line")
	if !strings.Contains(c, "plain fallback line") || done {
		t.Fatalf("plain fallback mismatch: c=%q done=%v", c, done)
	}

	_, _, evt, _ = parseCLIStreamLine("claude-cli", `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"src/app.tsx"}}]}}`)
	if evt == nil || evt["target"] != "src/app.tsx" {
		t.Fatalf("expected claude tool target src/app.tsx, got %v", evt)
	}

	_, _, evt, _ = parseCLIStreamLine("gemini-cli", `{"type":"tool_use","tool_id":"g1","tool_name":"shell","parameters":{"command":"npm test"}}`)
	if evt == nil || evt["target"] != "npm test" {
		t.Fatalf("expected gemini tool target npm test, got %v", evt)
	}

	c, _, _, done = parseCLIStreamLine("opencode-cli", `{"type":"text","part":{"text":"hello opencode"}}`)
	if c != "hello opencode" || done {
		t.Fatalf("opencode text parse mismatch: c=%q done=%v", c, done)
	}
	_, _, evt, _ = parseCLIStreamLine("opencode-cli", `{"type":"tool_use","part":{"callID":"oc1","tool":"read","state":{"input":{"path":"README.md"}}}}`)
	if evt == nil || evt["target"] != "README.md" {
		t.Fatalf("expected opencode tool target README.md, got %v", evt)
	}
	_, _, _, done = parseCLIStreamLine("opencode-cli", `{"type":"step_finish"}`)
	if !done {
		t.Fatalf("expected opencode step_finish done=true")
	}

	if cid := extractCLISessionID("antigravity-cli", `{"event":"init","conversation_id":"conv-agy-1"}`); cid != "conv-agy-1" {
		t.Fatalf("expected antigravity conversation_id conv-agy-1, got %q", cid)
	}
	c, th, _, done = parseCLIStreamLine("antigravity-cli", `{"event":"step_update","step_update":{"step_index":1,"state":"ACTIVE","step_type":"agent_response","text_delta":"OK"}}`)
	if c != "OK" || th != "" || done {
		t.Fatalf("antigravity step_update mismatch: c=%q th=%q done=%v", c, th, done)
	}
	_, _, _, done = parseCLIStreamLine("antigravity-cli", `{"event":"result","result":{"status":"SUCCESS"}}`)
	if !done {
		t.Fatalf("expected antigravity result done=true")
	}

	if got := resolveAntigravityModel("gemini-4-neon-high", "medium"); got != "gemini-4-neon-medium" {
		t.Fatalf("expected gemini-4-neon-medium, got %q", got)
	}
	if got := resolveAntigravityModel("gemini-4-neon-high", "extra"); got != "gemini-4-neon-xhigh" {
		t.Fatalf("expected gemini-4-neon-xhigh, got %q", got)
	}
	if got := resolveAntigravityModel("claude-opus-5-5-high", "extra"); got != "claude-opus-5-5-high" {
		t.Fatalf("expected claude-opus-5-5-high cap, got %q", got)
	}
	if got := resolveAntigravityModel("gemini-pro-orchestrator-neon", "low"); got != "gemini-pro-orchestrator-neon" {
		t.Fatalf("expected orchestrator unchanged, got %q", got)
	}
}

func TestHandleCLIProviders(t *testing.T) {
	srv := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/cli-providers", nil)
	rec := httptest.NewRecorder()
	srv.handleCLIProviders(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var payload struct {
		Providers []cliProviderInfo `json:"providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(payload.Providers) != 5 {
		t.Fatalf("expected 5 cli providers, got %d", len(payload.Providers))
	}
	for _, p := range payload.Providers {
		if len(p.Models) == 0 {
			t.Fatalf("provider %s has no models", p.ID)
		}
	}
}
