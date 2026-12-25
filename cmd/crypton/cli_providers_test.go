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

func TestExtractCLIToolTargetCaseInsensitiveAndNested(t *testing.T) {
	if got := extractCLIToolTarget(map[string]any{"CommandLine": "go test ./..."}); got != "go test ./..." {
		t.Fatalf("expected CommandLine target, got %q", got)
	}
	if got := extractCLIToolTarget(map[string]any{"Path": `C:\repo\hola_miguel.typ`}); got != `C:\repo\hola_miguel.typ` {
		t.Fatalf("expected Path target, got %q", got)
	}
	if got := extractCLIToolTarget(map[string]any{"TargetFile": "src/App.tsx"}); got != "src/App.tsx" {
		t.Fatalf("expected TargetFile target, got %q", got)
	}
	if got := extractCLIToolTarget(map[string]any{"toolSummary": "Compile Typst PDF", "CommandLine": "typst compile hola.typ"}); got != "typst compile hola.typ" {
		t.Fatalf("expected CommandLine priority over toolSummary, got %q", got)
	}
	if got := extractCLIToolTarget(map[string]any{"toolSummary": "Compile Typst PDF"}); got != "Compile Typst PDF" {
		t.Fatalf("expected toolSummary fallback, got %q", got)
	}
	if got := extractCLIToolTarget(map[string]any{"tool_input": map[string]any{"file_path": "nested/main.go"}}); got != "nested/main.go" {
		t.Fatalf("expected nested tool_input target, got %q", got)
	}
}

