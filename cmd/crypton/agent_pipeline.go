package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

type pipelineStageStatus struct {
	Name       string `json:"name"`
	Status     string `json:"status"` // "ok" | "warn" | "error" | "skipped"
	DurationMs int64  `json:"durationMs"`
	Summary    string `json:"summary"`
}

type cyberPipelineReport struct {
	Schema         string                `json:"schema"`
	GeneratedAt    string                `json:"generatedAt"`
	Workspace      string                `json:"workspace"`
	Mode           string                `json:"mode"`
	RiskScore      int                   `json:"riskScore"` // 0 (worst) to 100 (cleanest)
	Grade          string                `json:"grade"`     // A+..F
	TotalMs        int64                 `json:"totalMs"`
	AutoRecorded   int                   `json:"autoRecorded"`
	CustomRules    int                   `json:"customRules"`
	Stages         []pipelineStageStatus `json:"stages"`
	Scan           *securityScanReport   `json:"scan,omitempty"`
	SBOM           *sbomReport           `json:"sbom,omitempty"`
	CVE            *cveScanReport        `json:"cve,omitempty"`
	Surface        *attackSurfaceReport  `json:"surface,omitempty"`
	Compliance     *complianceAssessment   `json:"compliance,omitempty"`
	DiffAudit      *gitDiffAuditReport   `json:"diffAudit,omitempty"`
	AuditChain     *auditChainVerification `json:"auditChain,omitempty"`
	ExecutiveBrief string                `json:"executiveBrief"`
}

func gradeFromPostureScore(score int) string {
	switch {
	case score >= 95:
		return "A+"
	case score >= 88:
		return "A"
	case score >= 78:
		return "B"
	case score >= 65:
		return "C"
	case score >= 50:
		return "D"
	default:
		return "F"
	}
}

