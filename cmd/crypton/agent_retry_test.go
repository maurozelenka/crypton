package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDoRequestWithRetryRecoversFrom429And503(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if n == 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	resp, err := doRequestWithRetry(context.Background(), srv.Client(), func() (*http.Request, error) {
		return http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	}, 3)
	if err != nil {
		t.Fatalf("expected retry to succeed, got err=%v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}
	if got := atomic.LoadInt32(&attempts); got != 3 {
		t.Fatalf("expected 3 attempts, got %d", got)
	}
}

func TestDoRequestWithRetryDoesNotRetry400(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()

	resp, err := doRequestWithRetry(context.Background(), srv.Client(), func() (*http.Request, error) {
		return http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	}, 3)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	defer resp.Body.Close()
	if atomic.LoadInt32(&attempts) != 1 {
		t.Fatalf("expected 400 to fail fast on 1 attempt, got %d", attempts)
	}
}

func TestFormatGitDirtySummary(t *testing.T) {
	out := formatGitDirtySummary("main\n", " M cmd/crypton/agent.go\n?? cmd/crypton/new.go\n")
	if !strings.Contains(out, "branch=main") || !strings.Contains(out, "cmd/crypton/agent.go") || !strings.Contains(out, "untracked=[cmd/crypton/new.go]") {
		t.Fatalf("unexpected git summary: %q", out)
	}
	clean := formatGitDirtySummary("main", "")
	if !strings.Contains(clean, "working tree clean") {
		t.Fatalf("expected clean tree note, got %q", clean)
	}
}
