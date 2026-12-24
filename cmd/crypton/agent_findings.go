package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type securityFinding struct {
	ID          string `json:"id"`
	Workspace   string `json:"workspace,omitempty"`
	TurnID      string `json:"turnId,omitempty"`
	Title       string `json:"title"`
	Severity    string `json:"severity"` // critical | high | medium | low | info
	CWE         string `json:"cwe,omitempty"`
	OWASP       string `json:"owasp,omitempty"`
	File        string `json:"file,omitempty"`
	Lines       string `json:"lines,omitempty"`
	Evidence    string `json:"evidence,omitempty"`
	Remediation string `json:"remediation,omitempty"`
	Status      string `json:"status"` // open | patched | verified | false_positive
	Note        string `json:"note,omitempty"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
}

func severityRank(sev string) int {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case "critical":
		return 0
	case "high":
		return 1
	case "medium":
		return 2
	case "low":
		return 3
	default:
		return 4
	}
}

func normalizeSeverity(sev string) string {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case "critical", "high", "medium", "low", "info":
		return strings.ToLower(strings.TrimSpace(sev))
	default:
		return "medium"
	}
}

func normalizeFindingStatus(st string) string {
	switch strings.ToLower(strings.TrimSpace(st)) {
	case "open", "patched", "verified", "false_positive":
		return strings.ToLower(strings.TrimSpace(st))
	default:
		return "open"
	}
}

type findingsStore struct {
	mu      sync.Mutex
	path    string
	loaded  bool
	entries []securityFinding
	maxSize int
}

var defaultFindings = newFindingsStore("")

func newFindingsStore(customPath string) *findingsStore {
	p := customPath
	if p == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			p = filepath.Join(home, ".crypton", "findings.json")
		}
	}
	return &findingsStore{
		path:    p,
		maxSize: 500,
	}
}

func (s *findingsStore) loadLocked() {
	if s.loaded || s.path == "" {
		return
	}
	s.loaded = true
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var saved []securityFinding
	if json.Unmarshal(raw, &saved) == nil {
		s.entries = saved
	}
}

func (s *findingsStore) saveLocked() {
	if s.path == "" {
		return
	}
	if len(s.entries) > s.maxSize {
		s.entries = s.entries[len(s.entries)-s.maxSize:]
	}
	_ = os.MkdirAll(filepath.Dir(s.path), 0o700)
	raw, err := json.MarshalIndent(s.entries, "", "  ")
	if err != nil {
		return
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err == nil {
		_ = os.Rename(tmp, s.path)
	}
}

func (s *findingsStore) add(f securityFinding) (securityFinding, error) {
	f.Title = strings.TrimSpace(f.Title)
	if f.Title == "" {
		return securityFinding{}, fmt.Errorf("record_finding requires a non-empty title")
	}
	var raw [3]byte
	_, _ = rand.Read(raw[:])
	now := time.Now().Unix()
	f.ID = "FND-" + strings.ToUpper(hex.EncodeToString(raw[:]))
	f.Severity = normalizeSeverity(f.Severity)
	f.Status = normalizeFindingStatus(f.Status)
	f.CWE = strings.TrimSpace(f.CWE)
	f.OWASP = strings.TrimSpace(f.OWASP)
	f.File = filepath.ToSlash(strings.TrimSpace(f.File))
	f.Lines = strings.TrimSpace(f.Lines)
	f.Evidence = strings.TrimSpace(f.Evidence)
	f.Remediation = strings.TrimSpace(f.Remediation)
	f.CreatedAt = now
	f.UpdatedAt = now

	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	s.entries = append(s.entries, f)
	s.saveLocked()
	return f, nil
}

func (s *findingsStore) updateStatus(id, status, note string) (securityFinding, error) {
	id = strings.ToUpper(strings.TrimSpace(id))
	if id == "" {
		return securityFinding{}, fmt.Errorf("update_finding requires a finding id")
	}
	normStatus := normalizeFindingStatus(status)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	for i := range s.entries {
		if strings.EqualFold(s.entries[i].ID, id) {
			s.entries[i].Status = normStatus
			if strings.TrimSpace(note) != "" {
				s.entries[i].Note = strings.TrimSpace(note)
			}
			s.entries[i].UpdatedAt = time.Now().Unix()
			s.saveLocked()
			return s.entries[i], nil
		}
	}
	return securityFinding{}, fmt.Errorf("finding %q not found", id)
}

func (s *findingsStore) list(workspace string) []securityFinding {
	ws := strings.TrimSpace(workspace)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	out := make([]securityFinding, 0)
	for _, f := range s.entries {
		if ws != "" && f.Workspace != ws {
			continue
		}
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool {
		ri, rj := severityRank(out[i].Severity), severityRank(out[j].Severity)
		if ri != rj {
			return ri < rj
		}
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	return out
}

func renderSecurityReportMarkdown(workspace string, findings []securityFinding, runs []agentRunStat, audit []auditLogEntry) string {
	var sb strings.Builder
	sb.WriteString("# Crypton Security Assessment Report\n\n")
	if workspace != "" {
		fmt.Fprintf(&sb, "- **Workspace:** `%s`\n", workspace)
	}
	fmt.Fprintf(&sb, "- **Generated:** %s\n", time.Now().UTC().Format(time.RFC3339))
	fmt.Fprintf(&sb, "- **Total Findings:** %d\n\n", len(findings))

	sevCounts := map[string]int{"critical": 0, "high": 0, "medium": 0, "low": 0, "info": 0}
	statusCounts := map[string]int{"open": 0, "patched": 0, "verified": 0, "false_positive": 0}
	for _, f := range findings {
		sevCounts[f.Severity]++
		statusCounts[f.Status]++
	}
	sb.WriteString("## Executive Summary\n\n")
	fmt.Fprintf(&sb, "- **By Severity:** Critical: %d | High: %d | Medium: %d | Low: %d | Info: %d\n",
		sevCounts["critical"], sevCounts["high"], sevCounts["medium"], sevCounts["low"], sevCounts["info"])
	fmt.Fprintf(&sb, "- **By Status:** Open: %d | Patched: %d | Verified: %d | False Positive: %d\n\n",
		statusCounts["open"], statusCounts["patched"], statusCounts["verified"], statusCounts["false_positive"])

	if len(findings) > 0 {
		sb.WriteString("## Findings Table\n\n")
		sb.WriteString("| ID | Severity | Status | CWE | OWASP | Location | Title |\n")
		sb.WriteString("|---|---|---|---|---|---|---|\n")
		for _, f := range findings {
			loc := f.File
			if f.Lines != "" {
				loc += ":" + f.Lines
			}
			fmt.Fprintf(&sb, "| %s | %s | %s | %s | %s | `%s` | %s |\n",
				f.ID, strings.ToUpper(f.Severity), f.Status, f.CWE, f.OWASP, loc, f.Title)
		}
		sb.WriteString("\n## Detailed Findings\n\n")
		for _, f := range findings {
			fmt.Fprintf(&sb, "### %s: %s (%s / %s)\n\n", f.ID, f.Title, strings.ToUpper(f.Severity), f.Status)
			if f.File != "" {
				fmt.Fprintf(&sb, "- **Location:** `%s` (lines %s)\n", f.File, f.Lines)
			}
			if f.CWE != "" || f.OWASP != "" {
				fmt.Fprintf(&sb, "- **Classification:** %s %s\n", f.CWE, f.OWASP)
			}
			if f.Evidence != "" {
				fmt.Fprintf(&sb, "- **Evidence:** %s\n", f.Evidence)
			}
			if f.Remediation != "" {
				fmt.Fprintf(&sb, "- **Remediation:** %s\n", f.Remediation)
			}
			if f.Note != "" {
				fmt.Fprintf(&sb, "- **Verification Note:** %s\n", f.Note)
			}
			sb.WriteByte('\n')
		}
	}

	if len(audit) > 0 {
		allowed, blocked := 0, 0
		for _, a := range audit {
			if a.Decision == "blocked" {
				blocked++
			} else {
				allowed++
			}
		}
		sb.WriteString("## Policy Audit Summary\n\n")
		fmt.Fprintf(&sb, "- **Policy Checks Recorded:** %d (Allowed: %d, Blocked: %d)\n\n", len(audit), allowed, blocked)
	}
	if len(runs) > 0 {
		totalTools, totalFails := 0, 0
		var totalMs int64
		for _, r := range runs {
			totalTools += r.ToolsRun
			totalFails += r.FailedTools
			totalMs += r.DurationMs
		}
		sb.WriteString("## Execution Telemetry\n\n")
		fmt.Fprintf(&sb, "- **Agent Runs:** %d | **Tools Executed:** %d | **Failed Calls:** %d | **Total Time:** %d ms\n",
			len(runs), totalTools, totalFails, totalMs)
	}
	return sb.String()
}

func (s *Server) handleAgentFindings(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		sendJSON(w, http.StatusOK, map[string]any{
			"findings": defaultFindings.list(ws),
		})
	case http.MethodPost:
		var body struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Note   string `json:"note"`
		}
		if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.ID) == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing finding id"})
			return
		}
		updated, err := defaultFindings.updateStatus(body.ID, body.Status, body.Note)
		if err != nil {
			sendJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "finding": updated})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func (s *Server) handleAgentReport(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	findings := defaultFindings.list(ws)
	runs := defaultAgentStats.snapshot()
	audit := defaultPolicyAudit.list(ws, 200)

	if format == "html" {
		htmlDoc := renderSecurityReportHTML(r.Context(), ws)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.URL.Query().Get("download") == "1" {
			w.Header().Set("Content-Disposition", `attachment; filename="crypton-security-report.html"`)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(htmlDoc))
		return
	}
	if format == "sarif" {
		w.Header().Set("Content-Disposition", `attachment; filename="crypton-report.sarif.json"`)
		sendJSON(w, http.StatusOK, renderSARIF210(ws, findings))
		return
	}
	if format == "json" {
		sendJSON(w, http.StatusOK, map[string]any{
			"workspace": ws,
			"findings":  findings,
			"runs":      runs,
			"audit":     audit,
		})
		return
	}
	md := renderSecurityReportMarkdown(ws, findings, runs, audit)
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(md))
}
