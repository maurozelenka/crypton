package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestDownloadFileWithProgressResumesViaHTTPRange(t *testing.T) {
	fullPayload := []byte("GGUF" + strings.Repeat("model-weight-chunk-", 400))
	var sawRangeHeader string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rng := r.Header.Get("Range")
		if strings.HasPrefix(rng, "bytes=") {
			sawRangeHeader = rng
			startStr := strings.TrimSuffix(strings.TrimPrefix(rng, "bytes="), "-")
			start, _ := strconv.Atoi(startStr)
			if start >= 0 && start < len(fullPayload) {
				part := fullPayload[start:]
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(fullPayload)-1, len(fullPayload)))
				w.Header().Set("Content-Length", strconv.Itoa(len(part)))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(part)
				return
			}
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(fullPayload)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(fullPayload)
	}))
	defer srv.Close()

	dst := filepath.Join(t.TempDir(), "model.gguf.part")
	// Pre-write first 1000 bytes to simulate an interrupted download.
	if err := os.WriteFile(dst, fullPayload[:1000], 0o644); err != nil {
		t.Fatal(err)
	}

	var lastDone, lastTotal int64
	err := downloadFileWithProgress(context.Background(), srv.URL, dst, int64(len(fullPayload)), func(done, total int64) {
		lastDone, lastTotal = done, total
	})
	if err != nil {
		t.Fatalf("resumable download failed: %v", err)
	}
	if sawRangeHeader != "bytes=1000-" {
		t.Fatalf("expected Range bytes=1000-, got %q", sawRangeHeader)
	}
	if lastDone != int64(len(fullPayload)) || lastTotal != int64(len(fullPayload)) {
		t.Fatalf("unexpected progress: done=%d total=%d want=%d", lastDone, lastTotal, len(fullPayload))
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != string(fullPayload) {
		t.Fatalf("resumed file content mismatch (len=%d want=%d)", len(got), len(fullPayload))
	}
	if err := verifyGGUFMagic(dst); err != nil {
		t.Fatalf("expected valid GGUF magic, got %v", err)
	}
}

func TestVerifyGGUFMagicRejectsInvalidFile(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.gguf")
	_ = os.WriteFile(bad, []byte("<html>404 Not Found</html>"), 0o644)
	if err := verifyGGUFMagic(bad); err == nil {
		t.Fatal("expected invalid GGUF magic to fail")
	}
}
