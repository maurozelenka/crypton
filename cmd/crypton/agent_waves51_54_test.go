package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCustomSASTRulesHotLoadAndOverride(t *testing.T) {
	ws := t.TempDir()
	ruleDir := filepath.Join(ws, ".crypton", "rules")
	if err := os.MkdirAll(ruleDir, 0o700); err != nil {
		t.Fatalf("mkdir rules: %v", err)
	}
	// 1. Add a valid custom rule + disable a built-in rule + include one broken regex warning.
	customJSON := `{
  "rules": [
    {
      "id": "CUST-CORP-SECRET",
      "category": "custom",
      "title": "Internal Corporate Bearer Token",
      "severity": "critical",
      "cwe": "CWE-798",
      "owasp": "A07:2021",
      "pattern": "CORP_INTERNAL_[A-Z0-9]{12}",
      "redact": true
    },
    {
      "id": "CRY-WEAK-HASH",
      "disabled": true
    },
    {
      "id": "CUST-BAD-REGEX",
      "title": "Broken",
      "pattern": "[unclosed"
    }
  ]
}`
	if err := os.WriteFile(filepath.Join(ruleDir, "corp.json"), []byte(customJSON), 0o600); err != nil {
		t.Fatalf("write custom rule: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ws, "service.go"), []byte(
		"package main\nconst tok = \"CORP_INTERNAL_998877665544\"\n",
	), 0o600); err != nil {
		t.Fatalf("write service.go: %v", err)
	}

	rules, sources, warns := loadEffectiveSecurityRules(ws)
	if len(warns) != 1 || warns[0].RuleID != "CUST-BAD-REGEX" {
		t.Fatalf("expected 1 warning for CUST-BAD-REGEX, got %+v", warns)
	}
	if sources["CUST-CORP-SECRET"] != "workspace" {
		t.Fatalf("expected workspace source for CUST-CORP-SECRET, got %q", sources["CUST-CORP-SECRET"])
	}
	for _, r := range rules {
		if r.ID == "CRY-WEAK-HASH" {
			t.Fatalf("expected CRY-WEAK-HASH to be disabled by custom workspace rule")
		}
	}

	// Verify runSecurityScan picks up custom rule and redacts token.
	rep, err := runSecurityScan(context.Background(), ws, "all", "", 50)
	if err != nil {
		t.Fatalf("runSecurityScan: %v", err)
	}
	foundCustom := false
	for _, h := range rep.Hits {
		if h.RuleID == "CUST-CORP-SECRET" {
			foundCustom = true
			if strings.Contains(h.Snippet, "CORP_INTERNAL_998877665544") || !strings.Contains(h.Snippet, "****") {
				t.Fatalf("expected custom secret to be redacted, got %q", h.Snippet)
			}
		}
	}
	if !foundCustom {
		t.Fatalf("expected CUST-CORP-SECRET hit in scan report, got %+v", rep.Hits)
	}

	// Verify post-edit security hook also enforces custom workspace rules.
	note, hookHits := scanEditedFilesSecurityHook(ws, []string{"service.go"})
	if note == "" || len(hookHits) != 1 || hookHits[0].RuleID != "CUST-CORP-SECRET" {
		t.Fatalf("expected post-edit security hook to catch custom rule, got hits=%+v", hookHits)
	}

	// Verify HTTP endpoint /api/agent/rules.
	srv := &Server{}
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3005/api/agent/rules?workspace="+ws, nil)
	req.RemoteAddr = "127.0.0.1:51234"
	rec := httptest.NewRecorder()
	srv.handleAgentRules(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleAgentRules status=%d body=%s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal rules response: %v", err)
	}
	if int(payload["customCount"].(float64)) < 1 {
		t.Fatalf("expected customCount >= 1, got %+v", payload)
	}
}

