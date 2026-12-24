package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWave59ContextualTriageAndSuppressions(t *testing.T) {
	ws := t.TempDir()
	_ = os.MkdirAll(filepath.Join(ws, "examples"), 0o755)

	// 1. High-confidence true positive with user-controlled input.
	_ = os.WriteFile(filepath.Join(ws, "api.js"), []byte(
		"function run(req, res) {\n  const expr = req.query.expr;\n  return eval(expr);\n}\n",
	), 0o600)
	// 2. Sanitized / commented / inline-ignored cases.
	_ = os.WriteFile(filepath.Join(ws, "safe.js"), []byte(
		"// crypton-ignore: INJ-DOM-XSS sanitized with DOMPurify\n"+
			"const clean = DOMPurify.sanitize(raw);\n"+
			"el.innerHTML = clean;\n"+
			"// eval(commentedOut)\n",
	), 0o600)
	// 3. Fixture file + rule suppressed via .crypton/suppressions.json.
	_ = os.WriteFile(filepath.Join(ws, "examples", "demo.js"), []byte(
		"export function demo(x){ return eval(x); }\n",
	), 0o600)

	// Add an audited suppression for examples/demo.js + validate empty reason is rejected.
	if _, err := addWorkspaceSuppression(ws, findingSuppression{RuleID: "INJ-JS-EVAL"}); err == nil {
		t.Fatalf("expected suppression without reason to fail validation")
	}
	sup, err := addWorkspaceSuppression(ws, findingSuppression{
		RuleID:    "INJ-JS-EVAL",
		File:      "examples/demo.js",
		Reason:    "Intentional sandbox demo file",
		Author:    "sec-lead",
		ExpiresAt: "2099-12-31",
	})
	if err != nil || !strings.HasPrefix(sup.ID, "SUP-") {
		t.Fatalf("addWorkspaceSuppression failed: %v %+v", err, sup)
	}

	// Expired suppression must NOT apply.
	if _, err := addWorkspaceSuppression(ws, findingSuppression{
		RuleID:    "INJ-JS-EVAL",
		File:      "api.js",
		Reason:    "Expired waiver",
		ExpiresAt: "2020-01-01",
	}); err != nil {
		t.Fatalf("add expired suppression: %v", err)
	}

	scanRep, err := runSecurityScan(context.Background(), ws, "all", "", 50)
	if err != nil {
		t.Fatalf("runSecurityScan: %v", err)
	}
	tRep := triageSecurityHits(ws, scanRep.Hits)
	if tRep.TotalInput < 3 {
		t.Fatalf("expected >= 3 hits to triage, got %+v", tRep)
	}
	var apiHit, demoHit *triagedScanHit
	for i := range tRep.Hits {
		if tRep.Hits[i].File == "api.js" {
			apiHit = &tRep.Hits[i]
		}
		if tRep.Hits[i].File == "examples/demo.js" {
			demoHit = &tRep.Hits[i]
		}
	}
	if apiHit == nil || apiHit.Suppressed || apiHit.Confidence != "high" || apiHit.ConfidenceScore < 85 {
		t.Fatalf("expected api.js to be high-confidence unsuppressed hit, got %+v", apiHit)
	}
	if demoHit == nil || !demoHit.Suppressed {
		t.Fatalf("expected examples/demo.js to be suppressed by suppressions.json, got %+v", demoHit)
	}

	// Verify HTTP DELETE /api/agent/suppressions removes suppression cleanly.
	srv := &Server{}
	req := httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:3005/api/agent/suppressions?workspace="+ws+"&id="+sup.ID, nil)
	req.RemoteAddr = "127.0.0.1:54111"
	rec := httptest.NewRecorder()
	srv.handleAgentSuppressions(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE suppression status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestWave60AuditHistoryAndDriftDelta(t *testing.T) {
	ws := t.TempDir()
	ctx := context.Background()

	_, err := recordAuditHistorySnapshot(ctx, ws, auditHistorySnapshot{
		Source:         "pipeline",
		Grade:          "C",
		RiskScore:      65,
		SeverityCounts: map[string]int{"critical": 1, "high": 1},
		Fingerprints:   []string{"SEC-AWS-KEY|app.js|1|critical", "INJ-JS-EVAL|app.js|3|high"},
	})
	if err != nil {
		t.Fatalf("record snap 1: %v", err)
	}
	_, err = recordAuditHistorySnapshot(ctx, ws, auditHistorySnapshot{
		Source:         "pipeline",
		Grade:          "B",
		RiskScore:      82,
		SeverityCounts: map[string]int{"high": 1, "medium": 1},
		Fingerprints:   []string{"INJ-JS-EVAL|app.js|3|high", "NET-CORS-STAR|srv.go|9|medium"},
	})
	if err != nil {
		t.Fatalf("record snap 2: %v", err)
	}

	hist := loadAuditHistory(ws)
	if len(hist) != 2 {
		t.Fatalf("expected 2 persisted audit snapshots, got %d", len(hist))
	}
	delta := computeAuditHistoryDelta(hist, "")
	if delta.Trend != "improved" || delta.ScoreDelta != 17 || delta.PersistentCount != 1 ||
		len(delta.FixedFindings) != 1 || len(delta.NewFindings) != 1 {
		t.Fatalf("unexpected audit drift delta: %+v", delta)
	}

	srv := &Server{}
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3005/api/agent/history?workspace="+ws, nil)
	req.RemoteAddr = "127.0.0.1:54112"
	rec := httptest.NewRecorder()
	srv.handleAgentHistory(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"trend":"improved"`) {
		t.Fatalf("handleAgentHistory status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestWave61ClosedLoopRemediationVerify(t *testing.T) {
	ws := t.TempDir()
	badFile := filepath.Join(ws, "calc.js")
	_ = os.WriteFile(badFile, []byte("export function calc(x) {\n  return eval(x);\n}\n"), 0o600)

	// Isolate findings store for this test.
	origStore := defaultFindings
	defaultFindings = newFindingsStore(filepath.Join(ws, "findings.json"))
	defer func() { defaultFindings = origStore }()

	saved, err := defaultFindings.add(securityFinding{
		Workspace:   ws,
		Title:       "Dynamic Code Execution via eval()",
		Severity:    "high",
		CWE:         "CWE-94",
		OWASP:       "A03:2021",
		File:        "calc.js",
		Lines:       "2",
		Evidence:    "[INJ-JS-EVAL] return eval(x);",
		Remediation: "Replace eval() with safe JSON.parse()",
		Status:      "open",
	})
	if err != nil {
		t.Fatalf("add finding: %v", err)
	}

	// 1. Brief includes code excerpt.
	brief, err := prepareRemediationBrief(context.Background(), ws, saved.ID)
	if err != nil || !strings.Contains(brief.CodeExcerpt, "eval(x)") {
		t.Fatalf("unexpected remediation brief: err=%v brief=%+v", err, brief)
	}

	// 2. Before patching, verifyFindingFix MUST fail and keep finding open.
	resBefore, err := verifyFindingFix(context.Background(), ws, saved.ID, false)
	if err != nil || resBefore.Verified || len(resBefore.RemainingHits) == 0 {
		t.Fatalf("expected unpatched finding to fail verification, got err=%v res=%+v", err, resBefore)
	}

	// 3. Apply fix to calc.js -> verifyFindingFix deterministically confirms clear and marks verified!
	_ = os.WriteFile(badFile, []byte("export function calc(x) {\n  return JSON.parse(x);\n}\n"), 0o600)
	payload, _ := json.Marshal(map[string]any{"workspace": ws, "id": saved.ID, "runTests": false})
	srv := &Server{}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/agent/findings/verify", bytes.NewReader(payload))
	req.RemoteAddr = "127.0.0.1:54113"
	rec := httptest.NewRecorder()
	srv.handleAgentFindingVerify(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleAgentFindingVerify status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resAfter findingVerificationResult
	if err := json.Unmarshal(rec.Body.Bytes(), &resAfter); err != nil || !resAfter.Verified || resAfter.Status != "verified" {
		t.Fatalf("expected verified finding after patch, got err=%v res=%+v", err, resAfter)
	}
}

func TestWave62UniversalSecurityReportIngestAndXXEGuard(t *testing.T) {
	ws := t.TempDir()
	origStore := defaultFindings
	defaultFindings = newFindingsStore(filepath.Join(ws, "findings.json"))
	defer func() { defaultFindings = origStore }()

	// 1. Reject unsafe XML DOCTYPE / ENTITY payloads.
	if _, err := ingestExternalSecurityReport(ws, "auto", []byte(`<!DOCTYPE foo [<!ENTITY xxe SYSTEM "file:///etc/passwd">]><report/>`)); err == nil {
		t.Fatalf("expected XXE payload to be rejected")
	}

	// 2. SARIF 2.1.0 (CodeQL/Semgrep) + deduplication on second import.
	sarif := `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"Semgrep","rules":[{"id":"go.sql","shortDescription":{"text":"SQL Injection"},"properties":{"tags":["CWE-89"]}}]}},"results":[{"ruleId":"go.sql","level":"error","message":{"text":"Unsanitized SQL"},"locations":[{"physicalLocation":{"artifactLocation":{"uri":"db.go"},"region":{"startLine":42}}}]}]}]}`
	r1, err := ingestExternalSecurityReport(ws, "auto", []byte(sarif))
	if err != nil || r1.Format != "sarif" || r1.Imported != 1 {
		t.Fatalf("SARIF ingest failed: err=%v rep=%+v", err, r1)
	}
	r1Dup, err := ingestExternalSecurityReport(ws, "sarif", []byte(sarif))
	if err != nil || r1Dup.Imported != 0 || r1Dup.SkippedDup != 1 {
		t.Fatalf("expected SARIF dedup, got err=%v rep=%+v", err, r1Dup)
	}

	// 3. Trivy JSON.
	trivy := `{"Results":[{"Target":"go.mod","Vulnerabilities":[{"VulnerabilityID":"CVE-2025-0001","PkgName":"golang.org/x/net","InstalledVersion":"0.17.0","FixedVersion":"0.33.0","Severity":"HIGH","Title":"HTTP/2 DoS","CweIDs":["CWE-400"]}]}]}`
	r2, err := ingestExternalSecurityReport(ws, "auto", []byte(trivy))
	if err != nil || r2.Format != "trivy" || r2.Imported != 1 {
		t.Fatalf("Trivy ingest failed: err=%v rep=%+v", err, r2)
	}

	// 4. npm audit JSON.
	npmAudit := `{"vulnerabilities":{"minimist":{"name":"minimist","severity":"critical","range":"<1.2.6","via":[{"title":"Prototype Pollution","cwe":["CWE-1321"]}]}}}`
	r3, err := ingestExternalSecurityReport(ws, "auto", []byte(npmAudit))
	if err != nil || r3.Format != "npm_audit" || r3.Imported != 1 {
		t.Fatalf("npm audit ingest failed: err=%v rep=%+v", err, r3)
	}

	// 5. govulncheck JSON stream.
	govuln := "{\"osv\":{\"id\":\"GO-2025-1234\",\"summary\":\"TLS panic\"}}\n{\"finding\":{\"osv\":\"GO-2025-1234\",\"trace\":[{\"module\":\"stdlib\",\"version\":\"v1.22.0\",\"position\":{\"filename\":\"tls.go\",\"line\":18}}]}}\n"
	r4, err := ingestExternalSecurityReport(ws, "auto", []byte(govuln))
	if err != nil || r4.Format != "govulncheck" || r4.Imported != 1 {
		t.Fatalf("govulncheck ingest failed: err=%v rep=%+v", err, r4)
	}

	// 6. Nuclei JSONL + ZAP JSON must strip credentials & query tokens!
	nuclei := `{"template-id":"exposed-env","matched-at":"https://user:pass@app.local/debug?token=secret123","info":{"name":"Exposed Debug Endpoint","severity":"high","classification":{"cwe-id":["CWE-200"]}}}` + "\n"
	r5, err := ingestExternalSecurityReport(ws, "auto", []byte(nuclei))
	if err != nil || r5.Format != "nuclei" || r5.Imported != 1 || strings.Contains(r5.Findings[0].Evidence, "secret123") || strings.Contains(r5.Findings[0].Evidence, "pass@") {
		t.Fatalf("Nuclei ingest or URL sanitization failed: err=%v rep=%+v", err, r5)
	}

	zap := `{"site":[{"@name":"https://admin:pw@lab.local:8443/app?sid=xyz","alerts":[{"pluginid":"10038","name":"Missing CSP","riskcode":"2","cweid":"693","solution":"<p>Add CSP</p>","count":"4"}]}]}`
	r6, err := ingestExternalSecurityReport(ws, "auto", []byte(zap))
	if err != nil || r6.Format != "zap" || r6.Imported != 1 || strings.Contains(r6.Findings[0].Evidence, "pw@") || strings.Contains(r6.Findings[0].Evidence, "sid=xyz") {
		t.Fatalf("ZAP ingest or sanitization failed: err=%v rep=%+v", err, r6)
	}
}
