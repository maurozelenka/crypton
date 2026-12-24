package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
)

type dfirAlert struct {
	Category  string `json:"category"`
	AttackRef string `json:"attackRef"`
	Severity  string `json:"severity"`
	Count     int    `json:"count"`
	Examples  []int  `json:"exampleLines"`
	Sample    string `json:"sample"`
}

type dfirIPStat struct {
	IP        string `json:"ip"`
	Defanged  string `json:"defanged"`
	Public    bool   `json:"public"`
	Hits      int    `json:"hits"`
	ErrorHits int    `json:"errorHits"`
}

type dfirTriageReport struct {
	Source         string         `json:"source"`
	LinesAnalyzed  int            `json:"linesAnalyzed"`
	FirstTimestamp string         `json:"firstTimestamp,omitempty"`
	LastTimestamp  string         `json:"lastTimestamp,omitempty"`
	StatusCounts   map[string]int `json:"statusCounts"`
	TopIPs         []dfirIPStat   `json:"topIps"`
	DefangedURLs   []string       `json:"defangedUrls,omitempty"`
	Hashes         []string       `json:"hashes,omitempty"`
	CVEs           []string       `json:"cves,omitempty"`
	Alerts         []dfirAlert    `json:"alerts"`
}

var (
	reDFIRTimestamp = regexp.MustCompile(`\b(?:\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?|\d{2}/[A-Z][a-z]{2}/\d{4}:\d{2}:\d{2}:\d{2}\s*[+-]\d{4}|[A-Z][a-z]{2}\s+\d{1,2}\s+\d{2}:\d{2}:\d{2})\b`)
	reDFIRIPv4      = regexp.MustCompile(`\b(?:(?:25[0-5]|2[0-4]\d|1?\d?\d)\.){3}(?:25[0-5]|2[0-4]\d|1?\d?\d)\b`)
	reDFIRURL       = regexp.MustCompile(`https?://[^\s"'<>()]{4,200}`)
	reDFIRHash      = regexp.MustCompile(`\b(?:[a-fA-F0-9]{64}|[a-fA-F0-9]{40}|[a-fA-F0-9]{32})\b`)
	reDFIRCVE       = regexp.MustCompile(`(?i)\bCVE-\d{4}-\d{4,7}\b`)
	reDFIRHTTPStat  = regexp.MustCompile(`(?:"\s+|\bstatus[=:\s]+)(2\d{2}|3\d{2}|4\d{2}|5\d{2})\b`)
)

type dfirSignature struct {
	Category  string
	AttackRef string
	Severity  string
	Pattern   *regexp.Regexp
}