// runCyberAuditPipeline fans out Crypton's pure-Go cybersecurity engines concurrently
// across goroutines, fuses their outputs into a unified posture score + executive brief,
// and optionally records deduplicated findings into the ledger in a single fast call.
func runCyberAuditPipeline(ctx context.Context, workspaceRoot, mode string, autoRecord, includeCVEs bool) (cyberPipelineReport, error) {
	allStart := time.Now()
	ws := strings.TrimSpace(workspaceRoot)
	if ws == "" {
		return cyberPipelineReport{}, fmt.Errorf("no workspace selected")
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "full_audit"
	}
	switch mode {
	case "full_audit", "supply_chain", "grc_pack", "pr_gate":
	default:
		return cyberPipelineReport{}, fmt.Errorf("unknown pipeline mode %q (valid: full_audit, supply_chain, grc_pack, pr_gate)", mode)
	}

	_, ruleSources, _ := loadEffectiveSecurityRules(ws)
	customRuleCount := 0
	for _, src := range ruleSources {
		if src != "builtin" {
			customRuleCount++
		}
	}

	rep := cyberPipelineReport{
		Schema:      "crypton.pipeline.v1",
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Workspace:   ws,
		Mode:        mode,
		CustomRules: customRuleCount,
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	addStage := func(st pipelineStageStatus) {
		mu.Lock()
		rep.Stages = append(rep.Stages, st)
		mu.Unlock()
	}

	runScanStage := mode == "full_audit" || mode == "supply_chain" || mode == "grc_pack"
	runSBOMStage := mode == "full_audit" || mode == "supply_chain"
	runSurfaceStage := mode == "full_audit"
	runComplianceStage := mode == "full_audit" || mode == "grc_pack"
	runChainStage := mode == "full_audit" || mode == "grc_pack"
	runDiffStage := mode == "full_audit" || mode == "pr_gate"
	runCVEStage := includeCVEs || mode == "supply_chain"

	if runScanStage {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t0 := time.Now()
			scope := "all"
			if mode == "supply_chain" {
				scope = "secrets"
			}
			scanRep, err := runSecurityScan(ctx, ws, scope, "", 100)
			if err != nil {
				addStage(pipelineStageStatus{Name: "SAST & Secrets", Status: "error", DurationMs: time.Since(t0).Milliseconds(), Summary: err.Error()})
				return
			}
			recorded := 0
			if autoRecord && len(scanRep.Hits) > 0 {
				recorded = importScanHitsAsFindings(ws, scanRep.Hits, 25)
			}
			status := "ok"
			if scanRep.Counts["critical"] > 0 || scanRep.Counts["high"] > 0 {
				status = "warn"
			}
			mu.Lock()
			rep.Scan = &scanRep
			rep.AutoRecorded = recorded
			mu.Unlock()
			addStage(pipelineStageStatus{
				Name:       "SAST & Secrets",
				Status:     status,
				DurationMs: time.Since(t0).Milliseconds(),
				Summary:    fmt.Sprintf("%d files · %d hit(s) (%d crit, %d high)", scanRep.FilesScanned, len(scanRep.Hits), scanRep.Counts["critical"], scanRep.Counts["high"]),
			})
		}()
	}

	if runSBOMStage {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t0 := time.Now()
			sbomRep, err := buildWorkspaceSBOM(ctx, ws)
			if err != nil {
				addStage(pipelineStageStatus{Name: "SBOM Inventory", Status: "error", DurationMs: time.Since(t0).Milliseconds(), Summary: err.Error()})
				return
			}
			status := "ok"
			if sbomRep.RiskyCount > 0 {
				status = "warn"
			}
			mu.Lock()
			rep.SBOM = &sbomRep
			mu.Unlock()
			addStage(pipelineStageStatus{
				Name:       "SBOM Inventory",
				Status:     status,
				DurationMs: time.Since(t0).Milliseconds(),
				Summary:    fmt.Sprintf("%d component(s) · %d hygiene flag(s)", sbomRep.Total, sbomRep.RiskyCount),
			})
		}()
	}

	if runSurfaceStage {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t0 := time.Now()
			surfRep, err := mapWorkspaceAttackSurface(ctx, ws, "")
			if err != nil {
				addStage(pipelineStageStatus{Name: "Attack Surface", Status: "error", DurationMs: time.Since(t0).Milliseconds(), Summary: err.Error()})
				return
			}
			status := "ok"
			if surfRep.FlaggedCount > 0 {
				status = "warn"
			}
			mu.Lock()
			rep.Surface = &surfRep
			mu.Unlock()
			addStage(pipelineStageStatus{
				Name:       "Attack Surface",
				Status:     status,
				DurationMs: time.Since(t0).Milliseconds(),
				Summary:    fmt.Sprintf("%d route(s) · %d flagged for auth/sink review", surfRep.TotalRoutes, surfRep.FlaggedCount),
			})
		}()
	}

	if runComplianceStage {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t0 := time.Now()
			compRep, err := runComplianceAssessment(ctx, ws)
			if err != nil {
				addStage(pipelineStageStatus{Name: "GRC Compliance", Status: "error", DurationMs: time.Since(t0).Milliseconds(), Summary: err.Error()})
				return
			}
			status := "ok"
			if compRep.FailCount > 0 {
				status = "warn"
			}
			mu.Lock()
			rep.Compliance = &compRep
			mu.Unlock()
			addStage(pipelineStageStatus{
				Name:       "GRC Compliance",
				Status:     status,
				DurationMs: time.Since(t0).Milliseconds(),
				Summary:    fmt.Sprintf("%d%% (%d pass, %d partial, %d fail)", compRep.ScorePercent, compRep.PassCount, compRep.PartialCount, compRep.FailCount),
			})
		}()
	}

	if runChainStage {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t0 := time.Now()
			chainRep := defaultPolicyAudit.verifyChain()
			status := "ok"
			summary := fmt.Sprintf("Verified (%d chained entries)", chainRep.Checked)
			if !chainRep.Valid {
				status = "error"
				summary = fmt.Sprintf("Integrity alert at entry #%d", chainRep.BrokenAt)
			}
			mu.Lock()
			rep.AuditChain = &chainRep
			mu.Unlock()
			addStage(pipelineStageStatus{
				Name:       "SHA-256 Audit Chain",
				Status:     status,
				DurationMs: time.Since(t0).Milliseconds(),
				Summary:    summary,
			})
		}()
	}

	if runDiffStage {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t0 := time.Now()
			diffRep, err := runGitDiffSecurityAudit(ctx, ws, "", false)
			if err != nil {
				addStage(pipelineStageStatus{Name: "Git Diff Guard", Status: "skipped", DurationMs: time.Since(t0).Milliseconds(), Summary: "No git diff context: " + err.Error()})
				return
			}
			status := "ok"
			if diffRep.Verdict == "BLOCK" {
				status = "error"
			} else if diffRep.Verdict == "WARN" {
				status = "warn"
			}
			mu.Lock()
			rep.DiffAudit = &diffRep
			mu.Unlock()
			addStage(pipelineStageStatus{
				Name:       "Git Diff Guard",
				Status:     status,
				DurationMs: time.Since(t0).Milliseconds(),
				Summary:    fmt.Sprintf("%s · %d changed file(s), +%d line(s), %d new hit(s)", diffRep.Verdict, len(diffRep.ChangedFiles), diffRep.AddedLines, len(diffRep.Hits)),
			})
		}()
	}

	if runCVEStage {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t0 := time.Now()
			pol := loadWorkspacePolicy(ws)
			if pol.Enabled && !pol.AllowNetwork {
				addStage(pipelineStageStatus{Name: "OSV.dev CVEs", Status: "skipped", DurationMs: time.Since(t0).Milliseconds(), Summary: "Skipped (offline RoE policy active)"})
				return
			}
			cveCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			cveRep, err := scanWorkspaceCVEs(cveCtx, ws, osvBatchEndpoint)
			if err != nil {
				addStage(pipelineStageStatus{Name: "OSV.dev CVEs", Status: "warn", DurationMs: time.Since(t0).Milliseconds(), Summary: "Lookup unavailable: " + err.Error()})
				return
			}
			status := "ok"
			if cveRep.TotalMatches > 0 {
				status = "warn"
			}
			mu.Lock()
			rep.CVE = &cveRep
			mu.Unlock()
			addStage(pipelineStageStatus{
				Name:       "OSV.dev CVEs",
				Status:     status,
				DurationMs: time.Since(t0).Milliseconds(),
				Summary:    fmt.Sprintf("%d advisory match(es) across %d pkg(s)", cveRep.TotalMatches, cveRep.QueriedCount),
			})
		}()
	}

	wg.Wait()

	// Compute unified Cyber Posture Score (100 down to 0).
	score := 100
	if rep.Scan != nil {
		score -= min(45, rep.Scan.Counts["critical"]*18+rep.Scan.Counts["high"]*9+rep.Scan.Counts["medium"]*3+rep.Scan.Counts["low"])
	}
	if rep.SBOM != nil && rep.SBOM.RiskyCount > 0 {
		score -= min(12, rep.SBOM.RiskyCount*2)
	}
	if rep.CVE != nil && rep.CVE.TotalMatches > 0 {
		score -= min(25, rep.CVE.TotalMatches*6)
	}
	if rep.Surface != nil && rep.Surface.FlaggedCount > 0 {
		score -= min(15, rep.Surface.FlaggedCount*3)
	}
	if rep.DiffAudit != nil && rep.DiffAudit.Verdict == "BLOCK" {
		score -= 15
	}
	if rep.AuditChain != nil && !rep.AuditChain.Valid {
		score -= 20
	}
	if rep.Compliance != nil && rep.Compliance.ScorePercent < 70 {
		score -= (70 - rep.Compliance.ScorePercent) / 5
	}
	if score < 0 {
		score = 0
	}
	rep.RiskScore = score
	rep.Grade = gradeFromPostureScore(score)
	rep.TotalMs = time.Since(allStart).Milliseconds()
	rep.ExecutiveBrief = formatCyberPipelineText(rep)
	return rep, nil
}

