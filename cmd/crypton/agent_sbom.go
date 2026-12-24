package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type sbomComponent struct {
	Name      string   `json:"name"`
	Version   string   `json:"version"`
	Ecosystem string   `json:"ecosystem"` // golang | npm | pypi | cargo | oci
	PURL      string   `json:"purl"`
	Manifest  string   `json:"manifest"`
	DevOnly   bool     `json:"devOnly,omitempty"`
	Flags     []string `json:"flags,omitempty"` // unpinned | latest_tag | insecure_source
}

type sbomReport struct {
	Workspace  string          `json:"workspace"`
	Generated  string          `json:"generated"`
	Total      int             `json:"total"`
	RiskyCount int             `json:"riskyCount"`
	ByEco      map[string]int  `json:"byEcosystem"`
	Components []sbomComponent `json:"components"`
}

func buildPURL(eco, name, version string) string {
	cleanName := strings.TrimPrefix(strings.TrimSpace(name), "/")
	cleanVer := strings.TrimSpace(version)
	if cleanVer == "" {
		return fmt.Sprintf("pkg:%s/%s", eco, cleanName)
	}
	return fmt.Sprintf("pkg:%s/%s@%s", eco, cleanName, cleanVer)
}

func parseGoMod(abs, rel string) []sbomComponent {
	f, err := os.Open(abs)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []sbomComponent
	inBlock := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "require (") {
			inBlock = true
			continue
		}
		if inBlock && line == ")" {
			inBlock = false
			continue
		}
		if strings.HasPrefix(line, "require ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "require "))
		} else if !inBlock {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name, ver := fields[0], fields[1]
		out = append(out, sbomComponent{
			Name:      name,
			Version:   ver,
			Ecosystem: "golang",
			PURL:      buildPURL("golang", name, ver),
			Manifest:  rel,
		})
	}
	return out
}

func parsePackageJSON(abs, rel string) []sbomComponent {
	raw, err := os.ReadFile(abs)
	if err != nil {
		return nil
	}
	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if json.Unmarshal(raw, &pkg) != nil {
		return nil
	}
	var out []sbomComponent
	addMap := func(m map[string]string, dev bool) {
		for name, ver := range m {
			v := strings.TrimSpace(ver)
			var flags []string
			lower := strings.ToLower(v)
			if v == "*" || lower == "latest" || v == "" {
				flags = append(flags, "unpinned")
			}
			if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "git+http://") {
				flags = append(flags, "insecure_source")
			}
			cleanVer := strings.TrimLeft(v, "^~>=< ")
			out = append(out, sbomComponent{
				Name:      name,
				Version:   v,
				Ecosystem: "npm",
				PURL:      buildPURL("npm", name, cleanVer),
				Manifest:  rel,
				DevOnly:   dev,
				Flags:     flags,
			})
		}
	}
	addMap(pkg.Dependencies, false)
	addMap(pkg.DevDependencies, true)
	return out
}

func parseRequirementsTxt(abs, rel string) []sbomComponent {
	f, err := os.Open(abs)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []sbomComponent
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") {
			continue
		}
		if idx := strings.Index(line, " #"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		name, ver := line, ""
		var flags []string
		if parts := strings.SplitN(line, "==", 2); len(parts) == 2 {
			name = strings.TrimSpace(parts[0])
			ver = strings.TrimSpace(parts[1])
		} else if idx := strings.IndexAny(line, ">=<~! "); idx > 0 {
			name = strings.TrimSpace(line[:idx])
			ver = strings.TrimSpace(line[idx:])
			flags = append(flags, "unpinned")
		} else {
			flags = append(flags, "unpinned")
		}
		if name == "" {
			continue
		}
		out = append(out, sbomComponent{
			Name:      name,
			Version:   ver,
			Ecosystem: "pypi",
			PURL:      buildPURL("pypi", name, ver),
			Manifest:  rel,
			Flags:     flags,
		})
	}
	return out
}

