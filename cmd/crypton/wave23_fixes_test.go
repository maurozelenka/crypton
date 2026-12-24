package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLiveOutputCapturesFinalTailBeyondLiveStreamCap(t *testing.T) {
	var summary terminalOutput
	emittedBytes := 0
	lo := &liveOutput{
		capture:   &summary,
		remaining: 256, // tiny live UI cap to simulate crossing the 256 KiB live display limit
		emit: func(s string) {
			emittedBytes += len(s)
		},
	}

	_, _ = lo.Write([]byte("HEAD_START_MARKER\n"))
	chunk := []byte(strings.Repeat("verbose build log line 0123456789\n", 400))
	_, _ = lo.Write(chunk)
	_, _ = lo.Write([]byte("FINAL_ROOT_CAUSE_ERROR: undefined symbol FooBar\n"))
	lo.flushCarry()

	got := summary.String()
	if !strings.Contains(got, "HEAD_START_MARKER") {
		t.Fatalf("expected opening head marker preserved, got len=%d", len(got))
	}
	if !strings.Contains(got, "FINAL_ROOT_CAUSE_ERROR: undefined symbol FooBar") {
		t.Fatalf("expected final tail error preserved even after live stream limit reached, got:\n%s", got)
	}
	if emittedBytes > 320 {
		t.Fatalf("expected live stream emissions to stay capped near 256 bytes, got %d", emittedBytes)
	}
}

func TestDeleteModelInDirUnlinksExternalGGUFWithoutDeletingSource(t *testing.T) {
	modelsDir := t.TempDir()
	externalDir := t.TempDir()
	extFile := filepath.Join(externalDir, "user-owned-model.gguf")
	if err := os.WriteFile(extFile, []byte("GGUF_FAKE_DATA"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkMeta := nativeModelMeta{
		Name:         "MyExternalModel",
		Repo:         "local-file",
		Filename:     "user-owned-model.gguf",
		ExternalPath: extFile,
	}
	metaBytes, _ := json.Marshal(linkMeta)
	linkPath := filepath.Join(modelsDir, "MyExternalModel.gguf.link.json")
	if err := os.WriteFile(linkPath, metaBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	unloadedPath := ""
	if err := deleteModelInDir(modelsDir, "MyExternalModel", func(p string) error {
		unloadedPath = p
		return nil
	}); err != nil {
		t.Fatalf("deleteModelInDir failed: %v", err)
	}
	if unloadedPath != extFile {
		t.Fatalf("expected unload callback for %q, got %q", extFile, unloadedPath)
	}
	if _, err := os.Stat(linkPath); !os.IsNotExist(err) {
		t.Fatal("expected .link.json metadata file to be removed")
	}
	if _, err := os.Stat(extFile); err != nil {
		t.Fatalf("CRITICAL: external user-owned .gguf must NOT be deleted on unlink: %v", err)
	}

	// Managed GGUF inside modelsDir SHOULD be deleted along with its sidecars.
	managed := filepath.Join(modelsDir, "local-qwen.gguf")
	_ = os.WriteFile(managed, []byte("GGUF"), 0o600)
	_ = os.WriteFile(managed+".meta.json", []byte(`{"name":"LocalQwen"}`), 0o600)
	_ = os.WriteFile(managed+".part", []byte("partial"), 0o600)
	if err := deleteModelInDir(modelsDir, "LocalQwen", nil); err != nil {
		t.Fatalf("managed delete failed: %v", err)
	}
	for _, p := range []string{managed, managed + ".meta.json", managed + ".part"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("expected managed file %s to be deleted", p)
		}
	}
}

func TestWorkspaceSearchFilesContextSkipsBinariesAndHonorsCancel(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "ok.go"), []byte("package app\n// needleSymbol\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "binary_blob"), append([]byte{0x00, 0x01, 0x02}, []byte("needleSymbol")...), 0o600)

	out, _ := workspaceSearchFilesContext(context.Background(), dir, "needleSymbol", "", false)
	if strings.Contains(out, "binary_blob") {
		t.Fatalf("expected extensionless binary skipped, got:\n%s", out)
	}
	if !strings.Contains(out, "ok.go:2:") {
		t.Fatalf("expected ok.go match, got:\n%s", out)
	}

	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	cOut, cSum := workspaceSearchFilesContext(cancelledCtx, dir, "needleSymbol", "", false)
	if cSum != "Cancelled" || !strings.HasPrefix(cOut, "Error:") {
		t.Fatalf("expected Cancelled result on cancelled context, got %q (%q)", cOut, cSum)
	}
}
