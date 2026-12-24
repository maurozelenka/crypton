package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type signedEngagementBundle struct {
	Schema            string                 `json:"schema"`
	GeneratedAt       string                 `json:"generatedAt"`
	ToolVersion       string                 `json:"toolVersion"`
	Workspace         string                 `json:"workspace"`
	Policy            EngagementPolicy       `json:"policy"`
	Findings          []securityFinding      `json:"findings"`
	MemoryFacts       []memoryFact           `json:"memoryFacts"`
	Telemetry         telemetrySnapshot      `json:"telemetry"`
	AuditChain        auditChainVerification `json:"auditChain"`
	RecentAudit       []auditLogEntry        `json:"recentAudit"`
	CustomRuleCount   int                    `json:"customRuleCount"`
	SectionDigests    map[string]string      `json:"sectionDigests"`
	BundleSHA256      string                 `json:"bundleSha256"`
}

type bundleVerifyResult struct {
	Valid             bool     `json:"valid"`
	ExpectedBundleSHA string   `json:"expectedBundleSha"`
	ActualBundleSHA   string   `json:"actualBundleSha"`
	TamperedSections  []string `json:"tamperedSections,omitempty"`
	Detail            string   `json:"detail"`
}

func sha256CanonicalJSON(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func computeBundleRootDigest(sectionDigests map[string]string, schema, generatedAt, toolVersion, workspace string) string {
	keys := make([]string, 0, len(sectionDigests))
	for k := range sectionDigests {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s|%s|%s|%s\n", schema, generatedAt, toolVersion, workspace)
	for _, k := range keys {
		fmt.Fprintf(&sb, "%s=%s\n", k, sectionDigests[k])
	}
	sum := sha256.Sum256([]byte(sb.String()))
	return hex.EncodeToString(sum[:])
}

// buildSignedEngagementBundle creates a portable, tamper-evident JSON snapshot of the
// entire cybersecurity engagement (RoE policy, findings, persistent memory, efficiency
// telemetry, SHA-256 audit trail) with per-section SHA-256 digests and a root manifest hash.
func buildSignedEngagementBundle(workspaceRoot string) (signedEngagementBundle, error) {
	ws := strings.TrimSpace(workspaceRoot)
	pol := loadWorkspacePolicy(ws)
	findings := defaultFindings.list(ws)
	memFacts := loadWorkspaceMemoryFacts(ws)
	telem := defaultTelemetry.summary()
	chain := defaultPolicyAudit.verifyChain()
	audits := defaultPolicyAudit.list(ws, 150)

	_, sources, _ := loadEffectiveSecurityRules(ws)
	customRules := 0
	for _, src := range sources {
		if src != "builtin" {
			customRules++
		}
	}

	b := signedEngagementBundle{
		Schema:          "crypton.engagement-bundle.v1",
		GeneratedAt:     time.Now().UTC().Format(time.RFC3339),
		ToolVersion:     appVersion,
		Workspace:       ws,
		Policy:          pol,
		Findings:        findings,
		MemoryFacts:     memFacts,
		Telemetry:       telem,
		AuditChain:      chain,
		RecentAudit:     audits,
		CustomRuleCount: customRules,
	}

	digests := map[string]string{}
	sections := map[string]any{
		"policy":      b.Policy,
		"findings":    b.Findings,
		"memoryFacts": b.MemoryFacts,
		"telemetry":   b.Telemetry,
		"auditChain":  b.AuditChain,
		"recentAudit": b.RecentAudit,
	}
	for name, val := range sections {
		d, err := sha256CanonicalJSON(val)
		if err != nil {
			return signedEngagementBundle{}, err
		}
		digests[name] = d
	}
	b.SectionDigests = digests
	b.BundleSHA256 = computeBundleRootDigest(digests, b.Schema, b.GeneratedAt, b.ToolVersion, b.Workspace)
	return b, nil
}

// verifySignedEngagementBundle recomputes every section SHA-256 and the root digest offline
// to detect any post-export tampering (for TFM auditability and enterprise handoffs).
func verifySignedEngagementBundle(b signedEngagementBundle) bundleVerifyResult {
	sections := map[string]any{
		"policy":      b.Policy,
		"findings":    b.Findings,
		"memoryFacts": b.MemoryFacts,
		"telemetry":   b.Telemetry,
		"auditChain":  b.AuditChain,
		"recentAudit": b.RecentAudit,
	}
	recomputed := make(map[string]string, len(sections))
	var tampered []string
	for name, val := range sections {
		d, err := sha256CanonicalJSON(val)
		if err != nil {
			tampered = append(tampered, name)
			continue
		}
		recomputed[name] = d
		if b.SectionDigests == nil || b.SectionDigests[name] != d {
			tampered = append(tampered, name)
		}
	}
	sort.Strings(tampered)
	actualRoot := computeBundleRootDigest(recomputed, b.Schema, b.GeneratedAt, b.ToolVersion, b.Workspace)
	valid := len(tampered) == 0 && b.BundleSHA256 != "" && b.BundleSHA256 == actualRoot
	detail := "All 6 engagement sections and root SHA-256 manifest verified intact."
	if !valid {
		if len(tampered) > 0 {
			detail = fmt.Sprintf("Integrity violation detected in section(s): %s", strings.Join(tampered, ", "))
		} else {
			detail = "Root bundleSha256 mismatch (metadata or digest header modified)."
		}
	}
	return bundleVerifyResult{
		Valid:             valid,
		ExpectedBundleSHA: b.BundleSHA256,
		ActualBundleSHA:   actualRoot,
		TamperedSections:  tampered,
		Detail:            detail,
	}
}

// generateHardenedCISecurityGate inspects the workspace stack and produces a least-privilege,
// pinned GitHub Actions security gate workflow tailored to the repo's real languages.
func generateHardenedCISecurityGate(workspaceRoot string) (string, []string) {
	ws := strings.TrimSpace(workspaceRoot)
	var stacks []string
	hasFile := func(rel string) bool {
		if ws == "" {
			return false
		}
		_, err := os.Stat(filepath.Join(ws, filepath.FromSlash(rel)))
		return err == nil
	}
	hasGo := hasFile("go.mod")
	hasNode := hasFile("package.json") || hasFile("client/package.json")
	hasNodeClient := !hasFile("package.json") && hasFile("client/package.json")
	hasPy := hasFile("requirements.txt") || hasFile("pyproject.toml")
	hasDocker := hasFile("Dockerfile") || hasFile("docker-compose.yml")

	if hasGo {
		stacks = append(stacks, "go")
	}
	if hasNode {
		stacks = append(stacks, "node")
	}
	if hasPy {
		stacks = append(stacks, "python")
	}
	if hasDocker {
		stacks = append(stacks, "docker")
	}
	if len(stacks) == 0 {
		stacks = append(stacks, "generic")
	}

	var sb strings.Builder
	sb.WriteString("# Generated by Crypton Cybersecurity AI Workstation\n")
	sb.WriteString("# Least-privilege CI Security Gate (OWASP / ISO 27001 / NIS2 aligned)\n")
	sb.WriteString("name: Crypton Security Gate\n\n")
	sb.WriteString("on:\n")
	sb.WriteString("  push:\n")
	sb.WriteString("    branches: [ main ]\n")
	sb.WriteString("  pull_request:\n")
	sb.WriteString("    branches: [ main ]\n\n")
	sb.WriteString("permissions:\n")
	sb.WriteString("  contents: read\n")
	sb.WriteString("  security-events: write\n\n")
	sb.WriteString("concurrency:\n")
	sb.WriteString("  group: crypton-sec-${{ github.ref }}\n")
	sb.WriteString("  cancel-in-progress: true\n\n")
	sb.WriteString("jobs:\n")
	sb.WriteString("  secrets-and-policy:\n")
	sb.WriteString("    runs-on: ubuntu-latest\n")
	sb.WriteString("    steps:\n")
	sb.WriteString("      - uses: actions/checkout@v4\n")
	sb.WriteString("        with:\n")
	sb.WriteString("          fetch-depth: 0\n")
	sb.WriteString("      - name: Scan committed files for leaked credentials\n")
	sb.WriteString("        run: |\n")
	sb.WriteString("          if git grep -nE '(AKIA|ASIA)[0-9A-Z]{16}|-----BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY-----|ghp_[A-Za-z0-9]{30,}' -- ':!*_test.*' ':!*.md'; then\n")
	sb.WriteString("            echo 'Secret pattern detected in repository!' && exit 1\n")
	sb.WriteString("          fi\n")

	if hasGo {
		sb.WriteString("\n  go-security-and-tests:\n")
		sb.WriteString("    runs-on: ubuntu-latest\n")
		sb.WriteString("    steps:\n")
		sb.WriteString("      - uses: actions/checkout@v4\n")
		sb.WriteString("      - uses: actions/setup-go@v5\n")
		sb.WriteString("        with:\n")
		sb.WriteString("          go-version-file: go.mod\n")
		sb.WriteString("      - name: Go vet & unit test suite\n")
		sb.WriteString("        run: |\n")
		sb.WriteString("          go vet ./...\n")
		sb.WriteString("          go test -race -count=1 ./...\n")
		sb.WriteString("      - name: Go vulnerability audit (govulncheck)\n")
		sb.WriteString("        run: go run golang.org/x/vuln/cmd/govulncheck@latest ./...\n")
	}

	if hasNode {
		workDir := "."
		if hasNodeClient {
			workDir = "client"
		}
		sb.WriteString("\n  node-security-and-audit:\n")
		sb.WriteString("    runs-on: ubuntu-latest\n")
		sb.WriteString("    defaults:\n")
		sb.WriteString("      run:\n")
		fmt.Fprintf(&sb, "        working-directory: %s\n", workDir)
		sb.WriteString("    steps:\n")
		sb.WriteString("      - uses: actions/checkout@v4\n")
		sb.WriteString("      - uses: actions/setup-node@v4\n")
		sb.WriteString("        with:\n")
		sb.WriteString("          node-version: '22'\n")
		sb.WriteString("      - name: Clean install & production audit\n")
		sb.WriteString("        run: |\n")
		sb.WriteString("          npm ci --ignore-scripts\n")
		sb.WriteString("          npm audit --omit=dev --audit-level=high\n")
		sb.WriteString("          npm run build\n")
	}

	if hasPy {
		sb.WriteString("\n  python-security-audit:\n")
		sb.WriteString("    runs-on: ubuntu-latest\n")
		sb.WriteString("    steps:\n")
		sb.WriteString("      - uses: actions/checkout@v4\n")
		sb.WriteString("      - uses: actions/setup-python@v5\n")
		sb.WriteString("        with:\n")
		sb.WriteString("          python-version: '3.12'\n")
		sb.WriteString("      - name: Dependency audit (pip-audit) & static check (bandit)\n")
		sb.WriteString("        run: |\n")
		sb.WriteString("          python -m pip install --upgrade pip pip-audit bandit\n")
		sb.WriteString("          if [ -f requirements.txt ]; then pip-audit -r requirements.txt; fi\n")
		sb.WriteString("          bandit -r . -ll -x tests,venv,.venv\n")
	}

	if hasDocker {
		sb.WriteString("\n  container-hardening:\n")
		sb.WriteString("    runs-on: ubuntu-latest\n")
		sb.WriteString("    steps:\n")
		sb.WriteString("      - uses: actions/checkout@v4\n")
		sb.WriteString("      - name: Check Dockerfile non-root & pinned base tags\n")
		sb.WriteString("        run: |\n")
		sb.WriteString("          if grep -iE '^FROM .*:latest' Dockerfile; then echo 'Unpinned :latest base image'; exit 1; fi\n")
		sb.WriteString("          if ! grep -iE '^USER ' Dockerfile; then echo 'Missing non-root USER instruction'; exit 1; fi\n")
	}

	return sb.String(), stacks
}

func (s *Server) handleAgentBundleExport(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	bundle, err := buildSignedEngagementBundle(ws)
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", `attachment; filename="crypton-signed-engagement.json"`)
	}
	sendJSON(w, http.StatusOK, bundle)
}

func (s *Server) handleAgentBundleVerify(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var bundle signedEngagementBundle
	if err := readJSONBody(r, &bundle); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid engagement bundle JSON: " + err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, verifySignedEngagementBundle(bundle))
}

func (s *Server) handleAgentCIWorkflow(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	yamlText, stacks := generateHardenedCISecurityGate(ws)
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Type", "text/yaml; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="crypton-security-gate.yml"`)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(yamlText))
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"filename": ".github/workflows/crypton-security-gate.yml",
		"stacks":   stacks,
		"yaml":     yamlText,
	})
}
