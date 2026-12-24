package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

var osvBatchEndpoint = "https://api.osv.dev/v1/querybatch"

type cveMatch struct {
	ID         string   `json:"id"`
	Aliases    []string `json:"aliases,omitempty"`
	Package    string   `json:"package"`
	Version    string   `json:"version"`
	Ecosystem  string   `json:"ecosystem"`
	Manifest   string   `json:"manifest"`
	Modified   string   `json:"modified,omitempty"`
	AdvisoryURL string  `json:"advisoryUrl"`
}

type cveScanReport struct {
	Workspace     string     `json:"workspace"`
	QueriedCount  int        `json:"queriedCount"`
	VulnPackages  int        `json:"vulnPackages"`
	TotalMatches  int        `json:"totalMatches"`
	Matches       []cveMatch `json:"matches"`
	DurationMs    int64      `json:"durationMs"`
}

func osvEcosystemName(eco string) string {
	switch strings.ToLower(strings.TrimSpace(eco)) {
	case "golang":
		return "Go"
	case "npm":
		return "npm"
	case "pypi":
		return "PyPI"
	case "cargo":
		return "crates.io"
	default:
		return ""
	}
}

func cleanVersionForOSV(eco, raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" || v == "*" || strings.EqualFold(v, "latest") {
		return ""
	}
	v = strings.TrimLeft(v, "^~>=< ")
	if idx := strings.IndexAny(v, " ,|"); idx > 0 {
		v = v[:idx]
	}
	if eco == "golang" {
		v = strings.TrimPrefix(v, "v")
	}
	if v == "" || strings.Contains(v, "*") || strings.Contains(v, "x") || strings.Contains(v, "X") {
		return ""
	}
	return v
}

func scanWorkspaceCVEs(ctx context.Context, workspaceRoot, endpoint string) (cveScanReport, error) {
	start := time.Now()
	sbom, err := buildWorkspaceSBOM(ctx, workspaceRoot)
	if err != nil {
		return cveScanReport{}, err
	}
	if endpoint == "" {
		endpoint = osvBatchEndpoint
	}

	type queryItem struct {
		comp sbomComponent
		eco  string
		ver  string
	}
	var items []queryItem
	seen := map[string]bool{}
	for _, c := range sbom.Components {
		eco := osvEcosystemName(c.Ecosystem)
		ver := cleanVersionForOSV(c.Ecosystem, c.Version)
		if eco == "" || ver == "" {
			continue
		}
		key := eco + "|" + c.Name + "|" + ver
		if seen[key] {
			continue
		}
		seen[key] = true
		items = append(items, queryItem{comp: c, eco: eco, ver: ver})
		if len(items) >= 120 {
			break
		}
	}
	if len(items) == 0 {
		return cveScanReport{
			Workspace:  workspaceRoot,
			DurationMs: time.Since(start).Milliseconds(),
		}, nil
	}

	queries := make([]map[string]any, len(items))
	for i, it := range items {
		queries[i] = map[string]any{
			"version": it.ver,
			"package": map[string]string{
				"name":      it.comp.Name,
				"ecosystem": it.eco,
			},
		}
	}
	reqBody, _ := json.Marshal(map[string]any{"queries": queries})

	transport := &http.Transport{TLSHandshakeTimeout: 8 * time.Second}
	if strings.HasPrefix(endpoint, "https://api.osv.dev/") {
		transport.DialContext = safePublicDialContext
	}
	client := &http.Client{Timeout: 15 * time.Second, Transport: transport}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return cveScanReport{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Crypton-Cybersecurity-AI/"+appVersion)

	resp, err := client.Do(req)
	if err != nil {
		return cveScanReport{}, fmt.Errorf("OSV.dev lookup failed: %w", err)
	}
	defer resp.Body.Close()
	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return cveScanReport{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return cveScanReport{}, fmt.Errorf("OSV.dev HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(rawResp)))
	}

	var parsed struct {
		Results []struct {
			Vulns []struct {
				ID       string   `json:"id"`
				Aliases  []string `json:"aliases"`
				Modified string   `json:"modified"`
			} `json:"vulns"`
		} `json:"results"`
	}
	if err := json.Unmarshal(rawResp, &parsed); err != nil {
		return cveScanReport{}, fmt.Errorf("invalid OSV.dev response: %w", err)
	}

	var matches []cveMatch
	vulnPkgs := map[string]bool{}
	for i, r := range parsed.Results {
		if i >= len(items) {
			break
		}
		it := items[i]
		for _, v := range r.Vulns {
			vulnPkgs[it.comp.PURL] = true
			matches = append(matches, cveMatch{
				ID:          v.ID,
				Aliases:     v.Aliases,
				Package:     it.comp.Name,
				Version:     it.comp.Version,
				Ecosystem:   it.comp.Ecosystem,
				Manifest:    it.comp.Manifest,
				Modified:    v.Modified,
				AdvisoryURL: "https://osv.dev/vulnerability/" + v.ID,
			})
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Package != matches[j].Package {
			return matches[i].Package < matches[j].Package
		}
		return matches[i].ID < matches[j].ID
	})

	return cveScanReport{
		Workspace:    workspaceRoot,
		QueriedCount: len(items),
		VulnPackages: len(vulnPkgs),
		TotalMatches: len(matches),
		Matches:      matches,
		DurationMs:   time.Since(start).Milliseconds(),
	}, nil
}

func formatCVEScanText(rep cveScanReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "OSV.dev Live CVE Scan: queried %d pinned package(s) in %dms -> %d vulnerability match(es) across %d package(s).\n",
		rep.QueriedCount, rep.DurationMs, rep.TotalMatches, rep.VulnPackages)
	if len(rep.Matches) == 0 {
		sb.WriteString("No known advisories matched declared pinned versions in OSV.dev.")
		return sb.String()
	}
	sb.WriteString("\nAdvisories (use find_references or inspect_dependencies(check_package=...) to verify real code reachability):\n")
	for _, m := range rep.Matches[:min(len(rep.Matches), 50)] {
		fmt.Fprintf(&sb, "- %s | %s@%s (%s, %s) -> %s\n", m.ID, m.Package, m.Version, m.Ecosystem, m.Manifest, m.AdvisoryURL)
	}
	if len(rep.Matches) > 50 {
		fmt.Fprintf(&sb, "... and %d more advisories.", len(rep.Matches)-50)
	}
	return strings.TrimRight(sb.String(), "\n")
}

func (s *Server) handleAgentCVEScan(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	if r.Method == http.MethodPost {
		var body struct {
			Workspace string `json:"workspace"`
		}
		if err := readJSONBody(r, &body); err == nil && strings.TrimSpace(body.Workspace) != "" {
			ws = strings.TrimSpace(body.Workspace)
		}
	}
	if ws == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace"})
		return
	}
	pol := loadWorkspacePolicy(ws)
	if pol.Enabled && !pol.AllowNetwork {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Workspace policy disables external network lookups (OSV.dev)"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()
	rep, err := scanWorkspaceCVEs(ctx, ws, osvBatchEndpoint)
	if err != nil {
		sendJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, rep)
}
