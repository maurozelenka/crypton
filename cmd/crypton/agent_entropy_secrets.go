package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type entropySecretHit struct {
	RuleID       string  `json:"ruleId"`
	File         string  `json:"file"`
	Line         int     `json:"line"`
	Variable     string  `json:"variable,omitempty"`
	Entropy      float64 `json:"entropy"`
	Snippet      string  `json:"snippet"`
	Commit       string  `json:"commit,omitempty"`
	StillPresent bool    `json:"stillPresent,omitempty"`
	Severity     string  `json:"severity"`
}

type gitHistorySecretsReport struct {
	Workspace      string             `json:"workspace"`
	CommitsScanned int                `json:"commitsScanned"`
	DurationMs     int64              `json:"durationMs"`
	TotalHits      int                `json:"totalHits"`
	Hits           []entropySecretHit `json:"hits"`
}

var (
	sensitiveAssignRe = regexp.MustCompile(`(?i)\b([a-z0-9_]*(?:secret|token|api[_-]?key|apikey|password|passwd|bearer|private[_-]?key|signing[_-]?key|auth[_-]?key|access[_-]?key|client[_-]?secret)[a-z0-9_]*)\b\s*[:=]\s*["'\x60]([^"'\x60\s]{16,160})["'\x60]`)
	uuidPatternRe     = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	integrityHashRe   = regexp.MustCompile(`^(?:sha256|sha384|sha512)-[A-Za-z0-9+/=]+$`)
	pureHexHashRe     = regexp.MustCompile(`^[0-9a-fA-F]{40}$|^[0-9a-fA-F]{64}$`)
)

func shannonEntropy(s string) float64 {
	if len(s) == 0 {
		return 0
	}
	var counts [256]int
	for i := 0; i < len(s); i++ {
		counts[s[i]]++
	}
	invLen := 1.0 / float64(len(s))
	entropy := 0.0
	for _, c := range counts {
		if c == 0 {
			continue
		}
		p := float64(c) * invLen
		entropy -= p * math.Log2(p)
	}
	return entropy
}

func redactRawSecretValue(val string) string {
	if len(val) <= 10 {
		return "****REDACTED****"
	}
	return val[:4] + "****" + val[len(val)-4:]
}

func isLikelyEntropyFalsePositive(val, fullLine string) bool {
	if len(val) < 16 {
		return true
	}
	if looksLikePlaceholderSecret(val) || looksLikePlaceholderSecret(fullLine) {
		return true
	}
	if envVarLoadCueRe.MatchString(fullLine) {
		return true
	}
	if uuidPatternRe.MatchString(val) || integrityHashRe.MatchString(val) {
		return true
	}
	// Ignore URLs, filesystem paths, CSS/template expressions, and purely lowercase English words.
	if strings.Contains(val, "://") || strings.Contains(val, "/") || strings.Contains(val, "${") || strings.Contains(val, "{{") {
		return true
	}
	if pureHexHashRe.MatchString(val) && strings.Contains(strings.ToLower(fullLine), "checksum") {
		return true
	}
	// Require at least 2 character classes (digit, lower, upper, symbol) to filter long camelCase identifiers.
	classes := 0
	hasLower, hasUpper, hasDigit, hasSym := false, false, false, false
	for i := 0; i < len(val); i++ {
		ch := val[i]
		switch {
		case ch >= 'a' && ch <= 'z':
			hasLower = true
		case ch >= 'A' && ch <= 'Z':
			hasUpper = true
		case ch >= '0' && ch <= '9':
			hasDigit = true
		default:
			hasSym = true
		}
	}
	if hasLower {
		classes++
	}
	if hasUpper {
		classes++
	}
	if hasDigit {
		classes++
	}
	if hasSym {
		classes++
	}
	return classes < 2 || (!hasDigit && !hasSym)
}

func detectEntropySecretsInLine(file string, lineNo int, line string) (entropySecretHit, bool) {
	if len(line) > 1500 || isCommentLine(line) {
		return entropySecretHit{}, false
	}
	m := sensitiveAssignRe.FindStringSubmatch(line)
	if m == nil {
		return entropySecretHit{}, false
	}
	varName, val := m[1], m[2]
	if isLikelyEntropyFalsePositive(val, line) {
		return entropySecretHit{}, false
	}
	ent := shannonEntropy(val)
	threshold := 3.6
	if len(val) >= 32 {
		threshold = 3.3
	}
	if ent < threshold {
		return entropySecretHit{}, false
	}
	redactedLine := strings.Replace(strings.TrimSpace(line), val, redactRawSecretValue(val), 1)
	if len(redactedLine) > 160 {
		redactedLine = redactedLine[:157] + "..."
	}
	return entropySecretHit{
		RuleID:   "SEC-ENTROPY-HIGH",
		File:     file,
		Line:     lineNo,
		Variable: varName,
		Entropy:  math.Round(ent*100) / 100,
		Snippet:  redactedLine,
		Severity: "high",
	}, true
}