var builtinDFIRSignatures = []dfirSignature{
	{
		Category:  "Path Traversal / LFI Probe",
		AttackRef: "T1190",
		Severity:  "high",
		Pattern:   regexp.MustCompile(`(?i)(?:\.\./|\.\.\\|%2e%2e%2f|%2e%2e/|/etc/passwd|/etc/shadow|win\.ini|boot\.ini)`),
	},
	{
		Category:  "SQL Injection Probe",
		AttackRef: "T1190",
		Severity:  "high",
		Pattern:   regexp.MustCompile(`(?i)(?:union\s+(?:all\s+)?select|'\s*or\s+['"]?1['"]?\s*=\s*['"]?1|information_schema|waitfor\s+delay|pg_sleep|sleep\s*\(\s*\d+\s*\))`),
	},
	{
		Category:  "Authentication Failure / Brute-Force Signal",
		AttackRef: "T1110",
		Severity:  "medium",
		Pattern:   regexp.MustCompile(`(?i)(?:failed password|invalid user|authentication fail|login fail|unauthorized|bad credentials|status[=:\s]+401\b|"\s+401\s)`),
	},
	{
		Category:  "SSRF / Cloud Metadata Probe",
		AttackRef: "T1552.005",
		Severity:  "critical",
		Pattern:   regexp.MustCompile(`(?i)(?:169\.254\.169\.254|metadata\.google\.internal|100\.100\.100\.200|latest/meta-data)`),
	},
	{
		Category:  "Suspicious Command / LOLBin Execution",
		AttackRef: "T1059",
		Severity:  "critical",
		Pattern:   regexp.MustCompile(`(?i)(?:powershell(?:\.exe)?\s+[^\n]*(?:-enc|-encodedcommand|-w\s+hidden)|certutil\s+[^\n]*-urlcache|\bmshta\s+http|bash\s+-i\s+>&|/dev/tcp/|\bnc\s+[^\n]*-e\s)`),
	},
	{
		Category:  "Automated Scanner / Sensitive File Recon",
		AttackRef: "T1595",
		Severity:  "medium",
		Pattern:   regexp.MustCompile(`(?i)(?:sqlmap|nikto|masscan|gobuster|dirbuster|wpscan|hydra|nuclei|/\.env\b|/\.git/config|/phpmyadmin|/wp-login\.php)`),
	},
	{
		Category:  "Cross-Site Scripting (XSS) Probe",
		AttackRef: "T1189",
		Severity:  "medium",
		Pattern:   regexp.MustCompile(`(?i)(?:<script\b|%3cscript|javascript:|onerror\s*=|onload\s*=)`),
	},
}

func defangIOC(s string) string {
	out := strings.ReplaceAll(s, "https://", "hxxps[://]")
	out = strings.ReplaceAll(out, "http://", "hxxp[://]")
	out = strings.ReplaceAll(out, ".", "[.]")
	return out
}

func isPublicIPv4(ipStr string) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	return !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() && !ip.IsUnspecified()
}

func analyzeLogsReader(source string, r io.Reader, maxLines int) dfirTriageReport {
	if maxLines <= 0 || maxLines > 20000 {
		maxLines = 10000
	}
	rep := dfirTriageReport{
		Source:       source,
		StatusCounts: map[string]int{"2xx": 0, "3xx": 0, "4xx": 0, "5xx": 0},
	}
	ipMap := map[string]*dfirIPStat{}
	urlSet := map[string]bool{}
	hashSet := map[string]bool{}
	cveSet := map[string]bool{}
	alertMap := map[string]*dfirAlert{}

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
	lineNo := 0
	for sc.Scan() && lineNo < maxLines {
		lineNo++
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		if ts := reDFIRTimestamp.FindString(line); ts != "" {
			if rep.FirstTimestamp == "" {
				rep.FirstTimestamp = ts
			}
			rep.LastTimestamp = ts
		}
		isErrLine := false
		if m := reDFIRHTTPStat.FindStringSubmatch(line); len(m) == 2 {
			bucket := m[1][:1] + "xx"
			rep.StatusCounts[bucket]++
			if m[1][0] == '4' || m[1][0] == '5' {
				isErrLine = true
			}
		} else if strings.Contains(strings.ToLower(line), "fail") || strings.Contains(strings.ToLower(line), "error") || strings.Contains(strings.ToLower(line), "denied") {
			isErrLine = true
		}

		for _, ip := range reDFIRIPv4.FindAllString(line, 4) {
			st, ok := ipMap[ip]
			if !ok {
				st = &dfirIPStat{IP: ip, Defanged: defangIOC(ip), Public: isPublicIPv4(ip)}
				ipMap[ip] = st
			}
			st.Hits++
			if isErrLine {
				st.ErrorHits++
			}
		}
		for _, u := range reDFIRURL.FindAllString(line, 3) {
			if len(urlSet) < 40 {
				urlSet[defangIOC(u)] = true
			}
		}
		for _, h := range reDFIRHash.FindAllString(line, 3) {
			if len(hashSet) < 40 {
				hashSet[strings.ToLower(h)] = true
			}
		}
		for _, cve := range reDFIRCVE.FindAllString(line, 4) {
			cveSet[strings.ToUpper(cve)] = true
		}

		for _, sig := range builtinDFIRSignatures {
			if !sig.Pattern.MatchString(line) {
				continue
			}
			a, ok := alertMap[sig.Category]
			if !ok {
				sample := strings.TrimSpace(line)
				if len(sample) > 160 {
					sample = sample[:157] + "..."
				}
				a = &dfirAlert{
					Category:  sig.Category,
					AttackRef: sig.AttackRef,
					Severity:  sig.Severity,
					Sample:    defangIOC(sample),
				}
				alertMap[sig.Category] = a
			}
			a.Count++
			if len(a.Examples) < 5 {
				a.Examples = append(a.Examples, lineNo)
			}
		}
	}
	rep.LinesAnalyzed = lineNo

	for _, st := range ipMap {
		rep.TopIPs = append(rep.TopIPs, *st)
	}
	sort.Slice(rep.TopIPs, func(i, j int) bool {
		if rep.TopIPs[i].ErrorHits != rep.TopIPs[j].ErrorHits {
			return rep.TopIPs[i].ErrorHits > rep.TopIPs[j].ErrorHits
		}
		return rep.TopIPs[i].Hits > rep.TopIPs[j].Hits
	})
	if len(rep.TopIPs) > 15 {
		rep.TopIPs = rep.TopIPs[:15]
	}

	for u := range urlSet {
		rep.DefangedURLs = append(rep.DefangedURLs, u)
	}
	sort.Strings(rep.DefangedURLs)
	for h := range hashSet {
		rep.Hashes = append(rep.Hashes, h)
	}
	sort.Strings(rep.Hashes)
	for c := range cveSet {
		rep.CVEs = append(rep.CVEs, c)
	}
	sort.Strings(rep.CVEs)

	for _, a := range alertMap {
		rep.Alerts = append(rep.Alerts, *a)
	}
	sort.Slice(rep.Alerts, func(i, j int) bool {
		ri, rj := severityRank(rep.Alerts[i].Severity), severityRank(rep.Alerts[j].Severity)
		if ri != rj {
			return ri < rj
		}
		return rep.Alerts[i].Count > rep.Alerts[j].Count
	})
	return rep
}

