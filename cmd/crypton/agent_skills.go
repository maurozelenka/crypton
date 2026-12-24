package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type agentSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Source      string `json:"source"` // workspace | user | builtin
	Body        string `json:"-"`
}

var builtinAgentSkills = []agentSkill{
	{
		Name:        "owasp-code-review",
		Description: "Defensive OWASP Top 10 & CWE source code audit playbook with evidence-backed reporting.",
		Source:      "builtin",
		Body: `# OWASP Code Review Playbook
1. Map entrypoints (HTTP handlers, IPC/RPC routes, CLI args, auth middleware) with explore_codebase or file_outline.
2. Check highest-impact CWE classes systematically:
   - Broken Access Control (CWE-284/862/863): missing auth/role checks, IDOR, path traversal.
   - Injection (CWE-78/89/94): raw SQL concatenation, shell command interpolation, unsafe template evaluation.
   - SSRF & Network Boundaries (CWE-918): unvalidated URLs, private IP / redirect bypasses.
   - Cryptographic & Session Hygiene (CWE-327/798): weak hashes, hardcoded secrets, insecure cookies/tokens.
3. For every confirmed issue, record exact file path, line numbers, severity, CWE/OWASP mapping, and minimal fix via record_finding.
4. Never report speculative issues without reading the exact source lines first.`,
	},
	{
		Name:        "secrets-and-config-audit",
		Description: "Audit Dockerfiles, CI/CD workflows, environment templates, CORS/headers, and dependency hygiene.",
		Source:      "builtin",
		Body: `# Secrets & Configuration Audit Playbook
1. Use glob_files to locate config files: Dockerfile*, docker-compose*.yml, .github/workflows/*.yml, package.json, go.mod, *.env.example.
2. Check for:
   - Hardcoded API keys, tokens, or default passwords committed in source or config.
   - Overly permissive bindings (0.0.0.0 without auth), wildcard CORS with credentials, missing security headers.
   - Containers running as root without resource/network isolation or unpinned base images.
3. Record each confirmed misconfiguration with exact file/line evidence and a concrete hardening diff.`,
	},
	{
		Name:        "patch-and-verify",
		Description: "Minimal remediation workflow: outline, read, patch atomically, run project tests, and update finding status.",
		Source:      "builtin",
		Body: `# Patch & Verify Playbook
1. Inspect the exact target symbol with file_outline and read_file before proposing changes.
2. Apply the smallest safe fix using edit_file, multi_edit, or patch_files (preserving existing style and unrelated code).
3. Run the relevant unit/integration test suite via run_command (or verify syntax checks) and confirm zero regressions.
4. Update any linked security finding status from open -> patched -> verified once tests pass.`,
	},
	{
		Name:        "blue-hardening-audit",
		Description: "Defensive hardening checklist for HTTP headers, auth/sessions, Docker containers, CI/CD, and least privilege.",
		Source:      "builtin",
		Body: `# Blue Team Hardening Playbook
1. Inspect HTTP server setup, middleware, CORS, CSP, cookie flags (HttpOnly, Secure, SameSite), and rate limiting.
2. Inspect containers and deployment manifests: non-root user, read-only rootfs, minimal base images, dropped capabilities, no exposed debug ports.
3. Verify secrets management: no hardcoded credentials, strict file permissions, safe environment variable handling.
4. Propose concrete minimal diffs and verify with tests.`,
	},
	{
		Name:        "detection-rules-and-triage",
		Description: "Write or review Sigma/YARA/WAF detection rules and triage local application, auth, or access logs.",
		Source:      "builtin",
		Body: `# Detection Engineering & Log Triage Playbook
1. Identify the attacker behavior or anomaly pattern (MITRE ATT&CK technique, auth brute force, path traversal, SSRF, suspicious process spawn).
2. Draft precise, low-false-positive detection logic (Sigma YAML, YARA rule, WAF/rate-limit rule, or structured log query) with clear metadata and test cases.
3. When triaging logs, correlate timestamps, source IPs, user/session IDs, status codes, and root-cause code paths.`,
	},
}

