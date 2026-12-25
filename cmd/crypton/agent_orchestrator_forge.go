package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

type orchestratorEvolutionReport struct {
	Generations         int  `json:"generations"`
	CandidatesRun       int  `json:"candidatesRun"`
	VerifiedCount       int  `json:"verifiedCount"`
	BestScore           int  `json:"bestScore"`
	ImprovedByEvolution bool `json:"improvedByEvolution"`
	Escalated           bool `json:"escalated,omitempty"`
	ShortCircuited      bool `json:"shortCircuited,omitempty"`
}

func cloneOrchestratorEvolution(e *orchestratorEvolutionReport) *orchestratorEvolutionReport {
	if e == nil {
		return nil
	}
	cp := *e
	return &cp
}

func recordForgeTrajectory(workspace, mode, prompt string, best orchestratorWorkerOutcome, all []orchestratorWorkerOutcome) {
	if best.Status != "done" || strings.TrimSpace(best.Output) == "" {
		return
	}
	chosenClean := stripThinkingBlocks(best.Output)
	if chosenClean == "" {
		return
	}
	var worst *orchestratorWorkerOutcome
	for i := range all {
		cand := &all[i]
		if cand.WorkerID == best.WorkerID {
			continue
		}
		if strings.TrimSpace(cand.Output) == "" && strings.TrimSpace(cand.Error) == "" {
			continue
		}
		if worst == nil || cand.RewardScore < worst.RewardScore {
			worst = cand
		}
	}
	verified := best.VerifyPassed != nil && *best.VerifyPassed
	rec := trajectoryRecord{
		Mode:         mode,
		Workspace:    workspace,
		Prompt:       prompt,
		ChosenModel:  best.Model.displayName(),
		ChosenOutput: chosenClean,
		ChosenDiff:   best.DiffPatch,
		ChosenScore:  best.RewardScore,
		Verified:     verified,
	}
	if worst != nil {
		rejOut := stripThinkingBlocks(worst.Output)
		if rejOut == "" {
			rejOut = worst.Error
		}
		rec.RejectedModel = worst.Model.displayName()
		rec.RejectedOutput = rejOut
		rec.RejectedScore = worst.RewardScore
	}
	defaultTrajectoryStore.record(workspace, rec)
}

func countVerifiedCandidates(cands []orchestratorWorkerOutcome) int {
	n := 0
	for _, c := range cands {
		if c.VerifyPassed != nil && *c.VerifyPassed {
			n++
		}
	}
	return n
}

func pickBestCandidate(cands []orchestratorWorkerOutcome) (int, orchestratorWorkerOutcome) {
	bestIdx := -1
	bestScore := -1
	for i, c := range cands {
		if c.Status != "done" || strings.TrimSpace(stripThinkingBlocks(c.Output)) == "" {
			continue
		}
		if bestIdx == -1 || c.RewardScore > bestScore {
			bestIdx = i
			bestScore = c.RewardScore
		}
	}
	if bestIdx < 0 {
		return -1, orchestratorWorkerOutcome{}
	}
	return bestIdx, cands[bestIdx]
}

func summarizeCandidateFailures(cands []orchestratorWorkerOutcome) (firstErr string, digest string) {
	var sb strings.Builder
	for _, c := range cands {
		if c.Status == "done" && (c.VerifyPassed == nil || *c.VerifyPassed) {
			continue
		}
		reason := c.Error
		if reason == "" && c.VerifyPassed != nil && !*c.VerifyPassed {
			reason = c.VerifyCmd + " failed: " + headTailTrim(c.VerifyOutput, 500, 500)
		}
		if reason == "" {
			reason = "low quality / incomplete output"
		}
		if firstErr == "" {
			firstErr = reason
		}
		fmt.Fprintf(&sb, "- %s (score=%d): %s\n", c.Model.displayName(), c.RewardScore, headTailTrim(reason, 360, 240))
	}
	return firstErr, strings.TrimSpace(sb.String())
}

