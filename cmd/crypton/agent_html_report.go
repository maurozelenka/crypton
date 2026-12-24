package main

import (
	"context"
	"fmt"
	"html"
	"path/filepath"
	"strings"
	"time"
)

type turnFollowup struct {
	Label  string `json:"label"`
	Prompt string `json:"prompt"`
}

// computeTurnFollowups derives up to 3 high-value contextual next actions after an agent turn
// (inspired by Freebuff suggest_followups, tailored to Crypton's Red/Blue/Purple/CTI/GRC workflows).
func computeTurnFollowups(domainID, specID, workspace string, ledger *turnLedger) []turnFollowup {
	var out []turnFollowup
	add := func(label, prompt string) {
		if len(out) >= 3 {
			return
		}
		for _, existing := range out {
			if existing.Label == label {
				return
			}
		}
		out = append(out, turnFollowup{Label: label, Prompt: prompt})
	}

	hasModified := ledger != nil && len(ledger.modifiedFilesCopy()) > 0
	openFindings := 0
	if workspace != "" {
		for _, f := range defaultFindings.list(workspace) {
			if f.Status == "open" {
				openFindings++
			}
		}
	}

	switch domainID {
	case "red":
		if openFindings > 0 {
			add("Patch open findings", "Call list_findings, load patch-and-verify, and propose minimal defensive patches for the highest-severity open finding.")
		} else {
			add("Run SAST & Secret scan", "Run security_scan(scope='all', auto_record=true) and verify every finding with read_file.")
		}
		add("Map Attack Surface", "Call map_attack_surface to generate an endpoint authorization matrix and Mermaid STRIDE trust-boundary diagram.")
		add("Check CVEs (OSV.dev)", "Run scan_cves and inspect_dependencies to check for vulnerable or unpinned supply-chain packages.")
	case "blue":
		if hasModified {
			add("Verify & close findings", "Run the project test suite, confirm zero regressions, and update fixed findings to verified via update_finding.")
		}
		add("Write Sigma detection", "Draft a Sigma YAML detection rule for the issue discussed above and verify it with validate_detection_rule.")
		add("Run GRC Scorecard", "Run compliance_assess to measure updated ISO 27001 / ENS / NIS2 / OWASP ASVS posture.")
	case "purple":
		add("Verify controls & tests", "Check test coverage for all security guards and update verified findings with update_finding.")
		add("Export Executive Report", "Call list_findings and summarize closed-loop Purple Team metrics (open vs patched vs verified).")
		add("STRIDE Threat Model", "Call map_attack_surface and produce a prioritized STRIDE threat model.")
	case "cti":
		add("Trace CVE reachability", "Call scan_cves and trace any matched advisory in our codebase using inspect_dependencies and find_references.")
		add("Draft YARA / Sigma", "Generate a YARA or Sigma detection rule for the TTPs discussed and verify it with validate_detection_rule.")
		add("Executive Threat Brief", "Summarize these TTPs into a concise CISO threat brief with confidence levels and mitigations.")
	case "grc":
		add("Run Compliance Scorecard", "Call compliance_assess to generate an evidence-backed ISO 27001 / ENS / NIS2 / ASVS gap matrix.")
		add("Prioritize Risk Register", "Call list_findings and build a Risk Register ranked by Likelihood x Impact with a 30-60-90 day roadmap.")
		add("Audit SBOM hygiene", "Call inspect_dependencies and flag any unpinned or :latest supply-chain risks.")
	default:
		if hasModified {
			add("Run security review", "Run security_scan on the modified files and verify no regressions or new vulnerabilities were introduced.")
			add("Add regression tests", "Write focused unit tests covering edge cases for the changes above and run them.")
		} else if workspace != "" {
			add("Quick SAST check", "Run security_scan(scope='all') to check this workspace for security or secret hygiene issues.")
		}
	}
	_ = specID
	return out
}

