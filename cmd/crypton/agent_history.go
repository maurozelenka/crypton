package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type auditHistorySnapshot struct {
	ID              string         `json:"id"`
	Timestamp       string         `json:"timestamp"`
	Commit          string         `json:"commit,omitempty"`
	Source          string         `json:"source"` // "pipeline" | "scan"
	Grade           string         `json:"grade"`
	RiskScore       int            `json:"riskScore"`
	SeverityCounts  map[string]int `json:"severityCounts"`
	CompliancePct   int            `json:"compliancePct"`
	FlaggedRoutes   int            `json:"flaggedRoutes"`
	RiskyDeps       int            `json:"riskyDeps"`
	Fingerprints    []string       `json:"fingerprints"`
}

type auditHistoryDelta struct {
	CurrentID       string   `json:"currentId"`
	BaselineID      string   `json:"baselineId,omitempty"`
	ScoreDelta      int      `json:"scoreDelta"`
	Trend           string   `json:"trend"` // "improved" | "regressed" | "stable" | "baseline"
	NewFindings     []string `json:"newFindings"`
	FixedFindings   []string `json:"fixedFindings"`
	PersistentCount int      `json:"persistentCount"`
}

var auditHistoryMu sync.Mutex

func auditHistoryFilePath(workspaceRoot string) (string, error) {
	dir, err := safeWorkspacePath(workspaceRoot, ".crypton")
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "audit_history.json"), nil
}

func scanHitFingerprint(h securityScanHit) string {
	return fmt.Sprintf("%s|%s|%d|%s", h.RuleID, filepath.ToSlash(h.File), h.Line, strings.ToLower(h.Severity))
}

func loadAuditHistory(workspaceRoot string) []auditHistorySnapshot {
	if strings.TrimSpace(workspaceRoot) == "" {
		return nil
	}
	p, err := auditHistoryFilePath(workspaceRoot)
	if err != nil {
		return nil
	}
	auditHistoryMu.Lock()
	defer auditHistoryMu.Unlock()
	raw, _, err := readJSONWithBackupFallback(p)
	if err != nil {
		return nil
	}
	var list []auditHistorySnapshot
	if json.Unmarshal(raw, &list) != nil {
		return nil
	}
	return list
}

func recordAuditHistorySnapshot(ctx context.Context, workspaceRoot string, snap auditHistorySnapshot) (auditHistorySnapshot, error) {
	if strings.TrimSpace(workspaceRoot) == "" {
		return auditHistorySnapshot{}, fmt.Errorf("no workspace selected")
	}
	p, err := auditHistoryFilePath(workspaceRoot)
	if err != nil {
		return auditHistorySnapshot{}, err
	}
	if snap.ID == "" {
		var nonce [4]byte
		_, _ = rand.Read(nonce[:])
		snap.ID = "AUD-" + strings.ToUpper(hex.EncodeToString(nonce[:]))
	}
	if snap.Timestamp == "" {
		snap.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	if snap.Commit == "" {
		c, cancel := context.WithTimeout(ctx, 2*time.Second)
		if sha, gerr := gitOutput(c, workspaceRoot, "rev-parse", "--short", "HEAD"); gerr == nil {
			snap.Commit = strings.TrimSpace(sha)
		}
		cancel()
	}
	if snap.SeverityCounts == nil {
		snap.SeverityCounts = map[string]int{}
	}

	auditHistoryMu.Lock()
	defer auditHistoryMu.Unlock()
	var list []auditHistorySnapshot
	if raw, _, rerr := readJSONWithBackupFallback(p); rerr == nil {
		_ = json.Unmarshal(raw, &list)
	}
	list = append(list, snap)
	if len(list) > 100 {
		list = list[len(list)-100:]
	}
	encoded, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return auditHistorySnapshot{}, err
	}
	if err := atomicWriteJSONDurable(p, encoded); err != nil {
		return auditHistorySnapshot{}, err
	}
	return snap, nil
}

func recordPipelineHistory(ctx context.Context, rep cyberPipelineReport) {
	if strings.TrimSpace(rep.Workspace) == "" {
		return
	}
	counts := map[string]int{"critical": 0, "high": 0, "medium": 0, "low": 0}
	var fps []string
	seen := map[string]bool{}
	if rep.Scan != nil {
		for k, v := range rep.Scan.Counts {
			counts[k] = v
		}
		for _, h := range rep.Scan.Hits {
			fp := scanHitFingerprint(h)
			if !seen[fp] {
				seen[fp] = true
				fps = append(fps, fp)
			}
		}
	}
	compPct, flaggedRoutes, riskyDeps := 0, 0, 0
	if rep.Compliance != nil {
		compPct = rep.Compliance.ScorePercent
	}
	if rep.Surface != nil {
		flaggedRoutes = rep.Surface.FlaggedCount
	}
	if rep.SBOM != nil {
		riskyDeps = rep.SBOM.RiskyCount
	}
	_, _ = recordAuditHistorySnapshot(ctx, rep.Workspace, auditHistorySnapshot{
		Source:         "pipeline",
		Grade:          rep.Grade,
		RiskScore:      rep.RiskScore,
		SeverityCounts: counts,
		CompliancePct:  compPct,
		FlaggedRoutes:  flaggedRoutes,
		RiskyDeps:      riskyDeps,
		Fingerprints:   fps,
	})
}

