package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAgentAutomaticModelFallbackOn429(t *testing.T) {
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"rate limit exceeded"}`))
	}))
	defer primary.Close()

	backup := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Recovered cleanly on fallback model.\"}}]}\n\n")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer backup.Close()

	srv := &Server{httpClient: backup.Client()}
	autoCP := false
	reqBody, _ := json.Marshal(agentRequest{
		Model:          "primary-70b",
		Provider:       "openai",
		BaseURL:        primary.URL,
		MaxSteps:       3,
		AutoCheckpoint: &autoCP,
		FallbackModels: []modelFallbackSpec{
			{Provider: "openai", Model: "backup-30b", BaseURL: backup.URL},
		},
		Messages: []incomingMessage{{Role: "user", Content: "Say hello"}},
	})

	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent", bytes.NewReader(reqBody))
	rec := httptest.NewRecorder()
	srv.handleAgent(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"agent_event":"model_fallback"`) || !strings.Contains(body, `"to":"backup-30b"`) {
		t.Fatalf("expected model_fallback SSE event, got:\n%s", body)
	}
	if !strings.Contains(body, "Recovered cleanly on fallback model.") {
		t.Fatalf("expected fallback model answer, got:\n%s", body)
	}
}
