package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type findingSuppression struct {
	ID        string `json:"id"`
	RuleID    string `json:"ruleId"`
	File      string `json:"file,omitempty"`
	Line      int    `json:"line,omitempty"`
	Reason    string `json:"reason"`
	Author    string `json:"author,omitempty"`
	ExpiresAt string `json:"expiresAt,omitempty"` // RFC3339 or YYYY-MM-DD optional
	CreatedAt string `json:"createdAt"`
}

type triagedScanHit struct {
	securityScanHit
	Confidence      string `json:"confidence"`      // high | medium | low
	ConfidenceScore int    `json:"confidenceScore"` // 0..100
	TriageReason    string `json:"triageReason"`
	Suppressed      bool   `json:"suppressed,omitempty"`
	SuppressionRef  string `json:"suppressionRef,omitempty"`
}

type triageReport struct {
	Workspace        string           `json:"workspace"`
	DurationMs       int64            `json:"durationMs"`
	TotalInput       int              `json:"totalInput"`
	HighConfidence   int              `json:"highConfidence"`
	MediumConfidence int              `json:"mediumConfidence"`
	LowConfidence    int              `json:"lowConfidence"`
	SuppressedCount  int              `json:"suppressedCount"`
	Hits             []triagedScanHit `json:"hits"`
}

var (
	suppressionsMu   sync.Mutex
	inlineIgnoreRe   = regexp.MustCompile(`(?i)crypton-ignore\s*:\s*([A-Z0-9_-]+)(?:\s+(.+))?`)
	sanitizerCueRe   = regexp.MustCompile(`(?i)\b(?:DOMPurify\.sanitize|sanitizeHtml|html\.EscapeString|url\.QueryEscape|strconv\.Atoi|filepath\.Clean|safeWorkspacePath|SafeLoader|CSafeLoader|prepared|parameterized|escapeHtml|bleach\.clean|shlex\.quote)\b`)
	envVarLoadCueRe  = regexp.MustCompile(`(?i)\b(?:os\.Getenv|process\.env\.|os\.environ|os\.LookupEnv|viper\.Get|config\.Get|env\.Get|getenv\s*\()`)
	exampleFixtureRe = regexp.MustCompile(`(?i)(?:^|/)(?:examples?|fixtures?|samples?|mocks?|testdata|__mocks__|docs?)/|\.(?:example|sample|fixture|mock|md|txt)$`)
)

func suppressionsFilePath(workspaceRoot string) (string, error) {
	dir, err := safeWorkspacePath(workspaceRoot, ".crypton")
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "suppressions.json"), nil
}

func isSuppressionExpired(s findingSuppression, now time.Time) bool {
	exp := strings.TrimSpace(s.ExpiresAt)
	if exp == "" {
		return false
	}
	if t, err := time.Parse(time.RFC3339, exp); err == nil {
		return now.After(t)
	}
	if t, err := time.Parse("2006-01-02", exp); err == nil {
		return now.After(t.Add(24 * time.Hour))
	}
	return false
}

func loadWorkspaceSuppressionsLocked(workspaceRoot string) []findingSuppression {
	if strings.TrimSpace(workspaceRoot) == "" {
		return nil
	}
	p, err := suppressionsFilePath(workspaceRoot)
	if err != nil {
		return nil
	}
	raw, _, err := readJSONWithBackupFallback(p)
	if err != nil {
		return nil
	}
	var list []findingSuppression
	if json.Unmarshal(raw, &list) != nil {
		return nil
	}
	return list
}

func loadWorkspaceSuppressions(workspaceRoot string) []findingSuppression {
	suppressionsMu.Lock()
	defer suppressionsMu.Unlock()
	return loadWorkspaceSuppressionsLocked(workspaceRoot)
}

func saveWorkspaceSuppressionsLocked(workspaceRoot string, list []findingSuppression) error {
	p, err := suppressionsFilePath(workspaceRoot)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteJSONDurable(p, raw)
}