func formatCyberPipelineText(rep cyberPipelineReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "## Crypton Parallel Cyber Audit Pipeline [%s]\n", rep.Mode)
	fmt.Fprintf(&sb, "Posture Grade: **%s (%d/100)** | Parallel duration: %dms | Custom SAST rules: %d\n",
		rep.Grade, rep.RiskScore, rep.TotalMs, rep.CustomRules)
	if rep.AutoRecorded > 0 {
		fmt.Fprintf(&sb, "Auto-recorded %d new finding(s) into workspace ledger.\n", rep.AutoRecorded)
	}
	sb.WriteString("\n### Stage Breakdown\n")
	for _, st := range rep.Stages {
		fmt.Fprintf(&sb, "- [%s] **%s** (%dms): %s\n", strings.ToUpper(st.Status), st.Name, st.DurationMs, st.Summary)
	}
	if rep.Scan != nil && len(rep.Scan.Hits) > 0 {
		sb.WriteString("\n### Top Static / Secret Findings\n")
		limit := min(len(rep.Scan.Hits), 10)
		for _, h := range rep.Scan.Hits[:limit] {
			fmt.Fprintf(&sb, "- [%s] %s (%s / %s) @ `%s:%d` -> `%s`\n",
				strings.ToUpper(h.Severity), h.Title, h.RuleID, h.CWE, h.File, h.Line, h.Snippet)
		}
		if len(rep.Scan.Hits) > limit {
			fmt.Fprintf(&sb, "- ... +%d more finding(s); run `security_scan` or open Cyber Ops panel.\n", len(rep.Scan.Hits)-limit)
		}
	}
	if rep.Surface != nil && rep.Surface.FlaggedCount > 0 {
		sb.WriteString("\n### Flagged Attack-Surface Routes\n")
		shown := 0
		for _, rt := range rep.Surface.routesFlagged() {
			fmt.Fprintf(&sb, "- `%s %s` (%s) @ `%s:%d` [%s]\n", rt.Method, rt.Path, rt.Framework, rt.File, rt.Line, rt.ReviewFlag)
			shown++
			if shown >= 8 {
				break
			}
		}
	}
	if rep.DiffAudit != nil && len(rep.DiffAudit.Hits) > 0 {
		sb.WriteString("\n### Newly Introduced Diff Regressions\n")
		for _, h := range rep.DiffAudit.Hits[:min(len(rep.DiffAudit.Hits), 8)] {
			fmt.Fprintf(&sb, "- [%s] %s @ `%s:%d` -> `%s`\n", strings.ToUpper(h.Severity), h.Title, h.File, h.Line, h.Snippet)
		}
	}
	if rep.CVE != nil && len(rep.CVE.Matches) > 0 {
		sb.WriteString("\n### OSV.dev CVE Advisories\n")
		for _, m := range rep.CVE.Matches[:min(len(rep.CVE.Matches), 8)] {
			fmt.Fprintf(&sb, "- `%s` in `%s@%s` (%s) -> %s\n", m.ID, m.Package, m.Version, m.Manifest, m.AdvisoryURL)
		}
	}
	return strings.TrimSpace(sb.String())
}

