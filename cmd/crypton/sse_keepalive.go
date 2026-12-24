package main

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// startSSEKeepalive emits standard SSE comment frames (": keepalive\n\n") on a
// periodic interval while a long LLM prefill, specialist, or tool call is running
// so WebView2, browsers, and LAN proxies never drop idle streaming connections.
// All writes are serialized through mu so keepalives never interleave with JSON events.
func startSSEKeepalive(
	ctx context.Context,
	w http.ResponseWriter,
	flusher http.Flusher,
	mu *sync.Mutex,
	interval time.Duration,
) func() {
	if w == nil || interval <= 0 {
		return func() {}
	}
	done := make(chan struct{})
	stopped := make(chan struct{})
	var once sync.Once
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case <-ticker.C:
				if mu != nil {
					mu.Lock()
				}
				_, err := fmt.Fprint(w, ": keepalive\n\n")
				if err == nil && flusher != nil {
					flusher.Flush()
				}
				if mu != nil {
					mu.Unlock()
				}
				if err != nil {
					return
				}
			}
		}
	}()
	return func() {
		once.Do(func() {
			close(done)
			<-stopped
		})
	}
}
