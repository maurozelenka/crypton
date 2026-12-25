package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIndexEditorAndConflict(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	path := "src/example.ts"
	old := "export function buildInvoice() { return 12 }\r\n" + strings.Repeat("// a\r\n", 4000)
	b := projectRequest{Root: root, Path: path, Content: &old}
	result, err := projectFile(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	b.Revision = result.(map[string]string)["revision"]
	if _, err = projectFile(ctx, projectRequest{Root: root, Path: "node_modules/excluded.ts", Content: &old}); err != nil {
		t.Fatal(err)
	}
	var cache indexCache
	idx, err := cache.scan(ctx, root, false)
	if err != nil || len(idx.Files) != 1 || !strings.Contains(idx.relevant("buildInvoice", 5), "src/example.ts:1") {
		t.Fatal(err, idx)
	}
	if idx.explicitContext(root, "Review src/example.ts") != "" {
		t.Fatal("large files should be read in ranges")
	}
	if err = os.WriteFile(filepath.Join(root, path), []byte("newer"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = projectFile(ctx, b); err == nil {
		t.Fatal("overwrote concurrent edit")
	}
	b.Content = nil
	if result, err = projectFile(ctx, b); err != nil || result.(map[string]string)["content"] != "newer" {
		t.Fatal(result, err)
	}
	if !strings.Contains(idx.explicitContext(root, "Review src/example.ts."), "newer") || idx.explicitContext(root, "Review another.ts") != "" {
		t.Fatal("expected current contents of explicitly named files only")
	}
}

func TestProjectGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	ctx := context.Background()
	root := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"config", "user.email", "fixture@example.invalid"}, {"config", "user.name", "Fixture"}} {
		if _, err := gitOutput(ctx, root, args...); err != nil {
			t.Fatal(err)
		}
	}
	b := projectRequest{Root: root, Path: "test file.txt"}
	run := func(action string) any {
		t.Helper()
		b.Action = action
		result, err := projectGit(ctx, b)
		if err != nil {
			t.Fatal(action, err)
		}
		return result
	}
	write := func(content string) {
		if err := os.WriteFile(filepath.Join(root, b.Path), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("first")
	if !strings.Contains(run("diff").(map[string]string)["diff"], "+ first") {
		t.Fatal("no preview")
	}
	run("stage")
	run("unstage")
	run("stage")
	b.Revision = run("status").(gitState).Revision
	write("second")
	run("stage")
	b.Action = "commit"
	b.Value = "fixture"
	if _, err := projectGit(ctx, b); err == nil {
		t.Fatal("committed an unreviewed index")
	}
	b.Revision = run("status").(gitState).Revision
	run("commit")
	b.Value = "example"
	run("branch")
	if run("status").(gitState).Branch != "example" {
		t.Fatal("branch missing")
	}
	b.Value = "main"
	run("switch")
	if run("status").(gitState).Branch != "main" {
		t.Fatal("switch failed")
	}
}

func TestTerminalStream(t *testing.T) {
	var chunks strings.Builder
	_, status := runLiveCommand(context.Background(), t.TempDir(), "echo project-test", func(chunk string) { chunks.WriteString(chunk) })
	if status != "Exit 0" || !strings.Contains(chunks.String(), "project-test") {
		t.Fatal(status, chunks.String())
	}
	out := liveOutput{remaining: 20, emit: func(s string) { chunks.WriteString(s) }}
	data := []byte("✓")
	out.Write(data[:1])
	out.Write(data[1:])
	if !strings.HasSuffix(chunks.String(), "✓") {
		t.Fatal(chunks.String())
	}
}

func TestMCPStreamableHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			w.WriteHeader(204)
			return
		}
		var data struct {
			Method string
			ID     int
			Params map[string]any
		}
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			t.Error(err)
			return
		}
		if data.Method != "initialize" && (r.Header.Get("Mcp-Session-Id") != "fixture" || r.Header.Get("MCP-Protocol-Version") != "2025-06-18") {
			t.Error("missing session headers")
		}
		result := map[string]any{}
		switch data.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "fixture")
			result = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"tools": map[string]any{}}}
		case "notifications/initialized":
			w.WriteHeader(202)
			return
		case "tools/list":
			result["tools"] = []mcpTool{{Name: "echo", Schema: map[string]any{"type": "object"}}}
		case "tools/call":
			if data.Params["name"] != "echo" {
				t.Error("wrong tool")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: {\"id\":%d,\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"ok\"}]}}\n\n", data.ID)
			return
		default:
			t.Error(data.Method)
		}
		json.NewEncoder(w).Encode(map[string]any{"id": data.ID, "jsonrpc": "2.0", "result": result})
	}))
	defer server.Close()
	tools, err := listMCP(context.Background(), server.URL)
	if err != nil || len(tools) != 1 || tools[0].Name != "echo" {
		t.Fatal(tools, err)
	}
	text, err := callMCP(context.Background(), server.URL, "echo", map[string]any{})
	if err != nil || text != "ok" {
		t.Fatal(text, err)
	}
}

