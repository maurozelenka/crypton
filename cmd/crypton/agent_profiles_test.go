package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResolveAgentProfileAndHTTPHandler(t *testing.T) {
	red := resolveAgentProfile("RED")
	if red.ID != "red" || !strings.Contains(red.SystemGuidance, "OWASP Top 10") {
		t.Fatalf("unexpected red profile: %+v", red)
	}
	blue := resolveAgentProfile("blue")
	if blue.ID != "blue" || !strings.Contains(blue.SystemGuidance, "Sigma") {
		t.Fatalf("unexpected blue profile: %+v", blue)
	}
	fallback := resolveAgentProfile("unknown")
	if fallback.ID != "code" {
		t.Fatalf("expected unknown profile to fall back to code, got %q", fallback.ID)
	}

	srv := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/agent/profiles", nil)
	rec := httptest.NewRecorder()
	srv.handleAgentProfiles(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var payload struct {
		Profiles []agentProfileSpec `json:"profiles"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil || len(payload.Profiles) != 3 {
		t.Fatalf("expected 3 profiles, got %+v (err=%v)", payload.Profiles, err)
	}
}
