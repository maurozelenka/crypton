package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type timeTravelStep struct {
	Seq        int    `json:"seq"`
	Event      string `json:"event"`
	Tool       string `json:"tool,omitempty"`
	Target     string `json:"target,omitempty"`
	Summary    string `json:"summary,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
	Failed     bool   `json:"failed,omitempty"`
	Timestamp  int64  `json:"ts"`
}

type timeTravelTurnView struct {
	TurnID         string           `json:"turnId"`
	Model          string           `json:"model,omitempty"`
	Provider       string           `json:"provider,omitempty"`
	Status         string           `json:"status,omitempty"`
	Goal           string           `json:"goal,omitempty"`
	FilesModified  []string         `json:"filesModified,omitempty"`
	ClaimScore     *int             `json:"claimScore,omitempty"`
	CompactedChars int              `json:"compactedChars,omitempty"`
	Steps          []timeTravelStep `json:"steps"`
}

type selfTestCheck struct {
	Name       string `json:"name"`
	Passed     bool   `json:"passed"`
	DurationMs int64  `json:"durationMs"`
	Detail     string `json:"detail"`
}

type engineSelfTestReport struct {
	Passed     int             `json:"passed"`
	Total      int             `json:"total"`
	AllGreen   bool            `json:"allGreen"`
	DurationMs int64           `json:"durationMs"`
	Checks     []selfTestCheck `json:"checks"`
}

func inspectTurnTimeTravel(turnID string) (timeTravelTurnView, error) {
	view := timeTravelTurnView{
		TurnID: turnID,
		Steps:  []timeTravelStep{},
	}
	for _, j := range defaultTurnJournal.list("", "", 50) {
		if j.TurnID == turnID {
			view.Model = j.Model
			view.Provider = j.Provider
			view.Status = j.Status
			view.Goal = j.Goal
			view.FilesModified = j.FilesModified
			view.CompactedChars = j.CompactedChars
			break
		}
	}
	events, err := defaultTurnEventLog.read(turnID)
	if err != nil {
		if os.IsNotExist(err) {
			return view, nil
		}
		return view, err
	}
	for _, ev := range events {
		kind, _ := ev.Event["agent_event"].(string)
		st := timeTravelStep{
			Seq:       ev.Seq,
			Event:     kind,
			Timestamp: ev.Timestamp,
		}
		if t, ok := ev.Event["tool"].(string); ok {
			st.Tool = t
		}
		if tgt, ok := ev.Event["target"].(string); ok {
			st.Target = tgt
		}
		if sum, ok := ev.Event["summary"].(string); ok {
			st.Summary = sum
		}
		if d, ok := ev.Event["durationMs"].(float64); ok {
			st.DurationMs = int64(d)
		}
		if f, ok := ev.Event["failed"].(bool); ok {
			st.Failed = f
		}
		if kind == "claim_verification" {
			if sc, ok := ev.Event["score"].(float64); ok {
				iv := int(sc)
				view.ClaimScore = &iv
			}
		}
		view.Steps = append(view.Steps, st)
	}
	return view, nil
}

func forkTurnFromStep(turnID string, upToSeq int) (map[string]any, error) {
	view, err := inspectTurnTimeTravel(turnID)
	if err != nil {
		return nil, err
	}
	var kept []timeTravelStep
	touched := map[string]bool{}
	var touchedList []string
	for _, st := range view.Steps {
		if upToSeq > 0 && st.Seq > upToSeq {
			break
		}
		kept = append(kept, st)
		if st.Event == "tool_result" && !st.Failed && (st.Tool == "write_file" || st.Tool == "edit_file" || st.Tool == "multi_edit") && st.Target != "" {
			if !touched[st.Target] {
				touched[st.Target] = true
				touchedList = append(touchedList, st.Target)
			}
		}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Time-travel fork from turn `%s` at event #%d.\n", turnID, upToSeq)
	if view.Goal != "" {
		fmt.Fprintf(&sb, "- Original task: %s\n", view.Goal)
	}
	if len(touchedList) > 0 {
		fmt.Fprintf(&sb, "- Files modified up to this checkpoint: %s\n", strings.Join(touchedList, ", "))
	}
	sb.WriteString("Explore an alternative cleaner approach from this checkpoint and verify with real tests.")
	return map[string]any{
		"turnId":     turnID,
		"upToSeq":    upToSeq,
		"stepsKept":  len(kept),
		"files":      touchedList,
		"forkPrompt": sb.String(),
	}, nil
}

func runAgentEngineSelfTest(ctx context.Context) engineSelfTestReport {
	startAll := time.Now()
	tmpDir, _ := os.MkdirTemp("", "crypton-selftest-*")
	defer os.RemoveAll(tmpDir)

	var checks []selfTestCheck
	run := func(name string, fn func() (bool, string)) {
		t0 := time.Now()
		ok, detail := fn()
		checks = append(checks, selfTestCheck{
			Name:       name,
			Passed:     ok,
			DurationMs: time.Since(t0).Milliseconds(),
			Detail:     detail,
		})
	}

	// 1. MCTS UCB1 & backprop
	run("mcts_ucb1_backprop", func() (bool, string) {
		tree := &mctsTree{
			RunID:  "st",
			RootID: "root",
			Nodes: map[string]*mctsNode{
				"root": {ID: "root", Status: "done"},
				"n1":   {ID: "n1", ParentID: "root", Depth: 1, Strategy: "a", Status: "done"},
				"n2":   {ID: "n2", ParentID: "root", Depth: 1, Strategy: "b", Status: "done"},
			},
		}
		backpropagateMCTS(tree, "n1", 40)
		backpropagateMCTS(tree, "n2", 90)
		sel := selectBestUCBNode(tree)
		return sel != nil && sel.ID == "n2", fmt.Sprintf("selected=%v ucb=%.2f", sel.ID, sel.UCBScore)
	})

	// 2. Hybrid RAG RRF + caller expansion
	run("hybrid_rag_rrf_callers", func() (bool, string) {
		ragDir := filepath.Join(tmpDir, "rag")
		_ = os.MkdirAll(ragDir, 0o755)
		_ = os.WriteFile(filepath.Join(ragDir, "calc.go"), []byte("package demo\nfunc ComputeInvoiceTotal(price int) int { return price * 2 }\n"), 0o644)
		_ = os.WriteFile(filepath.Join(ragDir, "handler.go"), []byte("package demo\nfunc HandleOrder() int { return ComputeInvoiceTotal(10) }\n"), 0o644)
		res := searchHybridCodeRAG(ctx, ragDir, "invoice total", 4, 400, true)
		defaultHybridRAGCache.invalidate(ragDir)
		hasCaller := false
		for _, h := range res.Hits {
			if strings.Contains(h.Via, "caller") {
				hasCaller = true
			}
		}
		return len(res.Hits) >= 2 && hasCaller, fmt.Sprintf("hits=%d caller=%v", len(res.Hits), hasCaller)
	})

	// 3. Claim Verifier grounding
	run("claim_verifier_grounding", func() (bool, string) {
		_ = os.WriteFile(filepath.Join(tmpDir, "real.go"), []byte("package x\n"), 0o644)
		bad := verifyResponseClaims(tmpDir, "I edited `ghost.go` and all tests pass.", newTurnLedger())
		good := verifyResponseClaims(tmpDir, "Checked `real.go`.", newTurnLedger())
		return !bad.Verified && good.Verified, fmt.Sprintf("bad=%d good=%d", bad.Score, good.Score)
	})

	// 4. Bandit router UCB1 (isolated store)
	run("bandit_router_ucb1", func() (bool, string) {
		br := &banditRouterStore{path: filepath.Join(tmpDir, "bandit.json"), arms: map[string]banditArmStats{}}
		br.recordOutcome("ollama", "qwen3-coder", "go_backend", true, 92, 400, 0)
		br.recordOutcome("ollama", "qwen3-coder", "go_backend", true, 95, 380, 0)
		br.recordOutcome("openai", "weak-m", "go_backend", false, 10, 900, 0.05)
		dec := br.recommend("fix go test in handler.go", []banditCandidate{
			{Provider: "ollama", Model: "qwen3-coder", IsLocal: true},
			{Provider: "openai", Model: "weak-m", IsLocal: false, EstCostUSD: 0.05},
		}, false, 0)
		return dec.Recommended.Model == "qwen3-coder", dec.Rationale
	})

	// 5. Live Steer bus
	run("live_steer_bus", func() (bool, string) {
		b := &liveSteerBus{}
		b.push("st-t", "st-r", "pivot")
		got := b.drain("st-t", "st-r")
		return len(got) == 1 && got[0].Message == "pivot", fmt.Sprintf("drained=%d", len(got))
	})

	// 6. Browser handoff broker
	run("browser_handoff_broker", func() (bool, string) {
		br := &browserHandoffBroker{pending: map[string]*pendingBrowserHandoff{}, timeout: 2 * time.Second}
		h := br.create("r", "t", "https://example.com", "login", "")
		ok := br.resolve(h.ID, browserHandoffDecision{Action: "resume"})
		dec, err := br.wait(ctx, h)
		return ok && err == nil && dec.Action == "resume", dec.Action
	})

	// 7. Goal judge evaluator
	run("goal_judge_evaluator", func() (bool, string) {
		g := agentGoal{ID: "g", Title: "Demo", Criteria: []goalCriterion{{ID: "c1", Text: "cache created"}}, MaxAutoContinues: 2}
		upd, v, cont := evaluateAgentGoal(ctx, g, "The cache was created cleanly.")
		return v.Achieved && !cont && upd.Status == "achieved", v.Summary
	})

	// 8. Aux vision metadata fallback
	run("aux_vision_metadata", func() (bool, string) {
		ok := modelSupportsVision("ollama", "qwen2.5vl:7b") && !modelSupportsVision("ollama", "deepseek-r1:14b")
		return ok, "classifier ok"
	})

	// 9. Context pruner retained tail
	run("context_pruner_retained_tail", func() (bool, string) {
		big := strings.Repeat("X", 2000)
		convo := []agentMessage{
			{Role: "system", Content: "s"},
			{Role: "tool", Content: big},
			{Role: "tool", Content: "tail1-" + big},
			{Role: "tool", Content: "tail2-" + big},
		}
		out, n, _ := pruneOldToolOutputsWithRetainedTail(convo, 2048, 2)
		return n == 1 && out[2].Content == convo[2].Content, fmt.Sprintf("pruned=%d", n)
	})

	// 10. Doom-loop detector
	run("doom_loop_detector", func() (bool, string) {
		d := newDoomLoopDetector()
		d.record("read_file", "a.go", "1", "ok")
		d.record("read_file", "b.go", "2", "ok")
		d.record("read_file", "a.go", "1", "ok")
		trig, pat, _ := d.record("read_file", "b.go", "2", "ok")
		return trig && pat == "ping_pong", pat
	})

	// 11. Saved logins redactor (isolated store)
	run("saved_logins_redactor", func() (bool, string) {
		sl := &savedLoginsStore{secretCache: map[string]string{"id1": "tok_selftest_999888"}}
		red := sl.redactText("header=tok_selftest_999888")
		return !strings.Contains(red, "tok_selftest_999888") && strings.Contains(red, "[REDACTED:SAVED_LOGIN]"), "redacted"
	})

	// 12. EventLog NDJSON durability (isolated store)
	run("event_log_ndjson_durability", func() (bool, string) {
		evStore := newTurnEventLogStore(filepath.Join(tmpDir, "events"))
		evStore.append("st-turn-1", map[string]any{"agent_event": "tool_result", "tool": "read_file", "target": "real.go"})
		evs, err := evStore.read("st-turn-1")
		return err == nil && len(evs) == 1, fmt.Sprintf("events=%d", len(evs))
	})

	passed := 0
	for _, c := range checks {
		if c.Passed {
			passed++
		}
	}
	return engineSelfTestReport{
		Passed:     passed,
		Total:      len(checks),
		AllGreen:   passed == len(checks),
		DurationMs: time.Since(startAll).Milliseconds(),
		Checks:     checks,
	}
}

func (s *Server) handleAgentTimeTravelTurns(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "turns": defaultTurnJournal.list("", "", 25)})
}

func (s *Server) handleAgentTimeTravelInspect(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	turnID := strings.TrimSpace(r.URL.Query().Get("turnId"))
	if !isSafeTurnID(turnID) {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid turnId"})
		return
	}
	view, err := inspectTurnTimeTravel(turnID)
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "turn": view})
}

func (s *Server) handleAgentTimeTravelForkStep(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		TurnID  string `json:"turnId"`
		UpToSeq int    `json:"upToSeq"`
	}
	if err := readJSONBody(r, &body); err != nil || !isSafeTurnID(body.TurnID) {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid turnId"})
		return
	}
	out, err := forkTurnFromStep(body.TurnID, body.UpToSeq)
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "fork": out})
}

func (s *Server) handleAgentEngineSelfTest(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	rep := runAgentEngineSelfTest(r.Context())
	sendJSON(w, http.StatusOK, map[string]any{"ok": rep.AllGreen, "report": rep})
}
