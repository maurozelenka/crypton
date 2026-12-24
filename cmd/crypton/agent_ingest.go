package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const maxIngestReportBytes = 4 * 1024 * 1024

type ingestReportSummary struct {
	Format     string            `json:"format"`
	TotalFound int               `json:"totalFound"`
	Imported   int               `json:"imported"`
	SkippedDup int               `json:"skippedDuplicates"`
	DurationMs int64             `json:"durationMs"`
	Findings   []securityFinding `json:"findings"`
}

var (
	unsafeXMLDoctypeRe = regexp.MustCompile(`(?i)<!\s*(?:DOCTYPE|ENTITY)\b`)
	cweExtractRe       = regexp.MustCompile(`(?i)\bCWE-\d+\b`)
)

func sanitizeExternalURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	// Strip query parameters, credentials, and fragments so secrets/tokens never enter the ledger.
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func mapGenericSeverity(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "critical", "crit", "4":
		return "critical"
	case "high", "error", "3":
		return "high"
	case "medium", "moderate", "warning", "warn", "2":
		return "medium"
	case "low", "note", "1":
		return "low"
	default:
		return "info"
	}
}

func detectExternalReportFormat(data []byte, explicit string) string {
	f := strings.ToLower(strings.TrimSpace(explicit))
	if f != "" && f != "auto" {
		return f
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return "unknown"
	}
	// Check JSON object formats first.
	var probe map[string]any
	if json.Unmarshal(trimmed, &probe) == nil {
		if _, ok := probe["runs"]; ok {
			return "sarif"
		}
		if _, ok := probe["Results"]; ok {
			return "trivy"
		}
		if _, ok := probe["vulnerabilities"]; ok {
			return "npm_audit"
		}
		if _, ok := probe["site"]; ok {
			return "zap"
		}
		if _, ok := probe["template-id"]; ok {
			return "nuclei"
		}
	}
	// Check JSONL formats (Nuclei or govulncheck).
	sc := bufio.NewScanner(bytes.NewReader(trimmed))
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var obj map[string]any
		if json.Unmarshal(line, &obj) != nil {
			break
		}
		if _, ok := obj["template-id"]; ok {
			return "nuclei"
		}
		if _, ok := obj["osv"]; ok {
			return "govulncheck"
		}
		if _, ok := obj["finding"]; ok {
			return "govulncheck"
		}
		if _, ok := obj["config"]; ok {
			return "govulncheck"
		}
	}
	return "unknown"
}

