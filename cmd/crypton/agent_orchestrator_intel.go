package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// orchestratorRoutingDecision captures the Auto-Topology Meta-Router choice.
type orchestratorRoutingDecision struct {
	ChosenMode   string                  `json:"chosenMode"`
	ChosenStages []orchestratorStageSpec `json:"chosenStages,omitempty"`
	Confidence   int                     `json:"confidence"`
	Reason       string                  `json:"reason"`
	Signals      []string                `json:"signals,omitempty"`
}

func matchAnyKeyword(lower string, keywords []string) []string {
	hits := []string{}
	for _, kw := range keywords {
		if strings.Contains(lower, kw) {
			hits = append(hits, kw)
		}
	}
	return hits
}

// chooseOptimalTopology picks the best execution topology (or composite chain)
// based on bilingual (ES/EN) prompt intent signals and workspace state.
func chooseOptimalTopology(prompt string, workerCount int, isGitRepo bool) orchestratorRoutingDecision {
	lower := strings.ToLower(strings.TrimSpace(prompt))

	secHits := matchAnyKeyword(lower, []string{
		"seguridad", "security", "hardening", "endurec", "race condition", "concurrencia",
		"crash", "edge case", "casos borde", "vulnerab", "audit", "auditor", "panic", "deadlock",
		"auth", "csrf", "xss", "sql injection", "injection", "breaker", "attack",
	})
	archHits := matchAnyKeyword(lower, []string{
		"arquitect", "architecture", "compara", "compare", "trade-off", "tradeoff",
		"qué enfoque", "que enfoque", "should we", "design", "diseña", "disena",
		"vs ", "versus", "mejor opción", "mejor opcion", "decisión", "decision", "consensus", "consenso",
	})
	bugHits := matchAnyKeyword(lower, []string{
		"arregla", "fix", "falla", "failing", "bug", "error", "no compila",
		"broken", "regression", "regresión", "test fail", "crash", "exception", "timeout",
	})
	buildHits := matchAnyKeyword(lower, []string{
		"implementa", "implement", "refactor", "endpoint", "módulo", "modulo", "module",
		"multiple files", "varios archivos", "with tests", "con tests", "con pruebas",
		"feature", "api ", "contract", "contrato", "migrate", "migra",
	})
	raceHits := matchAnyKeyword(lower, []string{
		"opciones", "variantes", "prueba varios", "alternatives", "fastest", "más rápido",
		"mas rapido", "redesign", "rediseñ", "redisen", "brainstorm", "prototype", "prototipo",
	})
	forgeHits := matchAnyKeyword(lower, []string{
		"best of n", "best-of-n", "evolve", "evolution", "test-time", "muestre", "explora soluciones",
	})
	cascadeHits := matchAnyKeyword(lower, []string{
		"cascade", "cascada", "fast first", "rápido primero", "rapido primero", "local primero", "escalate",
	})
	tddHits := matchAnyKeyword(lower, []string{
		"tdd", "test-driven", "test driven", "red-green", "red green", "tests primero", "primero tests", "primero pruebas",
	})

	dedupe := func(lists ...[]string) []string {
		seen := map[string]bool{}
		out := []string{}
		for _, lst := range lists {
			for _, item := range lst {
				if !seen[item] {
					seen[item] = true
					out = append(out, item)
					if len(out) >= 5 {
						return out
					}
				}
			}
		}
		return out
	}

	if len(tddHits) > 0 {
		return orchestratorRoutingDecision{
			ChosenMode: "tdd",
			Confidence: 91,
			Reason:     "Test-driven workflow requested: TDD runs failing RED tests first, implements minimal GREEN code, then refactors safely.",
			Signals:    dedupe(tddHits),
		}
	}
	if len(forgeHits) > 0 {
		return orchestratorRoutingDecision{
			ChosenMode: "best_of_n",
			Confidence: 89,
			Reason:     "Test-time scaling requested: Best-of-N samples diverse temperatures/seeds and evolves a verified Generation 2 winner.",
			Signals:    dedupe(forgeHits),
		}
	}
	if len(cascadeHits) > 0 {
		return orchestratorRoutingDecision{
			ChosenMode: "cascade",
			Confidence: 87,
			Reason:     "Fast-first escalation requested: Cascade verifies a fast draft first and escalates only if the gate fails.",
			Signals:    dedupe(cascadeHits),
		}
	}
	if len(secHits) > 0 && len(archHits) > 0 {
		return orchestratorRoutingDecision{
			ChosenMode: "pipeline",
			ChosenStages: []orchestratorStageSpec{
				{Mode: "council", Label: "Blind Council"},
				{Mode: "red_blue", Label: "Red/Blue"},
			},
			Confidence: 92,
			Reason:     "Architectural ambiguity combined with security/reliability requirements: chain Blind Council then Red/Blue hardening.",
			Signals:    dedupe(archHits, secHits),
		}
	}
	if len(secHits) > 0 {
		return orchestratorRoutingDecision{
			ChosenMode: "red_blue",
			Confidence: 88,
			Reason:     "Security, concurrency, or edge-case hardening detected: adversarial Builder vs Breaker loop catches flaws.",
			Signals:    dedupe(secHits),
		}
	}
	if len(archHits) > 0 {
		return orchestratorRoutingDecision{
			ChosenMode: "council",
			Confidence: 86,
			Reason:     "Design decision or trade-off comparison detected: Blind Council avoids anchoring bias and scores consensus.",
			Signals:    dedupe(archHits),
		}
	}
	if len(bugHits) > 0 {
		return orchestratorRoutingDecision{
			ChosenMode: "autopilot",
			Confidence: 88,
			Reason:     "Bugfix or failing check detected: Autopilot iterates edits with auto-verify and automatic failover.",
			Signals:    dedupe(bugHits),
		}
	}
	if len(buildHits) > 0 && isGitRepo {
		return orchestratorRoutingDecision{
			ChosenMode: "spec_swarm",
			Confidence: 84,
			Reason:     "Multi-part implementation in a Git repo: Spec Swarm freezes the contract and isolates file ownership.",
			Signals:    dedupe(buildHits),
		}
	}
	if len(raceHits) > 0 {
		return orchestratorRoutingDecision{
			ChosenMode: "race",
			Confidence: 82,
			Reason:     "Creative alternatives requested: Race runs models in parallel so you can compare and pick the winner.",
			Signals:    dedupe(raceHits),
		}
	}
	return orchestratorRoutingDecision{
		ChosenMode: "orchestrator",
		Confidence: 75,
		Reason:     fmt.Sprintf("General task for %d worker(s): Orchestrator decomposes into parallel subtasks and synthesizes.", max(1, workerCount)),
		Signals:    []string{"default-parallel"},
	}
}

