package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStartSSEKeepaliveEmitsCommentsAndStopsCleanly(t *testing.T) {
	rec := httptest.NewRecorder()
	var mu sync.Mutex
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	stop := startSSEKeepalive(ctx, rec, rec, &mu, 20*time.Millisecond)
	time.Sleep(75 * time.Millisecond)

	// Interleave real SSE events concurrently with keepalive frames.
	mu.Lock()
	emitSSE(rec, rec, map[string]any{"done": false, "message": map[string]string{"content": "ok"}})
	mu.Unlock()

	stop()
	// Calling stop twice must be idempotent and never panic.
	stop()

	body := rec.Body.String()
	if !strings.Contains(body, ": keepalive\n\n") {
		t.Fatalf("expected SSE keepalive comment frames, got:\n%q", body)
	}
	if !strings.Contains(body, `"content":"ok"`) {
		t.Fatalf("expected interleaved SSE data event, got:\n%q", body)
	}
}