func formatDFIRTriageText(rep dfirTriageReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "DFIR Log Triage (%s): analyzed %d line(s).\n", rep.Source, rep.LinesAnalyzed)
	if rep.FirstTimestamp != "" {
		fmt.Fprintf(&sb, "Time window: %s -> %s\n", rep.FirstTimestamp, rep.LastTimestamp)
	}
	fmt.Fprintf(&sb, "HTTP status buckets: 2xx=%d | 3xx=%d | 4xx=%d | 5xx=%d\n",
		rep.StatusCounts["2xx"], rep.StatusCounts["3xx"], rep.StatusCounts["4xx"], rep.StatusCounts["5xx"])

	if len(rep.Alerts) > 0 {
		sb.WriteString("\nDetected Threat Signals (MITRE ATT&CK):\n")
		for _, a := range rep.Alerts {
			fmt.Fprintf(&sb, "- [%s] %s (%s): %d match(es), lines %v\n  Sample: %s\n",
				strings.ToUpper(a.Severity), a.Category, a.AttackRef, a.Count, a.Examples, a.Sample)
		}
	} else {
		sb.WriteString("\nNo built-in threat signatures triggered.\n")
	}

	if len(rep.TopIPs) > 0 {
		sb.WriteString("\nTop Source IPs (defanged):\n")
		for _, ip := range rep.TopIPs[:min(len(rep.TopIPs), 10)] {
			scope := "private/local"
			if ip.Public {
				scope = "public"
			}
			fmt.Fprintf(&sb, "- %s (%s): %d hits (%d errors)\n", ip.Defanged, scope, ip.Hits, ip.ErrorHits)
		}
	}
	if len(rep.CVEs) > 0 {
		fmt.Fprintf(&sb, "\nReferenced CVEs: %s\n", strings.Join(rep.CVEs, ", "))
	}
	if len(rep.DefangedURLs) > 0 {
		fmt.Fprintf(&sb, "\nDefanged URLs (%d): %s\n", len(rep.DefangedURLs), strings.Join(rep.DefangedURLs[:min(len(rep.DefangedURLs), 10)], ", "))
	}
	if len(rep.Hashes) > 0 {
		fmt.Fprintf(&sb, "\nExtracted Hashes (%d): %s\n", len(rep.Hashes), strings.Join(rep.Hashes[:min(len(rep.Hashes), 8)], ", "))
	}
	return strings.TrimRight(sb.String(), "\n")
}