func addWorkspaceSuppression(workspaceRoot string, s findingSuppression) (findingSuppression, error) {
	s.RuleID = strings.TrimSpace(s.RuleID)
	s.File = filepath.ToSlash(strings.TrimSpace(s.File))
	s.Reason = strings.TrimSpace(s.Reason)
	s.Author = strings.TrimSpace(s.Author)
	s.ExpiresAt = strings.TrimSpace(s.ExpiresAt)
	if s.RuleID == "" {
		return findingSuppression{}, fmt.Errorf("ruleId is required")
	}
	if s.Reason == "" {
		return findingSuppression{}, fmt.Errorf("reason is required for audited suppressions")
	}
	if s.ExpiresAt != "" {
		if _, err1 := time.Parse(time.RFC3339, s.ExpiresAt); err1 != nil {
			if _, err2 := time.Parse("2006-01-02", s.ExpiresAt); err2 != nil {
				return findingSuppression{}, fmt.Errorf("invalid expiresAt %q (use YYYY-MM-DD or RFC3339)", s.ExpiresAt)
			}
		}
	}
	var nonce [4]byte
	_, _ = rand.Read(nonce[:])
	s.ID = "SUP-" + strings.ToUpper(hex.EncodeToString(nonce[:]))
	s.CreatedAt = time.Now().UTC().Format(time.RFC3339)

	suppressionsMu.Lock()
	defer suppressionsMu.Unlock()
	list := loadWorkspaceSuppressionsLocked(workspaceRoot)
	list = append(list, s)
	if len(list) > 300 {
		list = list[len(list)-300:]
	}
	if err := saveWorkspaceSuppressionsLocked(workspaceRoot, list); err != nil {
		return findingSuppression{}, err
	}
	return s, nil
}

func deleteWorkspaceSuppression(workspaceRoot, id string) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	suppressionsMu.Lock()
	defer suppressionsMu.Unlock()
	list := loadWorkspaceSuppressionsLocked(workspaceRoot)
	out := make([]findingSuppression, 0, len(list))
	removed := false
	for _, item := range list {
		if item.ID == id {
			removed = true
			continue
		}
		out = append(out, item)
	}
	if !removed {
		return false
	}
	_ = saveWorkspaceSuppressionsLocked(workspaceRoot, out)
	return true
}

func matchSuppression(h securityScanHit, supps []findingSuppression, now time.Time) (findingSuppression, bool) {
	hFile := filepath.ToSlash(strings.TrimSpace(h.File))
	for _, s := range supps {
		if isSuppressionExpired(s, now) {
			continue
		}
		if s.RuleID != "*" && !strings.EqualFold(s.RuleID, h.RuleID) {
			continue
		}
		if s.File != "" && !strings.EqualFold(filepath.ToSlash(s.File), hFile) {
			continue
		}
		if s.Line > 0 && s.Line != h.Line {
			continue
		}
		return s, true
	}
	return findingSuppression{}, false
}

func isCommentLine(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, "//") || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "/*") || strings.HasPrefix(t, "*") || strings.HasPrefix(t, "<!--")
}

