package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type remediationBrief struct {
	Finding          securityFinding       `json:"finding"`
	CodeExcerpt      string                `json:"codeExcerpt,omitempty"`
	Impact           *impactAnalysisReport `json:"impact,omitempty"`
	RecommendedTests []string              `json:"recommendedTests,omitempty"`
	PromptBrief      string                `json:"promptBrief"`
}

type findingVerificationResult struct {
	FindingID        string                `json:"findingId"`
	Verified         bool                  `json:"verified"`
	Status           string                `json:"status"`
	File             string                `json:"file,omitempty"`
	RemainingHits    []securityScanHit     `json:"remainingHits,omitempty"`
	Impact           *impactAnalysisReport `json:"impact,omitempty"`
	RecommendedTests []string              `json:"recommendedTests,omitempty"`
	TestCommand      string                `json:"testCommand,omitempty"`
	TestPassed       bool                  `json:"testPassed,omitempty"`
	TestSummary      string                `json:"testSummary,omitempty"`
	Detail           string                `json:"detail"`
	VerifiedAt       string                `json:"verifiedAt"`
}

var (
	evidenceRuleIDRe = regexp.MustCompile(`^\[([A-Z0-9_-]+)\]`)
	firstLineNumRe   = regexp.MustCompile(`\d+`)
)

