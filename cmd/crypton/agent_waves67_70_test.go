package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestWave67OfflineDemoLabCreationAndEndToEndAudit(t *testing.T) {
	labDir := filepath.Join(t.TempDir(), "crypton-demo-lab")
	payload, _ := json.Marshal(map[string]string{"path": labDir})
	srv := &Server{}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/demo/create", bytes.NewReader(payload))
	req.RemoteAddr = "127.0.0.1:56101"
	rec := httptest.NewRecorder()
	srv.handleAgentDemoCreate(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleAgentDemoCreate status=%d body=%s", rec.Code, rec.Body.String())
	}
	var created demoLabResult
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || len(created.Files) < 8 || !created.SafeOffline {
		t.Fatalf("unexpected demo lab result: err=%v res=%+v", err, created)
	}

	// Run full parallel pipeline + supply-chain + triage + DFIR log triage on the generated demo lab!
	pipeRep, err := runCyberAuditPipeline(context.Background(), labDir, "full_audit", false, false)
	if err != nil || pipeRep.Scan == nil || len(pipeRep.Scan.Hits) < 5 || pipeRep.CustomRules < 1 {
		t.Fatalf("demo lab pipeline failed: err=%v rep=%+v", err, pipeRep)
	}
	tr := triageSecurityHits(labDir, pipeRep.Scan.Hits)
	if tr.SuppressedCount < 1 || tr.HighConfidence < 3 {
		t.Fatalf("expected demo lab to showcase both suppressed FP and high-confidence hits, got %+v", tr)
	}
	scRep, err := auditWorkspaceSupplyChain(context.Background(), labDir)
	if err != nil || scRep.AlertCount < 1 {
		t.Fatalf("expected supply-chain alert in demo lab, err=%v rep=%+v", err, scRep)
	}
	logRaw, err := os.ReadFile(filepath.Join(labDir, "logs", "access.log"))
	if err != nil {
		t.Fatalf("read demo log: %v", err)
	}
	dfir := analyzeLogsReader("logs/access.log", bytes.NewReader(logRaw), 100)
	if len(dfir.Alerts) < 2 || len(dfir.TopIPs) < 1 || dfir.TopIPs[0].Defanged != "203[.]0[.]113[.]42" {
		t.Fatalf("expected DFIR alerts & defanged IP in demo lab, got %+v", dfir)
	}
}

func TestWave68ShannonEntropyAndGitHistorySecretScanner(t *testing.T) {
	// 1. Unit checks for Shannon entropy detector & FP guards.
	hit, ok := detectEntropySecretsInLine("auth.go", 12, `const signing_key = "kP9vR2mX7qL4wN8bT1cZ6fH3jD5yS0aE"`)
	if !ok || hit.Entropy < 3.5 || strings.Contains(hit.Snippet, "kP9vR2mX7qL4wN8bT1cZ6fH3jD5yS0aE") || !strings.Contains(hit.Snippet, "****") {
		t.Fatalf("expected redacted high-entropy hit, got ok=%v hit=%+v", ok, hit)
	}
	for _, fpLine := range []string{
		`const token = "550e8400-e29b-41d4-a716-446655440000"`,
		`const api_key = os.Getenv("PROD_API_KEY_LONG_NAME")`,
		`const secret = "placeholder_dummy_value_12345678"`,
		`// const token = "kP9vR2mX7qL4wN8bT1cZ6fH3jD5yS0aE"`,
	} {
		if h, bad := detectEntropySecretsInLine("fp.go", 1, fpLine); bad {
			t.Fatalf("false positive on %q: %+v", fpLine, h)
		}
	}

	// 2. Real Git repo: commit secret -> delete it in commit #2 -> scanGitHistorySecrets catches & redacts it!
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
	runGit("config", "user.email", "hist@crypton.local")
	runGit("config", "user.name", "Crypton History")

	_ = os.WriteFile(filepath.Join(ws, "config.go"), []byte("package cfg\nconst client_secret = \"zQ8mN3pV6xK2wR9tB5fH1jL7cD4yS0eA\"\n"), 0o600)
	runGit("add", ".")
	runGit("commit", "-m", "accidentally committed secret")

	_ = os.WriteFile(filepath.Join(ws, "config.go"), []byte("package cfg\nimport \"os\"\nvar client_secret = os.Getenv(\"CLIENT_SECRET\")\n"), 0o600)
	runGit("add", ".")
	runGit("commit", "-m", "remove hardcoded secret")

	payload, _ := json.Marshal(map[string]any{"workspace": ws, "commits": 10})
	srv := &Server{}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/git/history-secrets", bytes.NewReader(payload))
	req.RemoteAddr = "127.0.0.1:56102"
	rec := httptest.NewRecorder()
	srv.handleAgentGitHistorySecrets(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleAgentGitHistorySecrets status=%d body=%s", rec.Code, rec.Body.String())
	}
	var rep gitHistorySecretsReport
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil || rep.TotalHits < 1 {
		t.Fatalf("expected historical secret hit, err=%v rep=%+v", err, rep)
	}
	if strings.Contains(rec.Body.String(), "zQ8mN3pV6xK2wR9tB5fH1jL7cD4yS0eA") {
		t.Fatalf("raw historical secret must NEVER appear unredacted in response!")
	}
}

