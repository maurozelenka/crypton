package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSpawnSubagentRunsAndBlocksRecursion(t *testing.T) {
	ws := t.TempDir()
	_ = os.WriteFile(filepath.Join(ws, "auth.go"), []byte("package auth\n\nfunc CheckToken(tok string) bool { return tok != \"\" }\n"), 0o600)

	var calls atomic.Int32
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var payload struct {
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		for _, tool := range payload.Tools {
			if tool.Function.Name == "spawn_subagent" {
				t.Errorf("subagent must never receive spawn_subagent tool (recursion guard failed)")
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Audit complete: auth.go CheckToken L3 checks non-empty token.\"}}]}\n\n")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer mockLLM.Close()

	srv := &Server{httpClient: mockLLM.Client()}
	parent := agentRequest{
		Model:         "mock-coder",
		Provider:      "openai",
		BaseURL:       mockLLM.URL,
		WorkspacePath: ws,
	}
	baseReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent", nil)
	disp := newSubagentDispatcher(srv, baseReq, parent, EngagementPolicy{})

	out, summary := disp.run(context.Background(), "security_auditor", "Review auth.go token validation")
	if !strings.Contains(out, "CheckToken L3") || !strings.HasPrefix(summary, "security_auditor report") {
		t.Fatalf("unexpected subagent output (%q):\n%s", summary, out)
	}
	if calls.Load() == 0 {
		t.Fatal("expected mock LLM to be called by subagent")
	}

	errOut, errSum := disp.run(context.Background(), "invalid_role", "test")
	if !strings.HasPrefix(errOut, "Error:") || errSum != "Invalid role" {
		t.Fatalf("expected invalid role rejection, got %q (%q)", errOut, errSum)
	}
}
