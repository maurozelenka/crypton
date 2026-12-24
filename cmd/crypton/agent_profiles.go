package main

import (
	"net/http"
	"strings"
)

type agentProfileSpec struct {
	ID             string   `json:"id"`
	Label          string   `json:"label"`
	Accent         string   `json:"accent"`
	Headline       string   `json:"headline"`
	DefaultSkills  []string `json:"defaultSkills,omitempty"`
	SystemGuidance string   `json:"-"`
}

var agentProfiles = map[string]agentProfileSpec{
	"code": {
		ID:       "code",
		Label:    "Code",
		Accent:   "#ff5b50",
		Headline: "What are we building",
	},
	"red": {
		ID:            "red",
		Label:         "Red",
		Accent:        "#ff4545",
		Headline:      "What are we auditing",
		DefaultSkills: []string{"owasp-code-review", "secrets-and-config-audit"},
		SystemGuidance: "Active Mode: RED (Authorized Security Assessment & AppSec Audit). " +
			"Operate strictly within the authorized local workspace and active EngagementPolicy. " +
			"Focus on attack-surface mapping, OWASP Top 10 / CWE code review, authentication/authorization boundaries, input validation, and configuration/secret hygiene. " +
			"Use load_skill('owasp-code-review') or load_skill('secrets-and-config-audit') when relevant, delegate focused inspections with spawn_subagent(role='security_auditor'), " +
			"and record every confirmed issue with exact file/line evidence via record_finding.",
	},
	"blue": {
		ID:            "blue",
		Label:         "Blue",
		Accent:        "#38bdf8",
		Headline:      "What are we defending",
		DefaultSkills: []string{"blue-hardening-audit", "detection-rules-and-triage", "patch-and-verify"},
		SystemGuidance: "Active Mode: BLUE (Defensive Hardening, Detection Engineering & Verified Remediation). " +
			"Focus on closing vulnerabilities with minimal, safe patches, hardening server/container/CI/HTTP configurations, writing actionable detection rules (Sigma, YARA, WAF, logging alerts), and triaging logs/incidents locally. " +
			"Use load_skill('blue-hardening-audit'), load_skill('detection-rules-and-triage'), or load_skill('patch-and-verify') when relevant, verify fixes with tests, and transition fixed findings via update_finding.",
	},
}

func resolveAgentProfile(id string) agentProfileSpec {
	key := strings.ToLower(strings.TrimSpace(id))
	if spec, ok := agentProfiles[key]; ok {
		return spec
	}
	return agentProfiles["code"]
}

func (s *Server) handleAgentProfiles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"profiles": []agentProfileSpec{
			agentProfiles["code"],
			agentProfiles["red"],
			agentProfiles["blue"],
		},
	})
}