func parseSARIFReport(data []byte) ([]securityFinding, error) {
	var doc struct {
		Runs []struct {
			Tool struct {
				Driver struct {
					Name  string `json:"name"`
					Rules []struct {
						ID               string `json:"id"`
						ShortDescription struct {
							Text string `json:"text"`
						} `json:"shortDescription"`
						Properties struct {
							Tags []string `json:"tags"`
						} `json:"properties"`
					} `json:"rules"`
				} `json:"driver"`
			} `json:"tool"`
			Results []struct {
				RuleID  string `json:"ruleId"`
				Level   string `json:"level"`
				Message struct {
					Text string `json:"text"`
				} `json:"message"`
				Locations []struct {
					PhysicalLocation struct {
						ArtifactLocation struct {
							URI string `json:"uri"`
						} `json:"artifactLocation"`
						Region struct {
							StartLine int `json:"startLine"`
							EndLine   int `json:"endLine"`
						} `json:"region"`
					} `json:"physicalLocation"`
				} `json:"locations"`
			} `json:"results"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("invalid SARIF JSON: %w", err)
	}
	var out []securityFinding
	for _, run := range doc.Runs {
		ruleTitle := map[string]string{}
		ruleCWE := map[string]string{}
		for _, r := range run.Tool.Driver.Rules {
			if r.ShortDescription.Text != "" {
				ruleTitle[r.ID] = r.ShortDescription.Text
			}
			for _, tag := range r.Properties.Tags {
				if m := cweExtractRe.FindString(tag); m != "" {
					ruleCWE[r.ID] = strings.ToUpper(m)
					break
				}
			}
		}
		toolName := strings.TrimSpace(run.Tool.Driver.Name)
		if toolName == "" {
			toolName = "SARIF"
		}
		for _, res := range run.Results {
			title := ruleTitle[res.RuleID]
			if title == "" {
				title = strings.TrimSpace(res.Message.Text)
			}
			if title == "" {
				title = res.RuleID
			}
			if len(title) > 160 {
				title = title[:157] + "..."
			}
			filePath, lines := "", ""
			if len(res.Locations) > 0 {
				pl := res.Locations[0].PhysicalLocation
				filePath = strings.TrimPrefix(filepath.ToSlash(pl.ArtifactLocation.URI), "file:///")
				if pl.Region.StartLine > 0 {
					lines = strconv.Itoa(pl.Region.StartLine)
					if pl.Region.EndLine > pl.Region.StartLine {
						lines += "-" + strconv.Itoa(pl.Region.EndLine)
					}
				}
			}
			cwe := ruleCWE[res.RuleID]
			if cwe == "" {
				if m := cweExtractRe.FindString(res.Message.Text); m != "" {
					cwe = strings.ToUpper(m)
				}
			}
			out = append(out, securityFinding{
				Title:       title,
				Severity:    mapGenericSeverity(res.Level),
				CWE:         cwe,
				File:        filePath,
				Lines:       lines,
				Evidence:    fmt.Sprintf("[%s:%s] %s", toolName, res.RuleID, strings.TrimSpace(res.Message.Text)),
				Remediation: "Review and remediate finding reported by " + toolName + ".",
				Status:      "open",
			})
			if len(out) >= 200 {
				return out, nil
			}
		}
	}
	return out, nil
}

func parseTrivyReport(data []byte) ([]securityFinding, error) {
	var doc struct {
		Results []struct {
			Target          string `json:"Target"`
			Vulnerabilities []struct {
				VulnerabilityID  string   `json:"VulnerabilityID"`
				PkgName          string   `json:"PkgName"`
				InstalledVersion string   `json:"InstalledVersion"`
				FixedVersion     string   `json:"FixedVersion"`
				Severity         string   `json:"Severity"`
				Title            string   `json:"Title"`
				CweIDs           []string `json:"CweIDs"`
			} `json:"Vulnerabilities"`
			Misconfigurations []struct {
				ID         string `json:"ID"`
				Title      string `json:"Title"`
				Severity   string `json:"Severity"`
				Resolution string `json:"Resolution"`
			} `json:"Misconfigurations"`
		} `json:"Results"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("invalid Trivy JSON: %w", err)
	}
	var out []securityFinding
	for _, r := range doc.Results {
		for _, v := range r.Vulnerabilities {
			cwe := ""
			if len(v.CweIDs) > 0 {
				cwe = v.CweIDs[0]
			}
			title := strings.TrimSpace(v.Title)
			if title == "" {
				title = fmt.Sprintf("%s in %s@%s", v.VulnerabilityID, v.PkgName, v.InstalledVersion)
			}
			rem := "Upgrade " + v.PkgName
			if v.FixedVersion != "" {
				rem = fmt.Sprintf("Upgrade %s from %s to %s", v.PkgName, v.InstalledVersion, v.FixedVersion)
			}
			out = append(out, securityFinding{
				Title:       title,
				Severity:    mapGenericSeverity(v.Severity),
				CWE:         cwe,
				OWASP:       "A06:2021",
				File:        r.Target,
				Evidence:    fmt.Sprintf("[Trivy:%s] %s@%s", v.VulnerabilityID, v.PkgName, v.InstalledVersion),
				Remediation: rem,
				Status:      "open",
			})
			if len(out) >= 200 {
				return out, nil
			}
		}
		for _, m := range r.Misconfigurations {
			out = append(out, securityFinding{
				Title:       m.Title,
				Severity:    mapGenericSeverity(m.Severity),
				OWASP:       "A05:2021",
				File:        r.Target,
				Evidence:    fmt.Sprintf("[Trivy:%s] %s", m.ID, m.Title),
				Remediation: m.Resolution,
				Status:      "open",
			})
			if len(out) >= 200 {
				return out, nil
			}
		}
	}
	return out, nil
}

func parseNPMAuditReport(data []byte) ([]securityFinding, error) {
	var doc struct {
		Vulnerabilities map[string]struct {
			Name     string `json:"name"`
			Severity string `json:"severity"`
			Range    string `json:"range"`
			Via      []any  `json:"via"`
		} `json:"vulnerabilities"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("invalid npm audit JSON: %w", err)
	}
	var out []securityFinding
	for pkg, v := range doc.Vulnerabilities {
		name := v.Name
		if name == "" {
			name = pkg
		}
		title := fmt.Sprintf("npm vulnerability in %s (%s)", name, v.Range)
		cwe := ""
		for _, item := range v.Via {
			if m, ok := item.(map[string]any); ok {
				if t, ok := m["title"].(string); ok && strings.TrimSpace(t) != "" {
					title = fmt.Sprintf("%s (%s)", strings.TrimSpace(t), name)
				}
				if cwes, ok := m["cwe"].([]any); ok && len(cwes) > 0 {
					if s, ok := cwes[0].(string); ok {
						cwe = s
					}
				}
				break
			}
		}
		out = append(out, securityFinding{
			Title:       title,
			Severity:    mapGenericSeverity(v.Severity),
			CWE:         cwe,
			OWASP:       "A06:2021",
			File:        "package.json",
			Evidence:    fmt.Sprintf("[npm-audit] %s range=%s", name, v.Range),
			Remediation: fmt.Sprintf("Run `npm audit fix` or upgrade `%s` to a patched version.", name),
			Status:      "open",
		})
		if len(out) >= 200 {
			break
		}
	}
	return out, nil
}

func parseGovulncheckReport(data []byte) ([]securityFinding, error) {
	// govulncheck -json emits a stream of JSON objects (may be multi-line pretty printed or JSONL).
	dec := json.NewDecoder(bytes.NewReader(data))
	osvSummary := map[string]string{}
	var out []securityFinding
	seen := map[string]bool{}
	for dec.More() {
		var msg struct {
			OSV *struct {
				ID      string `json:"id"`
				Summary string `json:"summary"`
			} `json:"osv"`
			Finding *struct {
				OSV   string `json:"osv"`
				Trace []struct {
					Module   string `json:"module"`
					Version  string `json:"version"`
					Position *struct {
						Filename string `json:"filename"`
						Line     int    `json:"line"`
					} `json:"position"`
				} `json:"trace"`
			} `json:"finding"`
		}
		if err := dec.Decode(&msg); err != nil {
			break
		}
		if msg.OSV != nil && msg.OSV.ID != "" {
			osvSummary[msg.OSV.ID] = msg.OSV.Summary
		}
		if msg.Finding != nil && msg.Finding.OSV != "" {
			id := msg.Finding.OSV
			if seen[id] {
				continue
			}
			seen[id] = true
			filePath, lines, mod := "go.mod", "", ""
			for _, tr := range msg.Finding.Trace {
				if tr.Module != "" && mod == "" {
					mod = tr.Module + "@" + tr.Version
				}
				if tr.Position != nil && tr.Position.Filename != "" {
					filePath = filepath.ToSlash(tr.Position.Filename)
					if tr.Position.Line > 0 {
						lines = strconv.Itoa(tr.Position.Line)
					}
					break
				}
			}
			title := osvSummary[id]
			if title == "" {
				title = fmt.Sprintf("Go vulnerability %s (%s)", id, mod)
			}
			out = append(out, securityFinding{
				Title:       title,
				Severity:    "high",
				OWASP:       "A06:2021",
				File:        filePath,
				Lines:       lines,
				Evidence:    fmt.Sprintf("[govulncheck:%s] %s", id, mod),
				Remediation: "Upgrade the vulnerable Go module in go.mod and re-run govulncheck.",
				Status:      "open",
			})
		}
	}
	return out, nil
}

func parseNucleiReport(data []byte) ([]securityFinding, error) {
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
	var out []securityFinding
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var item struct {
			TemplateID string `json:"template-id"`
			MatchedAt  string `json:"matched-at"`
			Host       string `json:"host"`
			Info       struct {
				Name           string `json:"name"`
				Severity       string `json:"severity"`
				Description    string `json:"description"`
				Remediation    string `json:"remediation"`
				Classification struct {
					CWEID []string `json:"cwe-id"`
				} `json:"classification"`
			} `json:"info"`
		}
		if json.Unmarshal(line, &item) != nil || item.TemplateID == "" {
			continue
		}
		target := sanitizeExternalURL(item.MatchedAt)
		if target == "" {
			target = sanitizeExternalURL(item.Host)
		}
		cwe := ""
		if len(item.Info.Classification.CWEID) > 0 {
			cwe = strings.ToUpper(item.Info.Classification.CWEID[0])
		}
		title := strings.TrimSpace(item.Info.Name)
		if title == "" {
			title = item.TemplateID
		}
		out = append(out, securityFinding{
			Title:       title,
			Severity:    mapGenericSeverity(item.Info.Severity),
			CWE:         cwe,
			File:        target,
			Evidence:    fmt.Sprintf("[Nuclei:%s] target=%s", item.TemplateID, target),
			Remediation: strings.TrimSpace(item.Info.Remediation),
			Status:      "open",
		})
		if len(out) >= 200 {
			break
		}
	}
	return out, nil
}

func parseZAPReport(data []byte) ([]securityFinding, error) {
	var doc struct {
		Site []struct {
			Name   string `json:"@name"`
			Alerts []struct {
				PluginID string `json:"pluginid"`
				Name     string `json:"name"`
				Alert    string `json:"alert"`
				RiskCode string `json:"riskcode"`
				RiskDesc string `json:"riskdesc"`
				CWEID    string `json:"cweid"`
				Solution string `json:"solution"`
				Count    string `json:"count"`
			} `json:"alerts"`
		} `json:"site"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("invalid ZAP JSON: %w", err)
	}
	var out []securityFinding
	for _, site := range doc.Site {
		cleanSite := sanitizeExternalURL(site.Name)
		for _, a := range site.Alerts {
			title := strings.TrimSpace(a.Name)
			if title == "" {
				title = strings.TrimSpace(a.Alert)
			}
			sev := mapGenericSeverity(a.RiskCode)
			if sev == "info" && a.RiskDesc != "" {
				sev = mapGenericSeverity(strings.Fields(a.RiskDesc)[0])
			}
			cwe := ""
			if n, err := strconv.Atoi(strings.TrimSpace(a.CWEID)); err == nil && n > 0 {
				cwe = fmt.Sprintf("CWE-%d", n)
			}
			// Never import request/response headers, cookies, or credentials -- only sanitized site summaries.
			out = append(out, securityFinding{
				Title:       title,
				Severity:    sev,
				CWE:         cwe,
				File:        cleanSite,
				Evidence:    fmt.Sprintf("[ZAP:%s] site=%s instances=%s", a.PluginID, cleanSite, strings.TrimSpace(a.Count)),
				Remediation: strings.TrimSpace(stripSimpleHTMLTags(a.Solution)),
				Status:      "open",
			})
			if len(out) >= 200 {
				return out, nil
			}
		}
	}
	return out, nil
}

var simpleTagStripRe = regexp.MustCompile(`<[^>]+>`)

func stripSimpleHTMLTags(s string) string {
	return strings.TrimSpace(simpleTagStripRe.ReplaceAllString(s, " "))
}

// ingestExternalSecurityReport parses SARIF 2.1.0, Trivy JSON, npm audit JSON, govulncheck JSON,
// Nuclei JSONL, or ZAP JSON with strict size/XXE checks and deduplicated ledger import.
func ingestExternalSecurityReport(workspaceRoot, format string, raw []byte) (ingestReportSummary, error) {
	start := time.Now()
	if len(raw) == 0 {
		return ingestReportSummary{}, fmt.Errorf("empty report payload")
	}
	if len(raw) > maxIngestReportBytes {
		return ingestReportSummary{}, fmt.Errorf("report exceeds %d MiB safety limit", maxIngestReportBytes/(1024*1024))
	}
	if unsafeXMLDoctypeRe.Match(raw) {
		return ingestReportSummary{}, fmt.Errorf("rejected unsafe XML DOCTYPE/ENTITY payload (XXE protection)")
	}

	detected := detectExternalReportFormat(raw, format)
	var parsed []securityFinding
	var err error
	switch detected {
	case "sarif":
		parsed, err = parseSARIFReport(raw)
	case "trivy":
		parsed, err = parseTrivyReport(raw)
	case "npm_audit", "npm":
		parsed, err = parseNPMAuditReport(raw)
	case "govulncheck":
		parsed, err = parseGovulncheckReport(raw)
	case "nuclei":
		parsed, err = parseNucleiReport(raw)
	case "zap":
		parsed, err = parseZAPReport(raw)
	default:
		return ingestReportSummary{}, fmt.Errorf("unsupported or unrecognized report format %q (supported: sarif, trivy, npm_audit, govulncheck, nuclei, zap)", detected)
	}
	if err != nil {
		return ingestReportSummary{}, err
	}

	ws := strings.TrimSpace(workspaceRoot)
	existing := defaultFindings.list(ws)
	seen := make(map[string]bool, len(existing))
	for _, f := range existing {
		seen[strings.ToLower(f.Title+"|"+f.File+"|"+f.Lines+"|"+f.CWE)] = true
	}

	var imported []securityFinding
	dups := 0
	for _, item := range parsed {
		key := strings.ToLower(strings.TrimSpace(item.Title) + "|" + filepath.ToSlash(strings.TrimSpace(item.File)) + "|" + strings.TrimSpace(item.Lines) + "|" + strings.TrimSpace(item.CWE))
		if seen[key] {
			dups++
			continue
		}
		seen[key] = true
		item.Workspace = ws
		saved, serr := defaultFindings.add(item)
		if serr == nil {
			imported = append(imported, saved)
		}
	}

	return ingestReportSummary{
		Format:     detected,
		TotalFound: len(parsed),
		Imported:   len(imported),
		SkippedDup: dups,
		DurationMs: time.Since(start).Milliseconds(),
		Findings:   imported,
	}, nil
}

func (s *Server) handleAgentImportReport(w http.ResponseWriter, r *http.Request) {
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
		Format    string `json:"format"`
		Path      string `json:"path"`
		Content   string `json:"content"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON: " + err.Error()})
		return
	}
	var raw []byte
	if strings.TrimSpace(body.Path) != "" {
		abs, err := safeWorkspacePath(body.Workspace, body.Path)
		if err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		info, serr := os.Stat(abs)
		if serr != nil {
			sendJSON(w, http.StatusNotFound, map[string]string{"error": serr.Error()})
			return
		}
		if info.Size() > maxIngestReportBytes {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Report file exceeds 4 MiB limit"})
			return
		}
		data, rerr := os.ReadFile(abs)
		if rerr != nil {
			sendJSON(w, http.StatusInternalServerError, map[string]string{"error": rerr.Error()})
			return
		}
		raw = data
	} else {
		raw = []byte(body.Content)
	}
	rep, err := ingestExternalSecurityReport(body.Workspace, body.Format, raw)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, rep)
}
