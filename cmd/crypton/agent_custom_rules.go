package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	maxCustomSecurityRules  = 200
	maxCustomRulePatternLen = 512
	maxCustomRuleFileBytes  = 256 * 1024
)

type customSecurityRuleSpec struct {
	ID          string   `json:"id"`
	Category    string   `json:"category"`
	Title       string   `json:"title"`
	Severity    string   `json:"severity"`
	CWE         string   `json:"cwe"`
	OWASP       string   `json:"owasp"`
	AttackRef   string   `json:"attackRef,omitempty"`
	Remediation string   `json:"remediation"`
	Extensions  []string `json:"extensions,omitempty"`
	FileNames   []string `json:"fileNames,omitempty"`
	Pattern     string   `json:"pattern"`
	Redact      bool     `json:"redact,omitempty"`
	Disabled    bool     `json:"disabled,omitempty"`
}

type customRuleWarning struct {
	Source string `json:"source"`
	RuleID string `json:"ruleId,omitempty"`
	Error  string `json:"error"`
}

type securityRuleSummary struct {
	ID         string   `json:"id"`
	Category   string   `json:"category"`
	Title      string   `json:"title"`
	Severity   string   `json:"severity"`
	CWE        string   `json:"cwe"`
	OWASP      string   `json:"owasp"`
	AttackRef  string   `json:"attackRef,omitempty"`
	Extensions []string `json:"extensions,omitempty"`
	FileNames  []string `json:"fileNames,omitempty"`
	Redact     bool     `json:"redact,omitempty"`
	Source     string   `json:"source"` // "builtin" | "global" | "workspace"
}

func normalizeRuleSeverity(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical":
		return "critical"
	case "high":
		return "high"
	case "medium":
		return "medium"
	case "low":
		return "low"
	default:
		return "medium"
	}
}

func normalizeRuleCategory(c string) string {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case "secrets", "injection", "crypto", "network", "infra", "custom":
		return strings.ToLower(strings.TrimSpace(c))
	default:
		return "custom"
	}
}

func parseCustomRuleFile(path string) ([]customSecurityRuleSpec, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxCustomRuleFileBytes {
		return nil, fmt.Errorf("rule file exceeds %d KiB limit", maxCustomRuleFileBytes/1024)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, nil
	}
	// Support array of rules, { "rules": [...] }, or a single rule object.
	if strings.HasPrefix(trimmed, "[") {
		var list []customSecurityRuleSpec
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
		return list, nil
	}
	var wrapper struct {
		Rules []customSecurityRuleSpec `json:"rules"`
	}
	if err := json.Unmarshal(raw, &wrapper); err == nil && len(wrapper.Rules) > 0 {
		return wrapper.Rules, nil
	}
	var single customSecurityRuleSpec
	if err := json.Unmarshal(raw, &single); err != nil {
		return nil, err
	}
	if strings.TrimSpace(single.ID) == "" && strings.TrimSpace(single.Pattern) == "" {
		return nil, fmt.Errorf("no rules found in JSON object")
	}
	return []customSecurityRuleSpec{single}, nil
}

func loadCustomRulesFromDir(dir, sourceLabel string) ([]securityScanRule, map[string]bool, []customRuleWarning) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, nil
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	var out []securityScanRule
	disabled := map[string]bool{}
	var warnings []customRuleWarning

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			continue
		}
		full := filepath.Join(dir, e.Name())
		srcName := sourceLabel + ":" + e.Name()
		specs, perr := parseCustomRuleFile(full)
		if perr != nil {
			warnings = append(warnings, customRuleWarning{Source: srcName, Error: perr.Error()})
			continue
		}
		for _, spec := range specs {
			id := strings.TrimSpace(spec.ID)
			if id == "" {
				warnings = append(warnings, customRuleWarning{Source: srcName, Error: "missing rule id"})
				continue
			}
			if spec.Disabled {
				disabled[id] = true
				continue
			}
			if len(out) >= maxCustomSecurityRules {
				warnings = append(warnings, customRuleWarning{Source: srcName, RuleID: id, Error: "custom rule cap reached (200)"})
				break
			}
			pat := strings.TrimSpace(spec.Pattern)
			if pat == "" {
				warnings = append(warnings, customRuleWarning{Source: srcName, RuleID: id, Error: "missing regex pattern"})
				continue
			}
			if len(pat) > maxCustomRulePatternLen {
				warnings = append(warnings, customRuleWarning{Source: srcName, RuleID: id, Error: fmt.Sprintf("pattern exceeds %d chars", maxCustomRulePatternLen)})
				continue
			}
			re, rerr := regexp.Compile(pat)
			if rerr != nil {
				warnings = append(warnings, customRuleWarning{Source: srcName, RuleID: id, Error: "invalid regex: " + rerr.Error()})
				continue
			}
			title := strings.TrimSpace(spec.Title)
			if title == "" {
				title = id
			}
			remediation := strings.TrimSpace(spec.Remediation)
			if remediation == "" {
				remediation = "Review this custom rule match and remediate according to your organization's security standard."
			}
			exts := make([]string, 0, len(spec.Extensions))
			for _, ext := range spec.Extensions {
				ext = strings.ToLower(strings.TrimSpace(ext))
				if ext != "" && !strings.HasPrefix(ext, ".") {
					ext = "." + ext
				}
				exts = append(exts, ext)
			}
			fnames := make([]string, 0, len(spec.FileNames))
			for _, fn := range spec.FileNames {
				fn = strings.ToLower(strings.TrimSpace(fn))
				if fn != "" {
					fnames = append(fnames, fn)
				}
			}
			out = append(out, securityScanRule{
				ID:          id,
				Category:    normalizeRuleCategory(spec.Category),
				Title:       title,
				Severity:    normalizeRuleSeverity(spec.Severity),
				CWE:         strings.TrimSpace(spec.CWE),
				OWASP:       strings.TrimSpace(spec.OWASP),
				AttackRef:   strings.TrimSpace(spec.AttackRef),
				Remediation: remediation,
				Extensions:  exts,
				FileNames:   fnames,
				Pattern:     re,
				Redact:      spec.Redact,
			})
		}
	}
	return out, disabled, warnings
}

