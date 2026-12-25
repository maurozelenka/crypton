package main

import (
	"context"
	"fmt"
)

// executeTDDMode runs a strict Red -> Green -> Refactor autonomous coding topology:
// 1. RED: writes failing unit tests first (flags bogus always-passing tests).
// 2. GREEN: iterates with minimal implementation until auto-verify passes (up to maxRounds).
// 3. REFACTOR: polishes the verified Green patch and rolls back automatically if tests regress.
func executeTDDMode(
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
	if maxRounds < 1 {
		maxRounds = 2
	}
	if maxRounds > 4 {
		maxRounds = 4
	}
	pickSpec := func(idx int) orchestratorModelSpec {
		if len(req.Workers) > idx {
			return req.Workers[idx]
		}
		if len(req.Workers) > 0 {
			return req.Workers[0]
		}
		if req.Coordinator != nil {
			return *req.Coordinator
		}
		return orchestratorModelSpec{Provider: "ollama", Model: "default"}
	}
	redSpec := pickSpec(0)
	greenSpec := pickSpec(1)
	refactorSpec := greenSpec
	if req.Reviewer != nil && req.Reviewer.effectiveModel() != "" {
		refactorSpec = *req.Reviewer
	} else if len(req.Workers) >= 3 {
		refactorSpec = req.Workers[2]
	}

	var allOutcomes []orchestratorWorkerOutcome

	// Phase 1: RED (failing tests first)
	addBoard("TDD Coordinator", "orchestrator", "phase", "Phase 1/3 [RED]: authoring failing tests before implementation.")
	redTask := orchestratorSubtask{
		ID:     idPrefix + "tdd-red",
		Title:  "TDD RED: Write failing tests",
		Role:   "tester",
		Prompt: fmt.Sprintf("TDD Phase RED. Write focused unit tests covering the requirement below WITHOUT writing the full production fix yet so the tests fail initially:\n\n%s", stagePrompt),
	}
	redOut := runOneWorker(redTask, redSpec, "agent", canIsolate, 1)
	redVerified := redOut.VerifyPassed != nil && !*redOut.VerifyPassed
	if redVerified {
		addBoard(redOut.Model.displayName(), "tester", "verify", "RED verified: new tests fail as expected before implementation.")
	} else {
		addBoard(redOut.Model.displayName(), "tester", "status", "RED note: tests did not fail yet (ensure assertions cover the missing behavior).")
	}
	allOutcomes = append(allOutcomes, redOut)
	setWorker(redOut)

	// Phase 2: GREEN (minimal passing implementation loop)
	var greenBest orchestratorWorkerOutcome
	greenPassed := false
	prevErr := redOut.VerifyOutput
	if prevErr == "" {
		prevErr = redOut.Error
	}
	for round := 1; round <= maxRounds; round++ {
		addBoard("TDD Coordinator", "orchestrator", "phase", fmt.Sprintf("Phase 2/3 [GREEN] round %d/%d: implementing minimal passing fix.", round, maxRounds))
		greenPrompt := fmt.Sprintf("TDD Phase GREEN (round %d/%d). Implement the minimal production change required to make all tests pass.\n\nRequirement:\n%s\n\nLatest test/output:\n%s", round, maxRounds, stagePrompt, headTailTrim(prevErr, 700, 400))
		greenTask := orchestratorSubtask{
			ID:     fmt.Sprintf("%stdd-green-r%d", idPrefix, round),
			Title:  fmt.Sprintf("TDD GREEN (round %d)", round),
			Role:   "implementer",
			Prompt: greenPrompt,
		}
		cur := runOneWorker(greenTask, greenSpec, "agent", canIsolate, round)
		allOutcomes = append(allOutcomes, cur)
		setWorker(cur)
		greenBest = cur
		if cur.VerifyPassed != nil && *cur.VerifyPassed {
			greenPassed = true
			addBoard(cur.Model.displayName(), "implementer", "verify", fmt.Sprintf("GREEN verified on round %d!", round))
			break
		}
		prevErr = cur.VerifyOutput
		if prevErr == "" {
			prevErr = cur.Error
		}
	}

	winner := greenBest
	winner.Winner = true

	// Phase 3: REFACTOR (only when GREEN passed; rollback safely on regression)
	if greenPassed {
		addBoard("TDD Coordinator", "orchestrator", "phase", "Phase 3/3 [REFACTOR]: polishing verified GREEN solution with regression guard.")
		refTask := orchestratorSubtask{
			ID:     idPrefix + "tdd-refactor",
			Title:  "TDD REFACTOR: Polish verified code",
			Role:   "reviewer",
			Prompt: fmt.Sprintf("TDD Phase REFACTOR. Tests are GREEN. Improve readability, modularity, or edge-case guards minimally without changing behavior.\n\nRequirement:\n%s\n\nPrevious GREEN diff/summary:\n%s", stagePrompt, headTailTrim(greenBest.Output, 600, 300)),
		}
		refOut := runOneWorker(refTask, refactorSpec, "agent", canIsolate, 1)
		allOutcomes = append(allOutcomes, refOut)
		setWorker(refOut)
		if refOut.VerifyPassed != nil && *refOut.VerifyPassed {
			winner = refOut
			winner.Winner = true
			addBoard(refOut.Model.displayName(), "reviewer", "verify", "REFACTOR verified: tests remain green.")
		} else {
			addBoard(refOut.Model.displayName(), "reviewer", "failover", "REFACTOR regressed tests; keeping verified GREEN solution.")
		}
		defaultReflexionStore.upsert(ws, reflexionLesson{
			Pattern:   "tdd",
			Mistake:   "Skipping failing test verification before implementation",
			FixRule:   "Verify RED failure first, implement minimal GREEN change, then refactor under passing test guard",
			VerifyCmd: winner.VerifyCmd,
			Model:     winner.Model.displayName(),
			Tags:      []string{"tdd", "testing"},
		})
	}

	recordForgeTrajectory(ws, "tdd", stagePrompt, winner, allOutcomes)
	summary := fmt.Sprintf(
		"### TDD Red-Green-Refactor Summary\n\n- **RED verified:** `%v`\n- **GREEN passed:** `%v`\n- **Winning step:** `%s` (`%s`)\n\n%s",
		redVerified,
		greenPassed,
		winner.TaskTitle,
		winner.Model.displayName(),
		stripThinkingBlocks(winner.Output),
	)
	outSynth = summary
	outWinner = winner.WorkerID
	emitSynth(summary)
	sendEvent(map[string]any{"type": "tdd_complete", "runId": runID, "redVerified": redVerified, "greenPassed": greenPassed, "winnerId": outWinner})
	if !greenPassed && winner.Status == "failed" {
		outErr = winner.Error
	}
	return outSynth, outWinner, outErr
}
