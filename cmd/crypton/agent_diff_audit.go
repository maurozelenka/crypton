package main

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type diffRouteAlert struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Snippet string `json:"snippet"`
	Note    string `json:"note"`
}

type gitDiffAuditReport struct {
	Workspace         string            `json:"workspace"`
	BaseRef           string            `json:"baseRef,omitempty"`
	StagedOnly        bool              `json:"stagedOnly"`
	Verdict           string            `json:"verdict"` // "PASS" | "WARN" | "BLOCK"
	ChangedFiles      []string          `json:"changedFiles"`
	AddedLines        int               `json:"addedLines"`
	DurationMs        int64             `json:"durationMs"`
	Hits              []securityScanHit `json:"hits"`
	DependencyChanges []string          `json:"dependencyChanges,omitempty"`
	NewRoutes         []diffRouteAlert  `json:"newRoutes,omitempty"`
	PRReviewMarkdown  string            `json:"prReviewMarkdown"`
}

var (
	diffHunkHeaderRe = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@`)
	diffNewRouteRe   = regexp.MustCompile(`(?:\.HandleFunc\s*\(|\.Handle\s*\(|\b(?:app|router)\.(?:get|post|put|patch|delete|all)\s*\(|@(?:app|router)\.(?:get|post|put|patch|delete|route)\s*\()`)
	diffAuthCueRe    = regexp.MustCompile(`(?i)\b(?:auth|jwt|session|token|requireAuth|middleware|localRequest|authorize|rbac|verify|guard|csrf)\b`)
)

func isDependencyManifestPath(rel string) bool {
	base := strings.ToLower(filepath.Base(rel))
	switch base {
	case "go.mod", "go.sum", "package.json", "package-lock.json", "pnpm-lock.yaml", "yarn.lock",
		"requirements.txt", "pyproject.toml", "poetry.lock", "cargo.toml", "cargo.lock", "dockerfile":
		return true
	}
	return strings.HasPrefix(base, "dockerfile.") || strings.HasPrefix(strings.ToLower(rel), ".github/workflows/")
}

func sanitizeGitDiffRef(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", nil
	}
	if strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, " \t\n\r;&|`$()") {
		return "", fmt.Errorf("invalid git ref %q", ref)
	}
	return ref, nil
}

// runGitDiffSecurityAudit parses unified git diff hunks and applies ALL active security rules
// (built-in + hot-loaded .crypton/rules/*.json) strictly to newly added (+) lines with exact
// destination file line numbers, avoiding legacy codebase noise while catching PR regressions.
func runGitDiffSecurityAudit(ctx context.Context, workspaceRoot, baseRef string, stagedOnly bool) (gitDiffAuditReport, error) {
	start := time.Now()
	root := strings.TrimSpace(workspaceRoot)
	if root == "" {
		return gitDiffAuditReport{}, fmt.Errorf("no workspace selected")
	}
	cleanRef, err := sanitizeGitDiffRef(baseRef)
	if err != nil {
		return gitDiffAuditReport{}, err
	}

	c, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	var diffArgs []string
	if cleanRef != "" {
		diffArgs = []string{"diff", "--unified=0", "--no-ext-diff", "--no-textconv", cleanRef + "...HEAD"}
	} else if stagedOnly {
		diffArgs = []string{"diff", "--cached", "--unified=0", "--no-ext-diff", "--no-textconv"}
	} else {
		// Audit both staged and unstaged changes against HEAD when HEAD exists; fall back to plain diff.
		if _, herr := gitOutput(c, root, "rev-parse", "--verify", "--quiet", "HEAD"); herr == nil {
			diffArgs = []string{"diff", "HEAD", "--unified=0", "--no-ext-diff", "--no-textconv"}
		} else {
			diffArgs = []string{"diff", "--cached", "--unified=0", "--no-ext-diff", "--no-textconv"}
		}
	}

	rawDiff, derr := gitOutput(c, root, diffArgs...)
	if derr != nil && cleanRef != "" {
		// Fallback to two-dot diff when merge-base is unavailable (e.g., single-branch repo).
		rawDiff, derr = gitOutput(c, root, "diff", "--unified=0", "--no-ext-diff", "--no-textconv", cleanRef)
	}
	if derr != nil {
		return gitDiffAuditReport{}, fmt.Errorf("git diff failed: %w", derr)
	}

	rules, _, _ := loadEffectiveSecurityRules(root)
	rep := analyzeUnifiedDiffText(root, cleanRef, stagedOnly, rawDiff, rules)
	rep.DurationMs = time.Since(start).Milliseconds()
	rep.PRReviewMarkdown = formatGitDiffPRReview(rep)
	return rep, nil
}

func analyzeUnifiedDiffText(workspaceRoot, baseRef string, stagedOnly bool, rawDiff string, rules []securityScanRule) gitDiffAuditReport {
	rep := gitDiffAuditReport{
		Workspace:  workspaceRoot,
		BaseRef:    baseRef,
		StagedOnly: stagedOnly,
		Verdict:    "PASS",
	}
	if strings.TrimSpace(rawDiff) == "" {
		return rep
	}

	seenFiles := map[string]bool{}
	seenDep := map[string]bool{}
	var currentFile string
	var applicable []securityScanRule
	var isTestFile bool
	var skipSelf bool
	curLine := 0

	lines := strings.Split(strings.ReplaceAll(rawDiff, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if strings.HasPrefix(line, "+++ b/") {
			currentFile = filepath.ToSlash(strings.TrimPrefix(line, "+++ b/"))
			lower := strings.ToLower(currentFile)
			if !seenFiles[currentFile] {
				seenFiles[currentFile] = true
				rep.ChangedFiles = append(rep.ChangedFiles, currentFile)
				if isDependencyManifestPath(currentFile) && !seenDep[currentFile] {
					seenDep[currentFile] = true
					rep.DependencyChanges = append(rep.DependencyChanges, currentFile)
				}
			}
			skipSelf = strings.HasSuffix(lower, "agent_scanner.go") ||
				strings.HasSuffix(lower, "agent_scanner_test.go") ||
				strings.HasSuffix(lower, "agent_diff_audit.go") ||
				strings.HasSuffix(lower, "agent_diff_audit_test.go")
			isTestFile = strings.Contains(lower, "_test.") || strings.Contains(lower, ".test.") || strings.Contains(lower, ".spec.")
			applicable = applicable[:0]
			if !skipSelf {
				for _, r := range rules {
					if ruleAppliesToFile(r, currentFile) {
						applicable = append(applicable, r)
					}
				}
			}
			curLine = 0
			continue
		}
		if strings.HasPrefix(line, "+++ /dev/null") {
			currentFile = ""
			applicable = nil
			curLine = 0
			continue
		}
		if m := diffHunkHeaderRe.FindStringSubmatch(line); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil {
				curLine = n
			}
			continue
		}
		if currentFile == "" || curLine <= 0 {
			continue
		}
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			added := line[1:]
			lineNo := curLine
			curLine++
			rep.AddedLines++
			if skipSelf || len(added) > 2000 {
				continue
			}
			// Check newly added routes without nearby auth cue in the same hunk window.
			if !isTestFile && diffNewRouteRe.MatchString(added) && len(rep.NewRoutes) < 15 {
				windowEnd := min(len(lines), i+6)
				windowText := added
				for k := max(0, i-2); k < windowEnd; k++ {
					windowText += "\n" + lines[k]
				}
				if !diffAuthCueRe.MatchString(windowText) {
					snip := strings.TrimSpace(added)
					if len(snip) > 120 {
						snip = snip[:117] + "..."
					}
					rep.NewRoutes = append(rep.NewRoutes, diffRouteAlert{
						File:    currentFile,
						Line:    lineNo,
						Snippet: snip,
						Note:    "Newly added route handler has no visible auth/guard cue in diff hunk; verify access control.",
					})
				}
			}
			for _, rule := range applicable {
				if !rule.Pattern.MatchString(added) {
					continue
				}
				if rule.Redact && (looksLikePlaceholderSecret(added) || isTestFile) {
					continue
				}
				if rule.ID == "INJ-PY-DESER" && (strings.Contains(added, "SafeLoader") || strings.Contains(added, "CSafeLoader")) {
					continue
				}
				snippet := strings.TrimSpace(added)
				if rule.Redact {
					snippet = redactSecretSnippet(added, rule.Pattern)
				} else if len(snippet) > 180 {
					snippet = snippet[:177] + "..."
				}
				rep.Hits = append(rep.Hits, securityScanHit{
					RuleID:      rule.ID,
					Category:    rule.Category,
					Title:       rule.Title,
					Severity:    rule.Severity,
					CWE:         rule.CWE,
					OWASP:       rule.OWASP,
					AttackRef:   rule.AttackRef,
					File:        currentFile,
					Line:        lineNo,
					Snippet:     snippet,
					Remediation: rule.Remediation,
				})
				if len(rep.Hits) >= 60 {
					break
				}
			}
		} else if !strings.HasPrefix(line, "-") && !strings.HasPrefix(line, `\`) {
			curLine++
		}
	}

	verdict := "PASS"
	for _, h := range rep.Hits {
		if h.Severity == "critical" || h.Severity == "high" || h.Category == "secrets" {
			verdict = "BLOCK"
			break
		}
		verdict = "WARN"
	}
	if verdict == "PASS" && (len(rep.NewRoutes) > 0 || len(rep.DependencyChanges) > 0) {
		verdict = "WARN"
	}
	rep.Verdict = verdict
	return rep
}

func formatGitDiffPRReview(rep gitDiffAuditReport) string {
	var sb strings.Builder
	scope := "working tree vs HEAD"
	if rep.BaseRef != "" {
		scope = rep.BaseRef + "...HEAD"
	} else if rep.StagedOnly {
		scope = "staged index"
	}
	fmt.Fprintf(&sb, "### Crypton Security Diff Review (%s) — Verdict: **%s**\n", scope, rep.Verdict)
	fmt.Fprintf(&sb, "- Scanned **%d changed file(s)** (**+%d added lines**) in %dms\n",
		len(rep.ChangedFiles), rep.AddedLines, rep.DurationMs)
	if len(rep.Hits) == 0 && len(rep.NewRoutes) == 0 && len(rep.DependencyChanges) == 0 {
		sb.WriteString("- No newly introduced secrets, SAST violations, unguarded routes, or supply-chain manifest changes detected.\n")
		return strings.TrimSpace(sb.String())
	}
	if len(rep.Hits) > 0 {
		sb.WriteString("\n#### Newly Introduced Security Findings\n")
		for _, h := range rep.Hits {
			fmt.Fprintf(&sb, "- **[%s]** `%s` (%s) at `%s:%d`: %s\n  - Snippet: `%s`\n  - Fix: %s\n",
				strings.ToUpper(h.Severity), h.RuleID, h.CWE, h.File, h.Line, h.Title, h.Snippet, h.Remediation)
		}
	}
	if len(rep.NewRoutes) > 0 {
		sb.WriteString("\n#### New Attack-Surface Routes Requiring Auth Verification\n")
		for _, rt := range rep.NewRoutes {
			fmt.Fprintf(&sb, "- `%s:%d`: `%s` — %s\n", rt.File, rt.Line, rt.Snippet, rt.Note)
		}
	}
	if len(rep.DependencyChanges) > 0 {
		sb.WriteString("\n#### Supply-Chain / CI Manifests Modified\n")
		for _, dep := range rep.DependencyChanges {
			fmt.Fprintf(&sb, "- `%s` (run `scan_cves` / SBOM diff before merge)\n", dep)
		}
	}
	return strings.TrimSpace(sb.String())
}

func (s *Server) handleAgentGitDiffAudit(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	baseRef := strings.TrimSpace(r.URL.Query().Get("baseRef"))
	stagedOnly := r.URL.Query().Get("stagedOnly") == "1" || r.URL.Query().Get("stagedOnly") == "true"
	if r.Method == http.MethodPost {
		var body struct {
			Workspace  string `json:"workspace"`
			BaseRef    string `json:"baseRef"`
			StagedOnly bool   `json:"stagedOnly"`
		}
		if err := readJSONBody(r, &body); err == nil {
			if strings.TrimSpace(body.Workspace) != "" {
				ws = strings.TrimSpace(body.Workspace)
			}
			if strings.TrimSpace(body.BaseRef) != "" {
				baseRef = strings.TrimSpace(body.BaseRef)
			}
			stagedOnly = body.StagedOnly
		}
	}
	rep, err := runGitDiffSecurityAudit(r.Context(), ws, baseRef, stagedOnly)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, rep)
}