func (s *Server) handleAgentOrchestrateRecommend(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Prompt        string `json:"prompt"`
		WorkspacePath string `json:"workspacePath"`
		WorkerCount   int    `json:"workerCount"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Prompt) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing prompt"})
		return
	}
	isGit := isGitRepoWorkspace(r.Context(), body.WorkspacePath)
	decision := chooseOptimalTopology(body.Prompt, body.WorkerCount, isGit)
	sendJSON(w, http.StatusOK, decision)
}

// Empirical Multi-Model Leaderboard
type modelLeaderboardRow struct {
	Key             string  `json:"key"`
	Provider        string  `json:"provider"`
	Model           string  `json:"model"`
	Label           string  `json:"label"`
	Runs            int     `json:"runs"`
	Wins            int     `json:"wins"`
	CouncilSamples  int     `json:"councilSamples"`
	CouncilScoreSum int     `json:"councilScoreSum"`
	AvgCouncilScore float64 `json:"avgCouncilScore"`
	VerifyPasses    int     `json:"verifyPasses"`
	VerifyFails     int     `json:"verifyFails"`
	Failovers       int     `json:"failovers"`
	TotalDurationMs int64   `json:"totalDurationMs"`
	AvgDurationMs   int64   `json:"avgDurationMs"`
	WinRatePct      int     `json:"winRatePct"`
	ReliabilityPct  int     `json:"reliabilityPct"`
	CompositeScore  float64 `json:"compositeScore"`
	LastUsedAt      string  `json:"lastUsedAt"`
}

type orchestratorLeaderboardStore struct {
	mu      sync.Mutex
	global  map[string]*modelLeaderboardRow
	loadedW map[string]bool
	byWS    map[string]map[string]*modelLeaderboardRow
}

var defaultLeaderboard = &orchestratorLeaderboardStore{
	global:  make(map[string]*modelLeaderboardRow),
	loadedW: make(map[string]bool),
	byWS:    make(map[string]map[string]*modelLeaderboardRow),
}

func leaderboardFilePath(workspace string) string {
	return filepath.Join(workspace, ".crypton", "swarm_leaderboard.json")
}

func (lb *orchestratorLeaderboardStore) loadLocked(workspace string) map[string]*modelLeaderboardRow {
	wsKey := strings.ToLower(strings.TrimSpace(workspace))
	if wsKey == "" {
		return lb.global
	}
	if m, ok := lb.byWS[wsKey]; ok && lb.loadedW[wsKey] {
		return m
	}
	m := make(map[string]*modelLeaderboardRow)
	path := leaderboardFilePath(workspace)
	if raw, err := os.ReadFile(path); err == nil {
		var saved []modelLeaderboardRow
		if json.Unmarshal(raw, &saved) == nil {
			for i := range saved {
				cp := saved[i]
				m[cp.Key] = &cp
			}
		}
	}
	lb.byWS[wsKey] = m
	lb.loadedW[wsKey] = true
	return m
}

func recomputeRow(row *modelLeaderboardRow) {
	if row.Runs > 0 {
		row.AvgDurationMs = row.TotalDurationMs / int64(row.Runs)
		row.WinRatePct = (row.Wins * 100) / row.Runs
		okRuns := row.Runs - row.Failovers
		if okRuns < 0 {
			okRuns = 0
		}
		row.ReliabilityPct = (okRuns * 100) / row.Runs
	}
	if row.CouncilSamples > 0 {
		row.AvgCouncilScore = float64(row.CouncilScoreSum) / float64(row.CouncilSamples)
	}
	verifyTotal := row.VerifyPasses + row.VerifyFails
	verifyRate := 0.7
	if verifyTotal > 0 {
		verifyRate = float64(row.VerifyPasses) / float64(verifyTotal)
	}
	councilNorm := 0.7
	if row.CouncilSamples > 0 {
		councilNorm = row.AvgCouncilScore / 10.0
	}
	winNorm := float64(row.WinRatePct) / 100.0
	relNorm := float64(row.ReliabilityPct) / 100.0
	row.CompositeScore = (winNorm*35 + councilNorm*30 + verifyRate*20 + relNorm*15)
}

func applyWorkerToLeaderboard(m map[string]*modelLeaderboardRow, wk orchestratorWorkerOutcome, nowISO string) {
	if wk.Status == "cancelled" || wk.Status == "pending" {
		return
	}
	key := providerEndpointKey(wk.Model.normalizedProvider(), wk.Model.BaseURL, wk.Model.effectiveModel())
	row, ok := m[key]
	if !ok {
		row = &modelLeaderboardRow{
			Key:      key,
			Provider: wk.Model.normalizedProvider(),
			Model:    wk.Model.effectiveModel(),
			Label:    wk.Model.displayName(),
		}
		m[key] = row
	}
	row.Label = wk.Model.displayName()
	row.Runs++
	if wk.Winner {
		row.Wins++
	}
	if wk.Score > 0 {
		row.CouncilSamples++
		row.CouncilScoreSum += wk.Score
	}
	if wk.VerifyPassed != nil {
		if *wk.VerifyPassed {
			row.VerifyPasses++
		} else {
			row.VerifyFails++
		}
	}
	if wk.FailoverFrom != "" || wk.Status == "failed" {
		row.Failovers++
	}
	row.TotalDurationMs += wk.DurationMs
	row.LastUsedAt = nowISO
	recomputeRow(row)
}

func (lb *orchestratorLeaderboardStore) recordRun(rec orchestratorRunRecord, workspace string) {
	if len(rec.Workers) == 0 {
		return
	}
	nowISO := time.Now().UTC().Format(time.RFC3339)
	lb.mu.Lock()
	defer lb.mu.Unlock()
	for _, wk := range rec.Workers {
		applyWorkerToLeaderboard(lb.global, wk, nowISO)
	}
	ws := strings.TrimSpace(workspace)
	if ws != "" {
		wsMap := lb.loadLocked(ws)
		for _, wk := range rec.Workers {
			applyWorkerToLeaderboard(wsMap, wk, nowISO)
		}
		rows := make([]modelLeaderboardRow, 0, len(wsMap))
		for _, r := range wsMap {
			rows = append(rows, *r)
		}
		if b, err := json.MarshalIndent(rows, "", "  "); err == nil {
			_ = os.MkdirAll(filepath.Dir(leaderboardFilePath(ws)), 0o700)
			_ = atomicWriteJSONDurable(leaderboardFilePath(ws), b)
		}
	}
}

func (lb *orchestratorLeaderboardStore) ranked(workspace string) []modelLeaderboardRow {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	source := lb.global
	if strings.TrimSpace(workspace) != "" {
		wsMap := lb.loadLocked(workspace)
		if len(wsMap) > 0 {
			source = wsMap
		}
	}
	rows := make([]modelLeaderboardRow, 0, len(source))
	for _, r := range source {
		rows = append(rows, *r)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].CompositeScore != rows[j].CompositeScore {
			return rows[i].CompositeScore > rows[j].CompositeScore
		}
		if rows[i].Wins != rows[j].Wins {
			return rows[i].Wins > rows[j].Wins
		}
		return rows[i].AvgDurationMs < rows[j].AvgDurationMs
	})
	return rows
}

func (s *Server) handleAgentOrchestrateLeaderboard(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	sendJSON(w, http.StatusOK, map[string]any{"rows": defaultLeaderboard.ranked(ws)})
}

// Mid-flight live steering
func (s *Server) handleAgentOrchestrateSteer(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		RunID   string `json:"runId"`
		Message string `json:"message"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.RunID) == "" || strings.TrimSpace(body.Message) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing runId or message"})
		return
	}
	msg, ok := defaultOrchestrator.pushSteer(strings.TrimSpace(body.RunID), strings.TrimSpace(body.Message))
	if !ok {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Run not found"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}

// Single-worker fork / re-run with another model
func (s *Server) handleAgentOrchestrateFork(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		RunID    string                `json:"runId"`
		WorkerID string                `json:"workerId"`
		Model    orchestratorModelSpec `json:"model"`
		CLIPaths map[string]string     `json:"cliPaths,omitempty"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.RunID) == "" || strings.TrimSpace(body.WorkerID) == "" || strings.TrimSpace(body.Model.Model) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing runId, workerId, or model"})
		return
	}
	rec, ok := defaultOrchestrator.get(strings.TrimSpace(body.RunID))
	if !ok {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Run not found"})
		return
	}
	var target *orchestratorWorkerOutcome
	for i := range rec.Workers {
		if rec.Workers[i].WorkerID == body.WorkerID {
			target = &rec.Workers[i]
			break
		}
	}
	if target == nil {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Worker not found"})
		return
	}
	prompt := strings.TrimSpace(target.TaskPrompt)
	if prompt == "" {
		prompt = rec.Prompt
	}
	start := time.Now()
	forkReq := orchestratorRequest{CLIPaths: body.CLIPaths, NumCtx: 8192, ApprovalMode: "ask"}
	sys := fmt.Sprintf("You are a forked %s worker re-running an assigned subtask with a fresh model perspective. Be concise and accurate.", target.Role)
	out, tc, runErr := s.runOrchestratorAgentStep(r.Context(), r, body.Model, "plan", rec.WorkspacePath, sys, prompt, forkReq, nil, nil)
	forkedID := fmt.Sprintf("%s-fork-%d", target.WorkerID, time.Now().UnixNano()%10000)
	forked := orchestratorWorkerOutcome{
		WorkerID:   forkedID,
		Model:      body.Model,
		Role:       target.Role,
		TaskTitle:  target.TaskTitle + " (fork)",
		TaskPrompt: prompt,
		Status:     "done",
		Output:     out,
		DurationMs: time.Since(start).Milliseconds(),
		ToolCalls:  tc,
		Round:      target.Round,
	}
	if runErr != nil {
		forked.Status = "failed"
		forked.Error = runErr.Error()
	}
	defaultOrchestrator.update(rec.RunID, func(cur *orchestratorRunRecord) {
		cur.Workers = append(cur.Workers, forked)
		cur.Board = append(cur.Board, orchestratorBoardMessage{
			ID:      fmt.Sprintf("b-%d", time.Now().UnixNano()),
			At:      time.Now().UTC().Format(time.RFC3339),
			From:    body.Model.displayName(),
			Role:    target.Role,
			Kind:    "status",
			Content: fmt.Sprintf("Forked %s (%s).", target.WorkerID, forked.Status),
		})
	})
	defaultLeaderboard.recordRun(orchestratorRunRecord{Workers: []orchestratorWorkerOutcome{forked}}, rec.WorkspacePath)
	updated, _ := defaultOrchestrator.get(rec.RunID)
	defaultOrchestrator.persist(updated)
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "worker": forked, "run": updated})
}

type smartTeamRecommendation struct {
	Routing           orchestratorRoutingDecision `json:"routing"`
	Coordinator       orchestratorModelSpec       `json:"coordinator"`
	Reviewer          *orchestratorModelSpec      `json:"reviewer,omitempty"`
	Workers           []orchestratorModelSpec     `json:"workers"`
	EstimatedLocalPct int                         `json:"estimatedLocalPct"`
	Reason            string                      `json:"reason"`
}

func recommendOptimalTeam(prompt, workspace string, ready []orchestratorModelSpec, preferLocalWorkers bool) smartTeamRecommendation {
	dec := chooseOptimalTopology(prompt, len(ready), strings.TrimSpace(workspace) != "")
	if len(ready) == 0 {
		return smartTeamRecommendation{
			Routing: dec,
			Reason:  "No ready models supplied; add at least one model to assemble a team.",
		}
	}
	lbRows := defaultLeaderboard.ranked(workspace)
	scoreByKey := make(map[string]float64, len(lbRows))
	for _, r := range lbRows {
		scoreByKey[r.Key] = r.CompositeScore
	}
	sorted := make([]orchestratorModelSpec, len(ready))
	copy(sorted, ready)
	sort.SliceStable(sorted, func(i, j int) bool {
		ki := providerEndpointKey(sorted[i].normalizedProvider(), sorted[i].BaseURL, sorted[i].effectiveModel())
		kj := providerEndpointKey(sorted[j].normalizedProvider(), sorted[j].BaseURL, sorted[j].effectiveModel())
		return scoreByKey[ki] > scoreByKey[kj]
	})

	coord := sorted[0]
	var reviewer *orchestratorModelSpec
	var workers []orchestratorModelSpec
	if len(sorted) > 1 {
		revCopy := sorted[1]
		reviewer = &revCopy
	}
	// When preferLocalWorkers is set, prefer open-weight/local models as workers to cut cloud spend.
	var localPool, cloudPool []orchestratorModelSpec
	for _, m := range sorted {
		if isOpenWeightModel(m.normalizedProvider(), m.effectiveModel()) {
			localPool = append(localPool, m)
		} else {
			cloudPool = append(cloudPool, m)
		}
	}
	if preferLocalWorkers && len(localPool) > 0 {
		if len(cloudPool) > 0 {
			coord = cloudPool[0]
		}
		for _, m := range localPool {
			if len(workers) >= 3 {
				break
			}
			workers = append(workers, m)
		}
	} else {
		for i, m := range sorted {
			if i == 0 && len(sorted) > 1 {
				continue
			}
			workers = append(workers, m)
			if len(workers) >= 3 {
				break
			}
		}
	}
	if len(workers) == 0 {
		workers = append(workers, coord)
	}
	localCount := 0
	for _, w := range workers {
		if isOpenWeightModel(w.normalizedProvider(), w.effectiveModel()) {
			localCount++
		}
	}
	localPct := 0
	if len(workers) > 0 {
		localPct = (localCount * 100) / len(workers)
	}
	reason := fmt.Sprintf("Selected %s (%d%% confidence) with top-ranked %s coordinating %d worker(s) (%d%% local/open-weight).",
		dec.ChosenMode, dec.Confidence, coord.displayName(), len(workers), localPct)
	return smartTeamRecommendation{
		Routing:           dec,
		Coordinator:       coord,
		Reviewer:          reviewer,
		Workers:           workers,
		EstimatedLocalPct: localPct,
		Reason:            reason,
	}
}

func (s *Server) handleAgentOrchestrateRecommendTeam(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Prompt             string                  `json:"prompt"`
		Workspace          string                  `json:"workspace"`
		Ready              []orchestratorModelSpec `json:"ready"`
		PreferLocalWorkers bool                    `json:"preferLocalWorkers"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	rec := recommendOptimalTeam(body.Prompt, body.Workspace, body.Ready, body.PreferLocalWorkers)
	sendJSON(w, http.StatusOK, rec)
}
