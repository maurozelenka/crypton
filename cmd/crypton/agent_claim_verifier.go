package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type claimIssue struct {
	Severity string `json:"severity"` // high | medium
	Kind     string `json:"kind"`     // phantom_file | unrecorded_edit | unverified_pass_claim
	Claim    string `json:"claim"`
	Detail   string `json:"detail"`
}

type claimVerificationReport struct {
	Score         int          `json:"score"`
	Verified      bool         `json:"verified"`
	CheckedFiles  int          `json:"checkedFiles"`
	CheckedClaims int          `json:"checkedClaims"`
	Issues        []claimIssue `json:"issues"`
	Summary       string       `json:"summary"`
	DurationMs    int64        `json:"durationMs"`
}

var (
	reCitedFilePath = regexp.MustCompile("`([a-zA-Z0-9_./\\\\-]+\\.(?:go|ts|tsx|js|jsx|mjs|py|rs|json|yml|yaml|css|html|md))`")
	reEditVerbNear  = regexp.MustCompile("(?i)\\b(?:edited|modified|updated|created|wrote|patched|fixed|modifiqu[eé]|edit[eé]|cre[eé]|actualic[eé])\\b[^\\n]{0,40}`([a-zA-Z0-9_./\\\\-]+\\.(?:go|ts|tsx|js|jsx|mjs|py|rs|json|yml|yaml|css|html|md))`")
	rePassClaim     = regexp.MustCompile(`(?i)\b(?:all tests pass(?:ed)?|tests? passed|build succeeded|compiles? cleanly|0 errors|zero errors|todos los tests pasan|compila sin errores|build en verde|verificado sin errores)\b`)
)

func isIgnoredPlaceholderPath(p string) bool {
	lower := strings.ToLower(p)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "file://") {
		return true
	}
	return strings.Contains(lower, "example.") || strings.Contains(lower, "your_file") || strings.Contains(lower, "path/to/")
}

func claimFileExistsInWorkspace(workspace, rel string) bool {
	if strings.TrimSpace(workspace) == "" {
		return true
	}
	clean := filepath.Clean(filepath.FromSlash(strings.TrimSpace(rel)))
	if filepath.IsAbs(clean) {
		_, err := os.Stat(clean)
		return err == nil
	}
	if abs, err := safeWorkspacePath(workspace, clean); err == nil {
		if _, serr := os.Stat(abs); serr == nil {
			return true
		}
	}
	// Check basename fallback inside indexed workspace files (common when LLM cites `agent.go`)
	base := filepath.Base(clean)
	found := false
	_ = filepath.WalkDir(workspace, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if ragSkipDirs[strings.ToLower(d.Name())] {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(d.Name(), base) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func verifyResponseClaims(workspace, responseText string, ledger *turnLedger) claimVerificationReport {
	start := time.Now()
	rep := claimVerificationReport{
		Score:    100,
		Verified: true,
		Issues:   []claimIssue{},
	}
	if strings.TrimSpace(responseText) == "" {
		rep.Summary = "No response text to verify."
		rep.DurationMs = time.Since(start).Milliseconds()
		return rep
	}

	seenFiles := map[string]bool{}
	for _, m := range reCitedFilePath.FindAllStringSubmatch(responseText, 24) {
		p := strings.TrimSpace(m[1])
		if p == "" || seenFiles[p] || isIgnoredPlaceholderPath(p) {
			continue
		}
		seenFiles[p] = true
		rep.CheckedFiles++
		if strings.TrimSpace(workspace) != "" && !claimFileExistsInWorkspace(workspace, p) {
			rep.Issues = append(rep.Issues, claimIssue{
				Severity: "high",
				Kind:     "phantom_file",
				Claim:    p,
				Detail:   fmt.Sprintf("Cited file '%s' does not exist in the workspace.", p),
			})
		}
	}

	if ledger != nil {
		modified := ledger.modifiedFilesCopy()
		seenEdits := map[string]bool{}
		for _, m := range reEditVerbNear.FindAllStringSubmatch(responseText, 12) {
			p := strings.TrimSpace(m[1])
			if p == "" || seenEdits[p] || isIgnoredPlaceholderPath(p) {
				continue
			}
			seenEdits[p] = true
			rep.CheckedClaims++
			if len(modified) == 0 {
				rep.Issues = append(rep.Issues, claimIssue{
					Severity: "medium",
					Kind:     "unrecorded_edit",
					Claim:    p,
					Detail:   fmt.Sprintf("Response claims '%s' was edited, but no file edits were recorded in this turn.", p),
				})
			}
		}

		if match := rePassClaim.FindString(responseText); match != "" {
			rep.CheckedClaims++
			ledger.mu.Lock()
			cmdCount := ledger.commandsRun
			ledger.mu.Unlock()
			if cmdCount == 0 || ledger.needsAutoVerify() {
				rep.Issues = append(rep.Issues, claimIssue{
					Severity: "high",
					Kind:     "unverified_pass_claim",
					Claim:    match,
					Detail:   "Response claims tests/build passed, but no passing verification command ran after the latest edits.",
				})
			}
		}
	}

	highCount := 0
	for _, iss := range rep.Issues {
		if iss.Severity == "high" {
			highCount++
			rep.Score -= 28
		} else {
			rep.Score -= 14
		}
	}
	if rep.Score < 0 {
		rep.Score = 0
	}
	rep.Verified = rep.Score >= 75 && highCount == 0
	if len(rep.Issues) == 0 {
		rep.Summary = fmt.Sprintf("Claims verified (%d/100; %d files checked).", rep.Score, rep.CheckedFiles)
	} else {
		rep.Summary = fmt.Sprintf("Found %d ungrounded claim(s) (%d/100).", len(rep.Issues), rep.Score)
	}
	rep.DurationMs = time.Since(start).Milliseconds()
	return rep
}

func verifyClaimsToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "verify_claims",
			"description": "Audit a draft answer against real workspace files and turn execution evidence to catch hallucinated file paths or unverified pass claims.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"response_text": map[string]any{"type": "string"},
				},
				"required": []string{"response_text"},
			},
		},
	}
}

func (s *Server) handleAgentVerifyClaims(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Workspace    string `json:"workspace"`
		ResponseText string `json:"responseText"`
		CommandsRun  int    `json:"commandsRun"`
		FilesEdited  int    `json:"filesEdited"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	var ledger *turnLedger
	if body.CommandsRun > 0 || body.FilesEdited > 0 {
		ledger = newTurnLedger()
		ledger.commandsRun = body.CommandsRun
		if body.CommandsRun > 0 {
			ledger.verifiedAfterEd = true
		}
		for i := 0; i < body.FilesEdited; i++ {
			ledger.filesModified = append(ledger.filesModified, fmt.Sprintf("file-%d", i+1))
		}
	}
	rep := verifyResponseClaims(body.Workspace, body.ResponseText, ledger)
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "report": rep})
}
