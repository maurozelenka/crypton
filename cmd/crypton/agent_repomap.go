package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var reRepoMapIdent = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]{2,}`)

type repoMapEntry struct {
	File    string   `json:"file"`
	Rank    float64  `json:"rank"`
	InDeg   int      `json:"inDeg"`
	OutDeg  int      `json:"outDeg"`
	Symbols []string `json:"symbols"`
}

func repoMapToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "repo_map",
			"description": "Compute a Personalized PageRank architectural Repo-Map ranking the most interconnected files and key symbols for a query.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":     map[string]any{"type": "string", "description": "Optional task/query terms to personalize ranking."},
					"max_chars": map[string]any{"type": "integer", "description": "Character budget for rendered map (default 1400)."},
				},
			},
		},
	}
}

func (s *Server) computeRankedRepoMap(ctx context.Context, workspace, query string, maxFiles int) ([]repoMapEntry, error) {
	if maxFiles <= 0 {
		maxFiles = 18
	}
	idx, err := s.index.scan(ctx, workspace, false)
	if err != nil {
		return nil, err
	}
	if len(idx.Files) == 0 {
		return nil, nil
	}

	// Collect code files (cap at 250 for <40ms latency).
	nodes := make([]string, 0, min(len(idx.Files), 250))
	nodeSet := make(map[string]bool, 256)
	for _, f := range idx.Files {
		if !codeExt.MatchString(f) {
			continue
		}
		nf := filepath.ToSlash(f)
		if nodeSet[nf] {
			continue
		}
		nodeSet[nf] = true
		nodes = append(nodes, nf)
		if len(nodes) >= 250 {
			break
		}
	}
	if len(nodes) == 0 {
		return nil, nil
	}

	// Map declared symbol name -> declaring files and file -> compact symbol list.
	symDefs := make(map[string][]string, len(idx.Symbols))
	fileSyms := make(map[string][]string, len(nodes))
	for _, sym := range idx.Symbols {
		nf := filepath.ToSlash(sym.Path)
		if !nodeSet[nf] || len(sym.Name) < 3 {
			continue
		}
		symDefs[sym.Name] = append(symDefs[sym.Name], nf)
		if len(fileSyms[nf]) < 10 {
			fileSyms[nf] = append(fileSyms[nf], fmt.Sprintf("%s:%d", sym.Name, sym.Line))
		}
	}

	// Build directed dependency edges caller -> definer.
	outEdges := make(map[string]map[string]bool, len(nodes))
	inDeg := make(map[string]int, len(nodes))
	outDeg := make(map[string]int, len(nodes))
	for _, f := range nodes {
		outEdges[f] = map[string]bool{}
		full := filepath.Join(workspace, filepath.FromSlash(f))
		data, rerr := os.ReadFile(full)
		if rerr != nil {
			continue
		}
		if len(data) > 64*1024 {
			data = data[:64*1024]
		}
		seen := make(map[string]bool, 128)
		for _, tok := range reRepoMapIdent.FindAllString(string(data), -1) {
			if seen[tok] {
				continue
			}
			seen[tok] = true
			defs := symDefs[tok]
			if len(defs) == 0 || len(defs) > 6 {
				continue
			}
			for _, target := range defs {
				if target == f || outEdges[f][target] {
					continue
				}
				outEdges[f][target] = true
				outDeg[f]++
				inDeg[target]++
			}
		}
	}

	// Personalization vector boosted by query terms.
	qTerms := reRepoMapIdent.FindAllString(strings.ToLower(strings.TrimSpace(query)), -1)
	pers := make(map[string]float64, len(nodes))
	persSum := 0.0
	for _, f := range nodes {
		w := 1.0
		fl := strings.ToLower(f)
		symsLower := strings.ToLower(strings.Join(fileSyms[f], " "))
		for _, qt := range qTerms {
			if strings.Contains(fl, qt) {
				w += 4.0
			} else if strings.Contains(symsLower, qt) {
				w += 2.5
			}
		}
		pers[f] = w
		persSum += w
	}
	for _, f := range nodes {
		pers[f] /= persSum
	}

	// Iterative Personalized PageRank (12 iterations, damping 0.85).
	const damping = 0.85
	rank := make(map[string]float64, len(nodes))
	next := make(map[string]float64, len(nodes))
	for _, f := range nodes {
		rank[f] = pers[f]
	}
	for iter := 0; iter < 12; iter++ {
		dangling := 0.0
		for _, f := range nodes {
			if outDeg[f] == 0 {
				dangling += rank[f]
			}
			next[f] = (1.0-damping)*pers[f] + damping*dangling*0
		}
		for _, f := range nodes {
			next[f] = (1.0-damping)*pers[f] + damping*dangling*pers[f]
		}
		for _, src := range nodes {
			deg := outDeg[src]
			if deg == 0 {
				continue
			}
			share := damping * rank[src] / float64(deg)
			for dst := range outEdges[src] {
				next[dst] += share
			}
		}
		for _, f := range nodes {
			rank[f] = next[f]
		}
	}

	entries := make([]repoMapEntry, 0, len(nodes))
	for _, f := range nodes {
		entries = append(entries, repoMapEntry{
			File:    f,
			Rank:    rank[f],
			InDeg:   inDeg[f],
			OutDeg:  outDeg[f],
			Symbols: fileSyms[f],
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Rank != entries[j].Rank {
			return entries[i].Rank > entries[j].Rank
		}
		return entries[i].InDeg > entries[j].InDeg
	})
	if len(entries) > maxFiles {
		entries = entries[:maxFiles]
	}
	return entries, nil
}

func (s *Server) renderRankedRepoMap(ctx context.Context, workspace, query string, maxChars int) string {
	if maxChars <= 0 {
		maxChars = 1400
	}
	entries, err := s.computeRankedRepoMap(ctx, workspace, query, 20)
	if err != nil || len(entries) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("[Ranked Repo-Map (PageRank)]")
	for _, e := range entries {
		line := fmt.Sprintf("\n%s (in=%d)", e.File, e.InDeg)
		if len(e.Symbols) > 0 {
			limit := len(e.Symbols)
			if limit > 6 {
				limit = 6
			}
			line += " :: " + strings.Join(e.Symbols[:limit], ", ")
		}
		if sb.Len()+len(line) > maxChars {
			break
		}
		sb.WriteString(line)
	}
	return sb.String()
}

func (s *Server) handleAgentRepoMap(w http.ResponseWriter, r *http.Request) {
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
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	entries, err := s.computeRankedRepoMap(r.Context(), ws, q, 25)
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"entries":  entries,
		"rendered": s.renderRankedRepoMap(r.Context(), ws, q, 1800),
	})
}
