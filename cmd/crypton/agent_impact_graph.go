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
	"sort"
	"strings"
	"time"
)

type impactNode struct {
	File        string   `json:"file"`
	Depth       int      `json:"depth"`
	IsTest      bool     `json:"isTest"`
	RiskSignals []string `json:"riskSignals,omitempty"`
}

type impactAnalysisReport struct {
	Workspace        string       `json:"workspace"`
	Targets          []string     `json:"targets"`
	MaxDepth         int          `json:"maxDepth"`
	TotalFilesParsed int          `json:"totalFilesParsed"`
	DurationMs       int64        `json:"durationMs"`
	DirectImporters  []string     `json:"directImporters"`
	Impacted         []impactNode `json:"impacted"`
	RecommendedTests []string     `json:"recommendedTests"`
	SecurityHotspots []string     `json:"securityHotspots,omitempty"`
	BlastRadiusScore string       `json:"blastRadiusScore"` // "LOW" | "MEDIUM" | "HIGH" | "CRITICAL"
	MermaidGraph     string       `json:"mermaidGraph"`
}

var (
	jsImportRe   = regexp.MustCompile(`(?:import\s+(?:[^'"]+?\s+from\s+)?|export\s+[^'"]+?\s+from\s+|require\s*\(\s*|import\s*\(\s*)['"]([^'"]+)['"]`)
	pyFromImpRe  = regexp.MustCompile(`^\s*from\s+(\.+[A-Za-z0-9_\.]*|[A-Za-z0-9_\.]+)\s+import\s+`)
	pyBareImpRe  = regexp.MustCompile(`^\s*import\s+([A-Za-z0-9_\.,\s]+)`)
	goPkgDeclRe  = regexp.MustCompile(`^\s*package\s+([A-Za-z_][A-Za-z0-9_]*)`)
	goSingleImp  = regexp.MustCompile(`^\s*import\s+(?:[A-Za-z_\.]+\s+)?"([^"]+)"`)
	goQuotedImp  = regexp.MustCompile(`^\s*(?:[A-Za-z_\.]+\s+)?"([^"]+)"`)
	impactSecCue = regexp.MustCompile(`(?i)\b(?:auth|jwt|oauth|session|token|crypto|tls|password|secret|rbac|policy|firewall|sanitize|sql|exec|middleware|handler|route)\b`)
)

func isTestFilePath(rel string) bool {
	lower := strings.ToLower(rel)
	base := filepath.Base(lower)
	return strings.HasSuffix(lower, "_test.go") ||
		strings.Contains(base, ".test.") ||
		strings.Contains(base, ".spec.") ||
		strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py") ||
		strings.HasSuffix(base, "_test.py")
}

func readGoModulePath(workspaceRoot string) string {
	raw, err := os.ReadFile(filepath.Join(workspaceRoot, "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}
	return ""
}

func resolveRelativeJSImport(fromRel, spec string, fileSet map[string]bool) string {
	if !strings.HasPrefix(spec, ".") {
		return ""
	}
	baseDir := filepath.ToSlash(filepath.Dir(fromRel))
	joined := filepath.ToSlash(filepath.Clean(filepath.Join(baseDir, spec)))
	if fileSet[joined] {
		return joined
	}
	exts := []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".json"}
	for _, ext := range exts {
		if fileSet[joined+ext] {
			return joined + ext
		}
	}
	for _, idx := range []string{"/index.ts", "/index.tsx", "/index.js", "/index.jsx"} {
		if fileSet[joined+idx] {
			return joined + idx
		}
	}
	return ""
}

func resolvePythonImport(fromRel, spec string, fileSet map[string]bool) string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return ""
	}
	if strings.HasPrefix(spec, ".") {
		dots := 0
		for dots < len(spec) && spec[dots] == '.' {
			dots++
		}
		rest := strings.ReplaceAll(spec[dots:], ".", "/")
		dir := filepath.ToSlash(filepath.Dir(fromRel))
		for i := 1; i < dots; i++ {
			dir = filepath.ToSlash(filepath.Dir(dir))
		}
		cand := filepath.ToSlash(filepath.Clean(filepath.Join(dir, rest)))
		if fileSet[cand+".py"] {
			return cand + ".py"
		}
		if fileSet[cand+"/__init__.py"] {
			return cand + "/__init__.py"
		}
		return ""
	}
	slashed := strings.ReplaceAll(spec, ".", "/")
	if fileSet[slashed+".py"] {
		return slashed + ".py"
	}
	if fileSet[slashed+"/__init__.py"] {
		return slashed + "/__init__.py"
	}
	return ""
}