func (s *findingsStore) getByID(id string) (securityFinding, bool) {
	id = strings.ToUpper(strings.TrimSpace(id))
	if id == "" {
		return securityFinding{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	for _, f := range s.entries {
		if strings.EqualFold(f.ID, id) {
			return f, true
		}
	}
	return securityFinding{}, false
}

func parseFindingLineRange(lines string) (int, int) {
	matches := firstLineNumRe.FindAllString(lines, 2)
	if len(matches) == 0 {
		return 0, 0
	}
	start, _ := strconv.Atoi(matches[0])
	end := start
	if len(matches) > 1 {
		if e, err := strconv.Atoi(matches[1]); err == nil && e >= start {
			end = e
		}
	}
	return start, end
}

func extractRuleIDFromFinding(f securityFinding) string {
	if m := evidenceRuleIDRe.FindStringSubmatch(strings.TrimSpace(f.Evidence)); m != nil {
		return m[1]
	}
	return ""
}

// prepareRemediationBrief gathers exact surrounding code lines, blast-radius impact,
// and targeted test files for a single finding ID so remediation patches are minimal and safe.
func prepareRemediationBrief(ctx context.Context, workspaceRoot, findingID string) (remediationBrief, error) {
	f, ok := defaultFindings.getByID(findingID)
	if !ok {
		return remediationBrief{}, fmt.Errorf("finding %q not found", findingID)
	}
	ws := strings.TrimSpace(workspaceRoot)
	if ws == "" {
		ws = f.Workspace
	}
	brief := remediationBrief{Finding: f}
	if ws != "" && f.File != "" {
		if abs, err := safeWorkspacePath(ws, f.File); err == nil {
			if raw, rerr := os.ReadFile(abs); rerr == nil {
				allLines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
				startL, endL := parseFindingLineRange(f.Lines)
				if startL <= 0 {
					startL = 1
					endL = min(len(allLines), 25)
				}
				lo := max(1, startL-8)
				hi := min(len(allLines), max(endL, startL)+8)
				var ex strings.Builder
				for ln := lo; ln <= hi; ln++ {
					fmt.Fprintf(&ex, "%d: %s\n", ln, allLines[ln-1])
				}
				brief.CodeExcerpt = strings.TrimRight(ex.String(), "\n")
			}
		}
		if imp, ierr := analyzeWorkspaceImpact(ctx, ws, []string{f.File}, 3); ierr == nil {
			brief.Impact = &imp
			brief.RecommendedTests = imp.RecommendedTests
		}
	}

	var pb strings.Builder
	fmt.Fprintf(&pb, "Remediate security finding %s [%s]: %s (%s / %s)\n",
		f.ID, strings.ToUpper(f.Severity), f.Title, f.CWE, f.OWASP)
	if f.File != "" {
		fmt.Fprintf(&pb, "Target: %s (lines %s)\n", f.File, f.Lines)
	}
	if f.Remediation != "" {
		fmt.Fprintf(&pb, "Guidance: %s\n", f.Remediation)
	}
	if len(brief.RecommendedTests) > 0 {
		fmt.Fprintf(&pb, "Impacted Tests: %s\n", strings.Join(brief.RecommendedTests, ", "))
	}
	if brief.CodeExcerpt != "" {
		fmt.Fprintf(&pb, "\nContext:\n%s\n", brief.CodeExcerpt)
	}
	pb.WriteString("\nApply a minimal safe patch, run tests, and call verify_finding_fix to close the finding with verified evidence.")
	brief.PromptBrief = strings.TrimSpace(pb.String())
	return brief, nil
}

// verifyFindingFix deterministically re-scans the affected file after a patch, verifies that
// the previously reported rule/CWE no longer triggers on or near the target lines, optionally
// runs project verification tests if allowed, and transitions the finding to `verified`.
func verifyFindingFix(ctx context.Context, workspaceRoot, findingID string, runTests bool) (findingVerificationResult, error) {
	f, ok := defaultFindings.getByID(findingID)
	if !ok {
		return findingVerificationResult{}, fmt.Errorf("finding %q not found", findingID)
	}
	ws := strings.TrimSpace(workspaceRoot)
	if ws == "" {
		ws = f.Workspace
	}
	if ws == "" {
		return findingVerificationResult{}, fmt.Errorf("no workspace available for finding %s", f.ID)
	}

	res := findingVerificationResult{
		FindingID:  f.ID,
		File:       f.File,
		Status:     f.Status,
		VerifiedAt: time.Now().UTC().Format(time.RFC3339),
	}

	if f.File == "" {
		res.Detail = "Finding has no file path to re-scan deterministically; update status manually after verification."
		return res, nil
	}

	// 1. Blast-radius impact check to identify recommended tests.
	if imp, ierr := analyzeWorkspaceImpact(ctx, ws, []string{f.File}, 3); ierr == nil {
		res.Impact = &imp
		res.RecommendedTests = imp.RecommendedTests
	}

	// 2. Re-scan the affected file using all active built-in + custom rules.
	_, fileHits := scanEditedFilesSecurityHook(ws, []string{f.File})
	targetRule := extractRuleIDFromFinding(f)
	startL, endL := parseFindingLineRange(f.Lines)

	// Filter hits that match the original rule/CWE around the target lines (or anywhere in file if no line range).
	var matching []securityScanHit
	for _, h := range fileHits {
		ruleMatch := (targetRule != "" && strings.EqualFold(h.RuleID, targetRule)) ||
			(f.CWE != "" && strings.EqualFold(h.CWE, f.CWE)) ||
			(targetRule == "" && f.CWE == "")
		if !ruleMatch {
			continue
		}
		if startL > 0 {
			if h.Line >= startL-5 && h.Line <= max(endL, startL)+5 {
				matching = append(matching, h)
			}
		} else {
			matching = append(matching, h)
		}
	}
	res.RemainingHits = matching

	if len(matching) > 0 {
		res.Verified = false
		res.Status = "open"
		res.Detail = fmt.Sprintf("Verification FAILED: %d matching security hit(s) still detected in %s.", len(matching), f.File)
		return res, nil
	}

	// 3. Also check contextual triage: if the file was deleted, verify cleanly.
	abs, err := safeWorkspacePath(ws, f.File)
	fileMissing := false
	if err == nil {
		if _, serr := os.Stat(abs); os.IsNotExist(serr) {
			fileMissing = true
		}
	}

	// 4. Optional deterministic verification test execution (only when requested AND RoE permits).
	if runTests {
		pol := loadWorkspacePolicy(ws)
		if pol.Enabled && pol.ReadOnly {
			res.TestSummary = "Skipped test execution (workspace RoE readOnly=true)"
		} else if cmd := selectAutoVerifyCommand(ws, []string{f.File}); cmd != "" {
			res.TestCommand = cmd
			_, sum := runLiveCommandWithTimeouts(ctx, ws, cmd, 60*time.Second, 30*time.Second, nil)
			res.TestSummary = sum
			res.TestPassed = (sum == "Exit 0")
			if !res.TestPassed {
				res.Verified = false
				res.Status = "patched"
				_, _ = defaultFindings.updateStatus(f.ID, "patched", fmt.Sprintf("Static check cleared %s, but verification command `%s` failed (%s) at %s", f.File, cmd, sum, res.VerifiedAt))
				res.Detail = fmt.Sprintf("Static violation cleared in %s, but `%s` returned %s; marked as patched (not verified).", f.File, cmd, sum)
				return res, nil
			}
		}
	}

	note := fmt.Sprintf("Deterministically verified clear in %s at %s", f.File, res.VerifiedAt)
	if fileMissing {
		note = fmt.Sprintf("Vulnerable file %s removed; verified at %s", f.File, res.VerifiedAt)
	}
	if res.TestCommand != "" && res.TestPassed {
		note += fmt.Sprintf(" (tests passed: %s)", res.TestCommand)
	}
	updated, uerr := defaultFindings.updateStatus(f.ID, "verified", note)
	if uerr != nil {
		return res, uerr
	}
	res.Verified = true
	res.Status = updated.Status
	res.Detail = note
	return res, nil
}

func formatFindingVerificationText(res findingVerificationResult) string {
	var sb strings.Builder
	state := "VERIFIED & CLOSED"
	if !res.Verified {
		state = "STILL PRESENT / NOT VERIFIED"
	}
	fmt.Fprintf(&sb, "Closed-Loop Remediation Verification [%s]: %s\n", res.FindingID, state)
	fmt.Fprintf(&sb, "Status: %s | Detail: %s\n", res.Status, res.Detail)
	if len(res.RemainingHits) > 0 {
		for _, h := range res.RemainingHits {
			fmt.Fprintf(&sb, "- Still matching [%s] %s @ %s:%d -> %s\n", strings.ToUpper(h.Severity), h.RuleID, h.File, h.Line, h.Snippet)
		}
	}
	if len(res.RecommendedTests) > 0 {
		fmt.Fprintf(&sb, "Recommended tests in blast radius: %s\n", strings.Join(res.RecommendedTests, ", "))
	}
	return strings.TrimSpace(sb.String())
}

func (s *Server) handleAgentFindingVerify(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Workspace string `json:"workspace"`
		ID        string `json:"id"`
		Mode      string `json:"mode"` // "verify" (default) | "brief"
		RunTests  bool   `json:"runTests"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.ID) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing finding id"})
		return
	}
	if strings.EqualFold(strings.TrimSpace(body.Mode), "brief") {
		brief, err := prepareRemediationBrief(r.Context(), body.Workspace, body.ID)
		if err != nil {
			sendJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		sendJSON(w, http.StatusOK, brief)
		return
	}
	res, err := verifyFindingFix(r.Context(), body.Workspace, body.ID, body.RunTests)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, res)
}
