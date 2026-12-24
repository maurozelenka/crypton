package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type securityScanRule struct {
	ID          string
	Category    string // secrets | injection | crypto | network | infra
	Title       string
	Severity    string // critical | high | medium | low
	CWE         string
	OWASP       string
	AttackRef   string
	Remediation string
	Extensions  []string // lowercase with dot, empty = all text files
	FileNames   []string // lowercase basename prefix/match (e.g. "dockerfile", ".github/workflows/")
	Pattern     *regexp.Regexp
	Redact      bool
}

type securityScanHit struct {
	RuleID      string `json:"ruleId"`
	Category    string `json:"category"`
	Title       string `json:"title"`
	Severity    string `json:"severity"`
	CWE         string `json:"cwe"`
	OWASP       string `json:"owasp"`
	AttackRef   string `json:"attackRef,omitempty"`
	File        string `json:"file"`
	Line        int    `json:"line"`
	Snippet     string `json:"snippet"`
	Remediation string `json:"remediation"`
}

type securityScanReport struct {
	Workspace    string            `json:"workspace"`
	Scope        string            `json:"scope"`
	FilesScanned int               `json:"filesScanned"`
	DurationMs   int64             `json:"durationMs"`
	Counts       map[string]int    `json:"counts"`
	Hits         []securityScanHit `json:"hits"`
	Truncated    bool              `json:"truncated"`
}

var placeholderIndicators = []string{
	"example", "dummy", "changeme", "placeholder", "your_api_key", "your-api-key",
	"xxxx", "test_key", "fake", "sample", "replace_me", "<token>", "<secret>", "00000000",
}