func TestSpecialistIsolation(t *testing.T) {
	root := t.TempDir()
	count := 0
	server := &Server{httpClient: &http.Client{Transport: scriptedTransport(func(req *http.Request) (*http.Response, error) {
		data, _ := io.ReadAll(req.Body)
		count++
		if !bytes.Contains(data, []byte("build command")) {
			t.Error("memory not passed")
		}
		if count <= 2 && (bytes.Contains(data, []byte("run_command")) || bytes.Contains(data, []byte("web_search")) || bytes.Contains(data, []byte("edit_file"))) {
			t.Error("unexpected specialist tools")
		}
		if count == 3 && !bytes.Contains(data, []byte("analysis 2")) {
			t.Error("missing reports")
		}
		reply := fmt.Sprintf(`{"message":{"content":"analysis %d"}}`, count)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})}}
	req := httptest.NewRequest("POST", "/api/agent", nil)
	w := httptest.NewRecorder()
	server.runAgent(w, req, agentRequest{Model: "fake", WorkspacePath: root, Provider: "ollama", Memory: "build command", Specialists: []string{"reviewer", "tester", "reviewer"}, Messages: []incomingMessage{{Role: "user", Content: "check"}}})
	if count != 3 || !strings.Contains(w.Body.String(), "analysis 3") {
		t.Fatal(count, w.Body.String())
	}
}

func TestProjectRequestBoundary(t *testing.T) {
	req := httptest.NewRequest("POST", "http://127.0.0.1:3005/api/project/terminal", nil)
	req.Header.Set("Origin", "https://example.invalid")
	if localRequest(req) {
		t.Fatal("cross-origin request accepted")
	}
	req.Header.Del("Origin")
	w := httptest.NewRecorder()
	new(Server).handleProject(w, req)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}

// Optional smoke test against an already-running local llama-server. Never loads
// or unloads a model and sends only the disposable fixture, not repository files.
func TestRunningNativeSpecialist(t *testing.T) {
	model := os.Getenv("CRYPTON_TEST_RUNNING_NATIVE")
	if model == "" {
		t.Skip("set CRYPTON_TEST_RUNNING_NATIVE to a loaded local model ID")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "invoice.go"), []byte("package sample\nfunc Fee() int { return 473 }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/agent", nil)
	ctx, cancel := context.WithTimeout(req.Context(), 120*time.Second)
	defer cancel()
	s := &Server{engine: &NativeEngine{}, httpClient: &http.Client{}}
	report, err := s.specialist(req.WithContext(ctx), agentRequest{Provider: "native", Model: model, WorkspacePath: root}, "reviewer", "Use read_file on invoice.go. Report only the integer returned by Fee().")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report, "473") {
		t.Fatalf("expected file evidence in report, received %q", report[:min(len(report), 150)])
	}
}

func TestProjectGitStatusCountsUntrackedFileLines(t *testing.T) {
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		if _, err := gitOutput(context.Background(), dir, args...); err != nil {
			t.Fatalf("git %v failed: %v", args, err)
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@crypton.local")
	runGit("config", "user.name", "Crypton Test")

	if err := os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("line1\nline2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "tracked.txt")
	runGit("commit", "-m", "initial")

	// Modify tracked file (+2 lines, -1 line).
	if err := os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("line1\nline2-mod\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Create untracked text file without trailing newline (3 lines).
	if err := os.WriteFile(filepath.Join(dir, "new_notes.txt"), []byte("a\nb\nc"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Create untracked binary file containing NUL byte (0 lines).
	if err := os.WriteFile(filepath.Join(dir, "blob.bin"), []byte{'a', 0x00, 'b', '\n', 'c'}, 0o644); err != nil {
		t.Fatal(err)
	}

	raw, err := projectGit(context.Background(), projectRequest{Root: dir, Action: "status"})
	if err != nil {
		t.Fatalf("projectGit status failed: %v", err)
	}
	state, ok := raw.(gitState)
	if !ok {
		t.Fatalf("expected gitState, got %T", raw)
	}
	found := map[string]gitEntry{}
	for _, ch := range state.Changes {
		found[filepath.ToSlash(ch.Path)] = ch
	}
	if tr, ok := found["tracked.txt"]; !ok || tr.Additions != 2 || tr.Deletions != 1 {
		t.Fatalf("unexpected tracked.txt entry: %+v", tr)
	}
	if nw, ok := found["new_notes.txt"]; !ok || nw.Additions != 3 || nw.Deletions != 0 {
		t.Fatalf("expected new_notes.txt to report 3 additions, got %+v", nw)
	}
	if bn, ok := found["blob.bin"]; !ok || bn.Additions != 0 || bn.Deletions != 0 {
		t.Fatalf("expected binary blob.bin to report 0 additions, got %+v", bn)
	}
}