// triageSecurityHits inspects +/-15 surrounding lines for every static/diff hit,
// checks inline `// crypton-ignore: <RULE-ID> <reason>` markers, workspace `.crypton/suppressions.json`,
// example/fixture paths, nearby sanitizers, and env-var vs hardcoded literal usage to assign
// calibrated confidence scores and drastically reduce false positives.
func triageSecurityHits(workspaceRoot string, hits []securityScanHit) triageReport {
	start := time.Now()
	now := time.Now().UTC()
	supps := loadWorkspaceSuppressions(workspaceRoot)

	fileLinesCache := map[string][]string{}
	loadFileLines := func(rel string) []string {
		if lines, ok := fileLinesCache[rel]; ok {
			return lines
		}
		abs, err := safeWorkspacePath(workspaceRoot, rel)
		if err != nil {
			fileLinesCache[rel] = nil
			return nil
		}
		raw, err := os.ReadFile(abs)
		if err != nil {
			fileLinesCache[rel] = nil
			return nil
		}
		lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
		fileLinesCache[rel] = lines
		return lines
	}

	rep := triageReport{
		Workspace:  workspaceRoot,
		TotalInput: len(hits),
		Hits:       make([]triagedScanHit, 0, len(hits)),
	}

	for _, h := range hits {
		score := 80
		switch strings.ToLower(h.Severity) {
		case "critical":
			score = 88
		case "high":
			score = 82
		case "medium":
			score = 72
		default:
			score = 62
		}
		var reasons []string
		suppressed := false
		suppRef := ""

		// 1. Check audited workspace suppressions.json first.
		if matched, ok := matchSuppression(h, supps, now); ok {
			suppressed = true
			suppRef = fmt.Sprintf("%s (%s)", matched.ID, matched.Reason)
			score = 10
			reasons = append(reasons, "suppressed by .crypton/suppressions.json: "+matched.Reason)
		}

		// 2. Inspect +/-15 lines of surrounding source context.
		lines := loadFileLines(h.File)
		var targetLine string
		var blockText string
		if len(lines) > 0 && h.Line >= 1 && h.Line <= len(lines) {
			targetLine = lines[h.Line-1]
			lo := max(0, h.Line-16)
			hi := min(len(lines), h.Line+15)
			blockText = strings.Join(lines[lo:hi], "\n")

			// Check inline suppression on same line, preceding line, or function-header comment (up to 2 lines above).
			for checkIdx := max(0, h.Line-3); checkIdx <= h.Line-1; checkIdx++ {
				if m := inlineIgnoreRe.FindStringSubmatch(lines[checkIdx]); m != nil {
					if strings.EqualFold(m[1], h.RuleID) || m[1] == "ALL" {
						suppressed = true
						note := strings.TrimSpace(m[2])
						if note == "" {
							note = "inline comment"
						}
						suppRef = "inline:" + m[1] + " (" + note + ")"
						score = 10
						reasons = append(reasons, "suppressed via inline crypton-ignore ("+note+")")
						break
					}
				}
			}

			if !suppressed {
				if isCommentLine(targetLine) {
					score -= 45
					reasons = append(reasons, "matched inside a comment line")
				}
				if h.Category == "secrets" && envVarLoadCueRe.MatchString(targetLine) {
					score -= 35
					reasons = append(reasons, "value appears loaded from environment/config rather than literal")
				}
				if (h.Category == "injection" || h.Category == "network") && sanitizerCueRe.MatchString(targetLine) {
					score -= 40
					reasons = append(reasons, "known sanitizer/guard called directly on matched line")
				} else if (h.Category == "injection" || h.Category == "network") && sanitizerCueRe.MatchString(blockText) {
					score -= 25
					reasons = append(reasons, "known sanitizer/guard cue present within +/-15 lines")
				}
				if h.Category == "secrets" && !envVarLoadCueRe.MatchString(targetLine) && !looksLikePlaceholderSecret(targetLine) {
					score += 8
					reasons = append(reasons, "hardcoded secret pattern without env-loader or placeholder cue")
				}
				if strings.Contains(blockText, "r.FormValue") || strings.Contains(blockText, "req.query") ||
					strings.Contains(blockText, "req.body") || strings.Contains(blockText, "request.args") {
					score += 10
					reasons = append(reasons, "user-controlled request input observed in surrounding block")
				}
			}
		}

		// 3. Check fixture / sample / test file heuristics.
		relSlash := filepath.ToSlash(h.File)
		if !suppressed {
			if exampleFixtureRe.MatchString(relSlash) {
				score -= 35
				reasons = append(reasons, "located in example/fixture/sample path")
			} else if isTestFilePath(relSlash) {
				score -= 30
				reasons = append(reasons, "located in unit test file")
			}
		}

		if score < 0 {
			score = 0
		}
		if score > 100 {
			score = 100
		}
		conf := "medium"
		switch {
		case score >= 75:
			conf = "high"
		case score < 45:
			conf = "low"
		}
		if len(reasons) == 0 {
			reasons = append(reasons, "direct static pattern match in production source context")
		}
		if suppressed {
			rep.SuppressedCount++
		} else {
			switch conf {
			case "high":
				rep.HighConfidence++
			case "medium":
				rep.MediumConfidence++
			default:
				rep.LowConfidence++
			}
		}

		rep.Hits = append(rep.Hits, triagedScanHit{
			securityScanHit: h,
			Confidence:      conf,
			ConfidenceScore: score,
			TriageReason:    strings.Join(reasons, "; "),
			Suppressed:      suppressed,
			SuppressionRef:  suppRef,
		})
	}

	// Sort unsuppressed highest-confidence, highest-severity hits first.
	sort.Slice(rep.Hits, func(i, j int) bool {
		if rep.Hits[i].Suppressed != rep.Hits[j].Suppressed {
			return !rep.Hits[i].Suppressed
		}
		if rep.Hits[i].ConfidenceScore != rep.Hits[j].ConfidenceScore {
			return rep.Hits[i].ConfidenceScore > rep.Hits[j].ConfidenceScore
		}
		return severityRank(rep.Hits[i].Severity) < severityRank(rep.Hits[j].Severity)
	})
	rep.DurationMs = time.Since(start).Milliseconds()
	return rep
}

