package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSafePublicDialContextBlocksLocalAndPrivateTargets(t *testing.T) {
	ctx := context.Background()
	for _, target := range []string{
		"127.0.0.1:8080",
		"[::1]:8080",
		"169.254.169.254:80",
		"10.0.0.1:443",
		"192.168.1.1:80",
		"localhost:3005",
		"api.internal.local:443",
	} {
		conn, err := safePublicDialContext(ctx, "tcp", target)
		if err == nil {
			_ = conn.Close()
			t.Fatalf("expected safePublicDialContext to block %q", target)
		}
	}
	if !isBlockedIP(net.ParseIP("224.0.0.1")) {
		t.Fatal("expected multicast IP to be blocked")
	}
	if isBlockedIP(net.ParseIP("1.1.1.1")) {
		t.Fatal("expected public IP 1.1.1.1 to be allowed")
	}
}

func TestExplorerAndRefsSkipExtensionlessBinariesAndUnicodeWholeWord(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package app\n\nfunc runToken() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Extensionless ELF/binary containing NUL bytes and the same symbol name should be skipped.
	binData := append([]byte{0x7f, 'E', 'L', 'F', 0x00, 0x00}, []byte("runToken\n")...)
	if err := os.WriteFile(filepath.Join(dir, "compiled_tool"), binData, 0o600); err != nil {
		t.Fatal(err)
	}

	expOut, _ := exploreCodebase(context.Background(), dir, "runToken", 5)
	if strings.Contains(expOut, "compiled_tool") {
		t.Fatalf("expected extensionless binary to be skipped by explorer, got:\n%s", expOut)
	}
	if !strings.Contains(expOut, "main.go") {
		t.Fatalf("expected main.go in explorer output, got:\n%s", expOut)
	}

	refOut, _ := findSymbolReferences(context.Background(), dir, "runToken", 20)
	if strings.Contains(refOut, "compiled_tool") {
		t.Fatalf("expected extensionless binary to be skipped by find_references, got:\n%s", refOut)
	}
	if !strings.Contains(refOut, "main.go") {
		t.Fatalf("expected main.go in find_references output, got:\n%s", refOut)
	}

	// Verify UTF-8 non-ASCII identifier boundaries.
	if containsWholeWord("αrunToken()", "runToken") {
		t.Fatal("expected multi-byte Unicode letter prefix to prevent whole-word match")
	}
	if !containsWholeWord("/* café */ runToken()", "runToken") {
		t.Fatal("expected valid whole-word match after UTF-8 comment")
	}
}
