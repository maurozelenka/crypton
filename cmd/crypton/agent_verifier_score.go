package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type candidateRewardBreakdown struct {
	Total           int      `json:"total"`
	VerifyPoints    int      `json:"verifyPoints"`
	PatchPoints     int      `json:"patchPoints"`
	HygienePoints   int      `json:"hygienePoints"`
	StaticPoints    int      `json:"staticPoints"`
	GroundingPoints int      `json:"groundingPoints"`
	Notes           []string `json:"notes,omitempty"`
}

var (
	reRewardSecret = regexp.MustCompile(`(?i)(sk-[a-z0-9]{20,}|akia[0-9a-z]{16}|begin private key|ghp_[a-z0-9]{20,})`)
	reRewardTodo   = regexp.MustCompile(`\b(TODO|FIXME)\b`)
)

func clampRewardInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func checkPatchAppliesCleanly(ctx context.Context, workspace, patch string) bool {
	clean := strings.TrimSpace(patch)
	if clean == "" {
		return false
	}
	if !strings.HasSuffix(clean, "\n") {
		clean += "\n"
	}
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(c, "git", "apply", "--check", "-")
	cmd.Dir = workspace
	cmd.Stdin = strings.NewReader(clean)
	hideCmdWindow(cmd)
	return cmd.Run() == nil
}

func isBraceLanguageFile(path string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(path))) {
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".rs":
		return true
	default:
		return false
	}
}

// scoreCandidateOutcome computes a deterministic 0..100 execution-grounded reward score
// across verification, patch cleanliness, diff hygiene, static sanity, and tool grounding.
func scoreCandidateOutcome(ctx context.Context, workspace string, wk orchestratorWorkerOutcome) candidateRewardBreakdown {
	var b candidateRewardBreakdown
	cleanOut := stripThinkingBlocks(wk.Output)
	if wk.Status != "done" || cleanOut == "" {
		b.Notes = append(b.Notes, "failed or empty output")
		return b
	}

	// 1. Verify (0..45)
	if wk.VerifyPassed != nil {
		if *wk.VerifyPassed {
			b.VerifyPoints = 45
			b.Notes = append(b.Notes, "verify:PASS")
		} else {
			b.VerifyPoints = 0
			b.Notes = append(b.Notes, "verify:FAIL")
		}
	} else {
		b.VerifyPoints = 18
		b.Notes = append(b.Notes, "verify:n/a")
	}

	// 2. Patch Cleanliness (0..15)
	hasPatch := strings.TrimSpace(wk.DiffPatch) != ""
	if hasPatch {
		if strings.TrimSpace(workspace) != "" {
			if checkPatchAppliesCleanly(ctx, workspace, wk.DiffPatch) {
				b.PatchPoints = 15
				b.Notes = append(b.Notes, "patch:clean")
			} else {
				b.PatchPoints = 0
				b.Notes = append(b.Notes, "patch:apply-check-failed")
			}
		} else {
			b.PatchPoints = 12
			b.Notes = append(b.Notes, "patch:unchecked")
		}
	} else if len(cleanOut) >= 40 {
		b.PatchPoints = 10
		b.Notes = append(b.Notes, "plan:substantive")
	}

	// 3. Diff Hygiene (0..15)
	b.HygienePoints = 15
	inspectText := cleanOut
	addedLines := 0
	deletedLines := 0
	if hasPatch {
		var addedBuf strings.Builder
		for _, ln := range strings.Split(strings.ReplaceAll(wk.DiffPatch, "\r\n", "\n"), "\n") {
			if strings.HasPrefix(ln, "+++") || strings.HasPrefix(ln, "---") {
				continue
			}
			if strings.HasPrefix(ln, "+") {
				addedLines++
				addedBuf.WriteString(ln[1:])
				addedBuf.WriteByte('\n')
			} else if strings.HasPrefix(ln, "-") {
				deletedLines++
			}
		}
		inspectText = addedBuf.String()
	}
	if reRewardSecret.MatchString(inspectText) {
		b.HygienePoints -= 15
		b.Notes = append(b.Notes, "hygiene:secret-detected")
	}
	if todoCount := len(reRewardTodo.FindAllString(inspectText, -1)); todoCount >= 3 {
		b.HygienePoints -= 6
		b.Notes = append(b.Notes, "hygiene:todo-stubs")
	}
	if hasPatch && deletedLines > 80 && addedLines == 0 {
		b.HygienePoints -= 5
		b.Notes = append(b.Notes, "hygiene:mass-delete")
	}
	b.HygienePoints = clampRewardInt(b.HygienePoints, 0, 15)

	// 4. Static Sanity (0..15)
	b.StaticPoints = 15
	if hasPatch {
		hasConflict := false
		curFile := ""
		addedOpen, addedClose, remOpen, remClose := 0, 0, 0, 0
		for _, ln := range strings.Split(strings.ReplaceAll(wk.DiffPatch, "\r\n", "\n"), "\n") {
			if strings.HasPrefix(ln, "diff --git ") {
				parts := strings.Fields(ln)
				if len(parts) >= 4 {
					curFile = strings.TrimPrefix(parts[3], "b/")
				}
				continue
			}
			if strings.HasPrefix(ln, "+++ b/") {
				curFile = strings.TrimSpace(strings.TrimPrefix(ln, "+++ b/"))
				continue
			}
			if strings.HasPrefix(ln, "+++") || strings.HasPrefix(ln, "---") {
				continue
			}
			if strings.HasPrefix(ln, "+") {
				body := ln[1:]
				if strings.HasPrefix(body, "<<<<<<<") || strings.HasPrefix(body, "=======") || strings.HasPrefix(body, ">>>>>>>") {
					hasConflict = true
					break
				}
				if isBraceLanguageFile(curFile) {
					addedOpen += strings.Count(body, "{")
					addedClose += strings.Count(body, "}")
				}
			} else if strings.HasPrefix(ln, "-") && isBraceLanguageFile(curFile) {
				body := ln[1:]
				remOpen += strings.Count(body, "{")
				remClose += strings.Count(body, "}")
			}
		}
		if hasConflict {
			b.StaticPoints = 0
			b.Notes = append(b.Notes, "static:conflict-markers")
		} else {
			delta := (addedOpen - addedClose) - (remOpen - remClose)
			if delta < 0 {
				delta = -delta
			}
			if delta > 3 {
				b.StaticPoints -= 8
				b.Notes = append(b.Notes, "static:brace-imbalance")
			}
		}
	}
	b.StaticPoints = clampRewardInt(b.StaticPoints, 0, 15)

	// 5. Tool Grounding (0..10)
	if wk.ToolCalls >= 2 {
		b.GroundingPoints = 10
	} else if wk.ToolCalls == 1 {
		b.GroundingPoints = 6
	} else {
		b.GroundingPoints = 3
	}

	b.Total = clampRewardInt(b.VerifyPoints+b.PatchPoints+b.HygienePoints+b.StaticPoints+b.GroundingPoints, 0, 100)
	return b
}
