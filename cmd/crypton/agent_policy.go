package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// EngagementPolicy defines technical Rules of Engagement (scope guard) enforced
// in Go before any agent tool executes. When Enabled is false, normal coding-agent
// behavior applies unchanged.
type EngagementPolicy struct {
	Enabled                bool     `json:"enabled"`
	Name                   string   `json:"name,omitempty"`
	ReadOnly               bool     `json:"readOnly,omitempty"`
	AllowNetwork           bool     `json:"allowNetwork"`
	AllowedPaths           []string `json:"allowedPaths,omitempty"`
	DeniedPaths            []string `json:"deniedPaths,omitempty"`
	AllowedCommandPrefixes []string `json:"allowedCommandPrefixes,omitempty"`
	DeniedCommandPatterns  []string `json:"deniedCommandPatterns,omitempty"`
}

func loadWorkspacePolicy(root string) EngagementPolicy {
	if strings.TrimSpace(root) == "" {
		return EngagementPolicy{}
	}
	p, err := safeWorkspacePath(root, filepath.Join(".crypton", "policy.json"))
	if err != nil {
		return EngagementPolicy{}
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return EngagementPolicy{}
	}
	var pol EngagementPolicy
	if json.Unmarshal(raw, &pol) != nil {
		return EngagementPolicy{}
	}
	return pol
}