func executeBestOfNMode(
	ctx context.Context,
	runID string,
	ws string,
	canIsolate bool,
	req orchestratorRequest,
	stagePrompt string,
	idPrefix string,
	maxRounds int,
	runOneWorker func(task orchestratorSubtask, spec orchestratorModelSpec, agentMode string, isolate bool, round int) orchestratorWorkerOutcome,
	setWorker func(orchestratorWorkerOutcome),
	addBoard func(from, role, kind, content string),
	sendEvent func(map[string]any),
	emitSynth func(string),
) (outSynth, outWinner, outErr string) {
	temps := []float64{0.15, 0.50, 0.85, 1.05}
	seeds := []int{101, 202, 303, 404}
	lenses := []struct {
		title string
		hint  string
	}{
		{"Minimal Surgical Fix", "Approach: apply the smallest surgical change that strictly solves the request without unrelated refactoring."},
		{"Clean Modular Design", "Approach: structure the solution cleanly into small, readable, well-named units."},
		{"Defensive Edge-Case Hardening", "Approach: guard boundaries, empty/nil inputs, error paths, and concurrency hazards carefully."},
		{"Alternative Architecture", "Approach: think creatively from first principles and explore a distinct cleaner design."},
	}

	var gen1Specs []orchestratorModelSpec
	if len(req.Workers) >= 2 {
		n := len(req.Workers)
		if n > 4 {
			n = 4
		}
		gen1Specs = make([]orchestratorModelSpec, n)
		copy(gen1Specs, req.Workers[:n])
	} else {
		base := req.Workers[0]
		gen1Specs = make([]orchestratorModelSpec, 3)
		for i := 0; i < 3; i++ {
			cp := base
			cp.ID = fmt.Sprintf("%s-n%d", base.ID, i+1)
			gen1Specs[i] = cp
		}
	}

	workerMode := "plan"
	if ws != "" && canIsolate {
		workerMode = "agent"
	}

	addBoard(req.Coordinator.displayName(), "forge", "status", fmt.Sprintf("Best-of-%d Generation 1 started across diverse temperatures and strategic lenses.", len(gen1Specs)))

	gen1Results := make([]orchestratorWorkerOutcome, len(gen1Specs))
	var wg sync.WaitGroup
	for i, sp := range gen1Specs {
		wg.Add(1)
		go func(idx int, baseSpec orchestratorModelSpec) {
			defer wg.Done()
			t := temps[idx%len(temps)]
			sd := seeds[idx%len(seeds)]
			lens := lenses[idx%len(lenses)]
			baseSpec.Temperature = &t
			baseSpec.Seed = &sd
			if baseSpec.ID == "" {
				baseSpec.ID = fmt.Sprintf("n%d", idx+1)
			}
			wID := fmt.Sprintf("%sg1-%s", idPrefix, baseSpec.ID)
			task := orchestratorSubtask{
				ID:       wID,
				Title:    fmt.Sprintf("Gen1 · %s", lens.title),
				Role:     "candidate",
				Prompt:   lens.hint + "\n\n" + stagePrompt,
				WorkerID: wID,
			}
			gen1Results[idx] = runOneWorker(task, baseSpec, workerMode, canIsolate, 1)
		}(i, sp)
	}
	wg.Wait()

	allResults := append([]orchestratorWorkerOutcome(nil), gen1Results...)
	gen1BestIdx, gen1Best := pickBestCandidate(gen1Results)
	generations := 1
	improvedByEvo := false

	gen1Verified := gen1BestIdx >= 0 && gen1Best.VerifyPassed != nil && *gen1Best.VerifyPassed
	shouldEvolve := !gen1Verified && gen1Best.RewardScore < 75 && maxRounds >= 2 && ctx.Err() == nil

	if shouldEvolve {
		generations = 2
		firstErr, failDigest := summarizeCandidateFailures(gen1Results)
		bestSnippet := ""
		if gen1BestIdx >= 0 {
			bestSnippet = headTailTrim(stripThinkingBlocks(gen1Best.Output), 1600, 800)
			if strings.TrimSpace(gen1Best.DiffPatch) != "" {
				bestSnippet += "\n\nBest Gen-1 Diff:\n" + headTailTrim(gen1Best.DiffPatch, 1400, 600)
			}
		}
		var evoPrompt strings.Builder
		evoPrompt.WriteString("EVOLUTIONARY GENERATION 2: Previous candidates did not fully pass verification or the quality gate.\n")
		evoPrompt.WriteString("Cross-pollinate the strongest parts below, fix every listed failure, and produce a verified solution.\n\n")
		evoPrompt.WriteString("Original request:\n" + stagePrompt + "\n")
		if bestSnippet != "" {
			evoPrompt.WriteString("\nBest Gen-1 draft:\n" + bestSnippet + "\n")
		}
		if failDigest != "" {
			evoPrompt.WriteString("\nGen-1 failures to eliminate:\n" + failDigest + "\n")
		}
		addBoard(req.Coordinator.displayName(), "forge", "plan", fmt.Sprintf("Gen-1 best score %d/100; launching Generation 2 cross-pollination.", gen1Best.RewardScore))

		gen2Temps := []float64{0.20, 0.45}
		gen2Seeds := []int{505, 606}
		gen2Count := 2
		gen2Results := make([]orchestratorWorkerOutcome, gen2Count)
		var wg2 sync.WaitGroup
		for i := 0; i < gen2Count; i++ {
			wg2.Add(1)
			go func(idx int) {
				defer wg2.Done()
				sp := req.Workers[idx%len(req.Workers)]
				t := gen2Temps[idx]
				sd := gen2Seeds[idx]
				sp.Temperature = &t
				sp.Seed = &sd
				wID := fmt.Sprintf("%sg2-e%d", idPrefix, idx+1)
				task := orchestratorSubtask{
					ID:       wID,
					Title:    fmt.Sprintf("Gen2 · Evolved %d", idx+1),
					Role:     "evolved",
					Prompt:   evoPrompt.String(),
					WorkerID: wID,
				}
				gen2Results[idx] = runOneWorker(task, sp, workerMode, canIsolate, 2)
			}(i)
		}
		wg2.Wait()
		allResults = append(allResults, gen2Results...)

		gen2BestIdx, gen2Best := pickBestCandidate(gen2Results)
		if gen2BestIdx >= 0 && (gen1BestIdx < 0 || gen2Best.RewardScore > gen1Best.RewardScore) {
			improvedByEvo = true
			if gen1BestIdx < 0 || (gen1Best.VerifyPassed != nil && !*gen1Best.VerifyPassed) || (gen2Best.VerifyPassed != nil && *gen2Best.VerifyPassed) {
				distillLessonFromRecovery(
					ws,
					stagePrompt,
					gen2Best.Model.displayName(),
					gen2Best.VerifyCmd,
					firstErr,
					headTailTrim(stripThinkingBlocks(gen2Best.Output), 160, 60),
				)
			}
		}
	}

	bestIdx, best := pickBestCandidate(allResults)
	evoReport := &orchestratorEvolutionReport{
		Generations:         generations,
		CandidatesRun:       len(allResults),
		VerifiedCount:       countVerifiedCandidates(allResults),
		BestScore:           best.RewardScore,
		ImprovedByEvolution: improvedByEvo,
	}
	defaultOrchestrator.update(runID, func(rec *orchestratorRunRecord) { rec.Evolution = cloneOrchestratorEvolution(evoReport) })
	sendEvent(map[string]any{"orchestrator_event": "evolution", "evolution": evoReport})

	if bestIdx < 0 {
		return "", "", "all best-of-N candidates failed"
	}
	best.Winner = true
	setWorker(best)
	outWinner = best.WorkerID
	outSynth = stripThinkingBlocks(best.Output)
	emitSynth(outSynth)
	recordForgeTrajectory(ws, "best_of_n", stagePrompt, best, allResults)
	addBoard(best.Model.displayName(), "winner", "synthesis", fmt.Sprintf("Best-of-N winner: %s (score %d/100, gen %d).", best.Model.displayName(), best.RewardScore, best.Generation))
	return outSynth, outWinner, ""
}