func recordScanHistory(ctx context.Context, rep securityScanReport) {
	if strings.TrimSpace(rep.Workspace) == "" {
		return
	}
	score := 100 - min(60, rep.Counts["critical"]*18+rep.Counts["high"]*9+rep.Counts["medium"]*3+rep.Counts["low"])
	if score < 0 {
		score = 0
	}
	var fps []string
	seen := map[string]bool{}
	for _, h := range rep.Hits {
		fp := scanHitFingerprint(h)
		if !seen[fp] {
			seen[fp] = true
			fps = append(fps, fp)
		}
	}
	_, _ = recordAuditHistorySnapshot(ctx, rep.Workspace, auditHistorySnapshot{
		Source:         "scan",
		Grade:          gradeFromPostureScore(score),
		RiskScore:      score,
		SeverityCounts: rep.Counts,
		Fingerprints:   fps,
	})
}

func computeAuditHistoryDelta(history []auditHistorySnapshot, baselineID string) auditHistoryDelta {
	if len(history) == 0 {
		return auditHistoryDelta{Trend: "baseline"}
	}
	cur := history[len(history)-1]
	if len(history) == 1 {
		return auditHistoryDelta{
			CurrentID:   cur.ID,
			Trend:       "baseline",
			NewFindings: cur.Fingerprints,
		}
	}
	prev := history[len(history)-2]
	if strings.TrimSpace(baselineID) != "" {
		for _, item := range history[:len(history)-1] {
			if item.ID == baselineID {
				prev = item
				break
			}
		}
	}

	prevSet := make(map[string]bool, len(prev.Fingerprints))
	for _, fp := range prev.Fingerprints {
		prevSet[fp] = true
	}
	curSet := make(map[string]bool, len(cur.Fingerprints))
	for _, fp := range cur.Fingerprints {
		curSet[fp] = true
	}

	var added, fixed []string
	persistent := 0
	for _, fp := range cur.Fingerprints {
		if prevSet[fp] {
			persistent++
		} else {
			added = append(added, fp)
		}
	}
	for _, fp := range prev.Fingerprints {
		if !curSet[fp] {
			fixed = append(fixed, fp)
		}
	}

	scoreDelta := cur.RiskScore - prev.RiskScore
	trend := "stable"
	if scoreDelta > 0 || (len(fixed) > len(added) && scoreDelta >= 0) {
		trend = "improved"
	} else if scoreDelta < 0 || len(added) > len(fixed) {
		trend = "regressed"
	}
	return auditHistoryDelta{
		CurrentID:       cur.ID,
		BaselineID:      prev.ID,
		ScoreDelta:      scoreDelta,
		Trend:           trend,
		NewFindings:     added,
		FixedFindings:   fixed,
		PersistentCount: persistent,
	}
}

func formatAuditHistoryText(history []auditHistorySnapshot, delta auditHistoryDelta) string {
	if len(history) == 0 {
		return "No historical audit snapshots recorded for this workspace yet. Run security_scan or run_cyber_pipeline first."
	}
	cur := history[len(history)-1]
	var sb strings.Builder
	fmt.Fprintf(&sb, "Audit History & Drift (%d snapshot(s)) | Latest: %s [%s %d/100] | Trend: %s (%+d pts)\n",
		len(history), cur.ID, cur.Grade, cur.RiskScore, strings.ToUpper(delta.Trend), delta.ScoreDelta)
	fmt.Fprintf(&sb, "Delta vs %s: NEW=%d | FIXED=%d | PERSISTENT=%d\n",
		delta.BaselineID, len(delta.NewFindings), len(delta.FixedFindings), delta.PersistentCount)
	if len(delta.NewFindings) > 0 {
		sb.WriteString("\nNew Findings:\n")
		for _, fp := range delta.NewFindings[:min(len(delta.NewFindings), 12)] {
			fmt.Fprintf(&sb, "- [NEW] %s\n", fp)
		}
	}
	if len(delta.FixedFindings) > 0 {
		sb.WriteString("\nFixed Findings:\n")
		for _, fp := range delta.FixedFindings[:min(len(delta.FixedFindings), 12)] {
			fmt.Fprintf(&sb, "- [FIXED] %s\n", fp)
		}
	}
	return strings.TrimSpace(sb.String())
}

func (s *Server) handleAgentHistory(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	baseline := strings.TrimSpace(r.URL.Query().Get("baseline"))
	history := loadAuditHistory(ws)
	delta := computeAuditHistoryDelta(history, baseline)
	sendJSON(w, http.StatusOK, map[string]any{
		"workspace": ws,
		"count":     len(history),
		"history":   history,
		"delta":     delta,
	})
}