// scanWorkspaceEntropySecrets scans live workspace text files for high-entropy secrets
// assigned to sensitive variable names (always redacted, with strict FP suppression).
func scanWorkspaceEntropySecrets(ctx context.Context, workspaceRoot string, maxHits int) ([]entropySecretHit, error) {
	ws := strings.TrimSpace(workspaceRoot)
	if ws == "" {
		return nil, fmt.Errorf("no workspace selected")
	}
	if maxHits <= 0 || maxHits > 100 {
		maxHits = 40
	}
	var hits []entropySecretHit
	_ = filepath.WalkDir(ws, func(p string, d os.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil || len(hits) >= maxHits {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != ws && (skipDirs[name] || name == "coverage" || name == ".idea" || name == ".vscode") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, rerr := filepath.Rel(ws, p)
		if rerr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		lower := strings.ToLower(relSlash)
		if isTestFilePath(lower) || strings.HasSuffix(lower, ".lock") || strings.HasSuffix(lower, "-lock.json") ||
			strings.HasSuffix(lower, ".min.js") || strings.HasSuffix(lower, ".map") ||
			strings.HasSuffix(lower, "agent_entropy_secrets.go") || strings.HasSuffix(lower, "agent_scanner.go") {
			return nil
		}
		if info, serr := d.Info(); serr == nil && info.Size() > 256*1024 {
			return nil
		}
		f, oerr := os.Open(p)
		if oerr != nil {
			return nil
		}
		var head [256]byte
		n, _ := f.Read(head[:])
		if n == 0 || bytes.IndexByte(head[:n], 0) >= 0 {
			f.Close()
			return nil
		}
		_, _ = f.Seek(0, 0)
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 32*1024), 256*1024)
		ln := 0
		for sc.Scan() && len(hits) < maxHits {
			ln++
			if hit, ok := detectEntropySecretsInLine(relSlash, ln, sc.Text()); ok {
				hit.StillPresent = true
				hits = append(hits, hit)
			}
		}
		f.Close()
		return nil
	})
	return hits, nil
}

