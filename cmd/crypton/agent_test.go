package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPlanEnforcedDuringDispatch(t *testing.T) {
	_, allowed := toolsForProject(true, true)
	if !allowed["read_file"] || !allowed["search_files"] {
		t.Fatal("missing inspection tools")
	}
	for _, name := range []string{"edit_file", "write_file", "run_command"} {
		if allowed[name] {
			t.Fatal(name)
		}
		w := httptest.NewRecorder()
		var tc ollamaToolReq
		tc.Function.Name = name
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		result := (agentRun{root: t.TempDir(), allowed: allowed, writer: w}).call(ctx, tc)
		cancel()
		if !strings.Contains(result.Content, "unavailable") || strings.Contains(w.Body.String(), "approval_request") {
			t.Fatal(result.Content)
		}
	}
}

func TestEditValidationAndConflict(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "file.txt")
	if err := os.WriteFile(path, []byte("line\r\nline\r\nend"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, old := range []string{"line", "missing", ""} {
		if _, err := proposeFile(root, "edit_file", map[string]any{"path": "file.txt", "old_text": old, "new_text": "new"}); err == nil {
			t.Fatal("accepted ambiguous or absent text")
		}
	}
	p, err := proposeFile(root, "edit_file", map[string]any{"path": "file.txt", "old_text": "line\nend", "new_text": "end\nline"})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := p.preview()
	if err != nil || !strings.Contains(preview, "- line") || !strings.Contains(preview, "+ end") {
		t.Fatal(preview, err)
	}
	if err = os.WriteFile(path, []byte("external edit"), 0644); err != nil {
		t.Fatal(err)
	}
	if err = p.commit(context.Background()); err == nil {
		t.Fatal("overwrote a newer edit")
	}
	if b, _ := os.ReadFile(path); string(b) != "external edit" {
		t.Fatal(string(b))
	}
	if _, err = proposeFile(root, "write_file", map[string]any{"path": "file.txt"}); err == nil {
		t.Fatal("accepted missing content")
	}
	if _, err = safeWorkspacePath(root, "../outside"); err == nil {
		t.Fatal("accepted outside project")
	}
}

func TestSourceRangeAndSummary(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "large.go"), []byte(strings.Repeat("abcdefghij\n", 1500)+"target"), 0644); err != nil {
		t.Fatal(err)
	}
	text, _ := readSourceRange(root, "large.go", 1501, 1501)
	if !strings.Contains(text, "target") || strings.Contains(text, "abc") {
		t.Fatal(text)
	}
	result := agentSummaryMessages([]agentMessage{{Role: "tool", Content: "Exit error: failed"}})
	if len(result) != 2 || !strings.Contains(result[0].Content, "failed") {
		t.Fatal(result)
	}
}

type scriptedTransport func(*http.Request) (*http.Response, error)

