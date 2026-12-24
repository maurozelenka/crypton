package main

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type omniSearchHit struct {
	Kind     string `json:"kind"` // file | symbol | finding | memory | turn | rule | skill
	ID       string `json:"id"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Score    int    `json:"score"`
}

type omniSearchReport struct {
	Workspace  string          `json:"workspace"`
	Query      string          `json:"query"`
	DurationMs int64           `json:"durationMs"`
	TotalHits  int             `json:"totalHits"`
	Counts     map[string]int  `json:"counts"`
	Hits       []omniSearchHit `json:"hits"`
}

func scoreOmniMatch(tokens []string, fields ...string) int {
	if len(tokens) == 0 {
		return 0
	}
	joined := strings.ToLower(strings.Join(fields, " "))
	primary := ""
	if len(fields) > 0 {
		primary = strings.ToLower(fields[0])
	}
	score := 0
	matchedTokens := 0
	for _, tok := range tokens {
		if strings.Contains(primary, tok) {
			score += 30
			if primary == tok {
				score += 25
			}
			matchedTokens++
		} else if strings.Contains(joined, tok) {
			score += 14
			matchedTokens++
		}
	}
	if matchedTokens == 0 {
		return 0
	}
	if matchedTokens == len(tokens) {
		score += 20
	}
	return score
}

// omniSearchWorkspace fans out in parallel across 6 workspace data sources (project files/symbols,
// security findings ledger, persistent memory facts, persisted turn journal, active SAST/custom rules,
// and built-in/workspace skills) in milliseconds to give agents and users instant cross-cutting context.
func (s *Server) omniSearchWorkspace(ctx context.Context, workspaceRoot, query string, limit int) omniSearchReport {
	var ic *indexCache
	if s != nil {
		ic = &s.index
	}
	return omniSearchWithCache(ctx, ic, workspaceRoot, query, limit)
}

func omniSearchWithCache(ctx context.Context, idxCache *indexCache, workspaceRoot, query string, limit int) omniSearchReport {
	start := time.Now()
	q := strings.TrimSpace(query)
	ws := strings.TrimSpace(workspaceRoot)
	if limit <= 0 || limit > 80 {
		limit = 30
	}
	rawTokens := strings.Fields(strings.ToLower(q))
	tokens := make([]string, 0, len(rawTokens))
	for _, t := range rawTokens {
		if len(t) >= 2 {
			tokens = append(tokens, t)
		}
	}
	if len(tokens) == 0 && q != "" {
		tokens = []string{strings.ToLower(q)}
	}

	rep := omniSearchReport{
		Workspace: ws,
		Query:     q,
		Counts:    map[string]int{},
	}
	if len(tokens) == 0 {
		rep.DurationMs = time.Since(start).Milliseconds()
		return rep
	}

	var mu sync.Mutex
	var all []omniSearchHit
	addHits := func(items []omniSearchHit) {
		if len(items) == 0 {
			return
		}
		mu.Lock()
		all = append(all, items...)
		mu.Unlock()
	}

	var wg sync.WaitGroup

	// 1. Project files & symbols (from cached index).
	if ws != "" && idxCache != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			idx, err := idxCache.scan(ctx, ws, false)
			if err != nil {
				return
			}
			var local []omniSearchHit
			for _, f := range idx.Files {
				if sc := scoreOmniMatch(tokens, f); sc > 0 {
					local = append(local, omniSearchHit{
						Kind:  "file",
						ID:    f,
						Title: f,
						File:  f,
						Line:  1,
						Score: sc,
					})
				}
			}
			for _, sym := range idx.Symbols {
				if sc := scoreOmniMatch(tokens, sym.Name, sym.Path, sym.Kind); sc > 0 {
					local = append(local, omniSearchHit{
						Kind:     "symbol",
						ID:       fmt.Sprintf("%s:%d:%s", sym.Path, sym.Line, sym.Name),
						Title:    sym.Name,
						Subtitle: fmt.Sprintf("%s in %s:%d", sym.Kind, sym.Path, sym.Line),
						File:     sym.Path,
						Line:     sym.Line,
						Score:    sc + 5,
					})
				}
			}
			addHits(local)
		}()
	}

	// 2. Security findings ledger.
	wg.Add(1)
	go func() {
		defer wg.Done()
		var local []omniSearchHit
		for _, f := range defaultFindings.list(ws) {
			if sc := scoreOmniMatch(tokens, f.Title, f.ID, f.CWE, f.OWASP, f.File, f.Evidence, f.Status); sc > 0 {
				lineNo, _ := parseFindingLineRange(f.Lines)
				local = append(local, omniSearchHit{
					Kind:     "finding",
					ID:       f.ID,
					Title:    fmt.Sprintf("[%s] %s", strings.ToUpper(f.Severity), f.Title),
					Subtitle: fmt.Sprintf("%s · %s · %s", f.Status, f.CWE, f.File),
					File:     f.File,
					Line:     lineNo,
					Score:    sc + 8,
				})
			}
		}
		addHits(local)
	}()

	// 3. Persistent cross-session workspace memory.
	if ws != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var local []omniSearchHit
			for _, m := range loadWorkspaceMemoryFacts(ws) {
				if sc := scoreOmniMatch(tokens, m.Key, m.Value, m.Category, m.Evidence); sc > 0 {
					local = append(local, omniSearchHit{
						Kind:     "memory",
						ID:       m.ID,
						Title:    m.Key,
						Subtitle: fmt.Sprintf("[%s] %s", m.Category, m.Value),
						Score:    sc + 6,
					})
				}
			}
			addHits(local)
		}()
	}

	// 4. Recent persisted turn journal.
	wg.Add(1)
	go func() {
		defer wg.Done()
		var local []omniSearchHit
		for _, t := range defaultTurnJournal.list(ws, "", 40) {
			if sc := scoreOmniMatch(tokens, t.Goal, t.TurnID, t.Status, strings.Join(t.FilesModified, " ")); sc > 0 {
				local = append(local, omniSearchHit{
					Kind:     "turn",
					ID:       t.TurnID,
					Title:    t.Goal,
					Subtitle: fmt.Sprintf("%s · step %d · %d tools", t.Status, t.LastStep, t.ToolsRun),
					Score:    sc,
				})
			}
		}
		addHits(local)
	}()

	// 5. Active SAST & custom rules.
	wg.Add(1)
	go func() {
		defer wg.Done()
		rules, sources, _ := loadEffectiveSecurityRules(ws)
		var local []omniSearchHit
		for _, r := range rules {
			if sc := scoreOmniMatch(tokens, r.ID, r.Title, r.Category, r.CWE, r.OWASP); sc > 0 {
				local = append(local, omniSearchHit{
					Kind:     "rule",
					ID:       r.ID,
					Title:    fmt.Sprintf("%s: %s", r.ID, r.Title),
					Subtitle: fmt.Sprintf("[%s / %s] %s (%s)", r.Severity, r.Category, r.CWE, sources[r.ID]),
					Score:    sc + 2,
				})
			}
		}
		addHits(local)
	}()

	// 6. Built-in & workspace playbooks/skills.
	wg.Add(1)
	go func() {
		defer wg.Done()
		var local []omniSearchHit
		for _, sk := range discoverAgentSkills(ws) {
			if sc := scoreOmniMatch(tokens, sk.Name, sk.Description, sk.Source); sc > 0 {
				local = append(local, omniSearchHit{
					Kind:     "skill",
					ID:       sk.Name,
					Title:    sk.Name,
					Subtitle: sk.Description,
					Score:    sc + 4,
				})
			}
		}
		addHits(local)
	}()

	wg.Wait()

	sort.Slice(all, func(i, j int) bool {
		if all[i].Score != all[j].Score {
			return all[i].Score > all[j].Score
		}
		if all[i].Kind != all[j].Kind {
			return all[i].Kind < all[j].Kind
		}
		return all[i].Title < all[j].Title
	})
	for _, h := range all {
		rep.Counts[h.Kind]++
	}
	rep.TotalHits = len(all)
	if len(all) > limit {
		all = all[:limit]
	}
	rep.Hits = all
	rep.DurationMs = time.Since(start).Milliseconds()
	return rep
}

func formatOmniSearchText(rep omniSearchReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Omni-Search for %q (%d total hit(s) in %dms)\n", rep.Query, rep.TotalHits, rep.DurationMs)
	if len(rep.Hits) == 0 {
		sb.WriteString("No matching files, symbols, findings, memory facts, turns, rules, or skills.")
		return sb.String()
	}
	for _, h := range rep.Hits {
		loc := ""
		if h.File != "" {
			loc = fmt.Sprintf(" (%s:%d)", h.File, max(1, h.Line))
		}
		sub := ""
		if h.Subtitle != "" {
			sub = " -- " + h.Subtitle
		}
		fmt.Fprintf(&sb, "- [%s] %s%s%s\n", strings.ToUpper(h.Kind), h.Title, loc, sub)
	}
	return strings.TrimSpace(sb.String())
}

func (s *Server) handleAgentOmniSearch(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := 30
	if lStr := strings.TrimSpace(r.URL.Query().Get("limit")); lStr != "" {
		if n, err := strconv.Atoi(lStr); err == nil && n > 0 {
			limit = n
		}
	}
	sendJSON(w, http.StatusOK, s.omniSearchWorkspace(r.Context(), ws, q, limit))
}