// --- Offline Sigma YAML & YARA Rule Validator & Tester ---

type ruleValidationResult struct {
	Format       string   `json:"format"` // sigma | yara
	Valid        bool     `json:"valid"`
	Errors       []string `json:"errors,omitempty"`
	Warnings     []string `json:"warnings,omitempty"`
	Indicators   []string `json:"indicators,omitempty"`
	SampleTested bool     `json:"sampleTested"`
	MatchedLines []int    `json:"matchedLines,omitempty"`
}

var (
	reYaraRuleDecl  = regexp.MustCompile(`(?m)^\s*rule\s+[A-Za-z_][A-Za-z0-9_]*\b`)
	reYaraStrLit    = regexp.MustCompile(`\$[A-Za-z0-9_]+\s*=\s*"((?:[^"\\]|\\.)+)"`)
	reSigmaTag      = regexp.MustCompile(`attack\.(?:t\d{4}(?:\.\d{3})?|[a-z_]+)`)
	reSigmaListItem = regexp.MustCompile(`^\s*-\s+['"]?([^'"]+)['"]?\s*$`)
)

func validateAndTestDetectionRule(format, ruleText, sampleLogs string) ruleValidationResult {
	fmtKind := strings.ToLower(strings.TrimSpace(format))
	text := strings.ReplaceAll(ruleText, "\r\n", "\n")
	if fmtKind == "" {
		if strings.Contains(text, "logsource:") || strings.Contains(text, "detection:") {
			fmtKind = "sigma"
		} else {
			fmtKind = "yara"
		}
	}
	res := ruleValidationResult{Format: fmtKind, Valid: true}
	if strings.TrimSpace(text) == "" {
		res.Valid = false
		res.Errors = append(res.Errors, "rule text is empty")
		return res
	}

	switch fmtKind {
	case "sigma":
		required := []string{"title:", "logsource:", "detection:"}
		for _, req := range required {
			if !strings.Contains(text, req) {
				res.Valid = false
				res.Errors = append(res.Errors, "missing required Sigma field: "+req)
			}
		}
		if !strings.Contains(text, "condition:") {
			res.Valid = false
			res.Errors = append(res.Errors, "missing required detection.condition field")
		}
		if !strings.Contains(text, "level:") {
			res.Warnings = append(res.Warnings, "recommended field missing: level (low|medium|high|critical)")
		}
		if !strings.Contains(text, "falsepositives:") {
			res.Warnings = append(res.Warnings, "recommended field missing: falsepositives")
		}
		if !reSigmaTag.MatchString(text) {
			res.Warnings = append(res.Warnings, "no MITRE ATT&CK tag found (e.g. attack.t1190)")
		}
		// Extract selection literal tokens under detection:
		inDetection := false
		for _, line := range strings.Split(text, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(line, "detection:") {
				inDetection = true
				continue
			}
			if inDetection && len(line) > 0 && line[0] != ' ' && line[0] != '\t' && strings.Contains(line, ":") {
				inDetection = false
			}
			if !inDetection || trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "condition:") {
				continue
			}
			if m := reSigmaListItem.FindStringSubmatch(line); len(m) == 2 {
				val := strings.Trim(strings.TrimSpace(m[1]), "*")
				if len(val) >= 2 {
					res.Indicators = append(res.Indicators, val)
				}
			}
		}

	case "yara":
		if !reYaraRuleDecl.MatchString(text) {
			res.Valid = false
			res.Errors = append(res.Errors, "missing valid 'rule <identifier>' declaration")
		}
		openBraces := strings.Count(text, "{")
		closeBraces := strings.Count(text, "}")
		if openBraces == 0 || openBraces != closeBraces {
			res.Valid = false
			res.Errors = append(res.Errors, fmt.Sprintf("unbalanced braces: %d '{' vs %d '}'", openBraces, closeBraces))
		}
		if !strings.Contains(text, "condition:") {
			res.Valid = false
			res.Errors = append(res.Errors, "missing required 'condition:' section")
		}
		if !strings.Contains(text, "meta:") {
			res.Warnings = append(res.Warnings, "recommended section missing: meta (author, description, date)")
		}
		for _, m := range reYaraStrLit.FindAllStringSubmatch(text, 40) {
			if len(m) == 2 && m[1] != "" {
				res.Indicators = append(res.Indicators, m[1])
			}
		}

	default:
		res.Valid = false
		res.Errors = append(res.Errors, fmt.Sprintf("unsupported rule format %q (use 'sigma' or 'yara')", format))
		return res
	}

	if strings.TrimSpace(sampleLogs) != "" && len(res.Indicators) > 0 {
		res.SampleTested = true
		for idx, line := range strings.Split(strings.ReplaceAll(sampleLogs, "\r\n", "\n"), "\n") {
			lower := strings.ToLower(line)
			for _, ind := range res.Indicators {
				if strings.Contains(lower, strings.ToLower(ind)) {
					res.MatchedLines = append(res.MatchedLines, idx+1)
					break
				}
			}
		}
	}
	return res
}