func (f scriptedTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Use the real HTTP approval and SSE endpoints with an in-memory model transport.
func TestAgentEditAndVerification(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "sample.txt")
	if err := os.WriteFile(path, []byte("first\r\nsecond\r\n"), 0644); err != nil {
		t.Fatal(err)
	}
	calls := []string{
		`{"message":{"tool_calls":[{"function":{"name":"read_file","arguments":{"path":"sample.txt"}}}]}}`,
		`{"message":{"tool_calls":[{"function":{"name":"edit_file","arguments":{"path":"sample.txt","old_text":"second","new_text":"updated"}}}]}}`,
		`{"message":{"tool_calls":[{"function":{"name":"run_command","arguments":{"command":"echo verify"}}}]}}`,
		`{"message":{"tool_calls":[{"function":{"name":"write_file","arguments":{"path":"rejected.txt","content":"not applied"}}}]}}`,
		`{"message":{"content":"finished"}}`,
	}
	server := &Server{httpClient: &http.Client{Transport: scriptedTransport(func(req *http.Request) (*http.Response, error) {
		if len(calls) == 0 {
			return nil, fmt.Errorf("unexpected model request")
		}
		raw, _ := io.ReadAll(req.Body)
		if len(calls) == 1 && (!bytes.Contains(raw, []byte("Rejected by user")) || !bytes.Contains(raw, []byte("Applied edit_file"))) {
			t.Error("missing tool results")
		}
		reply := calls[0]
		calls = calls[1:]
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})}}
	mux := http.NewServeMux()
	mux.HandleFunc("/agent", server.handleAgent)
	mux.HandleFunc("/approve", server.handleAgentApprove)
	ts := httptest.NewServer(mux)
	defer ts.Close()
	client := &http.Client{Timeout: 20 * time.Second}
	payload, _ := json.Marshal(map[string]any{"workspacePath": root, "model": "fixture", "messages": []map[string]string{{"role": "user", "content": "test"}}})
	resp, err := client.Post(ts.URL+"/agent", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	scan := bufio.NewScanner(resp.Body)
	approvals := 0
	verified, finished := false, false
	for scan.Scan() {
		var ev struct {
			Event                              string `json:"agent_event"`
			ID, Tool, Output, Preview, Summary string
			Done                               bool
		}
		if json.Unmarshal([]byte(strings.TrimPrefix(scan.Text(), "data: ")), &ev) != nil {
			continue
		}
		if ev.Done {
			finished = true
		}
		if ev.Event == "tool_result" && ev.Tool == "run_command" {
			verified = ev.Summary == "Exit 0" && strings.Contains(ev.Output, "verify")
		}
		if ev.Event != "approval_request" {
			continue
		}
		approvals++
		if ev.Tool == "edit_file" {
			b, _ := os.ReadFile(path)
			if !strings.Contains(string(b), "second") || !strings.Contains(ev.Preview, "+ updated") {
				t.Fatal("invalid preview or premature write")
			}
		}
		decision, _ := json.Marshal(map[string]any{"id": ev.ID, "approved": ev.Tool != "write_file"})
		response, err := client.Post(ts.URL+"/approve", "application/json", bytes.NewReader(decision))
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != 200 {
			t.Fatal(response.Status)
		}
	}
	if err := scan.Err(); err != nil {
		t.Fatal(err)
	}
	if approvals != 3 || !verified || !finished {
		t.Fatalf("approvals=%d verified=%v finished=%v", approvals, verified, finished)
	}
	if b, _ := os.ReadFile(path); string(b) != "first\r\nupdated\r\n" {
		t.Fatal(string(b))
	}
	if _, err := os.Stat(filepath.Join(root, "rejected.txt")); !os.IsNotExist(err) {
		t.Fatal("rejected action ran")
	}
}

func TestUndoPreservesNewerChangesAndIsSingleUse(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "sample.txt")
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("before")
	p, err := proposeFile(root, "edit_file", map[string]any{"path": "sample.txt", "old_text": "before", "new_text": "after"})
	if err != nil {
		t.Fatal(err)
	}
	if err = p.commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	server := &Server{}
	server.edits.remember("edit", *p)
	undo := func(workspace string) int {
		data, _ := json.Marshal(map[string]string{"id": "edit", "workspace": workspace})
		req := httptest.NewRequest(http.MethodPost, "/api/agent/undo", bytes.NewReader(data))
		w := httptest.NewRecorder()
		server.handleAgentUndo(w, req)
		return w.Code
	}
	if undo("different") != 404 {
		t.Fatal("wrong workspace accepted")
	}
	write("newer")
	if undo(root) != 409 {
		t.Fatal("undo should have detected a conflict")
	}
	if data, _ := os.ReadFile(path); string(data) != "newer" {
		t.Fatal("lost subsequent change")
	}
	write("after")
	if undo(root) != 200 || undo(root) != 404 {
		t.Fatal("undo must be single-use")
	}
	if data, _ := os.ReadFile(path); string(data) != "before" {
		t.Fatal("failed to restore original")
	}
}

func TestTerminalOutputIsBounded(t *testing.T) {
	var out terminalOutput
	data := bytes.Repeat([]byte("logs"), 100000)
	n, err := out.Write(data)
	if err != nil || n != len(data) || !out.truncated || out.head.Len()+len(out.tail) != 12000 {
		t.Fatal("unexpected output retention")
	}
}

