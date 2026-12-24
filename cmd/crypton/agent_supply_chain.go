package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type supplyChainAlert struct {
	Type        string `json:"type"`     // typosquat | unpinned_url | install_script | lockfile_drift | copyleft_license
	Severity    string `json:"severity"` // critical | high | medium | low
	Ecosystem   string `json:"ecosystem"`
	Package     string `json:"package"`
	Manifest    string `json:"manifest"`
	Detail      string `json:"detail"`
	Remediation string `json:"remediation"`
}

type licenseEntry struct {
	Manifest string `json:"manifest"`
	Package  string `json:"package"`
	License  string `json:"license"`
	Risk     string `json:"risk"` // permissive | copyleft | unknown
}

type supplyChainAuditReport struct {
	Workspace      string             `json:"workspace"`
	DurationMs     int64              `json:"durationMs"`
	TotalPackages  int                `json:"totalPackages"`
	AlertCount     int                `json:"alertCount"`
	Alerts         []supplyChainAlert `json:"alerts"`
	LicenseCounts  map[string]int     `json:"licenseCounts"`
	Licenses       []licenseEntry     `json:"licenses,omitempty"`
	LockfileStatus []string           `json:"lockfileStatus"`
}

var popularPackagesByEco = map[string][]string{
	"npm": {
		"react", "react-dom", "express", "lodash", "axios", "typescript", "webpack", "vite",
		"eslint", "prettier", "next", "tailwindcss", "zod", "chalk", "commander", "dotenv",
		"jsonwebtoken", "bcrypt", "mongoose", "prisma", "lucide-react", "framer-motion",
	},
	"pypi": {
		"requests", "numpy", "pandas", "flask", "django", "fastapi", "uvicorn", "pydantic",
		"sqlalchemy", "pytest", "cryptography", "pillow", "boto3", "scipy", "pyyaml", "httpx",
		"beautifulsoup4", "celery", "redis", "urllib3", "jinja2", "click",
	},
	"golang": {
		"github.com/gin-gonic/gin", "github.com/gorilla/mux", "github.com/gorilla/websocket",
		"github.com/stretchr/testify", "github.com/spf13/cobra", "github.com/spf13/viper",
		"golang.org/x/crypto", "golang.org/x/net", "golang.org/x/sys", "google.golang.org/grpc",
	},
}

var (
	suspiciousInstallScriptRe = regexp.MustCompile(`(?i)(?:curl\s+|wget\s+|powershell|bash\s+-c|sh\s+-c|base64\s+-d|node\s+-e|python\s+-c|nc\s+|chmod\s+\+x|eval\s*\()`)
	unpinnedURLDepRe          = regexp.MustCompile(`(?i)^(?:git\+|https?://|github:|bitbucket:|gitlab:)`)
)

func levenshteinDist(a, b string) int {
	la, lb := len(a), len(b)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}

// detectTyposquatTarget checks whether pkg is within Levenshtein edit distance 1-2
// (including single adjacent character transposition) of a top ecosystem package without being identical.
func detectTyposquatTarget(eco, pkg string) string {
	popular := popularPackagesByEco[strings.ToLower(eco)]
	if len(popular) == 0 {
		return ""
	}
	norm := strings.ToLower(strings.TrimSpace(pkg))
	if eco == "golang" {
		norm = strings.TrimPrefix(norm, "https://")
	}
	if len(norm) < 4 {
		return ""
	}
	for _, ref := range popular {
		if norm == ref {
			return ""
		}
	}
	for _, ref := range popular {
		d := levenshteinDist(norm, ref)
		maxAllowed := 1
		if len(ref) >= 6 {
			maxAllowed = 2
		}
		if d > 0 && d <= maxAllowed {
			return ref
		}
	}
	return ""
}