// loadEffectiveSecurityRules merges built-in SAST/secret rules with hot-loaded custom rules
// from ~/.crypton/rules/*.json and <workspace>/.crypton/rules/*.json. Custom rules with a
// matching ID override built-in definitions; disabled:true suppresses an ID cleanly.
func loadEffectiveSecurityRules(workspaceRoot string) ([]securityScanRule, map[string]string, []customRuleWarning) {
	byID := make(map[string]securityScanRule, len(builtinSecurityRules)+16)
	order := make([]string, 0, len(builtinSecurityRules)+16)
	sources := make(map[string]string, len(builtinSecurityRules)+16)

	for _, r := range builtinSecurityRules {
		byID[r.ID] = r
		order = append(order, r.ID)
		sources[r.ID] = "builtin"
	}

	var allWarnings []customRuleWarning
	applyLayer := func(dir, label string) {
		if strings.TrimSpace(dir) == "" {
			return
		}
		customs, disabled, warns := loadCustomRulesFromDir(dir, label)
		allWarnings = append(allWarnings, warns...)
		for id := range disabled {
			delete(byID, id)
			delete(sources, id)
		}
		for _, r := range customs {
			if _, exists := byID[r.ID]; !exists {
				order = append(order, r.ID)
			}
			byID[r.ID] = r
			sources[r.ID] = label
		}
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		applyLayer(filepath.Join(home, ".crypton", "rules"), "global")
	}
	if ws := strings.TrimSpace(workspaceRoot); ws != "" {
		applyLayer(filepath.Join(ws, ".crypton", "rules"), "workspace")
	}

	rules := make([]securityScanRule, 0, len(byID))
	for _, id := range order {
		if r, ok := byID[id]; ok {
			rules = append(rules, r)
		}
	}
	return rules, sources, allWarnings
}

func (s *Server) handleAgentRules(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	rules, sources, warnings := loadEffectiveSecurityRules(ws)
	summaries := make([]securityRuleSummary, 0, len(rules))
	builtinCount, customCount := 0, 0
	for _, rule := range rules {
		src := sources[rule.ID]
		if src == "builtin" {
			builtinCount++
		} else {
			customCount++
		}
		summaries = append(summaries, securityRuleSummary{
			ID:         rule.ID,
			Category:   rule.Category,
			Title:      rule.Title,
			Severity:   rule.Severity,
			CWE:        rule.CWE,
			OWASP:      rule.OWASP,
			AttackRef:  rule.AttackRef,
			Extensions: rule.Extensions,
			FileNames:  rule.FileNames,
			Redact:     rule.Redact,
			Source:     src,
		})
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"total":        len(summaries),
		"builtinCount": builtinCount,
		"customCount":  customCount,
		"warnings":     warnings,
		"rules":        summaries,
	})
}

type customRuleTestMatch struct {
	Line    int    `json:"line"`
	Raw     string `json:"raw"`
	Preview string `json:"preview"`
}

func customUIRulesPath(workspaceRoot string) (string, error) {
	dir, err := safeWorkspacePath(workspaceRoot, ".crypton/rules")
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "custom-ui.json"), nil
}

