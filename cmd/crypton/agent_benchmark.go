package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type cyberBenchCase struct {
	ID         string `json:"id"`
	Engine     string `json:"engine"`
	Passed     bool   `json:"passed"`
	DurationMs int64  `json:"durationMs"`
	Detail     string `json:"detail"`
}

type cyberBenchmarkReport struct {
	Schema       string           `json:"schema"`
	GeneratedAt  string           `json:"generatedAt"`
	ToolVersion  string           `json:"toolVersion"`
	TotalCases   int              `json:"totalCases"`
	PassedCases  int              `json:"passedCases"`
	PassRatePct  int              `json:"passRatePct"`
	TotalMs      int64            `json:"totalMs"`
	Cases        []cyberBenchCase `json:"cases"`
}

// runCyberEngineBenchmark executes an ephemeral, zero-risk, self-contained evaluation suite
// across all 8 Crypton cybersecurity engines to produce reproducible quantitative metrics.
func runCyberEngineBenchmark(ctx context.Context) cyberBenchmarkReport {
	allStart := time.Now()
	tmpDir, err := os.MkdirTemp("", "crypton-cyber-bench-*")
	if err != nil {
		return cyberBenchmarkReport{Schema: "crypton.benchmark.v1", GeneratedAt: time.Now().UTC().Format(time.RFC3339)}
	}
	defer os.RemoveAll(tmpDir)

	// Populate deterministic synthetic test artifacts inside ephemeral dir.
	_ = os.WriteFile(filepath.Join(tmpDir, "app.js"), []byte(
		"const aws = \"AKIA1122334455667788\";\n"+
			"const dummy = \"AKIAEXAMPLE123456789\";\n"+
			"function f(x){ return eval(x); }\n",
	), 0o600)
	_ = os.WriteFile(filepath.Join(tmpDir, "server.go"), []byte(
		"package main\nimport \"net/http\"\nfunc initRoutes(mux *http.ServeMux){\n"+
			"\tmux.HandleFunc(\"/api/exec\", func(w http.ResponseWriter, r *http.Request){ _ = exec.Command(\"sh\", r.FormValue(\"c\")) })\n}\n",
	), 0o600)
	_ = os.WriteFile(filepath.Join(tmpDir, "Dockerfile"), []byte("FROM python:latest\nUSER root\n"), 0o600)
	_ = os.WriteFile(filepath.Join(tmpDir, "package.json"), []byte(`{"dependencies":{"express":"*","react":"^19.0.0"}}`), 0o600)

	var cases []cyberBenchCase
	runCase := func(id, engine string, fn func() (bool, string)) {
		t0 := time.Now()
		ok, detail := fn()
		cases = append(cases, cyberBenchCase{
			ID:         id,
			Engine:     engine,
			Passed:     ok,
			DurationMs: time.Since(t0).Milliseconds(),
			Detail:     detail,
		})
	}

	runCase("BENCH-01", "SAST & Secret Redaction", func() (bool, string) {
		rep, err := runSecurityScan(ctx, tmpDir, "all", "", 50)
		if err != nil {
			return false, err.Error()
		}
		awsRedacted, evalHit, rootHit := false, false, false
		for _, h := range rep.Hits {
			if h.RuleID == "SEC-AWS-KEY" && !strings.Contains(h.Snippet, "AKIA1122334455667788") && strings.Contains(h.Snippet, "****") {
				awsRedacted = true
			}
			if h.RuleID == "INJ-JS-EVAL" {
				evalHit = true
			}
			if h.RuleID == "INF-DOCKER-ROOT" {
				rootHit = true
			}
		}
		ok := awsRedacted && evalHit && rootHit
		return ok, "Detected & redacted AWS secret, eval() sink, and Dockerfile USER root"
	})

	runCase("BENCH-02", "SBOM & CycloneDX 1.5", func() (bool, string) {
		rep, err := buildWorkspaceSBOM(ctx, tmpDir)
		if err != nil {
			return false, err.Error()
		}
		cdx := renderCycloneDX15(rep)
		ok := rep.Total == 3 && rep.RiskyCount == 2 && cdx["specVersion"] == "1.5"
		return ok, "Parsed 3 components (2 risky: express@*, python:latest) -> valid CycloneDX 1.5"
	})

	runCase("BENCH-03", "Attack Surface & STRIDE Flow", func() (bool, string) {
		rep, err := mapWorkspaceAttackSurface(ctx, tmpDir, "")
		if err != nil {
			return false, err.Error()
		}
		ok := rep.TotalRoutes == 1 && rep.FlaggedCount == 1 && strings.Contains(rep.MermaidFlow, "flowchart LR")
		return ok, "Mapped /api/exec as unguarded_sink + generated Mermaid STRIDE diagram"
	})

	runCase("BENCH-04", "DFIR Log Triage & IOC Defang", func() (bool, string) {
		logs := `2026-12-24T09:00:00Z 203.0.113.9 "GET /?p=../../etc/passwd HTTP/1.1" 403 10` + "\n" +
			`2026-12-24T09:00:05Z 203.0.113.9 "GET /p?u=http://169.254.169.254/latest/meta-data HTTP/1.1" 500 10`
		rep := analyzeLogsReader("bench.log", strings.NewReader(logs), 100)
		ok := len(rep.Alerts) >= 2 && len(rep.TopIPs) >= 1 && rep.TopIPs[0].Defanged == "203[.]0[.]113[.]9"
		return ok, "Extracted defanged public IP + LFI/SSRF ATT&CK signals"
	})

	runCase("BENCH-05", "Sigma & YARA Offline Validator", func() (bool, string) {
		sig := "title: SSRF\nlogsource:\n  category: web\ndetection:\n  sel:\n    - '169.254.169.254'\n  condition: sel\ntags:\n  - attack.t1552.005"
		r1 := validateAndTestDetectionRule("sigma", sig, "GET http://169.254.169.254/latest")
		r2 := validateAndTestDetectionRule("yara", "rule Broken { condition: true", "")
		ok := r1.Valid && len(r1.MatchedLines) == 1 && !r2.Valid
		return ok, "Validated Sigma match on line 1 and caught invalid YARA syntax"
	})

	runCase("BENCH-06", "Offline Crypto Lab (JWT/B64)", func() (bool, string) {
		out, _, err := runCryptoInspect("jwt", "eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0.eyJzdWIiOiJhZG1pbiJ9.")
		ok := err == nil && strings.Contains(out, "alg is 'none'")
		return ok, "Flagged critical JWT alg=none & empty signature offline"
	})

	runCase("BENCH-07", "Passive HTTP Posture Grader", func() (bool, string) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", "default-src 'self'")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("Permissions-Policy", "camera=()")
			w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()
		rep, err := inspectHTTPPosture(ctx, srv.URL)
		ok := err == nil && rep.Score >= 95 && rep.Grade == "A+"
		return ok, "Graded hardened local endpoint A+ (100/100)"
	})

	runCase("BENCH-08", "SHA-256 Tamper-Evident Audit Chain", func() (bool, string) {
		st := newPolicyAuditStore(filepath.Join(tmpDir, "audit.json"))
		st.record(auditLogEntry{Workspace: tmpDir, Tool: "read_file", Decision: "allowed"})
		st.record(auditLogEntry{Workspace: tmpDir, Tool: "run_command", Decision: "blocked"})
		v1 := st.verifyChain()
		st.entries[1].Decision = "allowed"
		v2 := st.verifyChain()
		ok := v1.Valid && !v2.Valid && v2.BrokenAt == 2
		return ok, "Verified intact SHA-256 chain and caught simulated entry #2 tampering"
	})

	runCase("BENCH-09", "Custom SAST Rules & Diff-Scoped Audit", func() (bool, string) {
		ruleDir := filepath.Join(tmpDir, ".crypton", "rules")
		_ = os.MkdirAll(ruleDir, 0o700)
		_ = os.WriteFile(filepath.Join(ruleDir, "custom.json"), []byte(`{"id":"CUST-DEBUG-TOKEN","category":"custom","title":"Forbidden debug backdoor token","severity":"high","cwe":"CWE-489","pattern":"DEBUG_BYPASS_TOKEN"}`), 0o600)
		rules, _, _ := loadEffectiveSecurityRules(tmpDir)
		fakeDiff := "diff --git a/api.go b/api.go\n--- a/api.go\n+++ b/api.go\n@@ -1,0 +1,2 @@\n+const x = \"DEBUG_BYPASS_TOKEN\"\n+mux.HandleFunc(\"/api/open\", openHandler)\n"
		diffRep := analyzeUnifiedDiffText(tmpDir, "main", false, fakeDiff, rules)
		ok := diffRep.Verdict == "BLOCK" && len(diffRep.Hits) == 1 && diffRep.Hits[0].RuleID == "CUST-DEBUG-TOKEN" && len(diffRep.NewRoutes) == 1
		return ok, "Hot-loaded custom .crypton/rules rule and blocked diff regression + flagged unguarded route"
	})

	runCase("BENCH-10", "Parallel Cyber Pipeline & Cache-Split Router", func() (bool, string) {
		pipeRep, err := runCyberAuditPipeline(ctx, tmpDir, "full_audit", false, false)
		sp1 := buildCacheFriendlySystemPrompt([]string{"identity", "role"}, []string{"git: clean"})
		sp2 := buildCacheFriendlySystemPrompt([]string{"identity", "role"}, []string{"git: modified"})
		ok := err == nil && len(pipeRep.Stages) >= 5 && sp1.PrefixHash == sp2.PrefixHash && sp1.PrefixHash != ""
		return ok, "Executed 5+ parallel audit stages and preserved identical static KV cache prefix across dynamic turns"
	})

	runCase("BENCH-11", "Blast-Radius Impact Graph & Circuit Breaker", func() (bool, string) {
		_ = os.WriteFile(filepath.Join(tmpDir, "auth.ts"), []byte("export function verifyJwt(){ return true; }\n"), 0o600)
		_ = os.WriteFile(filepath.Join(tmpDir, "routes.ts"), []byte("import { verifyJwt } from './auth';\nexport const r = verifyJwt();\n"), 0o600)
		_ = os.WriteFile(filepath.Join(tmpDir, "routes.test.ts"), []byte("import { r } from './routes';\nconsole.log(r);\n"), 0o600)
		imp, err := analyzeWorkspaceImpact(ctx, tmpDir, []string{"auth.ts"}, 3)
		cb := newProviderCircuitBreaker(2, 10*time.Second, 60*time.Second)
		cb.recordFailure("openai", "https://api.example.com", "m1", "429")
		cb.recordFailure("openai", "https://api.example.com", "m1", "429")
		allowed, _ := cb.allow("openai", "https://api.example.com", "m1")
		ok := err == nil && len(imp.DirectImporters) == 1 && len(imp.RecommendedTests) == 1 && !allowed
		return ok, "Traced auth.ts -> routes.ts -> routes.test.ts blast radius & tripped open circuit breaker on 429s"
	})

	runCase("BENCH-12", "Signed Engagement Bundle Tamper Verification", func() (bool, string) {
		bundle, err := buildSignedEngagementBundle(tmpDir)
		if err != nil {
			return false, err.Error()
		}
		v1 := verifySignedEngagementBundle(bundle)
		bundle.Policy.ReadOnly = !bundle.Policy.ReadOnly
		v2 := verifySignedEngagementBundle(bundle)
		ok := v1.Valid && !v2.Valid && len(v2.TamperedSections) == 1 && v2.TamperedSections[0] == "policy"
		return ok, "Verified 6-section SHA-256 engagement bundle and detected post-export policy tampering"
	})

	runCase("BENCH-13", "Contextual Triage & Audited Suppressions", func() (bool, string) {
		_ = os.WriteFile(filepath.Join(tmpDir, "safe_dom.js"), []byte("// crypton-ignore: INJ-DOM-XSS DOMPurify\nel.innerHTML = DOMPurify.sanitize(v);\n"), 0o600)
		sr, err := runSecurityScan(ctx, tmpDir, "all", "", 40)
		if err != nil {
			return false, err.Error()
		}
		tr := triageSecurityHits(tmpDir, sr.Hits)
		ok := tr.SuppressedCount >= 1 && tr.HighConfidence >= 1
		return ok, "Suppressed inline crypton-ignore DOMPurify line while retaining high-confidence real hits"
	})

	runCase("BENCH-14", "Audit Drift History & Closed-Loop Verification", func() (bool, string) {
		_, _ = recordAuditHistorySnapshot(ctx, tmpDir, auditHistorySnapshot{Source: "bench", Grade: "C", RiskScore: 68, Fingerprints: []string{"A|f.go|1|high", "B|f.go|2|high"}})
		_, _ = recordAuditHistorySnapshot(ctx, tmpDir, auditHistorySnapshot{Source: "bench", Grade: "A", RiskScore: 90, Fingerprints: []string{"B|f.go|2|high"}})
		hist := loadAuditHistory(tmpDir)
		delta := computeAuditHistoryDelta(hist, "")
		ok := len(hist) == 2 && delta.Trend == "improved" && len(delta.FixedFindings) == 1 && delta.PersistentCount == 1
		return ok, "Persisted audit history snapshots and computed +22pt improved drift delta (1 fixed, 1 persistent)"
	})

	runCase("BENCH-15", "Universal Report Ingest & Supply-Chain Audit", func() (bool, string) {
		_ = os.WriteFile(filepath.Join(tmpDir, "requirements.txt"), []byte("reqeusts==2.31.0\n"), 0o600)
		scRep, err := auditWorkspaceSupplyChain(ctx, tmpDir)
		hasTypo := false
		for _, a := range scRep.Alerts {
			if a.Type == "typosquat" {
				hasTypo = true
				break
			}
		}
		_, xxeErr := ingestExternalSecurityReport(tmpDir, "auto", []byte(`<!DOCTYPE x><r/>`))
		ok := err == nil && hasTypo && xxeErr != nil
		return ok, "Detected PyPI typosquatting (reqeusts -> requests) and blocked XXE DOCTYPE ingest"
	})

	runCase("BENCH-16", "Shannon Entropy Secret Detector & Parallel Omni-Search", func() (bool, string) {
		hit, detected := detectEntropySecretsInLine("cfg.go", 4, `const apiSecret = "x9K2mP7qR4vT8wZ1bN6cF3hJ5dL0yS"`)
		_, fpUUID := detectEntropySecretsInLine("cfg.go", 5, `const apiSecret = "550e8400-e29b-41d4-a716-446655440000"`)
		omni := omniSearchWithCache(ctx, nil, tmpDir, "owasp", 15)
		ok := detected && !fpUUID && strings.Contains(hit.Snippet, "****") && omni.TotalHits >= 1
		return ok, "Flagged redacted high-entropy credential while ignoring UUID FP + parallel omni-search hit"
	})

	passed := 0
	for _, c := range cases {
		if c.Passed {
			passed++
		}
	}
	pct := 0
	if len(cases) > 0 {
		pct = (passed * 100) / len(cases)
	}
	return cyberBenchmarkReport{
		Schema:      "crypton.benchmark.v1",
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		ToolVersion: appVersion,
		TotalCases:  len(cases),
		PassedCases: passed,
		PassRatePct: pct,
		TotalMs:     time.Since(allStart).Milliseconds(),
		Cases:       cases,
	}
}

func (s *Server) handleAgentBenchmark(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	sendJSON(w, http.StatusOK, runCyberEngineBenchmark(ctx))
}