func TestParseAntigravityToolInfoAndFullCommand(t *testing.T) {
	longCmd := `powershell -NoProfile -Command "Get-ChildItem -Path C:\Users\Mauro\.gemini\antigravity\scratch\crimson-ollama-ui\cmd\crypton -Filter '*.go' | Sort-Object Length -Descending | Select-Object -First 5 Name,Length"`
	if len(longCmd) <= 160 {
		t.Fatalf("expected longCmd > 160 chars, got %d", len(longCmd))
	}
	activeLine, err := json.Marshal(map[string]any{
		"event": "step_update",
		"step_update": map[string]any{
			"step_index": 2,
			"state":      "ACTIVE",
			"step_type":  "tool",
			"tool_name":  "run_command",
			"tool_info": map[string]any{
				"name": "run_command",
				"parameters": map[string]any{
					"CommandLine": longCmd,
					"toolSummary": "List largest Go files",
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal active: %v", err)
	}
	_, _, evt, done := parseCLIStreamLine("antigravity-cli", string(activeLine))
	if done || evt == nil {
		t.Fatalf("expected ACTIVE tool_call event, got evt=%v done=%v", evt, done)
	}
	if evt["agent_event"] != "tool_call" || evt["id"] != "agy-2" {
		t.Fatalf("unexpected active event: %v", evt)
	}
	if evt["target"] != longCmd {
		t.Fatalf("expected untruncated command %q, got %q", longCmd, evt["target"])
	}

	doneLine, err := json.Marshal(map[string]any{
		"event": "step_update",
		"step_update": map[string]any{
			"step_index":       2,
			"state":            "DONE",
			"step_type":        "tool",
			"tool_name":        "run_command",
			"duration_seconds": 0.793,
			"tool_info": map[string]any{
				"name": "run_command",
				"parameters": map[string]any{
					"CommandLine": longCmd,
				},
				"output": "Command exited with code 0.\n\nCommand output:\nPROBE_123\r\n",
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal done: %v", err)
	}
	_, _, evt, done = parseCLIStreamLine("antigravity-cli", string(doneLine))
	if done || evt == nil {
		t.Fatalf("expected DONE tool_result event, got evt=%v done=%v", evt, done)
	}
	if evt["agent_event"] != "tool_result" || evt["target"] != longCmd {
		t.Fatalf("unexpected done event: %v", evt)
	}
	if !strings.Contains(evt["output"].(string), "PROBE_123") {
		t.Fatalf("expected output from tool_info.output, got %q", evt["output"])
	}
	if evt["durationMs"] != int64(793) {
		t.Fatalf("expected durationMs 793, got %v", evt["durationMs"])
	}
	if evt["args"] == "" || !strings.Contains(evt["args"].(string), "PROBE_123") && !strings.Contains(evt["args"].(string), "Get-ChildItem") {
		t.Fatalf("expected args JSON to include command, got %q", evt["args"])
	}

	// File operations with Path, TargetFile, Content, Target/Replacement
	readLine := `{"event":"step_update","step_update":{"step_index":3,"state":"DONE","step_type":"tool","tool_name":"read_file","duration_seconds":0.2,"tool_info":{"name":"read_file","parameters":{"Path":"C:\\repo\\go.mod"},"output":"10 lines, 208 bytes"}}}`
	_, _, evt, _ = parseCLIStreamLine("antigravity-cli", readLine)
	if evt == nil || evt["target"] != `C:\repo\go.mod` || evt["output"] != "10 lines, 208 bytes" {
		t.Fatalf("read_file parse mismatch: %v", evt)
	}

	writeLine := `{"event":"step_update","step_update":{"step_index":4,"state":"DONE","step_type":"tool","tool_name":"write_file","tool_info":{"name":"write_file","parameters":{"TargetFile":"C:\\repo\\hola.typ","Content":"= Hello\n"}}}}`
	_, _, evt, _ = parseCLIStreamLine("antigravity-cli", writeLine)
	if evt == nil || evt["target"] != `C:\repo\hola.typ` || !strings.Contains(evt["args"].(string), "Content") {
		t.Fatalf("write_file parse mismatch: %v", evt)
	}

	editLine := `{"event":"step_update","step_update":{"step_index":5,"state":"DONE","step_type":"tool","tool_name":"edit_file","tool_info":{"name":"edit_file","parameters":{"Path":"C:\\repo\\main.go","Target":"old()","Replacement":"new()"}}}}`
	_, _, evt, _ = parseCLIStreamLine("antigravity-cli", editLine)
	if evt == nil || evt["target"] != `C:\repo\main.go` || !strings.Contains(evt["args"].(string), "Replacement") {
		t.Fatalf("edit_file parse mismatch: %v", evt)
	}

	// Stringified JSON parameters inside tool_info
	strParamLine := `{"event":"step_update","step_update":{"step_index":6,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":"{\"CommandLine\":\"echo JSON_STR\"}"}}}`
	_, _, evt, _ = parseCLIStreamLine("antigravity-cli", strParamLine)
	if evt == nil || evt["target"] != "echo JSON_STR" {
		t.Fatalf("stringified tool_info parameters mismatch: %v", evt)
	}

	// Codex file_change event
	codexFileLine := `{"type":"item.completed","item":{"id":"fc-1","type":"file_change","changes":[{"path":"src/a.ts","kind":"update"},{"path":"src/b.ts","kind":"add"}]}}`
	_, _, evt, _ = parseCLIStreamLine("codex-cli", codexFileLine)
	if evt == nil || evt["agent_event"] != "tool_result" || evt["tool"] != "edit_file" || evt["target"] != "src/a.ts, src/b.ts" {
		t.Fatalf("codex file_change mismatch: %v", evt)
	}

	// Snake_case antigravity-cli tool_info fields and structured stdout/stderr/exit_code output
	snakeCmdLine := `{"event":"step_update","step_update":{"step_index":7,"state":"DONE","step_type":"tool","tool_name":"run_command","tool_info":{"parameters":{"command_line":"typst compile hola.typ"},"output":{"stdout":"compiled ok\n","stderr":"warn line\n","exit_code":0}}}}`
	_, _, evt, _ = parseCLIStreamLine("antigravity-cli", snakeCmdLine)
	if evt == nil || evt["target"] != "typst compile hola.typ" {
		t.Fatalf("snake_case command_line mismatch: %v", evt)
	}
	outStr, _ := evt["output"].(string)
	if !strings.Contains(outStr, "compiled ok") || !strings.Contains(outStr, "warn line") || !strings.Contains(outStr, "Command exited with code 0") {
		t.Fatalf("expected formatted stdout/stderr/exit_code, got %q", outStr)
	}

	snakeFileLine := `{"event":"step_update","step_update":{"step_index":8,"state":"DONE","step_type":"tool","tool_name":"write_file","tool_info":{"parameters":{"target_file":"C:\\repo\\notes.md","code_content":"# Hi\n"}}}}`
	_, _, evt, _ = parseCLIStreamLine("antigravity-cli", snakeFileLine)
	if evt == nil || evt["target"] != `C:\repo\notes.md` || !strings.Contains(evt["args"].(string), "code_content") {
		t.Fatalf("snake_case target_file mismatch: %v", evt)
	}
}

func TestHandleStaticAPI404(t *testing.T) {
	srv := &Server{}
	req := httptest.NewRequest(http.MethodPost, "/api/nonexistent", nil)
	rec := httptest.NewRecorder()
	srv.handleStatic(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown POST /api/*, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHealthIncludesBuildMeta(t *testing.T) {
	srv := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	srv.handleHealth(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid health json: %v", err)
	}
	if _, ok := payload["pid"]; !ok {
		t.Fatalf("expected pid in /api/health, got %v", payload)
	}
	if _, ok := payload["exeModTime"]; !ok {
		t.Fatalf("expected exeModTime in /api/health, got %v", payload)
	}
}
