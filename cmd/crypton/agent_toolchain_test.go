package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDetectProjectToolchainGoAndClientNode(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n\ngo 1.24\n"), 0o644)
	clientDir := filepath.Join(dir, "client")
	_ = os.MkdirAll(clientDir, 0o755)
	_ = os.WriteFile(filepath.Join(clientDir, "package.json"), []byte(`{"scripts":{"build":"vite build","test":"vitest"}}`), 0o644)
	_ = os.WriteFile(filepath.Join(clientDir, "pnpm-lock.yaml"), []byte("lockfileVersion: 9\n"), 0o644)

	out := detectProjectToolchain(dir)
	if !strings.Contains(out, "Go (go test ./...") {
		t.Fatalf("expected Go toolchain, got %q", out)
	}
	if !strings.Contains(out, "Node/client (pnpm run test, pnpm run build)") {
		t.Fatalf("expected Node/client pnpm commands, got %q", out)
	}
}