func parseCargoToml(abs, rel string) []sbomComponent {
	f, err := os.Open(abs)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []sbomComponent
	inDeps := false
	isDev := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			lower := strings.ToLower(line)
			inDeps = lower == "[dependencies]" || lower == "[dev-dependencies]"
			isDev = lower == "[dev-dependencies]"
			continue
		}
		if !inDeps {
			continue
		}
		kv := strings.SplitN(line, "=", 2)
		if len(kv) != 2 {
			continue
		}
		name := strings.TrimSpace(kv[0])
		val := strings.Trim(strings.TrimSpace(kv[1]), `"'`)
		if strings.HasPrefix(val, "{") {
			if idx := strings.Index(val, "version"); idx >= 0 {
				sub := val[idx:]
				if q1 := strings.IndexByte(sub, '"'); q1 >= 0 {
					if q2 := strings.IndexByte(sub[q1+1:], '"'); q2 >= 0 {
						val = sub[q1+1 : q1+1+q2]
					}
				}
			}
		}
		var flags []string
		if val == "*" || val == "" {
			flags = append(flags, "unpinned")
		}
		out = append(out, sbomComponent{
			Name:      name,
			Version:   val,
			Ecosystem: "cargo",
			PURL:      buildPURL("cargo", name, val),
			Manifest:  rel,
			DevOnly:   isDev,
			Flags:     flags,
		})
	}
	return out
}

func parseDockerfileImages(abs, rel string) []sbomComponent {
	f, err := os.Open(abs)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []sbomComponent
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if len(line) < 5 || !strings.EqualFold(line[:5], "FROM ") {
			continue
		}
		fields := strings.Fields(line[5:])
		image := ""
		for _, tok := range fields {
			if strings.HasPrefix(tok, "--") {
				continue
			}
			image = tok
			break
		}
		if image == "" || strings.EqualFold(image, "scratch") {
			continue
		}
		name, ver := image, "latest"
		var flags []string
		if strings.Contains(image, "@sha256:") {
			parts := strings.SplitN(image, "@", 2)
			name, ver = parts[0], parts[1]
		} else if idx := strings.LastIndex(image, ":"); idx > strings.LastIndex(image, "/") {
			name, ver = image[:idx], image[idx+1:]
			if strings.EqualFold(ver, "latest") {
				flags = append(flags, "latest_tag")
			}
		} else {
			flags = append(flags, "latest_tag")
		}
		out = append(out, sbomComponent{
			Name:      name,
			Version:   ver,
			Ecosystem: "oci",
			PURL:      buildPURL("oci", name, ver),
			Manifest:  rel,
			Flags:     flags,
		})
	}
	return out
}

func buildWorkspaceSBOM(ctx context.Context, workspaceRoot string) (sbomReport, error) {
	root := strings.TrimSpace(workspaceRoot)
	if root == "" {
		return sbomReport{}, fmt.Errorf("no workspace selected")
	}
	var components []sbomComponent
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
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
			if p != root && (skipDirs[name] || name == "coverage") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		lower := strings.ToLower(name)
		switch {
		case lower == "go.mod":
			components = append(components, parseGoMod(p, relSlash)...)
		case lower == "package.json":
			components = append(components, parsePackageJSON(p, relSlash)...)
		case lower == "requirements.txt" || (strings.HasPrefix(lower, "requirements") && strings.HasSuffix(lower, ".txt")):
			components = append(components, parseRequirementsTxt(p, relSlash)...)
		case lower == "cargo.toml":
			components = append(components, parseCargoToml(p, relSlash)...)
		case lower == "dockerfile" || strings.HasPrefix(lower, "dockerfile."):
			components = append(components, parseDockerfileImages(p, relSlash)...)
		}
		return nil
	})

	sort.Slice(components, func(i, j int) bool {
		if len(components[i].Flags) != len(components[j].Flags) {
			return len(components[i].Flags) > len(components[j].Flags)
		}
		if components[i].Ecosystem != components[j].Ecosystem {
			return components[i].Ecosystem < components[j].Ecosystem
		}
		return components[i].Name < components[j].Name
	})

	byEco := map[string]int{}
	risky := 0
	for _, c := range components {
		byEco[c.Ecosystem]++
		if len(c.Flags) > 0 {
			risky++
		}
	}

	return sbomReport{
		Workspace:  root,
		Generated:  time.Now().UTC().Format(time.RFC3339),
		Total:      len(components),
		RiskyCount: risky,
		ByEco:      byEco,
		Components: components,
	}, nil
}

