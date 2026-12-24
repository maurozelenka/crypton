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
	if errMsg := quickVerifyEditedContent("app.tsx", []byte("export function App() { const s = \"unmatched {\"; return (<div>ok</div>); }\n")); errMsg != "" {
		t.Fatalf("expected valid TSX with string literal brace to pass, got %q", errMsg)
	}
	if errMsg := quickVerifyEditedContent("broken.ts", []byte("export function broken() {\n  if (true) {\n    return 1;\n}\n")); !strings.Contains(errMsg, "unclosed '{'") {
		t.Fatalf("expected unclosed brace error in TS, got %q", errMsg)
	}
	if errMsg := quickVerifyEditedContent("bad.css", []byte(".card { color: red; ]] }\n")); !strings.Contains(errMsg, "mismatched ']'") {
		t.Fatalf("expected mismatched bracket error in CSS, got %q", errMsg)
	}
	// JSX contractions and JS regex literals with unbalanced delimiters must not trigger false positives.
	jsxWithApostrophe := `export function Notice({ name }: { name: string }) {
  const re = /[\(\{']/g;
  return (
    <div>
      <p>Don't touch user's {re.test(name) ? "matched" : "ok"} state</p>
    </div>
  );
}
`
	if errMsg := quickVerifyEditedContent("Notice.tsx", []byte(jsxWithApostrophe)); errMsg != "" {
		t.Fatalf("expected valid TSX with apostrophes and regex literal to pass, got %q", errMsg)
	}
}
