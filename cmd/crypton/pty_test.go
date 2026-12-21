package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTerminalShellsAndBoundary(t *testing.T) {
	srv := &Server{}
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3005/api/terminal/shells", nil)
	rec := httptest.NewRecorder()
	srv.handleTerminalShells(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var out struct {
		Shells     []shellInfo `json:"shells"`
		DefaultCwd string      `json:"defaultCwd"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(out.Shells) == 0 || out.DefaultCwd == "" {
		t.Fatalf("expected shells and defaultCwd, got %+v", out)
	}

	cross := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3005/api/terminal/shells", nil)
	cross.Header.Set("Origin", "https://evil.invalid")
	rec2 := httptest.NewRecorder()
	srv.handleTerminalShells(rec2, cross)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin, got %d", rec2.Code)
	}
}

func TestGitCheckpointAndRestore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	ctx := context.Background()
	root := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@example.invalid"},
		{"config", "user.name", "Test"},
	} {
		if _, err := gitOutput(ctx, root, args...); err != nil {
			t.Fatal(err)
		}
	}
	fp := filepath.Join(root, "app.txt")
	if err := os.WriteFile(fp, []byte("v1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitOutput(ctx, root, "add", "."); err != nil {
		t.Fatal(err)
	}
	if _, err := gitOutput(ctx, root, "commit", "-m", "init"); err != nil {
		t.Fatal(err)
	}
	// Make an uncommitted v2 edit, then capture checkpoint before agent mutates it to v3
	if err := os.WriteFile(fp, []byte("v2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cpID, err := captureGitCheckpoint(ctx, root, "turn-test1234")
	if err != nil || cpID != "turn-test1234" {
		t.Fatalf("capture failed: id=%q err=%v", cpID, err)
	}
	if err := os.WriteFile(fp, []byte("v3-broken\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := projectGit(ctx, projectRequest{Root: root, Action: "checkpoint_restore", Value: cpID}); err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	got, _ := os.ReadFile(fp)
	if string(got) != "v2\n" {
		t.Fatalf("expected v2 after restore, got %q", string(got))
	}
}

func TestParallelReadOnlyToolBatchOrder(t *testing.T) {
	calls := []string{
		`{"message":{"tool_calls":[{"function":{"name":"calculate","arguments":{"expression":"10+5"}}},{"function":{"name":"calculate","arguments":{"expression":"20*2"}}}]}}`,
		`{"message":{"content":"done"}}`,
	}
	var secondReq string
	srv := &Server{httpClient: &http.Client{Transport: scriptedTransport(func(req *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(req.Body)
		if len(calls) == 1 {
			secondReq = string(raw)
		}
		reply := calls[0]
		calls = calls[1:]
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})}}
	req := httptest.NewRequest(http.MethodPost, "/api/agent", nil)
	w := httptest.NewRecorder()
	srv.runAgent(w, req, agentRequest{
		Model:    "fixture",
		Provider: "ollama",
		Messages: []incomingMessage{{Role: "user", Content: "calc both"}},
	})
	i1 := strings.Index(secondReq, "10+5 = 15")
	i2 := strings.Index(secondReq, "20*2 = 40")
	if i1 < 0 || i2 < 0 || i1 > i2 {
		t.Fatalf("expected ordered parallel tool results in second request, got i1=%d i2=%d", i1, i2)
	}
}
