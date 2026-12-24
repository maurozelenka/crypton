package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type complianceControl struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	ISO27001   string `json:"iso27001"`
	ENS        string `json:"ens"`
	NIS2       string `json:"nis2"`
	OWASPASVS  string `json:"owaspAsvs"`
	Status     string `json:"status"` // pass | partial | fail
	Evidence   string `json:"evidence"`
	ActionItem string `json:"actionItem,omitempty"`
}

type complianceAssessment struct {
	Workspace    string              `json:"workspace"`
	GeneratedAt  string              `json:"generatedAt"`
	ScorePercent int                 `json:"scorePercent"`
	PassCount    int                 `json:"passCount"`
	PartialCount int                 `json:"partialCount"`
	FailCount    int                 `json:"failCount"`
	Controls     []complianceControl `json:"controls"`
}

func fileExistsInWorkspace(root string, rels ...string) bool {
	for _, r := range rels {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(r))); err == nil {
			return true
		}
	}
	return false
}

func hasAnyFilesMatching(root, dir, suffix string) int {
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), suffix) {
			count++
		}
	}
	return count
}

func runComplianceAssessment(ctx context.Context, workspaceRoot string) (complianceAssessment, error) {
	root := strings.TrimSpace(workspaceRoot)
	if root == "" {
		return complianceAssessment{}, fmt.Errorf("no workspace selected")
	}
	scanRep, _ := runSecurityScan(ctx, root, "all", "", 150)
	sbomRep, _ := buildWorkspaceSBOM(ctx, root)
	surfaceRep, _ := mapWorkspaceAttackSurface(ctx, root, "")
	pol := loadWorkspacePolicy(root)
	chain := defaultPolicyAudit.verifyChain()
	findings := defaultFindings.list(root)

	openCritHigh := 0
	for _, f := range findings {
		if f.Status == "open" && (f.Severity == "critical" || f.Severity == "high") {
			openCritHigh++
		}
	}

	secretHits, injHits, cryptoHits, infraHits := 0, 0, 0, 0
	for _, h := range scanRep.Hits {
		switch h.Category {
		case "secrets":
			secretHits++
		case "injection":
			injHits++
		case "crypto":
			cryptoHits++
		case "infra":
			infraHits++
		}
	}

	var controls []complianceControl

	// 1. Secret Management Hygiene
	if secretHits == 0 {
		controls = append(controls, complianceControl{
			ID: "CTRL-SEC-01", Title: "No Hardcoded Secrets or Private Keys",
			ISO27001: "A.5.17 / A.8.24", ENS: "mp.info.3", NIS2: "Art. 21(2)(h)", OWASPASVS: "V2.10 / V6.4",
			Status:   "pass",
			Evidence: fmt.Sprintf("0 secret hits across %d scanned files.", scanRep.FilesScanned),
		})
	} else {
		controls = append(controls, complianceControl{
			ID: "CTRL-SEC-01", Title: "No Hardcoded Secrets or Private Keys",
			ISO27001: "A.5.17 / A.8.24", ENS: "mp.info.3", NIS2: "Art. 21(2)(h)", OWASPASVS: "V2.10 / V6.4",
			Status:     "fail",
			Evidence:   fmt.Sprintf("%d potential hardcoded secret(s)/key(s) detected.", secretHits),
			ActionItem: "Rotate exposed credentials immediately and move to environment variables or secret vault.",
		})
	}

	// 2. Injection & Input Validation Controls
	if injHits == 0 {
		controls = append(controls, complianceControl{
			ID: "CTRL-APP-02", Title: "Injection & Unsafe Execution Sink Hygiene",
			ISO27001: "A.8.28", ENS: "mp.sw.1", NIS2: "Art. 21(2)(e)", OWASPASVS: "V5.2 / V5.3",
			Status:   "pass",
			Evidence: "0 high-risk static injection sinks flagged.",
		})
	} else {
		controls = append(controls, complianceControl{
			ID: "CTRL-APP-02", Title: "Injection & Unsafe Execution Sink Hygiene",
			ISO27001: "A.8.28", ENS: "mp.sw.1", NIS2: "Art. 21(2)(e)", OWASPASVS: "V5.2 / V5.3",
			Status:     "partial",
			Evidence:   fmt.Sprintf("%d static injection/DOM sink(s) require manual review or sanitization.", injHits),
			ActionItem: "Review flagged sinks in Cyber Ops -> SAST and replace with parameterized/escaped APIs.",
		})
	}

	// 3. Cryptographic & TLS Configuration
	if cryptoHits == 0 {
		controls = append(controls, complianceControl{
			ID: "CTRL-CRY-03", Title: "Strong Cryptography & Certificate Verification",
			ISO27001: "A.8.24", ENS: "mp.com.2", NIS2: "Art. 21(2)(h)", OWASPASVS: "V6.2 / V9.1",
			Status:   "pass",
			Evidence: "No disabled TLS verification or legacy MD5/SHA-1 hashes detected.",
		})
	} else {
		controls = append(controls, complianceControl{
			ID: "CTRL-CRY-03", Title: "Strong Cryptography & Certificate Verification",
			ISO27001: "A.8.24", ENS: "mp.com.2", NIS2: "Art. 21(2)(h)", OWASPASVS: "V6.2 / V9.1",
			Status:     "fail",
			Evidence:   fmt.Sprintf("%d cryptographic/TLS weakness hit(s) detected.", cryptoHits),
			ActionItem: "Enable TLS certificate validation and replace weak legacy hashes with SHA-256/Argon2id.",
		})
	}

	// 4. Supply Chain & SBOM Hygiene
	if sbomRep.Total == 0 {
		controls = append(controls, complianceControl{
			ID: "CTRL-SUP-04", Title: "Software Supply Chain & Pinning (SBOM)",
			ISO27001: "A.5.19 / A.8.30", ENS: "op.pl.2", NIS2: "Art. 21(2)(d)", OWASPASVS: "V14.2",
			Status:     "partial",
			Evidence:   "No standard dependency manifests (go.mod/package.json/requirements.txt) detected.",
			ActionItem: "Maintain pinned lockfiles and export CycloneDX SBOM per release.",
		})
	} else if sbomRep.RiskyCount == 0 {
		controls = append(controls, complianceControl{
			ID: "CTRL-SUP-04", Title: "Software Supply Chain & Pinning (SBOM)",
			ISO27001: "A.5.19 / A.8.30", ENS: "op.pl.2", NIS2: "Art. 21(2)(d)", OWASPASVS: "V14.2",
			Status:   "pass",
			Evidence: fmt.Sprintf("%d SBOM components inventoried with 0 unpinned/latest risk flags.", sbomRep.Total),
		})
	} else {
		controls = append(controls, complianceControl{
			ID: "CTRL-SUP-04", Title: "Software Supply Chain & Pinning (SBOM)",
			ISO27001: "A.5.19 / A.8.30", ENS: "op.pl.2", NIS2: "Art. 21(2)(d)", OWASPASVS: "V14.2",
			Status:     "partial",
			Evidence:   fmt.Sprintf("%d of %d SBOM components have unpinned/latest/insecure flags.", sbomRep.RiskyCount, sbomRep.Total),
			ActionItem: "Pin container image tags and wildcard package versions; export CycloneDX 1.5 SBOM.",
		})
	}

	// 5. Container & CI/CD Hardening
	if infraHits == 0 {
		controls = append(controls, complianceControl{
			ID: "CTRL-INF-05", Title: "Container & CI/CD Least Privilege",
			ISO27001: "A.8.9 / A.8.25", ENS: "op.exp.3", NIS2: "Art. 21(2)(e)", OWASPASVS: "V14.1",
			Status:   "pass",
			Evidence: "0 privileged container, root Dockerfile, or unsafe CI workflow hits.",
		})
	} else {
		controls = append(controls, complianceControl{
			ID: "CTRL-INF-05", Title: "Container & CI/CD Least Privilege",
			ISO27001: "A.8.9 / A.8.25", ENS: "op.exp.3", NIS2: "Art. 21(2)(e)", OWASPASVS: "V14.1",
			Status:     "fail",
			Evidence:   fmt.Sprintf("%d container/CI supply-chain misconfiguration(s) detected.", infraHits),
			ActionItem: "Run containers as non-root, drop privileged flags, and restrict GITHUB_TOKEN permissions.",
		})
	}

	// 6. Access Control & Route Guard Coverage
	if surfaceRep.TotalRoutes == 0 {
		controls = append(controls, complianceControl{
			ID: "CTRL-ACC-06", Title: "API Entrypoint Access Control Review",
			ISO27001: "A.5.15 / A.8.3", ENS: "op.acc.1", NIS2: "Art. 21(2)(i)", OWASPASVS: "V4.1",
			Status:   "pass",
			Evidence: "No exposed HTTP API routes found in workspace.",
		})
	} else if surfaceRep.FlaggedCount == 0 {
		controls = append(controls, complianceControl{
			ID: "CTRL-ACC-06", Title: "API Entrypoint Access Control Review",
			ISO27001: "A.5.15 / A.8.3", ENS: "op.acc.1", NIS2: "Art. 21(2)(i)", OWASPASVS: "V4.1",
			Status:   "pass",
			Evidence: fmt.Sprintf("All %d discovered API routes include local auth/guard cues.", surfaceRep.TotalRoutes),
		})
	} else {
		controls = append(controls, complianceControl{
			ID: "CTRL-ACC-06", Title: "API Entrypoint Access Control Review",
			ISO27001: "A.5.15 / A.8.3", ENS: "op.acc.1", NIS2: "Art. 21(2)(i)", OWASPASVS: "V4.1",
			Status:     "partial",
			Evidence:   fmt.Sprintf("%d/%d discovered routes have local auth cues (%d rely on global middleware or need verification).", surfaceRep.GuardedCount, surfaceRep.TotalRoutes, surfaceRep.FlaggedCount),
			ActionItem: "Verify global middleware or add explicit auth checks on flagged routes in Surface Map.",
		})
	}

	// 7. Tamper-Evident Audit Logging
	if chain.Valid {
		controls = append(controls, complianceControl{
			ID: "CTRL-LOG-07", Title: "Tamper-Evident Cryptographic Audit Trail",
			ISO27001: "A.8.15", ENS: "op.exp.8", NIS2: "Art. 21(2)(b)", OWASPASVS: "V7.2 / V7.3",
			Status:   "pass",
			Evidence: fmt.Sprintf("SHA-256 audit hash chain verified (%d chained entries).", chain.Checked),
		})
	} else {
		controls = append(controls, complianceControl{
			ID: "CTRL-LOG-07", Title: "Tamper-Evident Cryptographic Audit Trail",
			ISO27001: "A.8.15", ENS: "op.exp.8", NIS2: "Art. 21(2)(b)", OWASPASVS: "V7.2 / V7.3",
			Status:     "fail",
			Evidence:   fmt.Sprintf("Audit chain integrity failed at entry #%d: %s", chain.BrokenAt, chain.Reason),
			ActionItem: "Investigate audit log modification immediately and rotate log archive.",
		})
	}

	// 8. Rules of Engagement / Scope Governance
	if pol.Enabled {
		controls = append(controls, complianceControl{
			ID: "CTRL-GOV-08", Title: "Enforced Scope Policy (Rules of Engagement)",
			ISO27001: "A.5.1 / A.8.2", ENS: "org.1", NIS2: "Art. 21(2)(a)", OWASPASVS: "V1.1",
			Status:   "pass",
			Evidence: fmt.Sprintf("Active policy %q enforced (readOnly=%v, allowNetwork=%v).", pol.Name, pol.ReadOnly, pol.AllowNetwork),
		})
	} else {
		controls = append(controls, complianceControl{
			ID: "CTRL-GOV-08", Title: "Enforced Scope Policy (Rules of Engagement)",
			ISO27001: "A.5.1 / A.8.2", ENS: "org.1", NIS2: "Art. 21(2)(a)", OWASPASVS: "V1.1",
			Status:     "partial",
			Evidence:   "Workspace .crypton/policy.json scope guard is currently disabled.",
			ActionItem: "Enable Rules of Engagement in Cyber Ops -> RoE & Audit to enforce scope boundaries and audit every tool call.",
		})
	}

	// 9. Vulnerability Remediation Governance
	if openCritHigh == 0 {
		controls = append(controls, complianceControl{
			ID: "CTRL-VUL-09", Title: "No Unresolved Critical/High Findings",
			ISO27001: "A.8.8", ENS: "op.exp.4", NIS2: "Art. 21(2)(e)", OWASPASVS: "V1.14",
			Status:   "pass",
			Evidence: fmt.Sprintf("0 open critical/high findings in ledger (%d total tracked).", len(findings)),
		})
	} else {
		controls = append(controls, complianceControl{
			ID: "CTRL-VUL-09", Title: "No Unresolved Critical/High Findings",
			ISO27001: "A.8.8", ENS: "op.exp.4", NIS2: "Art. 21(2)(e)", OWASPASVS: "V1.14",
			Status:     "fail",
			Evidence:   fmt.Sprintf("%d open critical/high finding(s) remain unpatched.", openCritHigh),
			ActionItem: "Switch to Blue -> Patch & Verify or Purple Team to patch and verify open critical/high findings.",
		})
	}

	// 10. Security Documentation, Ignore Hygiene & Automated CI
	hasIgnore := fileExistsInWorkspace(root, ".gitignore")
	hasSecDoc := fileExistsInWorkspace(root, "SECURITY.md", "docs/SECURITY.md", ".github/SECURITY.md")
	ciCount := hasAnyFilesMatching(root, ".github/workflows", ".yml") + hasAnyFilesMatching(root, ".github/workflows", ".yaml")
	if hasIgnore && (hasSecDoc || ciCount > 0) {
		controls = append(controls, complianceControl{
			ID: "CTRL-SDLC-10", Title: "Secure SDLC Hygiene (.gitignore, CI, Security Policy)",
			ISO27001: "A.8.25 / A.8.29", ENS: "mp.sw.2", NIS2: "Art. 21(2)(e)", OWASPASVS: "V14.1",
			Status:   "pass",
			Evidence: fmt.Sprintf(".gitignore=%v, SECURITY.md=%v, GitHub workflows=%d.", hasIgnore, hasSecDoc, ciCount),
		})
	} else {
		controls = append(controls, complianceControl{
			ID: "CTRL-SDLC-10", Title: "Secure SDLC Hygiene (.gitignore, CI, Security Policy)",
			ISO27001: "A.8.25 / A.8.29", ENS: "mp.sw.2", NIS2: "Art. 21(2)(e)", OWASPASVS: "V14.1",
			Status:     "partial",
			Evidence:   fmt.Sprintf(".gitignore=%v, SECURITY.md=%v, GitHub workflows=%d.", hasIgnore, hasSecDoc, ciCount),
			ActionItem: "Add SECURITY.md disclosure policy and automated CI security checks.",
		})
	}

	passCount, partialCount, failCount := 0, 0, 0
	points := 0
	for _, c := range controls {
		switch c.Status {
		case "pass":
			passCount++
			points += 100
		case "partial":
			partialCount++
			points += 50
		default:
			failCount++
		}
	}
	score := 0
	if len(controls) > 0 {
		score = points / len(controls)
	}

	return complianceAssessment{
		Workspace:    root,
		GeneratedAt:  time.Now().UTC().Format(time.RFC3339),
		ScorePercent: score,
		PassCount:    passCount,
		PartialCount: partialCount,
		FailCount:    failCount,
		Controls:     controls,
	}, nil
}

func formatComplianceText(rep complianceAssessment) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "GRC Compliance Scorecard (ISO 27001:2022 / ENS / NIS2 / OWASP ASVS): %d%% (%d pass, %d partial, %d fail)\n\n",
		rep.ScorePercent, rep.PassCount, rep.PartialCount, rep.FailCount)
	sb.WriteString("| Control | Status | ISO 27001 | ENS | NIS2 | ASVS | Evidence |\n")
	sb.WriteString("|---|---|---|---|---|---|---|\n")
	for _, c := range rep.Controls {
		fmt.Fprintf(&sb, "| %s %s | %s | %s | %s | %s | %s | %s |\n",
			c.ID, c.Title, strings.ToUpper(c.Status), c.ISO27001, c.ENS, c.NIS2, c.OWASPASVS, c.Evidence)
	}
	return strings.TrimRight(sb.String(), "\n")
}

func (s *Server) handleAgentCompliance(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	rep, err := runComplianceAssessment(ctx, ws)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, rep)
}