func TestMultiEditAtomicAndRollback(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "app.txt")
	if err := os.WriteFile(path, []byte("alpha\nbeta\ngamma\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// If second edit fails, first must not mutate disk.
	if _, err := proposeFile(root, "multi_edit", map[string]any{
		"path": "app.txt",
		"edits": []any{
			map[string]any{"old_text": "alpha", "new_text": "ALPHA"},
			map[string]any{"old_text": "missing", "new_text": "X"},
		},
	}); err == nil {
		t.Fatal("expected multi_edit to fail when one edit misses")
	}
	if b, _ := os.ReadFile(path); string(b) != "alpha\nbeta\ngamma\n" {
		t.Fatalf("file modified on failed multi_edit: %q", string(b))
	}
	p, err := proposeFile(root, "multi_edit", map[string]any{
		"path": "app.txt",
		"edits": []any{
			map[string]any{"old_text": "alpha", "new_text": "ALPHA"},
			map[string]any{"old_text": "gamma", "new_text": "GAMMA"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "ALPHA\nbeta\nGAMMA\n" {
		t.Fatalf("unexpected multi_edit result: %q", string(b))
	}
}

func TestCompactAgentConvo(t *testing.T) {
	longTool := strings.Repeat("x", 3000)
	convo := []agentMessage{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "u1"},
		{Role: "tool", Content: longTool},
		{Role: "tool", Content: longTool},
		{Role: "assistant", Content: "step1"},
		{Role: "tool", Content: longTool},
		{Role: "assistant", Content: "step2"},
		{Role: "user", Content: "recent"},
	}
	compacted := compactAgentConvo(convo, 2048)
	if compacted[0].Content != "sys" || compacted[1].Content != "u1" || compacted[len(compacted)-1].Content != "recent" {
		t.Fatal("system/user/recent messages must stay intact")
	}
	if !strings.Contains(compacted[2].Content, "trimmed") {
		t.Fatalf("expected old tool output to be trimmed, got len=%d", len(compacted[2].Content))
	}
	if compacted[len(compacted)-3].Content != longTool {
		t.Fatal("recent tool output within last 4 messages should stay untouched")
	}
}

func TestParseInlineToolCalls(t *testing.T) {
	allowed := map[string]bool{"read_file": true}
	raw := "Let me check.\n<tool_call>{\"name\":\"read_file\",\"arguments\":{\"path\":\"a.go\"}}</tool_call>\n<tool_call>{\"name\":\"run_command\",\"arguments\":{\"command\":\"rm\"}}</tool_call>"
	cleaned, calls := parseInlineToolCalls(raw, allowed, 2)
	if len(calls) != 1 || calls[0].Function.Name != "read_file" || calls[0].Function.Arguments["path"] != "a.go" {
		t.Fatalf("unexpected inline calls: %+v", calls)
	}
	if strings.Contains(cleaned, "<tool_call>") {
		t.Fatalf("expected tool_call tag stripped: %q", cleaned)
	}
}

func TestLiveAutoApproveUpgradeMidTurn(t *testing.T) {
	root := t.TempDir()
	path1 := filepath.Join(root, "a.txt")
	path2 := filepath.Join(root, "b.txt")
	_ = os.WriteFile(path1, []byte("one"), 0644)
	_ = os.WriteFile(path2, []byte("two"), 0644)

	calls := []string{
		`{"message":{"tool_calls":[{"function":{"name":"edit_file","arguments":{"path":"a.txt","old_text":"one","new_text":"ONE"}}},{"function":{"name":"edit_file","arguments":{"path":"b.txt","old_text":"two","new_text":"TWO"}}}]}}`,
		`{"message":{"content":"done"}}`,
	}
	srv := &Server{httpClient: &http.Client{Transport: scriptedTransport(func(req *http.Request) (*http.Response, error) {
		if len(calls) == 0 {
			return nil, fmt.Errorf("unexpected request")
		}
		reply := calls[0]
		calls = calls[1:]
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})}}
	mux := http.NewServeMux()
	mux.HandleFunc("/agent", srv.handleAgent)
	mux.HandleFunc("/approve", srv.handleAgentApprove)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	payload, _ := json.Marshal(map[string]any{"workspacePath": root, "model": "fixture", "approvalMode": "ask", "messages": []map[string]string{{"role": "user", "content": "edit both"}}})
	resp, err := http.Post(ts.URL+"/agent", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	approvals := 0
	scan := bufio.NewScanner(resp.Body)
	for scan.Scan() {
		var ev struct {
			Event string `json:"agent_event"`
			ID    string `json:"id"`
		}
		if json.Unmarshal([]byte(strings.TrimPrefix(scan.Text(), "data: ")), &ev) != nil {
			continue
		}
		if ev.Event == "approval_request" {
			approvals++
			body, _ := json.Marshal(map[string]any{"id": ev.ID, "approved": true, "autoApprove": "edits"})
			r, err := http.Post(ts.URL+"/approve", "application/json", bytes.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			r.Body.Close()
		}
	}
	if approvals != 1 {
		t.Fatalf("expected only 1 approval after autoApprove=edits, got %d", approvals)
	}
	if b, _ := os.ReadFile(path2); string(b) != "TWO" {
		t.Fatalf("expected second edit auto-approved and applied, got %q", string(b))
	}
}

func TestSearchFilesFiltered(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "main.go"), []byte("func AlphaBeta() {}\n"), 0644)
	_ = os.WriteFile(filepath.Join(root, "notes.txt"), []byte("AlphaBeta text\n"), 0644)

	txt, sum := workspaceSearchFilesFiltered(root, "Alpha.*Beta", "*.go", true)
	if !strings.Contains(txt, "main.go:1:") || strings.Contains(txt, "notes.txt") {
		t.Fatalf("unexpected filtered search result: %q (%s)", txt, sum)
	}
}