func validateCustomRuleSpec(spec customSecurityRuleSpec) (customSecurityRuleSpec, *regexp.Regexp, error) {
	spec.ID = strings.TrimSpace(spec.ID)
	spec.Title = strings.TrimSpace(spec.Title)
	spec.Pattern = strings.TrimSpace(spec.Pattern)
	spec.Category = normalizeRuleCategory(spec.Category)
	spec.Severity = normalizeRuleSeverity(spec.Severity)
	spec.CWE = strings.TrimSpace(spec.CWE)
	spec.OWASP = strings.TrimSpace(spec.OWASP)
	spec.Remediation = strings.TrimSpace(spec.Remediation)
	if spec.ID == "" {
		return spec, nil, fmt.Errorf("rule id is required")
	}
	if spec.Disabled {
		return spec, nil, nil
	}
	if spec.Pattern == "" {
		return spec, nil, fmt.Errorf("regex pattern is required")
	}
	if len(spec.Pattern) > maxCustomRulePatternLen {
		return spec, nil, fmt.Errorf("pattern exceeds %d chars", maxCustomRulePatternLen)
	}
	re, err := regexp.Compile(spec.Pattern)
	if err != nil {
		return spec, nil, fmt.Errorf("invalid regex: %w", err)
	}
	if spec.Title == "" {
		spec.Title = spec.ID
	}
	if spec.Remediation == "" {
		spec.Remediation = "Review and remediate match for custom rule " + spec.ID
	}
	return spec, re, nil
}

func testCustomRulePattern(pattern, sample string, redact bool) ([]customRuleTestMatch, error) {
	pat := strings.TrimSpace(pattern)
	if pat == "" {
		return nil, fmt.Errorf("pattern is required")
	}
	if len(pat) > maxCustomRulePatternLen {
		return nil, fmt.Errorf("pattern exceeds %d chars", maxCustomRulePatternLen)
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return nil, fmt.Errorf("invalid regex: %w", err)
	}
	var matches []customRuleTestMatch
	for idx, line := range strings.Split(strings.ReplaceAll(sample, "\r\n", "\n"), "\n") {
		if !re.MatchString(line) {
			continue
		}
		preview := strings.TrimSpace(line)
		if redact {
			preview = redactSecretSnippet(line, re)
		}
		matches = append(matches, customRuleTestMatch{
			Line:    idx + 1,
			Raw:     strings.TrimSpace(line),
			Preview: preview,
		})
		if len(matches) >= 50 {
			break
		}
	}
	return matches, nil
}

func upsertWorkspaceCustomRule(workspaceRoot string, spec customSecurityRuleSpec) (customSecurityRuleSpec, error) {
	clean, _, err := validateCustomRuleSpec(spec)
	if err != nil {
		return customSecurityRuleSpec{}, err
	}
	p, err := customUIRulesPath(workspaceRoot)
	if err != nil {
		return customSecurityRuleSpec{}, err
	}
	var list []customSecurityRuleSpec
	if existing, perr := parseCustomRuleFile(p); perr == nil {
		list = existing
	}
	replaced := false
	for i := range list {
		if strings.EqualFold(list[i].ID, clean.ID) {
			list[i] = clean
			replaced = true
			break
		}
	}
	if !replaced {
		if len(list) >= maxCustomSecurityRules {
			return customSecurityRuleSpec{}, fmt.Errorf("custom rule limit reached (%d)", maxCustomSecurityRules)
		}
		list = append(list, clean)
	}
	payload, err := json.MarshalIndent(map[string]any{"rules": list}, "", "  ")
	if err != nil {
		return customSecurityRuleSpec{}, err
	}
	if err := atomicWriteJSONDurable(p, payload); err != nil {
		return customSecurityRuleSpec{}, err
	}
	return clean, nil
}

func deleteWorkspaceCustomRule(workspaceRoot, id string) (bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return false, fmt.Errorf("missing rule id")
	}
	p, err := customUIRulesPath(workspaceRoot)
	if err != nil {
		return false, err
	}
	list, err := parseCustomRuleFile(p)
	if err != nil {
		return false, nil
	}
	out := make([]customSecurityRuleSpec, 0, len(list))
	removed := false
	for _, item := range list {
		if strings.EqualFold(item.ID, id) {
			removed = true
			continue
		}
		out = append(out, item)
	}
	if !removed {
		return false, nil
	}
	payload, err := json.MarshalIndent(map[string]any{"rules": out}, "", "  ")
	if err != nil {
		return false, err
	}
	return true, atomicWriteJSONDurable(p, payload)
}

func (s *Server) handleAgentCustomRuleCRUD(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodPost:
		var body struct {
			Workspace string                 `json:"workspace"`
			Rule      customSecurityRuleSpec `json:"rule"`
		}
		if err := readJSONBody(r, &body); err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
			return
		}
		saved, err := upsertWorkspaceCustomRule(body.Workspace, body.Rule)
		if err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "rule": saved})
	case http.MethodDelete:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		removed, err := deleteWorkspaceCustomRule(ws, id)
		if err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if !removed {
			sendJSON(w, http.StatusNotFound, map[string]string{"error": "Custom rule not found"})
			return
		}
		sendJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func (s *Server) handleAgentCustomRuleTest(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Pattern string `json:"pattern"`
		Sample  string `json:"sample"`
		Redact  bool   `json:"redact"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	matches, err := testCustomRulePattern(body.Pattern, body.Sample, body.Redact)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"valid":   true,
		"count":   len(matches),
		"matches": matches,
	})
}