// analyzeWorkspaceImpact builds a pure-Go dependency graph across Go, JS/TS, and Python files
// and runs BFS from the target file(s) to compute exact direct importers, transitive blast radius,
// security hotspot proximity, recommended tests, and a Mermaid dependency diagram.
func analyzeWorkspaceImpact(ctx context.Context, workspaceRoot string, rawTargets []string, maxDepth int) (impactAnalysisReport, error) {
	start := time.Now()
	root := strings.TrimSpace(workspaceRoot)
	if root == "" {
		return impactAnalysisReport{}, fmt.Errorf("no workspace selected")
	}
	if maxDepth <= 0 {
		maxDepth = 3
	}
	if maxDepth > 6 {
		maxDepth = 6
	}

	var targets []string
	targetSet := map[string]bool{}
	for _, rt := range rawTargets {
		clean := filepath.ToSlash(strings.TrimSpace(rt))
		clean = strings.TrimPrefix(clean, "./")
		if clean == "" {
			continue
		}
		if _, err := safeWorkspacePath(root, clean); err != nil {
			return impactAnalysisReport{}, fmt.Errorf("invalid target path %q: %w", rt, err)
		}
		if !targetSet[clean] {
			targetSet[clean] = true
			targets = append(targets, clean)
		}
	}
	if len(targets) == 0 {
		return impactAnalysisReport{}, fmt.Errorf("at least one target file path is required")
	}

	// Step 1: Collect source files across workspace.
	var files []string
	fileSet := map[string]bool{}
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
			if p != root && (skipDirs[name] || name == "coverage" || name == ".idea" || name == ".vscode") {
				return filepath.SkipDir
			}
			return nil
		}
		if len(files) >= 3000 {
			return filepath.SkipAll
		}
		ext := strings.ToLower(filepath.Ext(name))
		switch ext {
		case ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".py":
		default:
			return nil
		}
		if info, serr := d.Info(); serr == nil && info.Size() > 512*1024 {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		files = append(files, relSlash)
		fileSet[relSlash] = true
		return nil
	})

	goModule := readGoModulePath(root)
	// Map Go package directory -> files in that package.
	goDirFiles := map[string][]string{}
	goDirTests := map[string][]string{}
	for _, f := range files {
		if strings.HasSuffix(strings.ToLower(f), ".go") {
			dir := filepath.ToSlash(filepath.Dir(f))
			if isTestFilePath(f) {
				goDirTests[dir] = append(goDirTests[dir], f)
			} else {
				goDirFiles[dir] = append(goDirFiles[dir], f)
			}
		}
	}

	// revAdj[dep] = list of files that import dep.
	revAdj := map[string]map[string]bool{}
	addEdge := func(importer, dep string) {
		if importer == "" || dep == "" || importer == dep {
			return
		}
		if revAdj[dep] == nil {
			revAdj[dep] = map[string]bool{}
		}
		revAdj[dep][importer] = true
	}

	// Track security risk cues per file.
	fileRiskSignals := map[string][]string{}

	for _, rel := range files {
		if ctx.Err() != nil {
			break
		}
		abs := filepath.Join(root, filepath.FromSlash(rel))
		f, err := os.Open(abs)
		if err != nil {
			continue
		}
		var head [256]byte
		n, _ := f.Read(head[:])
		if n == 0 || bytes.IndexByte(head[:n], 0) >= 0 {
			f.Close()
			continue
		}
		_, _ = f.Seek(0, 0)

		ext := strings.ToLower(filepath.Ext(rel))
		inGoImportBlock := false
		riskSeen := map[string]bool{}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 32*1024), 256*1024)
		lineCount := 0
		for sc.Scan() {
			lineCount++
			line := sc.Text()
			if lineCount <= 400 {
				if m := impactSecCue.FindString(line); m != "" {
					kw := strings.ToLower(m)
					if !riskSeen[kw] && len(riskSeen) < 4 {
						riskSeen[kw] = true
						fileRiskSignals[rel] = append(fileRiskSignals[rel], kw)
					}
				}
			}
			switch ext {
			case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs":
				for _, m := range jsImportRe.FindAllStringSubmatch(line, -1) {
					if dep := resolveRelativeJSImport(rel, m[1], fileSet); dep != "" {
						addEdge(rel, dep)
					}
				}
			case ".py":
				if m := pyFromImpRe.FindStringSubmatch(line); m != nil {
					if dep := resolvePythonImport(rel, m[1], fileSet); dep != "" {
						addEdge(rel, dep)
					}
				} else if m := pyBareImpRe.FindStringSubmatch(line); m != nil {
					for _, part := range strings.Split(m[1], ",") {
						mod := strings.Fields(strings.TrimSpace(part))
						if len(mod) > 0 {
							if dep := resolvePythonImport(rel, mod[0], fileSet); dep != "" {
								addEdge(rel, dep)
							}
						}
					}
				}
			case ".go":
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "import (") {
					inGoImportBlock = true
					continue
				}
				if inGoImportBlock {
					if trimmed == ")" {
						inGoImportBlock = false
						continue
					}
					if m := goQuotedImp.FindStringSubmatch(trimmed); m != nil && goModule != "" && strings.HasPrefix(m[1], goModule+"/") {
						subPkg := strings.TrimPrefix(m[1], goModule+"/")
						for _, targetFile := range goDirFiles[subPkg] {
							addEdge(rel, targetFile)
						}
					}
				} else if m := goSingleImp.FindStringSubmatch(trimmed); m != nil && goModule != "" && strings.HasPrefix(m[1], goModule+"/") {
					subPkg := strings.TrimPrefix(m[1], goModule+"/")
					for _, targetFile := range goDirFiles[subPkg] {
						addEdge(rel, targetFile)
					}
				}
			}
		}
		f.Close()
	}

	// For Go files in the same package directory, connect package siblings & package tests.
	for dir, nonTests := range goDirFiles {
		tests := goDirTests[dir]
		for _, src := range nonTests {
			for _, tst := range tests {
				addEdge(tst, src)
			}
			// Connect same-package Go files only when a target is in this dir, via direct package coupling.
			if targetSet[src] {
				for _, peer := range nonTests {
					if peer != src {
						addEdge(peer, src)
					}
				}
			}
		}
	}

	// Step 2: BFS traversal over revAdj from all targets.
	type queueItem struct {
		file  string
		depth int
	}
	visited := map[string]int{}
	queue := make([]queueItem, 0, len(targets))
	for _, tgt := range targets {
		visited[tgt] = 0
		queue = append(queue, queueItem{file: tgt, depth: 0})
	}

	var directImporters []string
	var impacted []impactNode
	testSet := map[string]bool{}
	hotspotSet := map[string]bool{}
	type edgePair struct{ from, to string }
	var mermaidEdges []edgePair

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.depth >= maxDepth {
			continue
		}
		importers := make([]string, 0, len(revAdj[cur.file]))
		for imp := range revAdj[cur.file] {
			importers = append(importers, imp)
		}
		sort.Strings(importers)
		for _, imp := range importers {
			if len(mermaidEdges) < 28 {
				mermaidEdges = append(mermaidEdges, edgePair{from: imp, to: cur.file})
			}
			if _, seen := visited[imp]; seen {
				continue
			}
			nextDepth := cur.depth + 1
			visited[imp] = nextDepth
			isTst := isTestFilePath(imp)
			sigs := fileRiskSignals[imp]
			if nextDepth == 1 && !isTst {
				directImporters = append(directImporters, imp)
			}
			if isTst {
				testSet[imp] = true
			} else if len(sigs) > 0 {
				hotspotSet[imp] = true
			}
			impacted = append(impacted, impactNode{
				File:        imp,
				Depth:       nextDepth,
				IsTest:      isTst,
				RiskSignals: sigs,
			})
			queue = append(queue, queueItem{file: imp, depth: nextDepth})
		}
	}

	// Include target's own risk cues and direct sibling tests (e.g. foo.ts -> foo.test.ts).
	for _, tgt := range targets {
		if len(fileRiskSignals[tgt]) > 0 {
			hotspotSet[tgt] = true
		}
		baseNoExt := strings.TrimSuffix(tgt, filepath.Ext(tgt))
		for _, f := range files {
			if isTestFilePath(f) && strings.HasPrefix(f, baseNoExt) {
				testSet[f] = true
			}
		}
	}

	sort.Slice(impacted, func(i, j int) bool {
		if impacted[i].Depth != impacted[j].Depth {
			return impacted[i].Depth < impacted[j].Depth
		}
		return impacted[i].File < impacted[j].File
	})
	recTests := make([]string, 0, len(testSet))
	for k := range testSet {
		recTests = append(recTests, k)
	}
	sort.Strings(recTests)
	hotspots := make([]string, 0, len(hotspotSet))
	for k := range hotspotSet {
		hotspots = append(hotspots, k)
	}
	sort.Strings(hotspots)

	nonTestImpacted := 0
	for _, n := range impacted {
		if !n.IsTest {
			nonTestImpacted++
		}
	}
	score := "LOW"
	switch {
	case nonTestImpacted >= 15 || len(hotspots) >= 6:
		score = "CRITICAL"
	case nonTestImpacted >= 7 || len(hotspots) >= 3:
		score = "HIGH"
	case nonTestImpacted >= 2 || len(hotspots) >= 1:
		score = "MEDIUM"
	}

	// Build compact Mermaid diagram.
	var mb strings.Builder
	mb.WriteString("flowchart RL\n")
	nodeIDs := map[string]string{}
	idFor := func(path string) string {
		if id, ok := nodeIDs[path]; ok {
			return id
		}
		id := fmt.Sprintf("N%d", len(nodeIDs)+1)
		nodeIDs[path] = id
		label := strings.ReplaceAll(path, `"`, `'`)
		if targetSet[path] {
			fmt.Fprintf(&mb, "  %s[\"%s (TARGET)\"]\n", id, label)
		} else {
			fmt.Fprintf(&mb, "  %s[\"%s\"]\n", id, label)
		}
		return id
	}
	for _, tgt := range targets {
		idFor(tgt)
	}
	for _, e := range mermaidEdges {
		fmt.Fprintf(&mb, "  %s --> %s\n", idFor(e.from), idFor(e.to))
	}

	return impactAnalysisReport{
		Workspace:        root,
		Targets:          targets,
		MaxDepth:         maxDepth,
		TotalFilesParsed: len(files),
		DurationMs:       time.Since(start).Milliseconds(),
		DirectImporters:  directImporters,
		Impacted:         impacted,
		RecommendedTests: recTests,
		SecurityHotspots: hotspots,
		BlastRadiusScore: score,
		MermaidGraph:     strings.TrimSpace(mb.String()),
	}, nil
}