func TestWave69ParallelOmniSearchAcrossAllSources(t *testing.T) {
	ws := t.TempDir()
	_ = os.WriteFile(filepath.Join(ws, "auth_guard.go"), []byte("package main\nfunc verifySentinelToken() bool { return true }\n"), 0o600)
	_, _ = upsertWorkspaceMemoryFact(ws, memoryFact{
		Category: "security_decision",
		Key:      "sentinel-jwt-rule",
		Value:    "All sentinel tokens must expire in 15m",
	})

	origFindings := defaultFindings
	defaultFindings = newFindingsStore(filepath.Join(ws, "findings.json"))
	defer func() { defaultFindings = origFindings }()
	_, _ = defaultFindings.add(securityFinding{
		Workspace: ws,
		Title:     "Sentinel token replay gap",
		Severity:  "high",
		File:      "auth_guard.go",
		Lines:     "2",
	})

	srv := &Server{}
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3005/api/agent/omni-search?workspace="+ws+"&q=sentinel", nil)
	req.RemoteAddr = "127.0.0.1:56103"
	rec := httptest.NewRecorder()
	srv.handleAgentOmniSearch(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleAgentOmniSearch status=%d body=%s", rec.Code, rec.Body.String())
	}
	var rep omniSearchReport
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal omni-search: %v", err)
	}
	if rep.Counts["symbol"] < 1 || rep.Counts["memory"] < 1 || rep.Counts["finding"] < 1 {
		t.Fatalf("expected omni-search hits across symbol, memory, and finding, got counts=%+v hits=%+v", rep.Counts, rep.Hits)
	}
}

func TestWave70Benchmark16of16AndConcurrencyStress(t *testing.T) {
	// 1. Full 16/16 self-benchmark must pass 100%.
	bench := runCyberEngineBenchmark(context.Background())
	if bench.TotalCases != 16 || bench.PassedCases != 16 || bench.PassRatePct != 100 {
		t.Fatalf("expected 16/16 (100%%) self-benchmark, got %d/%d (%d%%): %+v",
			bench.PassedCases, bench.TotalCases, bench.PassRatePct, bench.Cases)
	}

	// 2. Concurrency stress test across atomic persistence, SHA-256 audit chain,
	// telemetry store, suppressions, index cache, and parallel cyber pipeline.
	ws := t.TempDir()
	_ = os.WriteFile(filepath.Join(ws, "app.go"), []byte("package main\nfunc StressHandler() {}\n"), 0o600)
	_ = os.WriteFile(filepath.Join(ws, "package.json"), []byte(`{"dependencies":{"express":"^4.19.0"}}`), 0o600)

	auditStore := newPolicyAuditStore(filepath.Join(ws, "stress_audit.json"))
	telemStore := newPersistentTelemetryStore(filepath.Join(ws, "stress_telemetry.json"))
	var idxCache indexCache

	const workers = 12
	var wg sync.WaitGroup
	errCh := make(chan error, workers*4)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			auditStore.record(auditLogEntry{
				Workspace: ws,
				Tool:      "read_file",
				Target:    fmt.Sprintf("f-%d.go", id),
				Decision:  "allowed",
			})
			telemStore.recordTurn(turnTelemetrySample{
				Model:          "stress-model",
				Domain:         "blue",
				Steps:          2,
				EstInputTokens: 500,
				EstOutTokens:   100,
				PrefixCacheHit: id%2 == 0,
				DurationMs:     50,
			})
			if _, err := addWorkspaceSuppression(ws, findingSuppression{
				RuleID: fmt.Sprintf("RULE-%d", id),
				Reason: "concurrent stress test",
			}); err != nil {
				errCh <- fmt.Errorf("suppression %d: %w", id, err)
			}
			if _, err := idxCache.scan(context.Background(), ws, id%3 == 0); err != nil {
				errCh <- fmt.Errorf("index scan %d: %w", id, err)
			}
			if id < 4 {
				if _, err := runCyberAuditPipeline(context.Background(), ws, "full_audit", false, false); err != nil {
					errCh <- fmt.Errorf("pipeline %d: %w", id, err)
				}
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrency stress failure: %v", err)
	}

	// Verify zero corruption and intact SHA-256 chain after concurrent writes!
	chainCheck := auditStore.verifyChain()
	if !chainCheck.Valid || chainCheck.Checked != workers {
		t.Fatalf("SHA-256 audit chain broken under concurrency: %+v", chainCheck)
	}
	tSnap := telemStore.summary()
	if tSnap.TotalTurns != workers {
		t.Fatalf("expected %d telemetry turns under concurrency, got %d", workers, tSnap.TotalTurns)
	}
	supps := loadWorkspaceSuppressions(ws)
	if len(supps) != workers {
		t.Fatalf("expected %d suppressions persisted without loss, got %d", workers, len(supps))
	}
}
