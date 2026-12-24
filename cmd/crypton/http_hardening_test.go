package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHandleStaticGzipAndImmutableCacheHeaders(t *testing.T) {
	bigJS := strings.Repeat("export function hello() { return 'crypton-agent-fast'; }\n", 80)
	memFS := fstest.MapFS{
		"index.html":            &fstest.MapFile{Data: []byte("<!doctype html><html><body>Crypton</body></html>")},
		"assets/app-abc123.js":  &fstest.MapFile{Data: []byte(bigJS)},
	}
	srv := &Server{embeddedFS: memFS}

	// 1. Embedded hashed asset with Accept-Encoding: gzip should return gzip + immutable Cache-Control.
	req := httptest.NewRequest(http.MethodGet, "/assets/app-abc123.js", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate")
	rec := httptest.NewRecorder()
	srv.handleStatic(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("expected gzip Content-Encoding, got %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "immutable") {
		t.Fatalf("expected immutable Cache-Control, got %q", got)
	}
	gr, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("invalid gzip body: %v", err)
	}
	decoded, err := io.ReadAll(gr)
	_ = gr.Close()
	if err != nil {
		t.Fatalf("gzip read failed: %v", err)
	}
	if string(decoded) != bigJS {
		t.Fatalf("decompressed JS mismatch: len=%d vs %d", len(decoded), len(bigJS))
	}

	// 2. HTML entry should always remain no-store.
	reqHTML := httptest.NewRequest(http.MethodGet, "/", nil)
	recHTML := httptest.NewRecorder()
	srv.handleStatic(recHTML, reqHTML)
	if got := recHTML.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("expected no-store for index.html, got %q", got)
	}
}

func TestHandleHealthEndpoint(t *testing.T) {
	srv := &Server{engine: &NativeEngine{}}
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	srv.handleHealth(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid health JSON: %v", err)
	}
	if okVal, _ := payload["ok"].(bool); !okVal {
		t.Fatalf("expected ok=true, got %+v", payload)
	}
	if ver, _ := payload["version"].(string); ver != appVersion {
		t.Fatalf("expected version %q, got %q", appVersion, ver)
	}
	if _, has := payload["goroutines"]; !has {
		t.Fatalf("missing goroutines metric: %+v", payload)
	}
}

func TestActiveRunRegistryCancelAllAndPrunePastRunning(t *testing.T) {
	reg := &activeRunRegistry{byID: make(map[string]*trackedRun), maxKeep: 2}
	ctx1, cancel1 := context.WithCancel(context.Background())
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel1()
	defer cancel2()

	// Oldest run stays running while 3 later runs finish; pruneLocked must evict finished turns instead of leaking.
	reg.register("run-long", "", "", "m", "p", cancel1)
	reg.register("run-done-1", "", "", "m", "p", func() {})
	reg.finish("run-done-1")
	reg.register("run-done-2", "", "", "m", "p", func() {})
	reg.finish("run-done-2")
	reg.register("run-active-2", "", "", "m", "p", cancel2)

	if len(reg.byID) != 2 {
		t.Fatalf("expected finished turns evicted down to maxKeep=2, got %d entries", len(reg.byID))
	}

	cancelled := reg.cancelAll()
	if cancelled != 2 {
		t.Fatalf("expected cancelAll to cancel 2 runs, got %d", cancelled)
	}
	if ctx1.Err() == nil || ctx2.Err() == nil {
		t.Fatal("expected both active contexts to be cancelled")
	}
}
