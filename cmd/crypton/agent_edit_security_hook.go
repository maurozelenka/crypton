package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// scanEditedFilesSecurityHook runs Crypton's deterministic SAST & secret rules against
// just-modified workspace files in milliseconds so the agent immediately catches and fixes
// any security regression (leaked key, eval, SQLi formatting, InsecureSkipVerify, USER root)
// before ending its turn.
func scanEditedFilesSecurityHook(workspaceRoot string, relPaths []string) (string, []securityScanHit) {
	if strings.TrimSpace(workspaceRoot) == "" || len(relPaths) == 0 {
		return "", nil
	}
	allRules, _, _ := loadEffectiveSecurityRules(workspaceRoot)
	seen := map[string]bool{}
	var hits []securityScanHit

	for _, rawRel := range relPaths {
		rel := filepath.ToSlash(strings.TrimSpace(rawRel))
		if rel == "" || seen[rel] {
			continue
		}
		seen[rel] = true
		lower := strings.ToLower(rel)
		if strings.HasSuffix(lower, "agent_scanner.go") || strings.HasSuffix(lower, "agent_scanner_test.go") {
			continue
		}
		abs, err := safeWorkspacePath(workspaceRoot, rel)
		if err != nil {
			continue
		}
		var applicable []securityScanRule
		for _, r := range allRules {
			if ruleAppliesToFile(r, rel) {
				applicable = append(applicable, r)
			}
		}
		if len(applicable) == 0 {
			continue
		}
		f, err := os.Open(abs)
		if err != nil {
			continue
		}
		var head [512]byte
		n, _ := f.Read(head[:])
		if n == 0 || bytes.IndexByte(head[:n], 0) >= 0 {
			f.Close()
			continue
		}
		_, _ = f.Seek(0, 0)
		isTestFile := strings.Contains(lower, "_test.") || strings.Contains(lower, ".test.") || strings.Contains(lower, ".spec.")
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
		lineNo := 0
		for sc.Scan() {
			lineNo++
			line := sc.Text()
			if len(line) > 2000 {
				continue
			}
			for _, rule := range applicable {
				if !rule.Pattern.MatchString(line) {
					continue
				}
				if rule.Redact && (looksLikePlaceholderSecret(line) || isTestFile) {
					continue
				}
				if rule.ID == "INJ-PY-DESER" && (strings.Contains(line, "SafeLoader") || strings.Contains(line, "CSafeLoader")) {
					continue
				}
				snippet := strings.TrimSpace(line)
				if rule.Redact {
					snippet = redactSecretSnippet(line, rule.Pattern)
				} else if len(snippet) > 140 {
					snippet = snippet[:137] + "..."
				}
				hits = append(hits, securityScanHit{
					RuleID:      rule.ID,
					Category:    rule.Category,
					Title:       rule.Title,
					Severity:    rule.Severity,
					CWE:         rule.CWE,
					OWASP:       rule.OWASP,
					AttackRef:   rule.AttackRef,
					File:        rel,
					Line:        lineNo,
					Snippet:     snippet,
					Remediation: rule.Remediation,
				})
				if len(hits) >= 12 {
					break
				}
			}
			if len(hits) >= 12 {
				break
			}
		}
		f.Close()
	}

	if len(hits) == 0 {
		return "", nil
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "\n\n[Security Hook Warning: %d potential security issue(s) detected in your edited file(s) -- fix before finishing:]\n", len(hits))
	for _, h := range hits {
		fmt.Fprintf(&sb, "- [%s] %s (%s) @ %s:%d -> %s | Fix: %s\n",
			strings.ToUpper(h.Severity), h.Title, h.CWE, h.File, h.Line, h.Snippet, h.Remediation)
	}
	return strings.TrimRight(sb.String(), "\n"), hits
}

// enforceContextSizeGuard is a pre-flight safety valve (Freebuff context-size-guard pattern)
// ensuring total conversation size never exceeds 90% of numCtx before calling the LLM API,
// preventing HTTP 400 context_length_exceeded errors on small local windows.
func enforceContextSizeGuard(convo []agentMessage, numCtx int) ([]agentMessage, bool) {
	if len(convo) <= 2 {
		return convo, false
	}
	if numCtx <= 0 {
		numCtx = 8192
	}
	// Reserve 10% headroom for tool schemas and generation output.
	maxChars := int(float64(numCtx) * 4.0 * 0.90)
	if maxChars < 6000 {
		maxChars = 6000
	}
	if convoCharLen(convo) <= maxChars {
		return convo, false
	}

	out := make([]agentMessage, len(convo))
	copy(out, convo)
	changed := false

	// Pass A: aggressively bound oversized tool outputs from oldest to newest (keeping last message intact).
	for i := 1; i < len(out)-1 && convoCharLen(out) > maxChars; i++ {
		if out[i].Role == "tool" && len(out[i].Content) > 900 {
			out[i].Content = headTailTrim(out[i].Content, 360, 280)
			changed = true
		}
	}
	// Pass B: if still over limit, trim long non-system intermediate messages while keeping system[0], first user, and final 2 messages.
	for i := 2; i < len(out)-2 && convoCharLen(out) > maxChars; i++ {
		if out[i].Role != "system" && len(out[i].Content) > 1200 {
			out[i].Content = headTailTrim(out[i].Content, 420, 320)
			changed = true
		}
	}
	return out, changed
}