// scanGitHistorySecrets scans the most recent N Git commits (bounded, fast, read-only)
// for both deterministic secret patterns AND high-entropy assignments -- catching secrets
// that were deleted in a later commit but remain exposed in Git history. All matches are redacted.
func scanGitHistorySecrets(ctx context.Context, workspaceRoot string, maxCommits int) (gitHistorySecretsReport, error) {
	start := time.Now()
	ws := strings.TrimSpace(workspaceRoot)
	if ws == "" {
		return gitHistorySecretsReport{}, fmt.Errorf("no workspace selected")
	}
	if maxCommits <= 0 {
		maxCommits = 20
	}
	if maxCommits > 100 {
		maxCommits = 100
	}

	c, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	rawLog, err := gitOutput(c, ws, "log", "-n", strconv.Itoa(maxCommits), "--unified=0", "--no-ext-diff", "--no-textconv", "-p", "--pretty=format:CRYPTON_COMMIT %h")
	if err != nil {
		return gitHistorySecretsReport{}, fmt.Errorf("git log failed: %w", err)
	}

	allRules, _, _ := loadEffectiveSecurityRules(ws)
	var secretRules []securityScanRule
	for _, r := range allRules {
		if r.Category == "secrets" || r.Redact {
			secretRules = append(secretRules, r)
		}
	}

	var hits []entropySecretHit
	seen := map[string]bool{}
	commitsSeen := map[string]bool{}
	curCommit := ""
	curFile := ""
	curLine := 0
	skipFile := false

	for _, line := range strings.Split(strings.ReplaceAll(rawLog, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "CRYPTON_COMMIT ") {
			curCommit = strings.TrimSpace(strings.TrimPrefix(line, "CRYPTON_COMMIT "))
			if curCommit != "" {
				commitsSeen[curCommit] = true
			}
			curFile = ""
			curLine = 0
			continue
		}
		if strings.HasPrefix(line, "+++ b/") {
			curFile = filepath.ToSlash(strings.TrimPrefix(line, "+++ b/"))
			lower := strings.ToLower(curFile)
			skipFile = isTestFilePath(lower) || strings.HasSuffix(lower, "agent_scanner.go") ||
				strings.HasSuffix(lower, "agent_entropy_secrets.go") || strings.HasSuffix(lower, "-lock.json") || strings.HasSuffix(lower, ".lock")
			curLine = 0
			continue
		}
		if m := diffHunkHeaderRe.FindStringSubmatch(line); m != nil {
			if n, perr := strconv.Atoi(m[1]); perr == nil {
				curLine = n
			}
			continue
		}
		if curFile == "" || skipFile || curLine <= 0 {
			continue
		}
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			added := line[1:]
			lineNo := curLine
			curLine++
			if len(added) > 1500 || len(hits) >= 60 {
				continue
			}

			// 1. Check deterministic secret pattern rules first.
			matchedPattern := false
			for _, rule := range secretRules {
				if !ruleAppliesToFile(rule, curFile) || !rule.Pattern.MatchString(added) {
					continue
				}
				if looksLikePlaceholderSecret(added) {
					continue
				}
				dedupKey := curCommit + "|" + curFile + "|" + rule.ID + "|" + strconv.Itoa(lineNo)
				if seen[dedupKey] {
					continue
				}
				seen[dedupKey] = true
				matchedPattern = true
				hits = append(hits, entropySecretHit{
					RuleID:   rule.ID,
					File:     curFile,
					Line:     lineNo,
					Snippet:  redactSecretSnippet(added, rule.Pattern),
					Commit:   curCommit,
					Severity: rule.Severity,
				})
				break
			}
			// 2. Otherwise check Shannon entropy on sensitive assignments.
			if !matchedPattern {
				if eHit, ok := detectEntropySecretsInLine(curFile, lineNo, added); ok {
					dedupKey := curCommit + "|" + curFile + "|ENT|" + eHit.Variable
					if !seen[dedupKey] {
						seen[dedupKey] = true
						eHit.Commit = curCommit
						hits = append(hits, eHit)
					}
				}
			}
		} else if !strings.HasPrefix(line, "-") && !strings.HasPrefix(line, `\`) {
			curLine++
		}
	}

	// Mark whether each historical file still exists on disk.
	for i := range hits {
		if abs, err := safeWorkspacePath(ws, hits[i].File); err == nil {
			if _, serr := os.Stat(abs); serr == nil {
				hits[i].StillPresent = true
			}
		}
	}

	return gitHistorySecretsReport{
		Workspace:      ws,
		CommitsScanned: len(commitsSeen),
		DurationMs:     time.Since(start).Milliseconds(),
		TotalHits:      len(hits),
		Hits:           hits,
	}, nil
}

func formatGitHistorySecretsText(rep gitHistorySecretsReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Git History & Shannon Entropy Secret Scan (%d commit(s) scanned in %dms): %d redacted hit(s)\n",
		rep.CommitsScanned, rep.DurationMs, rep.TotalHits)
	if len(rep.Hits) == 0 {
		sb.WriteString("No exposed secrets or high-entropy credential literals found in recent Git history.")
		return sb.String()
	}
	for _, h := range rep.Hits {
		entStr := ""
		if h.Entropy > 0 {
			entStr = fmt.Sprintf(" entropy=%.2f", h.Entropy)
		}
		fmt.Fprintf(&sb, "- [%s] %s @ commit %s (%s:%d%s) -> %s\n",
			strings.ToUpper(h.Severity), h.RuleID, h.Commit, h.File, h.Line, entStr, h.Snippet)
	}
	return strings.TrimSpace(sb.String())
}

func (s *Server) handleAgentGitHistorySecrets(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	commits := 20
	if cStr := strings.TrimSpace(r.URL.Query().Get("commits")); cStr != "" {
		if n, err := strconv.Atoi(cStr); err == nil && n > 0 {
			commits = n
		}
	}
	if r.Method == http.MethodPost {
		var body struct {
			Workspace string `json:"workspace"`
			Commits   int    `json:"commits"`
		}
		if err := readJSONBody(r, &body); err == nil {
			if strings.TrimSpace(body.Workspace) != "" {
				ws = strings.TrimSpace(body.Workspace)
			}
			if body.Commits > 0 {
				commits = body.Commits
			}
		}
	}
	rep, err := scanGitHistorySecrets(r.Context(), ws, commits)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, rep)
}