var builtinSecurityRules = []securityScanRule{
	// --- SECRETS & CREDENTIALS (CWE-798) ---
	{
		ID:          "SEC-AWS-KEY",
		Category:    "secrets",
		Title:       "Hardcoded AWS Access Key ID",
		Severity:    "critical",
		CWE:         "CWE-798",
		OWASP:       "A07:2021",
		AttackRef:   "T1552.001",
		Remediation: "Revoke the key in IAM immediately and load credentials from environment variables or a secret manager.",
		Pattern:     regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`),
		Redact:      true,
	},
	{
		ID:          "SEC-GH-TOKEN",
		Category:    "secrets",
		Title:       "Hardcoded GitHub Personal Access Token",
		Severity:    "critical",
		CWE:         "CWE-798",
		OWASP:       "A07:2021",
		AttackRef:   "T1552.001",
		Remediation: "Revoke the token in GitHub Settings and inject it via CI secrets or local env variables.",
		Pattern:     regexp.MustCompile(`\b(?:ghp_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,}|gho_[A-Za-z0-9]{30,})\b`),
		Redact:      true,
	},
	{
		ID:          "SEC-PEM-KEY",
		Category:    "secrets",
		Title:       "Private Cryptographic Key Committed in Repository",
		Severity:    "critical",
		CWE:         "CWE-321",
		OWASP:       "A02:2021",
		AttackRef:   "T1552.004",
		Remediation: "Remove the private key from source control, rotate the keypair/certificate, and store keys outside the repo.",
		Pattern:     regexp.MustCompile(`-----BEGIN (?:RSA |EC |DSA |OPENSSH |PGP )?PRIVATE KEY-----`),
		Redact:      true,
	},
	{
		ID:          "SEC-OPENAI-ANTHROPIC",
		Category:    "secrets",
		Title:       "Hardcoded LLM / Cloud API Secret Key",
		Severity:    "critical",
		CWE:         "CWE-798",
		OWASP:       "A07:2021",
		AttackRef:   "T1552.001",
		Remediation: "Rotate the exposed API key and read it at runtime from environment variables or OS credential storage.",
		Pattern:     regexp.MustCompile(`\b(?:sk-(?:proj-|ant-api\d+-)?[A-Za-z0-9_-]{24,}|AIza[0-9A-Za-z_-]{35}|xox[baprs]-[0-9A-Za-z-]{20,}|sk_live_[0-9A-Za-z]{20,})\b`),
		Redact:      true,
	},
	{
		ID:          "SEC-DB-DSN",
		Category:    "secrets",
		Title:       "Database Connection String with Embedded Password",
		Severity:    "high",
		CWE:         "CWE-798",
		OWASP:       "A07:2021",
		AttackRef:   "T1552.001",
		Remediation: "Move database credentials to environment variables or secret mounts instead of literal URIs.",
		Pattern:     regexp.MustCompile(`(?i)\b(?:postgres(?:ql)?|mysql|mongodb(?:\+srv)?|redis|amqp)://[^:\s"'/]+:[^@\s"'/]{4,}@[^\s"'/]+`),
		Redact:      true,
	},
	// --- INJECTION & CODE EXECUTION ---
	{
		ID:          "INJ-JS-EVAL",
		Category:    "injection",
		Title:       "Dynamic Code Execution via eval() or new Function()",
		Severity:    "high",
		CWE:         "CWE-94",
		OWASP:       "A03:2021",
		AttackRef:   "T1059.007",
		Remediation: "Eliminate eval/new Function; use JSON.parse, explicit dispatch maps, or a safe parser.",
		Extensions:  []string{".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs"},
		Pattern:     regexp.MustCompile(`\b(?:eval\s*\(|new\s+Function\s*\()`),
	},
	{
		ID:          "INJ-DOM-XSS",
		Category:    "injection",
		Title:       "Unsafe HTML Injection Sink (dangerouslySetInnerHTML / innerHTML)",
		Severity:    "high",
		CWE:         "CWE-79",
		OWASP:       "A03:2021",
		AttackRef:   "T1189",
		Remediation: "Render text nodes via framework escaping or sanitize HTML strictly with DOMPurify before insertion.",
		Extensions:  []string{".js", ".jsx", ".ts", ".tsx", ".vue", ".svelte", ".html"},
		Pattern:     regexp.MustCompile(`dangerouslySetInnerHTML|\.\s*(?:innerHTML|outerHTML)\s*=|document\.write\s*\(`),
	},
	{
		ID:          "INJ-PY-SHELL",
		Category:    "injection",
		Title:       "Python Subprocess Executed with shell=True or os.system",
		Severity:    "high",
		CWE:         "CWE-78",
		OWASP:       "A03:2021",
		AttackRef:   "T1059",
		Remediation: "Pass commands as argument arrays with shell=False and validate all user-supplied arguments.",
		Extensions:  []string{".py"},
		Pattern:     regexp.MustCompile(`subprocess\.[A-Za-z_]+\([^)]*shell\s*=\s*True|\bos\.system\s*\(`),
	},
	{
		ID:          "INJ-PY-DESER",
		Category:    "injection",
		Title:       "Unsafe Python Deserialization (pickle / unsafe yaml.load)",
		Severity:    "critical",
		CWE:         "CWE-502",
		OWASP:       "A08:2021",
		AttackRef:   "T1059.006",
		Remediation: "Use JSON or yaml.safe_load() instead of pickle.loads() or yaml.load() on untrusted input.",
		Extensions:  []string{".py"},
		Pattern:     regexp.MustCompile(`\bpickle\.loads?\s*\(|\byaml\.load\s*\([^)]*\)`),
	},
	{
		ID:          "INJ-SQL-FMT",
		Category:    "injection",
		Title:       "Potential SQL Injection via Formatted Query String",
		Severity:    "high",
		CWE:         "CWE-89",
		OWASP:       "A03:2021",
		AttackRef:   "T1190",
		Remediation: "Use parameterized prepared statements (? / $1 placeholders) instead of string formatting or concatenation.",
		Extensions:  []string{".go", ".py", ".js", ".ts", ".java", ".php", ".rb"},
		Pattern:     regexp.MustCompile(`(?i)(?:fmt\.Sprintf|execute|query|raw)\s*\(\s*[f"'\x60][^"'\x60]*\b(?:SELECT|INSERT\s+INTO|UPDATE\s+\w+\s+SET|DELETE\s+FROM)\b[^"'\x60]*(?:%s|\$\{|\{\s*\w|\+\s*\w)`),
	},
	{
		ID:          "INJ-GO-HTML",
		Category:    "injection",
		Title:       "Unescaped Go html/template Bypass (template.HTML / template.JS)",
		Severity:    "medium",
		CWE:         "CWE-79",
		OWASP:       "A03:2021",
		Remediation: "Avoid wrapping untrusted input in template.HTML/template.JS; sanitize or let html/template auto-escape.",
		Extensions:  []string{".go"},
		Pattern:     regexp.MustCompile(`\btemplate\.(?:HTML|JS|URL|HTMLAttr)\s*\(`),
	},
	{
		ID:          "INJ-NODE-EXEC",
		Category:    "injection",
		Title:       "Shell Command Execution via child_process exec/execSync",
		Severity:    "high",
		CWE:         "CWE-78",
		OWASP:       "A03:2021",
		AttackRef:   "T1059",
		Remediation: "Prefer execFile / spawn with an explicit argument array and shell: false.",
		Extensions:  []string{".js", ".ts", ".mjs", ".cjs"},
		Pattern:     regexp.MustCompile(`\bchild_process\b[^\n]*\bexec(?:Sync)?\s*\(|\bexec(?:Sync)?\s*\(\s*` + "`" + `[^` + "`" + `]*\$\{`),
	},
	// --- CRYPTO & TLS HYGIENE ---
	{
		ID:          "CRY-TLS-SKIP",
		Category:    "crypto",
		Title:       "TLS Certificate Verification Disabled",
		Severity:    "high",
		CWE:         "CWE-295",
		OWASP:       "A02:2021",
		AttackRef:   "T1557",
		Remediation: "Keep TLS certificate validation enabled; configure a trusted custom CA bundle for internal labs instead of disabling verification.",
		Extensions:  []string{".go", ".js", ".ts", ".py", ".java", ".yaml", ".yml", ".json"},
		Pattern:     regexp.MustCompile(`InsecureSkipVerify\s*:\s*true|rejectUnauthorized\s*:\s*false|NODE_TLS_REJECT_UNAUTHORIZED\s*=\s*["']?0|verify\s*=\s*False`),
	},
	{
		ID:          "CRY-WEAK-HASH",
		Category:    "crypto",
		Title:       "Weak Legacy Hash Function (MD5 / SHA-1)",
		Severity:    "medium",
		CWE:         "CWE-327",
		OWASP:       "A02:2021",
		Remediation: "Use SHA-256/SHA-512 for integrity checks and Argon2id, bcrypt, or scrypt for password hashing.",
		Extensions:  []string{".go", ".py", ".js", ".ts", ".java", ".php"},
		Pattern:     regexp.MustCompile(`\b(?:md5\.New|md5\.Sum|sha1\.New|hashlib\.md5|hashlib\.sha1|createHash\s*\(\s*['"](?:md5|sha1)['"]\s*\))`),
	},
	// --- NETWORK & ACCESS CONTROL ---
	{
		ID:          "NET-CORS-STAR",
		Category:    "network",
		Title:       "Permissive Wildcard CORS Header",
		Severity:    "medium",
		CWE:         "CWE-942",
		OWASP:       "A05:2021",
		Remediation: "Restrict Access-Control-Allow-Origin to an explicit allowlist of trusted origins.",
		Extensions:  []string{".go", ".js", ".ts", ".py", ".java", ".nginx", ".conf", ".yaml", ".yml"},
		Pattern:     regexp.MustCompile(`Access-Control-Allow-Origin["']?\s*[:,]\s*["']\*["']`),
	},
	{
		ID:          "NET-COOKIE-INSECURE",
		Category:    "network",
		Title:       "Session Cookie Missing HttpOnly or Secure Flag",
		Severity:    "medium",
		CWE:         "CWE-614",
		OWASP:       "A05:2021",
		Remediation: "Set HttpOnly: true, Secure: true, and SameSite=Lax/Strict on authentication and session cookies.",
		Extensions:  []string{".go", ".js", ".ts", ".py"},
		Pattern:     regexp.MustCompile(`(?:HttpOnly|httpOnly|Secure|secure)\s*:\s*false`),
	},
	// --- INFRA, CONTAINERS & CI/CD SUPPLY CHAIN ---
	{
		ID:          "INF-DOCKER-PRIV",
		Category:    "infra",
		Title:       "Privileged Container or Docker Socket Mount",
		Severity:    "critical",
		CWE:         "CWE-250",
		OWASP:       "A05:2021",
		AttackRef:   "T1611",
		Remediation: "Remove privileged: true and /var/run/docker.sock mounts; grant only minimal Linux capabilities.",
		FileNames:   []string{"dockerfile", "docker-compose", "compose.y", ".yml", ".yaml"},
		Pattern:     regexp.MustCompile(`privileged\s*:\s*true|--privileged|/var/run/docker\.sock`),
	},
	{
		ID:          "INF-DOCKER-ROOT",
		Category:    "infra",
		Title:       "Container Configured to Run as Root User",
		Severity:    "medium",
		CWE:         "CWE-250",
		OWASP:       "A05:2021",
		Remediation: "Create and switch to a non-root user (USER appuser) inside the Dockerfile.",
		FileNames:   []string{"dockerfile"},
		Pattern:     regexp.MustCompile(`(?i)^\s*USER\s+(?:root|0)\b`),
	},
	{
		ID:          "INF-PIPE-SHELL",
		Category:    "infra",
		Title:       "Remote Script Piped Directly into Shell (curl/wget | sh)",
		Severity:    "high",
		CWE:         "CWE-829",
		OWASP:       "A08:2021",
		AttackRef:   "T1105",
		Remediation: "Download pinned release artifacts, verify SHA-256 checksums or signatures, and inspect before execution.",
		Extensions:  []string{".sh", ".bash", ".yml", ".yaml", ".ps1", ""},
		Pattern:     regexp.MustCompile(`(?i)(?:curl|wget)\s+[^\n|]{4,}\|\s*(?:sudo\s+)?(?:ba)?sh\b`),
	},
	{
		ID:          "INF-GHA-PERMS",
		Category:    "infra",
		Title:       "Overly Broad GitHub Actions Token Permissions or pull_request_target",
		Severity:    "high",
		CWE:         "CWE-269",
		OWASP:       "A05:2021",
		Remediation: "Scope GITHUB_TOKEN permissions to minimal read-only scopes and avoid checking out untrusted PR code under pull_request_target.",
		FileNames:   []string{".github/workflows/"},
		Pattern:     regexp.MustCompile(`permissions\s*:\s*write-all|\bpull_request_target\b`),
	},
}