func TestGitDiffSecurityAuditorRealRepo(t *testing.T) {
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
	runGit("config", "user.email", "audit@crypton.local")
	runGit("config", "user.name", "Crypton Audit")

	// Commit legacy file with an old issue -- diff audit MUST NOT report legacy untouched lines!
	if err := os.WriteFile(filepath.Join(ws, "legacy.js"), []byte("function old(x){ return eval(x); }\n"), 0o600); err != nil {
		t.Fatalf("write legacy.js: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ws, "handler.go"), []byte("package main\nfunc health() {}\n"), 0o600); err != nil {
		t.Fatalf("write handler.go: %v", err)
	}
	runGit("add", ".")
	runGit("commit", "-m", "initial")

	// Now introduce ONLY a new regression + unguarded route + dependency change in working tree.
	if err := os.WriteFile(filepath.Join(ws, "handler.go"), []byte(
		"package main\nfunc health() {}\nconst k = \"AKIA9988776655443322\"\nfunc reg(mux *http.ServeMux) {\n\tmux.HandleFunc(\"/api/admin/drop\", dropAll)\n}\n",
	), 0o600); err != nil {
		t.Fatalf("update handler.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ws, "package.json"), []byte(`{"dependencies":{"axios":"1.7.0"}}`), 0o600); err != nil {
		t.Fatalf("write package.json: %v", err)
	}
	runGit("add", "package.json")

	rep, err := runGitDiffSecurityAudit(context.Background(), ws, "", false)
	if err != nil {
		t.Fatalf("runGitDiffSecurityAudit: %v", err)
	}
	if rep.Verdict != "BLOCK" {
		t.Fatalf("expected BLOCK verdict, got %s (hits=%+v)", rep.Verdict, rep.Hits)
	}
	for _, h := range rep.Hits {
		if h.File == "legacy.js" {
			t.Fatalf("diff auditor must ignore untouched legacy.js, got %+v", h)
		}
	}
	if len(rep.Hits) != 1 || rep.Hits[0].RuleID != "SEC-AWS-KEY" || rep.Hits[0].Line != 3 {
		t.Fatalf("expected single SEC-AWS-KEY hit at handler.go:3, got %+v", rep.Hits)
	}
	if len(rep.NewRoutes) != 1 || rep.NewRoutes[0].Line != 5 {
		t.Fatalf("expected 1 new unguarded route alert at line 5, got %+v", rep.NewRoutes)
	}
	if len(rep.DependencyChanges) != 1 || rep.DependencyChanges[0] != "package.json" {
		t.Fatalf("expected package.json dependency change, got %+v", rep.DependencyChanges)
	}
	if !strings.Contains(rep.PRReviewMarkdown, "Verdict: **BLOCK**") {
		t.Fatalf("expected markdown PR review header, got %q", rep.PRReviewMarkdown)
	}
}

func TestCacheFriendlyPromptSplitAdaptiveRouterAndTelemetry(t *testing.T) {
	static := []string{"You are Crypton Agent", "Role: Blue Team SOC", "Toolchain: Go"}
	p1 := buildCacheFriendlySystemPrompt(static, []string{"git branch: main (clean)"})
	p2 := buildCacheFriendlySystemPrompt(static, []string{"git branch: main (2 modified)"})
	if p1.PrefixHash != p2.PrefixHash {
		t.Fatalf("static prefix hash changed when only dynamic tail changed: %s vs %s", p1.PrefixHash, p2.PrefixHash)
	}
	if !strings.Contains(p2.combinedSystemMessage(), "[Turn-Specific Dynamic Context]") {
		t.Fatalf("expected dynamic context separator in combined prompt")
	}

	store := newPersistentTelemetryStore(filepath.Join(t.TempDir(), "telemetry.json"))
	hit1 := store.checkAndRememberPrefix("/repo/a", "gpt-5", p1.PrefixHash)
	hit2 := store.checkAndRememberPrefix("/repo/a", "gpt-5", p2.PrefixHash)
	if hit1 || !hit2 {
		t.Fatalf("expected miss then hit on identical static prefix, got hit1=%v hit2=%v", hit1, hit2)
	}

	quickPlan := routeAdaptiveTurnBudget("what port does this use?", "code", "code-general", "openai", "o3-mini", "xhigh", 0, 10, p1, false)
	if quickPlan.Complexity != "quick" || quickPlan.EffectiveMaxSteps != 4 || quickPlan.EffectiveEffort != "high" {
		t.Fatalf("unexpected quick router plan: %+v", quickPlan)
	}
	deepPlan := routeAdaptiveTurnBudget("Run a complete OWASP + STRIDE security audit across this repo", "red", "red-appsec", "openai", "gpt-4o", "", 0, 80, p2, true)
	if deepPlan.Complexity != "deep" || deepPlan.EffectiveMaxSteps != 14 || !deepPlan.PrefixCacheHit {
		t.Fatalf("unexpected deep router plan: %+v", deepPlan)
	}

	store.recordTurn(turnTelemetrySample{
		Model:          "o3-mini",
		Provider:       "openai",
		Domain:         "blue",
		Steps:          3,
		EstInputTokens: 2400,
		EstOutTokens:   450,
		SavedChars:     4000,
		PrefixCacheHit: false,
		ToolsRun:       5,
		DurationMs:     1200,
	})
	store.recordTurn(turnTelemetrySample{
		Model:          "o3-mini",
		Provider:       "openai",
		Domain:         "blue",
		Steps:          2,
		EstInputTokens: 2100,
		EstOutTokens:   300,
		SavedChars:     2000,
		PrefixCacheHit: true,
		ToolsRun:       3,
		DurationMs:     800,
	})

	// Reload from disk in a fresh store instance to prove durable atomic persistence.
	reloaded := newPersistentTelemetryStore(store.path)
	snap := reloaded.summary()
	if snap.TotalTurns != 2 || snap.PrefixCacheHitRatePct != 50 || snap.SavedCompactionTokens != 1500 || snap.ByDomain["blue"] != 2 {
		t.Fatalf("unexpected persisted telemetry snapshot: %+v", snap)
	}
}

func TestParallelCyberPipelineAnd10SuiteBenchmark(t *testing.T) {
	ws := t.TempDir()
	_ = os.WriteFile(filepath.Join(ws, "app.js"), []byte("const x = eval(userInput);\n"), 0o600)
	_ = os.WriteFile(filepath.Join(ws, "package.json"), []byte(`{"dependencies":{"lodash":"*"}}`), 0o600)

	rep, err := runCyberAuditPipeline(context.Background(), ws, "full_audit", false, false)
	if err != nil {
		t.Fatalf("runCyberAuditPipeline: %v", err)
	}
	if len(rep.Stages) < 5 {
		t.Fatalf("expected >= 5 parallel stages, got %d (%+v)", len(rep.Stages), rep.Stages)
	}
	if rep.Scan == nil || len(rep.Scan.Hits) == 0 || rep.SBOM == nil || rep.SBOM.RiskyCount == 0 {
		t.Fatalf("expected scan hit + risky SBOM in pipeline report: %+v", rep)
	}
	if rep.Grade == "" || !strings.Contains(rep.ExecutiveBrief, "Crypton Parallel Cyber Audit Pipeline") {
		t.Fatalf("unexpected pipeline brief/grade: grade=%q", rep.Grade)
	}

	// Verify >=10-suite self-benchmark passes 100%.
	bench := runCyberEngineBenchmark(context.Background())
	if bench.TotalCases < 10 || bench.PassedCases != bench.TotalCases || bench.PassRatePct != 100 {
		t.Fatalf("expected >=10 suites 100%% cyber benchmark, got %d/%d (%d%%): %+v",
			bench.PassedCases, bench.TotalCases, bench.PassRatePct, bench.Cases)
	}
}
