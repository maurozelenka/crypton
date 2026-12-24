package main

import (
	"strings"
	"testing"
)

func TestQuickVerifyEditedContentGoAndJSON(t *testing.T) {
	if errMsg := quickVerifyEditedContent("ok.go", []byte("package main\nfunc main() {}\n")); errMsg != "" {
		t.Fatalf("expected valid Go file to pass, got %q", errMsg)
	}
	if errMsg := quickVerifyEditedContent("bad.go", []byte("package main\nfunc main( {\n")); !strings.Contains(errMsg, "Go syntax error") {
		t.Fatalf("expected Go syntax error, got %q", errMsg)
	}
	if errMsg := quickVerifyEditedContent("ok.json", []byte(`{"name":"crypton","ok":true}`)); errMsg != "" {
		t.Fatalf("expected valid JSON to pass, got %q", errMsg)
	}
	if errMsg := quickVerifyEditedContent("bad.json", []byte(`{"name":"crypton",}`)); !strings.Contains(errMsg, "invalid JSON syntax") {
		t.Fatalf("expected JSON syntax error, got %q", errMsg)
	}
	if errMsg := quickVerifyEditedContent("notes.md", []byte("# hello")); errMsg != "" {
		t.Fatalf("expected non-checked extension to pass, got %q", errMsg)
	}
}