func formatImpactAnalysisText(rep impactAnalysisReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Dependency Impact & Blast-Radius Analysis (%d source files parsed in %dms)\n", rep.TotalFilesParsed, rep.DurationMs)
	fmt.Fprintf(&sb, "Targets: %s | Blast Radius: %s | Direct Importers: %d | Total Impacted: %d\n",
		strings.Join(rep.Targets, ", "), rep.BlastRadiusScore, len(rep.DirectImporters), len(rep.Impacted))
	if len(rep.DirectImporters) > 0 {
		sb.WriteString("\nDirect Importers (Depth 1):\n")
		for _, f := range rep.DirectImporters[:min(len(rep.DirectImporters), 20)] {
			fmt.Fprintf(&sb, "- %s\n", f)
		}
	}
	if len(rep.SecurityHotspots) > 0 {
		sb.WriteString("\nSecurity-Sensitive Files in Blast Radius:\n")
		for _, h := range rep.SecurityHotspots[:min(len(rep.SecurityHotspots), 12)] {
			fmt.Fprintf(&sb, "- %s\n", h)
		}
	}
	if len(rep.RecommendedTests) > 0 {
		sb.WriteString("\nRecommended Tests to Run:\n")
		for _, tst := range rep.RecommendedTests[:min(len(rep.RecommendedTests), 15)] {
			fmt.Fprintf(&sb, "- %s\n", tst)
		}
	}
	return strings.TrimSpace(sb.String())
}

func (s *Server) handleAgentImpact(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	var paths []string
	if p := strings.TrimSpace(r.URL.Query().Get("path")); p != "" {
		paths = append(paths, p)
	}
	maxDepth := 3
	if r.Method == http.MethodPost {
		var body struct {
			Workspace string   `json:"workspace"`
			Path      string   `json:"path"`
			Paths     []string `json:"paths"`
			MaxDepth  int      `json:"maxDepth"`
		}
		if err := readJSONBody(r, &body); err == nil {
			if strings.TrimSpace(body.Workspace) != "" {
				ws = strings.TrimSpace(body.Workspace)
			}
			if strings.TrimSpace(body.Path) != "" {
				paths = append(paths, body.Path)
			}
			paths = append(paths, body.Paths...)
			if body.MaxDepth > 0 {
				maxDepth = body.MaxDepth
			}
		}
	}
	rep, err := analyzeWorkspaceImpact(r.Context(), ws, paths, maxDepth)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, rep)
}
