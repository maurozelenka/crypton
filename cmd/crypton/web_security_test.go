package main

import (
	"context"
	"strings"
	"testing"
)

func TestWebFetchBlocksPrivateAndLoopbackURLs(t *testing.T) {
	blocked := []string{
		"http://127.0.0.1:3005/api/state",
		"http://localhost:11434/api/tags",
		"http://169.254.169.254/latest/meta-data/",
		"http://192.168.1.1/admin",
		"http://10.0.0.1/secret",
		"file:///etc/passwd",
	}
	for _, u := range blocked {
		if isSafePublicHTTPURL(u) {
			t.Fatalf("expected SSRF guard to block %q", u)
		}
		_, err := fetchURLSnippet(context.Background(), u)
		if err == nil || !strings.Contains(err.Error(), "blocked") {
			t.Fatalf("expected blocked error for %q, got %v", u, err)
		}
	}
	if !isSafePublicHTTPURL("https://example.com/docs") {
		t.Fatal("expected public https URL to be allowed")
	}
}
