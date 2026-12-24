package main

import (
	"testing"
)

func TestRepairAndUnmarshalJSON(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "trailing comma and markdown fence",
			raw:  "```json\n{\"path\": \"main.go\", \"query\": \"init\",}\n```",
			want: "main.go",
		},
		{
			name: "unescaped newline inside string",
			raw:  "{\"path\": \"a.go\", \"old_text\": \"line1\nline2\"}",
			want: "a.go",
		},
		{
			name: "missing closing brace",
			raw:  "{\"path\": \"b.go\", \"query\": \"hello\"",
			want: "b.go",
		},
	}

	for _, tc := range cases {
		var parsed map[string]any
		if err := repairAndUnmarshalJSON(tc.raw, &parsed); err != nil {
			t.Fatalf("%s: expected repair to succeed, got err=%v", tc.name, err)
		}
		if parsed["path"] != tc.want {
			t.Fatalf("%s: got path=%v, want %q", tc.name, parsed["path"], tc.want)
		}
	}
}

func TestSourceReadCacheHitAndInvalidation(t *testing.T) {
	c := &sourceReadCache{entries: make(map[string]cachedSource), maxSize: 2}
	c.put("/repo/a.go", 100, 12, "package main")

	if got, ok := c.get("/repo/a.go", 100, 12); !ok || got != "package main" {
		t.Fatalf("expected cache hit, ok=%v got=%q", ok, got)
	}
	// Changed mtime must miss immediately.
	if _, ok := c.get("/repo/a.go", 101, 12); ok {
		t.Fatal("expected cache miss after mtime change")
	}
	// LRU eviction when exceeding maxSize=2.
	c.put("/repo/b.go", 200, 5, "hello")
	c.put("/repo/c.go", 300, 5, "world")
	if _, ok := c.get("/repo/a.go", 100, 12); ok {
		t.Fatal("expected oldest entry to be evicted")
	}
}
