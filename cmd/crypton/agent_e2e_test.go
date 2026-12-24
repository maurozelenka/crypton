package main

import (
	"bytes"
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

func TestAgentEndToEndExploreFuzzyEditJournalAndTurnRollback(t *testing.T) {
	ws := t.TempDir()
	origCode := "package main\n\nfunc greet() string {\n\treturn \"hello\"\n}\n"
	mainPath := filepath.Join(ws, "main.go")
	if err := os.WriteFile(mainPath, []byte(origCode), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "helper.go"), []byte("package main\nfunc helper() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Isolate journal to temp file for test cleanliness.
	prevJournal := defaultTurnJournal
	defaultTurnJournal = newTurnJournalStore(filepath.Join(t.TempDir(), "journal.json"))
	defer func() { defaultTurnJournal = prevJournal }()

	var stepNum int32
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&stepNum, 1)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)

		sendDelta := func(payload string) {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
			if flusher != nil {
				flusher.Flush()
			}
		}

		switch n {
		case 1:
			// Step 1: parallel read-only calls with trailing comma in JSON args (tests JSON repair + batching).
			sendDelta(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"explore_codebase","arguments":"{\"query\":\"greet\",}"}},{"index":1,"id":"c2","function":{"name":"read_files","arguments":"{\"paths\":[\"main.go\",\"helper.go\"]}"}}]}}]}`)
			sendDelta(`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`)
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		case 2:
			// Step 2: edit_file using aliased keys (file_path/old_string/new_string) AND wrong indentation (spaces instead of tab).
			argsJSON, _ := json.Marshal(map[string]any{
				"file_path":  "./main.go",
				"old_string": "func greet() string {\n    return \"hello\"\n}",
				"new_string": "func greet() string {\n    return \"crypton\"\n}",
			})
			chunk, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{
					"delta": map[string]any{
						"tool_calls": []map[string]any{{
							"index": 0,
							"id":    "c3",
							"function": map[string]any{
								"name":      "edit_file",
								"arguments": string(argsJSON),
							},
						}},
					},
				}},
			})
			sendDelta(string(chunk))
			sendDelta(`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`)
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		default:
			sendDelta(`{"choices":[{"delta":{"content":"Updated greet() to return crypton."}}]}`)
			sendDelta(`{"choices":[{"delta":{},"finish_reason":"stop"}]}`)
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		}
	}))
	defer mockLLM.Close()

	srv := &Server{httpClient: mockLLM.Client()}
	autoCP := false
	reqBody, _ := json.Marshal(agentRequest{
		Model:          "mock-coder",
		Provider:       "openai",
		BaseURL:        mockLLM.URL,
		WorkspacePath:  ws,
		ApprovalMode:   "full",
		ThreadID:       "thread-e2e",
		MaxSteps:       5,
		AutoCheckpoint: &autoCP,
		Messages:       []incomingMessage{{Role: "user", Content: "Change greet to return crypton"}},
	})

	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent", bytes.NewReader(reqBody))
	rec := httptest.NewRecorder()
	srv.handleAgent(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}

	// Verify fuzzy edit succeeded and preserved original tab indentation.
	updatedBytes, err := os.ReadFile(mainPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(updatedBytes), "\treturn \"crypton\"") {
		t.Fatalf("expected tab-indented updated code, got:\n%q", string(updatedBytes))
	}

	// Extract turnId from turn_summary SSE event.
	turnID := ""
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		if !strings.HasPrefix(line, "data: {") {
			continue
		}
		var ev map[string]any
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev) == nil && ev["agent_event"] == "turn_summary" {
			turnID, _ = ev["turnId"].(string)
		}
	}
	if turnID == "" {
		t.Fatalf("expected turn_summary SSE event with turnId, body:\n%s", rec.Body.String())
	}

	// Verify journal persisted the completed turn.
	jEntries := defaultTurnJournal.list(ws, "thread-e2e", 5)
	if len(jEntries) != 1 || jEntries[0].Status != "completed" || len(jEntries[0].FilesModified) != 1 {
		t.Fatalf("unexpected journal entry: %+v", jEntries)
	}

	// Verify POST /api/agent/undo-turn rolls main.go back to exact original contents.
	undoPayload, _ := json.Marshal(map[string]string{"turnId": turnID, "workspace": ws})
	undoReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/undo-turn", bytes.NewReader(undoPayload))
	undoReq.Host = "127.0.0.1:3005"
	undoRec := httptest.NewRecorder()
	srv.handleAgentUndoTurn(undoRec, undoReq)
	if undoRec.Code != http.StatusOK {
		t.Fatalf("undo-turn failed (%d): %s", undoRec.Code, undoRec.Body.String())
	}
	revertedBytes, _ := os.ReadFile(mainPath)
	if string(revertedBytes) != origCode {
		t.Fatalf("expected rollback to restore exact original code, got:\n%q", string(revertedBytes))
	}
}