// renderCycloneDX15 outputs a valid CycloneDX 1.5 JSON SBOM suitable for EU CRA / NIS2 / ISO compliance.
func renderCycloneDX15(rep sbomReport) map[string]any {
	comps := make([]map[string]any, 0, len(rep.Components))
	for _, c := range rep.Components {
		compType := "library"
		if c.Ecosystem == "oci" {
			compType = "container"
		}
		entry := map[string]any{
			"type":    compType,
			"name":    c.Name,
			"version": c.Version,
			"purl":    c.PURL,
			"properties": []map[string]string{
				{"name": "crypton:manifest", "value": c.Manifest},
				{"name": "crypton:ecosystem", "value": c.Ecosystem},
			},
		}
		if len(c.Flags) > 0 {
			props := entry["properties"].([]map[string]string)
			props = append(props, map[string]string{"name": "crypton:riskFlags", "value": strings.Join(c.Flags, ",")})
			entry["properties"] = props
		}
		comps = append(comps, entry)
	}
	return map[string]any{
		"bomFormat":   "CycloneDX",
		"specVersion": "1.5",
		"version":     1,
		"metadata": map[string]any{
			"timestamp": rep.Generated,
			"tools": []map[string]string{
				{
					"vendor":  "Crypton",
					"name":    "Crypton Cybersecurity AI",
					"version": appVersion,
				},
			},
			"component": map[string]string{
				"type": "application",
				"name": filepath.Base(rep.Workspace),
			},
		},
		"components": comps,
	}
}

func formatDependencyAuditText(ctx context.Context, rep sbomReport, checkPkg string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Workspace SBOM Inventory: %d components (%d with hygiene risk flags).\n", rep.Total, rep.RiskyCount)
	if len(rep.ByEco) > 0 {
		ecos := make([]string, 0, len(rep.ByEco))
		for k, v := range rep.ByEco {
			ecos = append(ecos, fmt.Sprintf("%s=%d", k, v))
		}
		sort.Strings(ecos)
		fmt.Fprintf(&sb, "Ecosystems: %s\n", strings.Join(ecos, ", "))
	}

	target := strings.ToLower(strings.TrimSpace(checkPkg))
	if target != "" {
		sb.WriteString("\nPackage Reachability Check for '" + checkPkg + "':\n")
		matched := 0
		for _, c := range rep.Components {
			if strings.Contains(strings.ToLower(c.Name), target) {
				matched++
				fmt.Fprintf(&sb, "- FOUND in %s: %s@%s (%s)", c.Manifest, c.Name, c.Version, c.PURL)
				if len(c.Flags) > 0 {
					fmt.Fprintf(&sb, " [flags: %s]", strings.Join(c.Flags, ", "))
				}
				sb.WriteByte('\n')
			}
		}
		if matched == 0 {
			sb.WriteString("- Not declared directly in scanned manifests (go.mod, package.json, requirements.txt, Cargo.toml, Dockerfile).\n")
		} else {
			searchOut, searchSum := workspaceSearchFilesContext(ctx, rep.Workspace, checkPkg, "", false)
			fmt.Fprintf(&sb, "\nCodebase import/reference trace (%s):\n%s\n", searchSum, headTailTrim(searchOut, 1800, 1200))
		}
		return strings.TrimRight(sb.String(), "\n")
	}

	if rep.RiskyCount > 0 {
		sb.WriteString("\nComponents with supply-chain hygiene flags:\n")
		shown := 0
		for _, c := range rep.Components {
			if len(c.Flags) == 0 {
				continue
			}
			shown++
			if shown > 25 {
				break
			}
			fmt.Fprintf(&sb, "- [%s] %s@%s (%s) -> %s\n", c.Ecosystem, c.Name, c.Version, c.Manifest, strings.Join(c.Flags, ", "))
		}
	}
	sb.WriteString("\nSample declared dependencies:\n")
	limit := min(len(rep.Components), 30)
	for i := 0; i < limit; i++ {
		c := rep.Components[i]
		fmt.Fprintf(&sb, "- %s (%s) %s [%s]\n", c.Name, c.Version, c.PURL, c.Manifest)
	}
	if len(rep.Components) > limit {
		fmt.Fprintf(&sb, "... and %d more (use check_package to trace a specific dependency or export CycloneDX via /api/agent/sbom).", len(rep.Components)-limit)
	}
	return strings.TrimRight(sb.String(), "\n")
}

func (s *Server) handleAgentSBOM(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	if ws == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	rep, err := buildWorkspaceSBOM(ctx, ws)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "cyclonedx" {
		w.Header().Set("Content-Disposition", `attachment; filename="crypton-sbom.cdx.json"`)
		sendJSON(w, http.StatusOK, renderCycloneDX15(rep))
		return
	}
	sendJSON(w, http.StatusOK, rep)
}