func distinctEscalator(primary orchestratorModelSpec, req orchestratorRequest) (orchestratorModelSpec, bool) {
	pKey := providerEndpointKey(primary.normalizedProvider(), primary.BaseURL, primary.effectiveModel())
	candidates := []orchestratorModelSpec{}
	if req.Reviewer != nil && strings.TrimSpace(req.Reviewer.Model) != "" {
		candidates = append(candidates, *req.Reviewer)
	}
	if len(req.Workers) > 1 {
		candidates = append(candidates, req.Workers[1])
	}
	if req.Coordinator != nil && strings.TrimSpace(req.Coordinator.Model) != "" {
		candidates = append(candidates, *req.Coordinator)
	}
	for _, c := range candidates {
		if providerEndpointKey(c.normalizedProvider(), c.BaseURL, c.effectiveModel()) != pKey {
			return c, true
		}
	}
	return orchestratorModelSpec{}, false
}

func executeCascadeMode(
	ctx context.Context,
	runID string,
	ws string,
	canIsolate bool,
	req orchestratorRequest,
	stagePrompt string,
	idPrefix string,
	runOneWorker func(task orchestratorSubtask, spec orchestratorModelSpec, agentMode string, isolate bool, round int) orchestratorWorkerOutcome,
	setWorker func(orchestratorWorkerOutcome),
	addBoard func(from, role, kind, content string),
	sendEvent func(map[string]any),
	emitSynth func(string),
) (outSynth, outWinner, outErr string) {
	primary := req.Workers[0]
	t1 := 0.20
	s1 := 101
	primary.Temperature = &t1
	primary.Seed = &s1

	workerMode := "plan"
	if ws != "" && canIsolate {
		workerMode = "agent"
	}
	s1ID := idPrefix + "cas-g1"
	s1Task := orchestratorSubtask{
		ID:       s1ID,
		Title:    "Stage 1 · Fast draft",
		Role:     "fast_draft",
		Prompt:   stagePrompt,
		WorkerID: s1ID,
	}
	addBoard(primary.displayName(), "cascade", "status", "Stage 1 fast draft started.")
	stage1 := runOneWorker(s1Task, primary, workerMode, canIsolate, 1)
	allResults := []orchestratorWorkerOutcome{stage1}

	gateThreshold := 70
	if stage1.VerifyPassed == nil {
		gateThreshold = 60
	}
	gatePass := stage1.Status == "done" && stage1.RewardScore >= gateThreshold && (stage1.VerifyPassed == nil || *stage1.VerifyPassed)
	if gatePass {
		stage1.Winner = true
		setWorker(stage1)
		evoReport := &orchestratorEvolutionReport{
			Generations:    1,
			CandidatesRun:  1,
			VerifiedCount:  countVerifiedCandidates(allResults),
			BestScore:      stage1.RewardScore,
			ShortCircuited: true,
		}
		defaultOrchestrator.update(runID, func(rec *orchestratorRunRecord) { rec.Evolution = cloneOrchestratorEvolution(evoReport) })
		sendEvent(map[string]any{"orchestrator_event": "evolution", "evolution": evoReport})
		outWinner = stage1.WorkerID
		outSynth = stripThinkingBlocks(stage1.Output)
		emitSynth(outSynth)
		recordForgeTrajectory(ws, "cascade", stagePrompt, stage1, allResults)
		addBoard(stage1.Model.displayName(), "cascade", "synthesis", fmt.Sprintf("Cascade short-circuited on Stage 1 PASS (score %d/100).", stage1.RewardScore))
		return outSynth, outWinner, ""
	}

	// Stage 2: surgical escalation
	firstErr, failDigest := summarizeCandidateFailures(allResults)
	var escPrompt strings.Builder
	escPrompt.WriteString("CASCADE ESCALATION: The fast Stage 1 attempt did not pass verification or quality gates.\n")
	escPrompt.WriteString("Fix the failure surgically using the trace below.\n\nOriginal request:\n" + stagePrompt + "\n")
	if clean := stripThinkingBlocks(stage1.Output); clean != "" {
		escPrompt.WriteString("\nStage 1 draft:\n" + headTailTrim(clean, 1500, 700) + "\n")
	}
	if strings.TrimSpace(stage1.DiffPatch) != "" {
		escPrompt.WriteString("\nStage 1 diff:\n" + headTailTrim(stage1.DiffPatch, 1400, 600) + "\n")
	}
	if failDigest != "" {
		escPrompt.WriteString("\nFailure trace:\n" + failDigest + "\n")
	}

	escSpec, hasDistinct := distinctEscalator(req.Workers[0], req)
	var stage2Results []orchestratorWorkerOutcome
	if hasDistinct && ctx.Err() == nil {
		addBoard(escSpec.displayName(), "cascade", "failover", fmt.Sprintf("Stage 1 score %d/100; escalating to %s.", stage1.RewardScore, escSpec.displayName()))
		s2ID := idPrefix + "cas-g2-esc"
		s2Task := orchestratorSubtask{
			ID:       s2ID,
			Title:    "Stage 2 · Escalation",
			Role:     "escalator",
			Prompt:   escPrompt.String(),
			WorkerID: s2ID,
		}
		res := runOneWorker(s2Task, escSpec, workerMode, canIsolate, 2)
		stage2Results = append(stage2Results, res)
	} else if ctx.Err() == nil {
		addBoard(req.Workers[0].displayName(), "cascade", "plan", fmt.Sprintf("Stage 1 score %d/100; launching 2 diverse evolutionary retries.", stage1.RewardScore))
		retryTemps := []float64{0.45, 0.75}
		retrySeeds := []int{202, 303}
		stage2Results = make([]orchestratorWorkerOutcome, 2)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				sp := req.Workers[0]
				t := retryTemps[idx]
				sd := retrySeeds[idx]
				sp.Temperature = &t
				sp.Seed = &sd
				s2ID := fmt.Sprintf("%scas-g2-r%d", idPrefix, idx+1)
				s2Task := orchestratorSubtask{
					ID:       s2ID,
					Title:    fmt.Sprintf("Stage 2 · Retry %d", idx+1),
					Role:     "retry",
					Prompt:   escPrompt.String(),
					WorkerID: s2ID,
				}
				stage2Results[idx] = runOneWorker(s2Task, sp, workerMode, canIsolate, 2)
			}(i)
		}
		wg.Wait()
	}
	allResults = append(allResults, stage2Results...)
	bestIdx, best := pickBestCandidate(allResults)
	improved := bestIdx > 0 && (stage1.Status != "done" || best.RewardScore > stage1.RewardScore)
	if improved {
		distillLessonFromRecovery(
			ws,
			stagePrompt,
			best.Model.displayName(),
			best.VerifyCmd,
			firstErr,
			headTailTrim(stripThinkingBlocks(best.Output), 160, 60),
		)
	}
	evoReport := &orchestratorEvolutionReport{
		Generations:         2,
		CandidatesRun:       len(allResults),
		VerifiedCount:       countVerifiedCandidates(allResults),
		BestScore:           best.RewardScore,
		ImprovedByEvolution: improved,
		Escalated:           true,
	}
	defaultOrchestrator.update(runID, func(rec *orchestratorRunRecord) { rec.Evolution = cloneOrchestratorEvolution(evoReport) })
	sendEvent(map[string]any{"orchestrator_event": "evolution", "evolution": evoReport})

	if bestIdx < 0 {
		return "", "", "cascade Stage 1 and Stage 2 both failed"
	}
	best.Winner = true
	setWorker(best)
	outWinner = best.WorkerID
	outSynth = stripThinkingBlocks(best.Output)
	emitSynth(outSynth)
	recordForgeTrajectory(ws, "cascade", stagePrompt, best, allResults)
	addBoard(best.Model.displayName(), "winner", "synthesis", fmt.Sprintf("Cascade escalated winner: %s (score %d/100).", best.Model.displayName(), best.RewardScore))
	return outSynth, outWinner, ""
}