// renderSecurityReportHTML builds a self-contained, print-ready, XSS-safe Executive HTML
// Cybersecurity Report combining Findings, Compliance Scorecard, SBOM summary, and SHA-256 Audit Seal.
func renderSecurityReportHTML(ctx context.Context, workspace string) string {
	findings := defaultFindings.list(workspace)
	chain := defaultPolicyAudit.verifyChain()
	var comp *complianceAssessment
	var sbom *sbomReport
	if strings.TrimSpace(workspace) != "" {
		if c, err := runComplianceAssessment(ctx, workspace); err == nil {
			comp = &c
		}
		if s, err := buildWorkspaceSBOM(ctx, workspace); err == nil {
			sbom = &s
		}
	}

	sevCounts := map[string]int{"critical": 0, "high": 0, "medium": 0, "low": 0, "info": 0}
	statusCounts := map[string]int{"open": 0, "patched": 0, "verified": 0, "false_positive": 0}
	for _, f := range findings {
		sevCounts[f.Severity]++
		statusCounts[f.Status]++
	}
	activeTotal := len(findings) - statusCounts["false_positive"]
	remPct := 100
	if activeTotal > 0 {
		remPct = ((statusCounts["patched"] + statusCounts["verified"]) * 100) / activeTotal
	}

	esc := html.EscapeString
	projectName := "Crypton Workspace"
	if workspace != "" {
		projectName = filepath.Base(workspace)
	}
	chainBadge := `<span class="badge pass">SHA-256 VERIFIED</span>`
	if !chain.Valid {
		chainBadge = `<span class="badge fail">CHAIN ALERT</span>`
	}
	headShort := "none"
	if len(chain.HeadHash) >= 16 {
		headShort = chain.HeadHash[:16] + "..."
	}

	var sb strings.Builder
	sb.WriteString(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">`)
	fmt.Fprintf(&sb, `<title>Crypton Security Report - %s</title>`, esc(projectName))
	sb.WriteString(`<style>
:root{--bg:#0b0b0f;--card:#13131a;--line:#262633;--fg:#ececf2;--muted:#9898a8;--accent:#ff4545;--ok:#10b981;--warn:#f59e0b;--bad:#ef4444}
*{box-sizing:border-box}body{margin:0;padding:32px;background:var(--bg);color:var(--fg);font:14px/1.6 -apple-system,Segoe UI,Roboto,sans-serif}
.wrap{max-width:1040px;margin:0 auto}h1{margin:0 0 6px;font-size:26px;letter-spacing:-.02em}h2{margin:28px 0 12px;font-size:17px;border-bottom:1px solid var(--line);padding-bottom:6px}
.meta{color:var(--muted);font-size:12px;font-family:Consolas,monospace}.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(170px,1fr));gap:12px;margin:20px 0}
.kpi{background:var(--card);border:1px solid var(--line);border-radius:12px;padding:14px}.kpi .v{font-size:24px;font-weight:700;font-family:Consolas,monospace}.kpi .l{font-size:11px;color:var(--muted);text-transform:uppercase}
table{width:100%;border-collapse:collapse;background:var(--card);border:1px solid var(--line);border-radius:10px;overflow:hidden;font-size:12.5px}
th,td{padding:9px 11px;border-bottom:1px solid var(--line);text-align:left;vertical-align:top}th{background:#181822;color:#b8b8c8;font-weight:600}
.badge{display:inline-block;padding:2px 7px;border-radius:999px;font:600 10.5px Consolas,monospace;text-transform:uppercase}
.critical,.fail{background:#ef444428;color:#fca5a5;border:1px solid #ef444466}.high{background:#f9731628;color:#fdba74;border:1px solid #f9731666}
.medium,.partial{background:#f59e0b24;color:#fcd34d;border:1px solid #f59e0b55}.low,.info{background:#38bdf822;color:#7dd3fc;border:1px solid #38bdf855}
.pass,.verified,.patched{background:#10b98124;color:#6ee7b7;border:1px solid #10b98155}.open{background:#ffffff12;color:#e4e4ea;border:1px solid #ffffff26}
.seal{background:var(--card);border:1px solid var(--line);border-radius:12px;padding:14px;margin-top:20px;font-family:Consolas,monospace;font-size:12px}
@media print{body{background:#fff;color:#111;padding:12px}.kpi,table,.seal{background:#fff;border-color:#d4d4d8}th{background:#f4f4f5;color:#111}.meta,.kpi .l{color:#52525b}}
</style></head><body><div class="wrap">`)

	fmt.Fprintf(&sb, `<h1>Crypton Cybersecurity Assessment Report</h1><div class="meta">Workspace: %s · Generated: %s · Engine: Crypton %s</div>`,
		esc(workspace), esc(time.Now().UTC().Format(time.RFC3339)), esc(appVersion))

	compVal := "N/A"
	if comp != nil {
		compVal = fmt.Sprintf("%d%%", comp.ScorePercent)
	}
	sbomVal := "0"
	if sbom != nil {
		sbomVal = fmt.Sprintf("%d (%d flagged)", sbom.Total, sbom.RiskyCount)
	}
	fmt.Fprintf(&sb, `<div class="grid">
<div class="kpi"><div class="v">%d</div><div class="l">Total Findings</div></div>
<div class="kpi"><div class="v">%d / %d</div><div class="l">Critical / High</div></div>
<div class="kpi"><div class="v">%d%%</div><div class="l">Remediation Rate</div></div>
<div class="kpi"><div class="v">%s</div><div class="l">GRC Posture Score</div></div>
<div class="kpi"><div class="v">%s</div><div class="l">SBOM Components</div></div>
</div>`, len(findings), sevCounts["critical"], sevCounts["high"], remPct, esc(compVal), esc(sbomVal))

	sb.WriteString(`<h2>1. Findings Ledger</h2>`)
	if len(findings) == 0 {
		sb.WriteString(`<p class="meta">No recorded findings for this workspace.</p>`)
	} else {
		sb.WriteString(`<table><thead><tr><th>ID</th><th>Severity</th><th>Status</th><th>CWE / OWASP</th><th>Location</th><th>Title &amp; Remediation</th></tr></thead><tbody>`)
		for _, f := range findings {
			loc := f.File
			if f.Lines != "" {
				loc += ":" + f.Lines
			}
			fmt.Fprintf(&sb, `<tr><td><code>%s</code></td><td><span class="badge %s">%s</span></td><td><span class="badge %s">%s</span></td><td>%s %s</td><td><code>%s</code></td><td><strong>%s</strong><br><span class="meta">%s</span></td></tr>`,
				esc(f.ID), esc(f.Severity), esc(f.Severity), esc(f.Status), esc(f.Status),
				esc(f.CWE), esc(f.OWASP), esc(loc), esc(f.Title), esc(f.Remediation))
		}
		sb.WriteString(`</tbody></table>`)
	}

	if comp != nil && len(comp.Controls) > 0 {
		sb.WriteString(`<h2>2. Compliance Scorecard (ISO/IEC 27001:2022 · Spanish ENS · EU NIS2 · OWASP ASVS)</h2>`)
		sb.WriteString(`<table><thead><tr><th>Control</th><th>Status</th><th>ISO 27001</th><th>ENS</th><th>NIS2</th><th>ASVS</th><th>Verified Evidence</th></tr></thead><tbody>`)
		for _, c := range comp.Controls {
			fmt.Fprintf(&sb, `<tr><td><strong>%s</strong> %s</td><td><span class="badge %s">%s</span></td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>`,
				esc(c.ID), esc(c.Title), esc(c.Status), esc(c.Status), esc(c.ISO27001), esc(c.ENS), esc(c.NIS2), esc(c.OWASPASVS), esc(c.Evidence))
		}
		sb.WriteString(`</tbody></table>`)
	}

	fmt.Fprintf(&sb, `<h2>3. Cryptographic Chain of Custody</h2><div class="seal">%s &nbsp; Checked entries: %d &nbsp;|&nbsp; Head SHA-256: %s &nbsp;|&nbsp; Legacy unhashed: %d</div>`,
		chainBadge, chain.Checked, esc(headShort), chain.LegacyUnhashed)

	sb.WriteString(`</div></body></html>`)
	return sb.String()
}