func ruleAppliesToFile(rule securityScanRule, relSlash string) bool {
	lower := strings.ToLower(relSlash)
	base := strings.ToLower(filepath.Base(relSlash))
	if len(rule.FileNames) > 0 {
		matched := false
		for _, fn := range rule.FileNames {
			if strings.Contains(lower, fn) || strings.HasPrefix(base, fn) || strings.HasSuffix(base, fn) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if len(rule.Extensions) > 0 {
		ext := strings.ToLower(filepath.Ext(base))
		matched := false
		for _, want := range rule.Extensions {
			if ext == want {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func looksLikePlaceholderSecret(line string) bool {
	lower := strings.ToLower(line)
	for _, p := range placeholderIndicators {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return false
}

func redactSecretSnippet(line string, re *regexp.Regexp) string {
	masked := re.ReplaceAllStringFunc(line, func(m string) string {
		if len(m) <= 10 {
			return "****REDACTED****"
		}
		return m[:4] + "****" + m[len(m)-4:]
	})
	masked = strings.TrimSpace(masked)
	if len(masked) > 180 {
		masked = masked[:177] + "..."
	}
	return masked
}

func runSecurityScan(ctx context.Context, workspaceRoot, scope, subdir string, maxHits int) (securityScanReport, error) {
	start := time.Now()
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "" {
		scope = "all"
	}
	if maxHits <= 0 || maxHits > 200 {
		maxHits = 100
	}
	root := strings.TrimSpace(workspaceRoot)
	if root == "" {
		return securityScanReport{}, fmt.Errorf("no workspace selected")
	}
	scanRoot := root
	if strings.TrimSpace(subdir) != "" {
		var err error
		scanRoot, err = safeWorkspacePath(root, subdir)
		if err != nil {
			return securityScanReport{}, err
		}
	}

	allRules, _, _ := loadEffectiveSecurityRules(root)
	rules := make([]securityScanRule, 0, len(allRules))
	for _, r := range allRules {
		if scope == "all" || r.Category == scope {
			rules = append(rules, r)
		}
	}
	if len(rules) == 0 {
		return securityScanReport{}, fmt.Errorf("unknown scan scope %q (valid: all, secrets, injection, crypto, network, infra, custom)", scope)
	}

	var files []string
	_ = filepath.WalkDir(scanRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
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
			if p != scanRoot && (skipDirs[name] || name == "coverage" || name == ".idea" || name == ".vscode") {
				return filepath.SkipDir
			}
			return nil
		}
		if len(files) >= 2500 {
			return filepath.SkipAll
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		lower := strings.ToLower(relSlash)
		// Skip compiled assets, lockfiles, and test fixtures that generate noisy secret patterns.
		if strings.HasSuffix(lower, ".min.js") || strings.HasSuffix(lower, ".map") ||
			strings.HasSuffix(lower, "-lock.json") || strings.HasSuffix(lower, ".lock") ||
			strings.HasSuffix(lower, ".svg") || strings.HasSuffix(lower, ".png") ||
			strings.HasSuffix(lower, ".jpg") || strings.HasSuffix(lower, ".woff2") ||
			strings.HasSuffix(lower, ".exe") || strings.HasSuffix(lower, ".gguf") {
			return nil
		}
		if info, serr := d.Info(); serr == nil && info.Size() > 512*1024 {
			return nil
		}
		files = append(files, relSlash)
		return nil
	})

	workers := runtime.NumCPU()
	if workers < 2 {
		workers = 2
	}
	if workers > 8 {
		workers = 8
	}
	jobs := make(chan string, len(files))
	for _, f := range files {
		jobs <- f
	}
	close(jobs)

	var mu sync.Mutex
	var hits []securityScanHit
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for rel := range jobs {
				if ctx.Err() != nil {
					return
				}
				// Skip scanner rule definitions themselves so scanning Crypton doesn't flag its own regexes.
				if strings.HasSuffix(strings.ToLower(rel), "agent_scanner.go") || strings.HasSuffix(strings.ToLower(rel), "agent_scanner_test.go") {
					continue
				}
				var applicable []securityScanRule
				for _, r := range rules {
					if ruleAppliesToFile(r, rel) {
						applicable = append(applicable, r)
					}
				}
				if len(applicable) == 0 {
					continue
				}
				abs := filepath.Join(root, filepath.FromSlash(rel))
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
				isTestFile := strings.Contains(strings.ToLower(rel), "_test.") || strings.Contains(strings.ToLower(rel), ".test.") || strings.Contains(strings.ToLower(rel), ".spec.")
				scanner := bufio.NewScanner(f)
				scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
				lineNo := 0
				var localHits []securityScanHit
				for scanner.Scan() {
					lineNo++
					line := scanner.Text()
					if len(line) > 2000 {
						continue
					}
					for _, rule := range applicable {
						if !rule.Pattern.MatchString(line) {
							continue
						}
						// Avoid flagging obvious dummy keys in tests or documentation.
						if rule.Redact && (looksLikePlaceholderSecret(line) || isTestFile) {
							continue
						}
						// Skip yaml.load when SafeLoader/CSafeLoader is explicitly passed.
						if rule.ID == "INJ-PY-DESER" && (strings.Contains(line, "SafeLoader") || strings.Contains(line, "CSafeLoader")) {
							continue
						}
						snippet := strings.TrimSpace(line)
						if rule.Redact {
							snippet = redactSecretSnippet(line, rule.Pattern)
						} else if len(snippet) > 180 {
							snippet = snippet[:177] + "..."
						}
						localHits = append(localHits, securityScanHit{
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
					}
				}
				f.Close()
				if len(localHits) > 0 {
					mu.Lock()
					hits = append(hits, localHits...)
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()

	sort.Slice(hits, func(i, j int) bool {
		ri, rj := severityRank(hits[i].Severity), severityRank(hits[j].Severity)
		if ri != rj {
			return ri < rj
		}
		if hits[i].File != hits[j].File {
			return hits[i].File < hits[j].File
		}
		return hits[i].Line < hits[j].Line
	})

	counts := map[string]int{"critical": 0, "high": 0, "medium": 0, "low": 0}
	for _, h := range hits {
		counts[h.Severity]++
	}
	truncated := false
	if len(hits) > maxHits {
		hits = hits[:maxHits]
		truncated = true
	}

	return securityScanReport{
		Workspace:    root,
		Scope:        scope,
		FilesScanned: len(files),
		DurationMs:   time.Since(start).Milliseconds(),
		Counts:       counts,
		Hits:         hits,
		Truncated:    truncated,
	}, nil
}

func importScanHitsAsFindings(workspace string, hits []securityScanHit, limit int) int {
	if limit <= 0 || limit > 40 {
		limit = 25
	}
	existing := defaultFindings.list(workspace)
	seen := make(map[string]bool, len(existing))
	for _, f := range existing {
		seen[f.File+"|"+f.Lines+"|"+f.CWE] = true
	}
	added := 0
	for _, h := range hits {
		if added >= limit {
			break
		}
		lineStr := strconv.Itoa(h.Line)
		key := h.File + "|" + lineStr + "|" + h.CWE
		if seen[key] {
			continue
		}
		seen[key] = true
		_, err := defaultFindings.add(securityFinding{
			Workspace:   workspace,
			Title:       h.Title,
			Severity:    h.Severity,
			CWE:         h.CWE,
			OWASP:       h.OWASP,
			File:        h.File,
			Lines:       lineStr,
			Evidence:    fmt.Sprintf("[%s] %s", h.RuleID, h.Snippet),
			Remediation: h.Remediation,
			Status:      "open",
		})
		if err == nil {
			added++
		}
	}
	return added
}

func formatSecurityScanReportText(rep securityScanReport, autoRecorded int) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Static Security Scan (%s): scanned %d files in %dms.\n", rep.Scope, rep.FilesScanned, rep.DurationMs)
	fmt.Fprintf(&sb, "Summary: Critical=%d | High=%d | Medium=%d | Low=%d (Total hits=%d)\n",
		rep.Counts["critical"], rep.Counts["high"], rep.Counts["medium"], rep.Counts["low"], len(rep.Hits))
	if autoRecorded > 0 {
		fmt.Fprintf(&sb, "Auto-recorded %d new deduplicated finding(s) into the findings ledger.\n", autoRecorded)
	}
	if len(rep.Hits) == 0 {
		sb.WriteString("No static rule hits detected in scanned files.")
		return sb.String()
	}
	sb.WriteString("\nFindings (verify exact source lines with read_file before reporting or patching):\n")
	for _, h := range rep.Hits {
		fmt.Fprintf(&sb, "- [%s] %s (%s / %s) @ %s:%d\n  Match: %s\n  Fix: %s\n",
			strings.ToUpper(h.Severity), h.Title, h.CWE, h.OWASP, h.File, h.Line, h.Snippet, h.Remediation)
	}
	if rep.Truncated {
		sb.WriteString("... [results capped; pass subdir or narrower scope to inspect further]")
	}
	return strings.TrimRight(sb.String(), "\n")
}

func sarifLevel(severity string) string {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "critical", "high":
		return "error"
	case "medium":
		return "warning"
	default:
		return "note"
	}
}

func parseStartLine(lines string) int {
	clean := strings.TrimSpace(lines)
	if clean == "" {
		return 1
	}
	if idx := strings.IndexAny(clean, "-–, "); idx > 0 {
		clean = clean[:idx]
	}
	n, err := strconv.Atoi(clean)
	if err != nil || n < 1 {
		return 1
	}
	return n
}

// renderSARIF210 renders recorded findings into an industry-standard SARIF 2.1.0 document
// compatible with GitHub Code Scanning, VS Code SARIF Viewer, and DefectDojo.
func renderSARIF210(workspace string, findings []securityFinding) map[string]any {
	rulesMap := map[string]map[string]any{}
	results := make([]map[string]any, 0, len(findings))

	for _, f := range findings {
		ruleID := strings.TrimSpace(f.CWE)
		if ruleID == "" {
			ruleID = f.ID
		}
		if _, ok := rulesMap[ruleID]; !ok {
			tags := []string{"security"}
			if f.CWE != "" {
				tags = append(tags, f.CWE)
			}
			if f.OWASP != "" {
				tags = append(tags, f.OWASP)
			}
			rulesMap[ruleID] = map[string]any{
				"id":   ruleID,
				"name": f.Title,
				"shortDescription": map[string]any{
					"text": f.Title,
				},
				"help": map[string]any{
					"text": f.Remediation,
				},
				"properties": map[string]any{
					"tags":              tags,
					"security-severity": severityToCVSSApprox(f.Severity),
				},
			}
		}
		locURI := f.File
		if locURI == "" {
			locURI = "workspace"
		}
		msg := f.Title
		if f.Evidence != "" {
			msg += " — " + f.Evidence
		}
		results = append(results, map[string]any{
			"ruleId": ruleID,
			"level":  sarifLevel(f.Severity),
			"message": map[string]any{
				"text": msg,
			},
			"locations": []map[string]any{
				{
					"physicalLocation": map[string]any{
						"artifactLocation": map[string]any{
							"uri": locURI,
						},
						"region": map[string]any{
							"startLine": parseStartLine(f.Lines),
						},
					},
				},
			},
			"properties": map[string]any{
				"findingId":   f.ID,
				"severity":    f.Severity,
				"status":      f.Status,
				"owasp":       f.OWASP,
				"remediation": f.Remediation,
			},
		})
	}

	rulesList := make([]map[string]any, 0, len(rulesMap))
	for _, r := range rulesMap {
		rulesList = append(rulesList, r)
	}
	sort.Slice(rulesList, func(i, j int) bool {
		return fmt.Sprint(rulesList[i]["id"]) < fmt.Sprint(rulesList[j]["id"])
	})

	return map[string]any{
		"$schema": "https://json.schemastore.org/sarif-2.1.0.json",
		"version": "2.1.0",
		"runs": []map[string]any{
			{
				"tool": map[string]any{
					"driver": map[string]any{
						"name":           "Crypton Cybersecurity AI",
						"informationUri": "https://github.com/maurozelenka/crypton",
						"version":        appVersion,
						"rules":          rulesList,
					},
				},
				"properties": map[string]any{
					"workspace": workspace,
					"generated": time.Now().UTC().Format(time.RFC3339),
				},
				"results": results,
			},
		},
	}
}

func severityToCVSSApprox(sev string) string {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case "critical":
		return "9.5"
	case "high":
		return "7.8"
	case "medium":
		return "5.5"
	case "low":
		return "3.1"
	default:
		return "1.0"
	}
}

func (s *Server) handleAgentScan(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	var workspace, scope, subdir string
	var autoRecord bool
	switch r.Method {
	case http.MethodGet:
		workspace = strings.TrimSpace(r.URL.Query().Get("workspace"))
		scope = strings.TrimSpace(r.URL.Query().Get("scope"))
		subdir = strings.TrimSpace(r.URL.Query().Get("subdir"))
		autoRecord = r.URL.Query().Get("autoRecord") == "1" || strings.EqualFold(r.URL.Query().Get("autoRecord"), "true")
	case http.MethodPost:
		var body struct {
			Workspace  string `json:"workspace"`
			Scope      string `json:"scope"`
			Subdir     string `json:"subdir"`
			AutoRecord bool   `json:"autoRecord"`
		}
		if err := readJSONBody(r, &body); err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid scan request"})
			return
		}
		workspace = strings.TrimSpace(body.Workspace)
		scope = strings.TrimSpace(body.Scope)
		subdir = strings.TrimSpace(body.Subdir)
		autoRecord = body.AutoRecord
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	if workspace == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	rep, err := runSecurityScan(ctx, workspace, scope, subdir, 120)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	recorded := 0
	if autoRecord {
		recorded = importScanHitsAsFindings(workspace, rep.Hits, 30)
	}
	recordScanHistory(ctx, rep)
	sendJSON(w, http.StatusOK, map[string]any{
		"report":       rep,
		"autoRecorded": recorded,
	})
}