func parseSkillMarkdown(fallbackName, source, raw string) agentSkill {
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	name := fallbackName
	desc := ""
	body := strings.TrimSpace(text)

	if strings.HasPrefix(text, "---\n") {
		if end := strings.Index(text[4:], "\n---"); end >= 0 {
			fm := text[4 : 4+end]
			body = strings.TrimSpace(text[4+end+4:])
			for _, line := range strings.Split(fm, "\n") {
				kv := strings.SplitN(line, ":", 2)
				if len(kv) != 2 {
					continue
				}
				k := strings.ToLower(strings.TrimSpace(kv[0]))
				v := strings.Trim(strings.TrimSpace(kv[1]), `"'`)
				switch k {
				case "name":
					if v != "" {
						name = v
					}
				case "description":
					if v != "" {
						desc = v
					}
				}
			}
		}
	}
	if desc == "" {
		for _, line := range strings.Split(body, "\n") {
			t := strings.TrimSpace(strings.TrimLeft(line, "#"))
			if t != "" {
				desc = t
				break
			}
		}
	}
	if len(desc) > 140 {
		desc = desc[:137] + "..."
	}
	return agentSkill{
		Name:        strings.ToLower(strings.TrimSpace(name)),
		Description: desc,
		Source:      source,
		Body:        body,
	}
}

func isValidSkillName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func discoverSkillsInDir(dir, source string, seen map[string]bool, out *[]agentSkill) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		if !strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
			continue
		}
		base := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil || len(raw) == 0 || len(raw) > 64*1024 {
			continue
		}
		sk := parseSkillMarkdown(base, source, string(raw))
		if !isValidSkillName(sk.Name) || seen[sk.Name] {
			continue
		}
		seen[sk.Name] = true
		*out = append(*out, sk)
	}
}

func discoverAgentSkills(workspaceRoot string) []agentSkill {
	seen := make(map[string]bool)
	var skills []agentSkill

	if strings.TrimSpace(workspaceRoot) != "" {
		if wsSkills, err := safeWorkspacePath(workspaceRoot, filepath.Join(".crypton", "skills")); err == nil {
			discoverSkillsInDir(wsSkills, "workspace", seen, &skills)
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		discoverSkillsInDir(filepath.Join(home, ".crypton", "skills"), "user", seen, &skills)
	}
	for _, b := range builtinAgentSkills {
		if !seen[b.Name] {
			seen[b.Name] = true
			skills = append(skills, b)
		}
	}
	sort.Slice(skills, func(i, j int) bool { return skills[i].Name < skills[j].Name })
	return skills
}

func skillCatalogHint(workspaceRoot string) string {
	skills := discoverAgentSkills(workspaceRoot)
	if len(skills) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("Available on-demand skills (call load_skill(name) only when the task matches):\n")
	for _, sk := range skills {
		fmt.Fprintf(&sb, "- %s (%s): %s\n", sk.Name, sk.Source, sk.Description)
	}
	return strings.TrimRight(sb.String(), "\n")
}

func loadAgentSkill(workspaceRoot, name string) (string, string) {
	clean := strings.ToLower(strings.TrimSpace(name))
	if !isValidSkillName(clean) {
		return fmt.Sprintf("Error: invalid skill name %q", name), "Invalid skill"
	}
	for _, sk := range discoverAgentSkills(workspaceRoot) {
		if sk.Name == clean {
			body := sk.Body
			if len(body) > 12000 {
				body = body[:12000] + "\n... [truncated]"
			}
			return fmt.Sprintf("[Skill: %s (%s)]\n%s", sk.Name, sk.Source, body), "Loaded " + sk.Name
		}
	}
	return fmt.Sprintf("Error: skill %q not found", clean), "Not found"
}

func (s *Server) handleAgentSkills(w http.ResponseWriter, r *http.Request) {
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
		"skills": discoverAgentSkills(ws),
	})
}
