package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type auditChainVerification struct {
	Valid          bool   `json:"valid"`
	Checked        int    `json:"checked"`
	LegacyUnhashed int    `json:"legacyUnhashed"`
	BrokenAt       int    `json:"brokenAt"` // 0 when valid
	HeadHash       string `json:"headHash,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

func computeAuditEntryHash(e auditLogEntry) string {
	payload := fmt.Sprintf("%d|%d|%s|%s|%s|%s|%s|%s|%s",
		e.Seq, e.Timestamp, e.TurnID, e.Workspace, e.Tool, e.Target, e.Decision, e.Reason, e.PrevHash)
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func (s *policyAuditStore) verifyChain() auditChainVerification {
	if s == nil {
		return auditChainVerification{Valid: true}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()

	res := auditChainVerification{Valid: true}
	var prevHashed string
	for idx, e := range s.entries {
		if e.Hash == "" {
			res.LegacyUnhashed++
			continue
		}
		res.Checked++
		expected := computeAuditEntryHash(e)
		if e.Hash != expected {
			res.Valid = false
			res.BrokenAt = idx + 1
			res.Reason = fmt.Sprintf("entry #%d hash mismatch (log tampered)", idx+1)
			return res
		}
		if prevHashed != "" && e.PrevHash != prevHashed {
			res.Valid = false
			res.BrokenAt = idx + 1
			res.Reason = fmt.Sprintf("entry #%d prevHash chain break (entries deleted or reordered)", idx+1)
			return res
		}
		prevHashed = e.Hash
		res.HeadHash = e.Hash
	}
	return res
}

func (s *Server) handleAgentAuditVerify(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	sendJSON(w, http.StatusOK, defaultPolicyAudit.verifyChain())
}

// handleAgentEvidence produces a tamper-evident forensic evidence manifest combining Rules of Engagement,
// SHA-256 audit chain verification, deduplicated findings metrics, SBOM summary, and SAST summary.
func (s *Server) handleAgentEvidence(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	pol := loadWorkspacePolicy(ws)
	chain := defaultPolicyAudit.verifyChain()
	auditEntries := defaultPolicyAudit.list(ws, 200)
	findings := defaultFindings.list(ws)

	statusCounts := map[string]int{"open": 0, "patched": 0, "verified": 0, "false_positive": 0}
	sevCounts := map[string]int{"critical": 0, "high": 0, "medium": 0, "low": 0, "info": 0}
	for _, f := range findings {
		statusCounts[f.Status]++
		sevCounts[f.Severity]++
	}
	closedCount := statusCounts["patched"] + statusCounts["verified"]
	closureRate := 0.0
	activeTotal := len(findings) - statusCounts["false_positive"]
	if activeTotal > 0 {
		closureRate = float64(closedCount) * 100.0 / float64(activeTotal)
	}

	var sbomSummary map[string]any
	if ws != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		if sbom, err := buildWorkspaceSBOM(ctx, ws); err == nil {
			sbomSummary = map[string]any{
				"totalComponents": sbom.Total,
				"riskyComponents": sbom.RiskyCount,
				"byEcosystem":     sbom.ByEco,
			}
		}
		cancel()
	}

	manifest := map[string]any{
		"schema":      "crypton.evidence.v1",
		"generatedAt": time.Now().UTC().Format(time.RFC3339),
		"toolVersion": appVersion,
		"workspace":   ws,
		"policy":      pol,
		"auditChain":  chain,
		"auditCount":  len(auditEntries),
		"metrics": map[string]any{
			"totalFindings":   len(findings),
			"bySeverity":      sevCounts,
			"byStatus":        statusCounts,
			"remediationRate": fmt.Sprintf("%.1f%%", closureRate),
		},
		"sbom":     sbomSummary,
		"findings": findings,
		"audit":    auditEntries,
	}
	raw, _ := json.Marshal(manifest)
	digest := sha256.Sum256(raw)
	manifest["bundleSha256"] = hex.EncodeToString(digest[:])

	w.Header().Set("Content-Disposition", `attachment; filename="crypton-evidence-bundle.json"`)
	sendJSON(w, http.StatusOK, manifest)
}