func formatRuleValidationText(r ruleValidationResult) string {
	var sb strings.Builder
	status := "VALID"
	if !r.Valid {
		status = "INVALID"
	}
	fmt.Fprintf(&sb, "Detection Rule Validation (%s): %s\n", strings.ToUpper(r.Format), status)
	if len(r.Errors) > 0 {
		sb.WriteString("Errors:\n")
		for _, e := range r.Errors {
			sb.WriteString("- " + e + "\n")
		}
	}
	if len(r.Warnings) > 0 {
		sb.WriteString("Warnings:\n")
		for _, w := range r.Warnings {
			sb.WriteString("- " + w + "\n")
		}
	}
	if len(r.Indicators) > 0 {
		fmt.Fprintf(&sb, "Extracted indicators (%d): %s\n", len(r.Indicators), strings.Join(r.Indicators[:min(len(r.Indicators), 12)], ", "))
	}
	if r.SampleTested {
		fmt.Fprintf(&sb, "Sample test result: matched %d line(s) %v\n", len(r.MatchedLines), r.MatchedLines[:min(len(r.MatchedLines), 15)])
	}
	return strings.TrimRight(sb.String(), "\n")
}

func (s *Server) handleAgentDFIRTriage(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Workspace string `json:"workspace"`
		Path      string `json:"path"`
		Text      string `json:"text"`
		MaxLines  int    `json:"maxLines"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid DFIR triage request"})
		return
	}
	if strings.TrimSpace(body.Path) != "" {
		abs, err := safeWorkspacePath(body.Workspace, body.Path)
		if err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		f, err := os.Open(abs)
		if err != nil {
			sendJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		defer f.Close()
		sendJSON(w, http.StatusOK, analyzeLogsReader(body.Path, f, body.MaxLines))
		return
	}
	if strings.TrimSpace(body.Text) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Provide either path or text to triage"})
		return
	}
	sendJSON(w, http.StatusOK, analyzeLogsReader("pasted-logs", strings.NewReader(body.Text), body.MaxLines))
}