func saveWorkspacePolicy(root string, pol EngagementPolicy) error {
	base, err := safeWorkspacePath(root, "")
	if err != nil {
		return err
	}
	dir := filepath.Join(base, ".crypton")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	target := filepath.Join(dir, "policy.json")
	raw, err := json.MarshalIndent(pol, "", "  ")
	if err != nil {
		return err
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

func matchesAnyGlob(patterns []string, relPath string) bool {
	norm := filepath.ToSlash(strings.TrimPrefix(strings.TrimSpace(relPath), "./"))
	for _, pat := range patterns {
		pat = strings.TrimSpace(pat)
		if pat == "" {
			continue
		}
		if matchGlobPattern(pat, norm) {
			return true
		}
	}
	return false
}

func isLoopbackWebURL(args map[string]any) bool {
	raw, _ := args["url"].(string)
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func (p EngagementPolicy) evaluateTool(toolName string, args map[string]any) (allowed bool, reason string) {
	if !p.Enabled {
		return true, ""
	}
	if p.ReadOnly && needsApproval(toolName) {
		return false, fmt.Sprintf("policy %q is read-only: %s is blocked", p.Name, toolName)
	}
	if !p.AllowNetwork && (toolName == "web_search" || toolName == "fetch_url" || toolName == "scan_cves" || ((toolName == "open_web" || toolName == "inspect_http_posture") && !isLoopbackWebURL(args))) {
		return false, fmt.Sprintf("policy %q disables external network tools (%s)", p.Name, toolName)
	}

	// Collect any workspace paths referenced by the tool call.
	var paths []string
	if single, ok := args["path"].(string); ok && strings.TrimSpace(single) != "" {
		paths = append(paths, strings.TrimSpace(single))
	}
	if toolName == "read_files" {
		if rawPaths, ok := args["paths"].([]any); ok {
			for _, item := range rawPaths {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					paths = append(paths, strings.TrimSpace(s))
				}
			}
		}
	}
	if toolName == "patch_files" {
		if rawChanges, ok := args["changes"].([]any); ok {
			for _, item := range rawChanges {
				if cm, ok := item.(map[string]any); ok {
					if s, ok := cm["path"].(string); ok && strings.TrimSpace(s) != "" {
						paths = append(paths, strings.TrimSpace(s))
					}
				}
			}
		}
	}
	for _, rel := range paths {
		if len(p.DeniedPaths) > 0 && matchesAnyGlob(p.DeniedPaths, rel) {
			return false, fmt.Sprintf("path %q matches denied policy scope", rel)
		}
		if len(p.AllowedPaths) > 0 && !matchesAnyGlob(p.AllowedPaths, rel) {
			return false, fmt.Sprintf("path %q is outside allowed policy scope", rel)
		}
	}

	if toolName == "run_command" {
		cmd, _ := args["command"].(string)
		cmdTrim := strings.TrimSpace(cmd)
		cmdLower := strings.ToLower(cmdTrim)
		for _, denied := range p.DeniedCommandPatterns {
			d := strings.ToLower(strings.TrimSpace(denied))
			if d != "" && strings.Contains(cmdLower, d) {
				return false, fmt.Sprintf("command matches denied policy pattern %q", denied)
			}
		}
		if len(p.AllowedCommandPrefixes) > 0 {
			okPrefix := false
			for _, pref := range p.AllowedCommandPrefixes {
				pr := strings.ToLower(strings.TrimSpace(pref))
				if pr != "" && (cmdLower == pr || strings.HasPrefix(cmdLower, pr+" ")) {
					okPrefix = true
					break
				}
			}
			if !okPrefix {
				return false, fmt.Sprintf("command %q is not in allowedCommandPrefixes", cmdTrim)
			}
		}
	}
	return true, ""
}

func (p EngagementPolicy) promptNotice() string {
	if !p.Enabled {
		return ""
	}
	var parts []string
	name := strings.TrimSpace(p.Name)
	if name == "" {
		name = "Workspace Engagement Policy"
	}
	parts = append(parts, fmt.Sprintf("Active scope policy (%s):", name))
	if p.ReadOnly {
		parts = append(parts, "- Mode: strict read-only (no edits or shell commands).")
	}
	if !p.AllowNetwork {
		parts = append(parts, "- Network: disabled (no web_search or fetch_url).")
	}
	if len(p.AllowedPaths) > 0 {
		parts = append(parts, "- Allowed paths: "+strings.Join(p.AllowedPaths, ", "))
	}
	if len(p.DeniedPaths) > 0 {
		parts = append(parts, "- Denied paths: "+strings.Join(p.DeniedPaths, ", "))
	}
	if len(p.AllowedCommandPrefixes) > 0 {
		parts = append(parts, "- Allowed command prefixes: "+strings.Join(p.AllowedCommandPrefixes, ", "))
	}
	return strings.Join(parts, "\n")
}

type auditLogEntry struct {
	Seq       int    `json:"seq,omitempty"`
	Timestamp int64  `json:"ts"`
	TurnID    string `json:"turnId,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Tool      string `json:"tool"`
	Target    string `json:"target,omitempty"`
	Decision  string `json:"decision"` // allowed | blocked
	Reason    string `json:"reason,omitempty"`
	PrevHash  string `json:"prevHash,omitempty"`
	Hash      string `json:"hash,omitempty"`
}

type policyAuditStore struct {
	mu      sync.Mutex
	path    string
	loaded  bool
	entries []auditLogEntry
	maxSize int
}

var defaultPolicyAudit = newPolicyAuditStore("")

func newPolicyAuditStore(customPath string) *policyAuditStore {
	p := customPath
	if p == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			p = filepath.Join(home, ".crypton", "audit_log.json")
		}
	}
	return &policyAuditStore{
		path:    p,
		maxSize: 500,
	}
}

func (s *policyAuditStore) loadLocked() {
	if s.loaded || s.path == "" {
		return
	}
	s.loaded = true
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var saved []auditLogEntry
	if json.Unmarshal(raw, &saved) == nil {
		s.entries = saved
	}
}

func (s *policyAuditStore) saveLocked() {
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

func (s *policyAuditStore) record(entry auditLogEntry) {
	if s == nil {
		return
	}
	if entry.Timestamp == 0 {
		entry.Timestamp = time.Now().Unix()
	}
	if len(entry.Target) > 200 {
		entry.Target = entry.Target[:200] + "..."
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if len(s.entries) > 0 {
		last := s.entries[len(s.entries)-1]
		entry.Seq = last.Seq + 1
		if last.Hash != "" {
			entry.PrevHash = last.Hash
		} else {
			entry.PrevHash = "genesis"
		}
	} else {
		entry.Seq = 1
		entry.PrevHash = "genesis"
	}
	entry.Hash = computeAuditEntryHash(entry)
	s.entries = append(s.entries, entry)
	s.saveLocked()
}

func (s *policyAuditStore) list(workspace string, limit int) []auditLogEntry {
	if s == nil {
		return nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	ws := strings.TrimSpace(workspace)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	out := make([]auditLogEntry, 0, min(limit, len(s.entries)))
	for i := len(s.entries) - 1; i >= 0 && len(out) < limit; i-- {
		e := s.entries[i]
		if ws != "" && e.Workspace != ws {
			continue
		}
		out = append(out, e)
	}
	return out
}

func (s *Server) handleAgentPolicy(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		sendJSON(w, http.StatusOK, map[string]any{
			"policy": loadWorkspacePolicy(ws),
		})
	case http.MethodPost:
		var body struct {
			Workspace string           `json:"workspace"`
			Policy    EngagementPolicy `json:"policy"`
		}
		if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Workspace) == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace or policy"})
			return
		}
		if err := saveWorkspacePolicy(body.Workspace, body.Policy); err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "policy": body.Policy})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func (s *Server) handleAgentAudit(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	sendJSON(w, http.StatusOK, map[string]any{
		"entries": defaultPolicyAudit.list(ws, 100),
	})
}
