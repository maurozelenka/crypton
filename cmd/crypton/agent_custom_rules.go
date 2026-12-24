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