func (r attackSurfaceReport) routesFlagged() []surfaceRoute {
	var out []surfaceRoute
	for _, rt := range r.Routes {
		if rt.ReviewFlag != "" {
			out = append(out, rt)
		}
	}
	return out
}

func (s *Server) handleAgentPipeline(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	mode := strings.TrimSpace(r.URL.Query().Get("mode"))
	autoRec := r.URL.Query().Get("autoRecord") == "1" || r.URL.Query().Get("autoRecord") == "true"
	includeCVEs := r.URL.Query().Get("includeCves") == "1" || r.URL.Query().Get("includeCves") == "true"
	if r.Method == http.MethodPost {
		var body struct {
			Workspace   string `json:"workspace"`
			Mode        string `json:"mode"`
			AutoRecord  bool   `json:"autoRecord"`
			IncludeCVEs bool   `json:"includeCves"`
		}
		if err := readJSONBody(r, &body); err == nil {
			if strings.TrimSpace(body.Workspace) != "" {
				ws = strings.TrimSpace(body.Workspace)
			}
			if strings.TrimSpace(body.Mode) != "" {
				mode = strings.TrimSpace(body.Mode)
			}
			autoRec = body.AutoRecord
			includeCVEs = body.IncludeCVEs
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	rep, err := runCyberAuditPipeline(ctx, ws, mode, autoRec, includeCVEs)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	recordPipelineHistory(ctx, rep)
	sendJSON(w, http.StatusOK, rep)
}