func formatTriageReportText(rep triageReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Contextual Triage & FP Reduction (%d hits analyzed in %dms)\n", rep.TotalInput, rep.DurationMs)
	fmt.Fprintf(&sb, "Confidence Breakdown: High=%d | Medium=%d | Low=%d | Suppressed=%d\n",
		rep.HighConfidence, rep.MediumConfidence, rep.LowConfidence, rep.SuppressedCount)
	for _, h := range rep.Hits[:min(len(rep.Hits), 30)] {
		tag := strings.ToUpper(h.Confidence)
		if h.Suppressed {
			tag = "SUPPRESSED"
		}
		fmt.Fprintf(&sb, "- [%s %d%%] [%s] %s @ %s:%d -- %s\n",
			tag, h.ConfidenceScore, strings.ToUpper(h.Severity), h.RuleID, h.File, h.Line, h.TriageReason)
	}
	return strings.TrimSpace(sb.String())
}

func (s *Server) handleAgentTriage(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Workspace string            `json:"workspace"`
		Scope     string            `json:"scope"`
		Hits      []securityScanHit `json:"hits"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	ws := strings.TrimSpace(body.Workspace)
	if ws == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace"})
		return
	}
	hits := body.Hits
	if len(hits) == 0 {
		scanRep, err := runSecurityScan(r.Context(), ws, body.Scope, "", 100)
		if err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		hits = scanRep.Hits
	}
	sendJSON(w, http.StatusOK, triageSecurityHits(ws, hits))
}

func (s *Server) handleAgentSuppressions(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		sendJSON(w, http.StatusOK, map[string]any{"suppressions": loadWorkspaceSuppressions(ws)})
	case http.MethodPost:
		var body struct {
			Workspace string             `json:"workspace"`
			Item      findingSuppression `json:"suppression"`
			RuleID    string             `json:"ruleId"`
			File      string             `json:"file"`
			Line      int                `json:"line"`
			Reason    string             `json:"reason"`
			Author    string             `json:"author"`
			ExpiresAt string             `json:"expiresAt"`
		}
		if err := readJSONBody(r, &body); err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
			return
		}
		item := body.Item
		if item.RuleID == "" {
			item.RuleID = body.RuleID
		}
		if item.File == "" {
			item.File = body.File
		}
		if item.Line == 0 {
			item.Line = body.Line
		}
		if item.Reason == "" {
			item.Reason = body.Reason
		}
		if item.Author == "" {
			item.Author = body.Author
		}
		if item.ExpiresAt == "" {
			item.ExpiresAt = body.ExpiresAt
		}
		saved, err := addWorkspaceSuppression(body.Workspace, item)
		if err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "suppression": saved})
	case http.MethodDelete:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if !deleteWorkspaceSuppression(ws, id) {
			sendJSON(w, http.StatusNotFound, map[string]string{"error": "Suppression not found"})
			return
		}
		sendJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}
