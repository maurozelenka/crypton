package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMultiLanguageImpactGraphAndHTTP(t *testing.T) {
	ws := t.TempDir()
	// Create multi-hop TS/JS + Go + Python dependency graph.
	_ = os.MkdirAll(filepath.Join(ws, "src", "auth"), 0o755)
	_ = os.MkdirAll(filepath.Join(ws, "src", "api"), 0o755)
	_ = os.WriteFile(filepath.Join(ws, "src", "auth", "token.ts"), []byte("export function verifyJwt(t: string) { return t.length > 0; }\n"), 0o600)
	_ = os.WriteFile(filepath.Join(ws, "src", "api", "middleware.ts"), []byte("import { verifyJwt } from '../auth/token';\nexport const guard = verifyJwt;\n"), 0o600)
	_ = os.WriteFile(filepath.Join(ws, "src", "api", "routes.ts"), []byte("import { guard } from './middleware';\nexport const handler = guard;\n"), 0o600)
	_ = os.WriteFile(filepath.Join(ws, "src", "api", "routes.test.ts"), []byte("import { handler } from './routes';\nconsole.log(handler);\n"), 0o600)

	rep, err := analyzeWorkspaceImpact(context.Background(), ws, []string{"src/auth/token.ts"}, 4)
	if err != nil {
		t.Fatalf("analyzeWorkspaceImpact: %v", err)
	}
	if len(rep.DirectImporters) != 1 || rep.DirectImporters[0] != "src/api/middleware.ts" {
		t.Fatalf("expected direct importer src/api/middleware.ts, got %+v", rep.DirectImporters)
	}
	if len(rep.Impacted) != 3 {
		t.Fatalf("expected 3 transitive impacted files (middleware, routes, routes.test), got %+v", rep.Impacted)
	}
	if len(rep.RecommendedTests) != 1 || rep.RecommendedTests[0] != "src/api/routes.test.ts" {
		t.Fatalf("expected recommended test src/api/routes.test.ts, got %+v", rep.RecommendedTests)
	}
	if len(rep.SecurityHotspots) < 2 {
		t.Fatalf("expected security hotspots flagged for auth/middleware/routes, got %+v", rep.SecurityHotspots)
	}
	if !strings.Contains(rep.MermaidGraph, "flowchart RL") || !strings.Contains(rep.MermaidGraph, "(TARGET)") {
		t.Fatalf("expected Mermaid graph with TARGET marker, got %q", rep.MermaidGraph)
	}

	// Verify /api/agent/impact HTTP endpoint.
	srv := &Server{}
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3005/api/agent/impact?workspace="+ws+"&path=src/auth/token.ts", nil)
	req.RemoteAddr = "127.0.0.1:52111"
	rec := httptest.NewRecorder()
	srv.handleAgentImpact(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleAgentImpact status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestIsolatedGitWorktreeSandboxLifecycle(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary unavailable")
	}
	ws := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = ws
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	runGit("init")
	runGit("config", "user.email", "wt@crypton.local")
	runGit("config", "user.name", "Crypton Worktree")
	_ = os.WriteFile(filepath.Join(ws, "main.go"), []byte("package main\nfunc main(){}\n"), 0o600)
	runGit("add", ".")
	runGit("commit", "-m", "init")

	// Reject path traversal or invalid names.
	if _, err := createIsolatedWorktree(context.Background(), ws, "../escape", "HEAD"); err == nil {
		t.Fatalf("expected path traversal worktree name to fail")
	}

	entry, err := createIsolatedWorktree(context.Background(), ws, "sec-fix", "HEAD")
	if err != nil {
		t.Fatalf("createIsolatedWorktree: %v", err)
	}
	if entry.Branch != "crypton/wt-sec-fix" || !entry.IsCrypton {
		t.Fatalf("unexpected worktree entry: %+v", entry)
	}

	// Duplicate branch/name must be blocked (sharedCheckoutGuard protection).
	if _, err := createIsolatedWorktree(context.Background(), ws, "sec-fix", "HEAD"); err == nil {
		t.Fatalf("expected duplicate worktree creation to be blocked")
	}

	// Edit a file inside the isolated worktree without touching the main workspace.
	_ = os.WriteFile(filepath.Join(entry.Path, "main.go"), []byte("package main\nfunc main(){ println(\"patched\") }\n"), 0o600)
	st, patch, err := diffIsolatedWorktree(context.Background(), ws, "sec-fix")
	if err != nil || !strings.Contains(patch, "patched") || !strings.Contains(st, "main.go") {
		t.Fatalf("expected diff in isolated worktree, err=%v st=%q patch=%q", err, st, patch)
	}

	// Main workspace file must remain untouched!
	origRaw, _ := os.ReadFile(filepath.Join(ws, "main.go"))
	if strings.Contains(string(origRaw), "patched") {
		t.Fatalf("isolated worktree edit leaked into primary workspace!")
	}

	entries, err := listGitWorktrees(context.Background(), ws)
	if err != nil || len(entries) < 2 {
		t.Fatalf("expected >= 2 worktrees (primary + sec-fix), err=%v entries=%+v", err, entries)
	}

	if err := removeIsolatedWorktree(context.Background(), ws, "sec-fix", true); err != nil {
		t.Fatalf("removeIsolatedWorktree: %v", err)
	}
}

func TestProviderCircuitBreakerStateMachineAndHealthyFallback(t *testing.T) {
	now := time.Unix(1700000000, 0)
	cb := newProviderCircuitBreaker(2, 30*time.Second, 120*time.Second)
	cb.nowFn = func() time.Time { return now }

	if ok, _ := cb.allow("openai", "https://api.a.local", "m-bad"); !ok {
		t.Fatalf("expected closed circuit initially")
	}
	st1 := cb.recordFailure("openai", "https://api.a.local", "m-bad", "HTTP 429")
	if st1 != circuitClosed {
		t.Fatalf("expected closed after 1 failure (threshold 2), got %s", st1)
	}
	st2 := cb.recordFailure("openai", "https://api.a.local", "m-bad", "HTTP 429")
	if st2 != circuitOpen {
		t.Fatalf("expected open after 2 failures, got %s", st2)
	}
	if ok, reason := cb.allow("openai", "https://api.a.local", "m-bad"); ok || !strings.Contains(reason, "circuit open") {
		t.Fatalf("expected allow=false while open, got ok=%v reason=%q", ok, reason)
	}

	// fallbackChain.nextHealthy MUST skip m-bad and return m-good immediately!
	fc := newFallbackChain([]modelFallbackSpec{
		{Provider: "openai", BaseURL: "https://api.a.local", Model: "m-bad"},
		{Provider: "openai", BaseURL: "https://api.b.local", Model: "m-good"},
	})
	picked, ok := fc.nextHealthy(cb)
	if !ok || picked.Model != "m-good" {
		t.Fatalf("expected nextHealthy to skip open m-bad and pick m-good, got ok=%v picked=%+v", ok, picked)
	}

	// Advance clock past 30s cooldown -> transitions to Half-Open and allows probe.
	now = now.Add(35 * time.Second)
	if ok, _ := cb.allow("openai", "https://api.a.local", "m-bad"); !ok {
		t.Fatalf("expected half-open probe allowed after cooldown")
	}
	cb.recordSuccess("openai", "https://api.a.local", "m-bad")
	snap := cb.snapshot()
	if len(snap) != 1 || snap[0].State != circuitClosed || snap[0].TotalSuccesses != 1 {
		t.Fatalf("expected closed circuit after half-open success, got %+v", snap)
	}
}

func TestSignedEngagementBundleTamperCheckCIGateAnd12SuiteBenchmark(t *testing.T) {
	ws := t.TempDir()
	_ = os.WriteFile(filepath.Join(ws, "go.mod"), []byte("module example.com/app\n\ngo 1.24\n"), 0o600)
	_ = os.WriteFile(filepath.Join(ws, "package.json"), []byte(`{"name":"web"}`), 0o600)
	_ = os.WriteFile(filepath.Join(ws, "requirements.txt"), []byte("fastapi==0.115.0\n"), 0o600)
	_ = os.WriteFile(filepath.Join(ws, "Dockerfile"), []byte("FROM golang:1.24-alpine\nUSER app\n"), 0o600)

	// 1. Hardened CI Gate generator detects all 4 stacks & enforces least-privilege permissions.
	yamlText, stacks := generateHardenedCISecurityGate(ws)
	if len(stacks) != 4 {
		t.Fatalf("expected 4 detected stacks (go, node, python, docker), got %v", stacks)
	}
	for _, want := range []string{"permissions:", "contents: read", "govulncheck", "npm audit", "pip-audit", "bandit", "container-hardening"} {
		if !strings.Contains(yamlText, want) {
			t.Fatalf("CI gate YAML missing expected control %q", want)
		}
	}

	// 2. Signed Engagement Bundle export + HTTP tamper verification.
	bundle, err := buildSignedEngagementBundle(ws)
	if err != nil {
		t.Fatalf("buildSignedEngagementBundle: %v", err)
	}
	vOK := verifySignedEngagementBundle(bundle)
	if !vOK.Valid || len(vOK.TamperedSections) != 0 {
		t.Fatalf("expected valid bundle, got %+v", vOK)
	}

	// Tamper with memoryFacts section and verify via HTTP POST /api/agent/bundle/verify.
	bundle.MemoryFacts = append(bundle.MemoryFacts, memoryFact{ID: "forged", Key: "k", Value: "v"})
	rawTampered, _ := json.Marshal(bundle)
	srv := &Server{}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/bundle/verify", bytes.NewReader(rawTampered))
	req.RemoteAddr = "127.0.0.1:53111"
	rec := httptest.NewRecorder()
	srv.handleAgentBundleVerify(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleAgentBundleVerify status=%d body=%s", rec.Code, rec.Body.String())
	}
	var vBad bundleVerifyResult
	if err := json.Unmarshal(rec.Body.Bytes(), &vBad); err != nil {
		t.Fatalf("unmarshal verify result: %v", err)
	}
	if vBad.Valid || len(vBad.TamperedSections) != 1 || vBad.TamperedSections[0] != "memoryFacts" {
		t.Fatalf("expected tampered memoryFacts detection, got %+v", vBad)
	}

	// 3. Full self-benchmark passes 100% (>=12 suites).
	bench := runCyberEngineBenchmark(context.Background())
	if bench.TotalCases < 12 || bench.PassedCases != bench.TotalCases || bench.PassRatePct != 100 {
		t.Fatalf("expected >=12 suites 100%% self-benchmark, got %d/%d (%d%%): %+v",
			bench.PassedCases, bench.TotalCases, bench.PassRatePct, bench.Cases)
	}
}
