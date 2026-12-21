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
	if len(payload.Providers) != 3 {
		t.Fatalf("expected 3 cli providers, got %d", len(payload.Providers))
	}
	for _, p := range payload.Providers {
		if len(p.Models) == 0 {
			t.Fatalf("provider %s has no models", p.ID)
		}
	}
}