func classifyLicenseRisk(lic string) string {
	u := strings.ToUpper(strings.TrimSpace(lic))
	if u == "" || u == "UNLICENSED" || u == "UNKNOWN" {
		return "unknown"
	}
	if strings.Contains(u, "AGPL") || strings.Contains(u, "GPL") || strings.Contains(u, "SSPL") || strings.Contains(u, "LGPL") {
		return "copyleft"
	}
	return "permissive"
}

// auditWorkspaceSupplyChain extends Crypton's SBOM inventory with typosquatting detection,
// unpinned Git/HTTP dependency checks, suspicious npm lifecycle script inspection,
// lockfile drift verification, and GRC license risk inventory.
func auditWorkspaceSupplyChain(ctx context.Context, workspaceRoot string) (supplyChainAuditReport, error) {
	start := time.Now()
	ws := strings.TrimSpace(workspaceRoot)
	if ws == "" {
		return supplyChainAuditReport{}, fmt.Errorf("no workspace selected")
	}

	sbomRep, err := buildWorkspaceSBOM(ctx, ws)
	if err != nil {
		return supplyChainAuditReport{}, err
	}

	rep := supplyChainAuditReport{
		Workspace:     ws,
		TotalPackages: sbomRep.Total,
		LicenseCounts: map[string]int{},
	}

	// 1. Check all SBOM components for typosquatting & unpinned Git/HTTP URLs.
	for _, c := range sbomRep.Components {
		if target := detectTyposquatTarget(c.Ecosystem, c.Name); target != "" {
			rep.Alerts = append(rep.Alerts, supplyChainAlert{
				Type:        "typosquat",
				Severity:    "high",
				Ecosystem:   c.Ecosystem,
				Package:     c.Name,
				Manifest:    c.Manifest,
				Detail:      fmt.Sprintf("Package %q closely resembles popular %s package %q (possible typosquatting)", c.Name, c.Ecosystem, target),
				Remediation: fmt.Sprintf("Verify spelling and publisher provenance; replace with %q if unintended.", target),
			})
		}
		if unpinnedURLDepRe.MatchString(c.Version) && !strings.Contains(c.Version, "#") {
			rep.Alerts = append(rep.Alerts, supplyChainAlert{
				Type:        "unpinned_url",
				Severity:    "high",
				Ecosystem:   c.Ecosystem,
				Package:     c.Name,
				Manifest:    c.Manifest,
				Detail:      fmt.Sprintf("Dependency %q installs from unpinned remote URL %q without commit SHA or integrity hash", c.Name, c.Version),
				Remediation: "Pin to a published registry semver or immutable full 40-character Git commit SHA.",
			})
		}
	}

	// 2. Inspect package.json manifests for lifecycle scripts, licenses, and lockfile drift.
	var pkgManifests []string
	for _, rel := range []string{"package.json", "client/package.json", "web/package.json", "frontend/package.json", "server/package.json"} {
		if _, serr := os.Stat(filepath.Join(ws, filepath.FromSlash(rel))); serr == nil {
			pkgManifests = append(pkgManifests, rel)
		}
	}
	for _, rel := range pkgManifests {
		abs := filepath.Join(ws, filepath.FromSlash(rel))
		raw, rerr := os.ReadFile(abs)
		if rerr != nil {
			continue
		}
		var pkg struct {
			Name            string            `json:"name"`
			License         string            `json:"license"`
			Scripts         map[string]string `json:"scripts"`
			Dependencies    map[string]string `json:"dependencies"`
			DevDependencies map[string]string `json:"devDependencies"`
		}
		if json.Unmarshal(raw, &pkg) != nil {
			continue
		}

		lic := strings.TrimSpace(pkg.License)
		if lic == "" {
			lic = "UNKNOWN"
		}
		lRisk := classifyLicenseRisk(lic)
		rep.LicenseCounts[lic]++
		rep.Licenses = append(rep.Licenses, licenseEntry{
			Manifest: rel,
			Package:  pkg.Name,
			License:  lic,
			Risk:     lRisk,
		})
		if lRisk == "copyleft" {
			rep.Alerts = append(rep.Alerts, supplyChainAlert{
				Type:        "copyleft_license",
				Severity:    "medium",
				Ecosystem:   "npm",
				Package:     pkg.Name,
				Manifest:    rel,
				Detail:      fmt.Sprintf("Manifest declares strong copyleft license %q (requires legal/GRC compliance review)", lic),
				Remediation: "Verify license compatibility with distribution obligations.",
			})
		}

		// Suspicious npm lifecycle scripts (preinstall / install / postinstall).
		for _, hook := range []string{"preinstall", "install", "postinstall", "prepare"} {
			cmd, ok := pkg.Scripts[hook]
			if !ok || strings.TrimSpace(cmd) == "" {
				continue
			}
			if suspiciousInstallScriptRe.MatchString(cmd) {
				rep.Alerts = append(rep.Alerts, supplyChainAlert{
					Type:        "install_script",
					Severity:    "critical",
					Ecosystem:   "npm",
					Package:     pkg.Name,
					Manifest:    rel,
					Detail:      fmt.Sprintf("Suspicious npm lifecycle hook %q executes shell/download command: %s", hook, cmd),
					Remediation: "Remove network/shell execution from install hooks and run `npm ci --ignore-scripts` in CI.",
				})
			}
		}

		// Lockfile drift check vs package-lock.json in same directory.
		dir := filepath.Dir(abs)
		lockPath := filepath.Join(dir, "package-lock.json")
		if lockRaw, lerr := os.ReadFile(lockPath); lerr == nil {
			var lockDoc struct {
				Packages map[string]struct {
					License   string `json:"license"`
					Integrity string `json:"integrity"`
				} `json:"packages"`
				Dependencies map[string]any `json:"dependencies"`
			}
			if json.Unmarshal(lockRaw, &lockDoc) == nil {
				missingInLock := 0
				for dep := range pkg.Dependencies {
					if _, ok1 := lockDoc.Packages["node_modules/"+dep]; !ok1 {
						if _, ok2 := lockDoc.Dependencies[dep]; !ok2 {
							missingInLock++
						}
					}
				}
				// Collect sample third-party licenses from package-lock.json.
				copyleftDeps := 0
				for k, meta := range lockDoc.Packages {
					if !strings.HasPrefix(k, "node_modules/") || meta.License == "" {
						continue
					}
					rep.LicenseCounts[meta.License]++
					if classifyLicenseRisk(meta.License) == "copyleft" && copyleftDeps < 10 {
						copyleftDeps++
						depName := strings.TrimPrefix(k, "node_modules/")
						rep.Licenses = append(rep.Licenses, licenseEntry{
							Manifest: filepath.ToSlash(filepath.Join(filepath.Dir(rel), "package-lock.json")),
							Package:  depName,
							License:  meta.License,
							Risk:     "copyleft",
						})
					}
				}
				if missingInLock > 0 {
					rep.Alerts = append(rep.Alerts, supplyChainAlert{
						Type:        "lockfile_drift",
						Severity:    "medium",
						Ecosystem:   "npm",
						Package:     pkg.Name,
						Manifest:    rel,
						Detail:      fmt.Sprintf("%d dependency(ies) in %s are missing from package-lock.json", missingInLock, rel),
						Remediation: "Regenerate package-lock.json cleanly and verify integrity hashes.",
					})
					rep.LockfileStatus = append(rep.LockfileStatus, fmt.Sprintf("%s: DRIFT (%d missing)", rel, missingInLock))
				} else {
					rep.LockfileStatus = append(rep.LockfileStatus, rel+": synced with package-lock.json")
				}
			}
		} else if len(pkg.Dependencies) > 0 {
			rep.Alerts = append(rep.Alerts, supplyChainAlert{
				Type:        "lockfile_drift",
				Severity:    "medium",
				Ecosystem:   "npm",
				Package:     pkg.Name,
				Manifest:    rel,
				Detail:      fmt.Sprintf("No package-lock.json found alongside %s (unpinned transitive resolution)", rel),
				Remediation: "Commit package-lock.json / pnpm-lock.yaml to guarantee reproducible cryptographic hashes.",
			})
			rep.LockfileStatus = append(rep.LockfileStatus, rel+": missing lockfile")
		}
	}

	// 3. Go lockfile (go.mod vs go.sum) integrity check + root LICENSE file check.
	if _, err := os.Stat(filepath.Join(ws, "go.mod")); err == nil {
		if _, serr := os.Stat(filepath.Join(ws, "go.sum")); serr == nil {
			rep.LockfileStatus = append(rep.LockfileStatus, "go.mod: go.sum present")
		} else {
			rep.Alerts = append(rep.Alerts, supplyChainAlert{
				Type:        "lockfile_drift",
				Severity:    "medium",
				Ecosystem:   "golang",
				Package:     "go.mod",
				Manifest:    "go.mod",
				Detail:      "go.mod exists without go.sum cryptographic checksum file",
				Remediation: "Run `go mod tidy` and commit go.sum.",
			})
			rep.LockfileStatus = append(rep.LockfileStatus, "go.mod: missing go.sum")
		}
	}
	if licRaw, lerr := os.ReadFile(filepath.Join(ws, "LICENSE")); lerr == nil {
		upper := strings.ToUpper(string(licRaw[:min(len(licRaw), 1024)]))
		detected := "CUSTOM"
		switch {
		case strings.Contains(upper, "MIT LICENSE"):
			detected = "MIT"
		case strings.Contains(upper, "APACHE LICENSE"):
			detected = "Apache-2.0"
		case strings.Contains(upper, "GNU AFFERO"):
			detected = "AGPL-3.0"
		case strings.Contains(upper, "GNU GENERAL PUBLIC LICENSE"):
			detected = "GPL"
		case strings.Contains(upper, "BSD"):
			detected = "BSD"
		}
		rep.LicenseCounts[detected]++
		rep.Licenses = append(rep.Licenses, licenseEntry{
			Manifest: "LICENSE",
			Package:  "workspace-root",
			License:  detected,
			Risk:     classifyLicenseRisk(detected),
		})
	}

	sort.Slice(rep.Alerts, func(i, j int) bool {
		return severityRank(rep.Alerts[i].Severity) < severityRank(rep.Alerts[j].Severity)
	})
	rep.AlertCount = len(rep.Alerts)
	rep.DurationMs = time.Since(start).Milliseconds()
	return rep, nil
}

func formatSupplyChainAuditText(rep supplyChainAuditReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Advanced Supply-Chain Audit (%d packages analyzed in %dms): %d alert(s)\n",
		rep.TotalPackages, rep.DurationMs, rep.AlertCount)
	if len(rep.LockfileStatus) > 0 {
		fmt.Fprintf(&sb, "Lockfiles: %s\n", strings.Join(rep.LockfileStatus, " | "))
	}
	if len(rep.LicenseCounts) > 0 {
		var lics []string
		for k, v := range rep.LicenseCounts {
			lics = append(lics, fmt.Sprintf("%s=%d", k, v))
		}
		sort.Strings(lics)
		fmt.Fprintf(&sb, "Licenses: %s\n", strings.Join(lics, ", "))
	}
	for _, a := range rep.Alerts[:min(len(rep.Alerts), 20)] {
		fmt.Fprintf(&sb, "- [%s] (%s) %s in %s: %s\n",
			strings.ToUpper(a.Severity), a.Type, a.Package, a.Manifest, a.Detail)
	}
	return strings.TrimSpace(sb.String())
}

func (s *Server) handleAgentSupplyChain(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	rep, err := auditWorkspaceSupplyChain(ctx, ws)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, rep)
}
