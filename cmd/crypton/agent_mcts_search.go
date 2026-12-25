package main

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

type mctsNode struct {
	ID            string   `json:"id"`
	ParentID      string   `json:"parentId,omitempty"`
	Depth         int      `json:"depth"`
	Strategy      string   `json:"strategy"`
	Hypothesis    string   `json:"hypothesis"`
	WorkerID      string   `json:"workerId,omitempty"`
	Model         string   `json:"model,omitempty"`
	Visits        int      `json:"visits"`
	TotalReward   float64  `json:"totalReward"`
	MeanReward    float64  `json:"meanReward"`
	UCBScore      float64  `json:"ucbScore"`
	BestReward    int      `json:"bestReward"`
	VerifyPassed  *bool    `json:"verifyPassed,omitempty"`
	Status        string   `json:"status"` // pending | done | failed
	DiffSummary   string   `json:"diffSummary,omitempty"`
	OutputExcerpt string   `json:"outputExcerpt,omitempty"`
	Children      []string `json:"children,omitempty"`
}

type mctsTree struct {
	RunID        string               `json:"runId"`
	RootID       string               `json:"rootId"`
	Nodes        map[string]*mctsNode `json:"nodes"`
	BestNodeID   string               `json:"bestNodeId,omitempty"`
	Iterations   int                  `json:"iterations"`
	EarlyStopped bool                 `json:"earlyStopped"`
	CreatedAt    string               `json:"createdAt"`
}

type mctsTreeStore struct {
	mu    sync.Mutex
	trees map[string]*mctsTree
	order []string
	max   int
}

var defaultMCTSTrees = &mctsTreeStore{
	trees: make(map[string]*mctsTree),
	max:   30,
}

func (s *mctsTreeStore) put(t *mctsTree) {
	if t == nil || strings.TrimSpace(t.RunID) == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.trees[t.RunID]; !exists {
		s.order = append(s.order, t.RunID)
		for len(s.order) > s.max {
			old := s.order[0]
			s.order = s.order[1:]
			delete(s.trees, old)
		}
	}
	s.trees[t.RunID] = t
}

func (s *mctsTreeStore) get(runID string) (*mctsTree, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.trees[strings.TrimSpace(runID)]
	return t, ok
}

func (s *mctsTreeStore) list() []*mctsTree {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*mctsTree, 0, len(s.order))
	for i := len(s.order) - 1; i >= 0; i-- {
		if t, ok := s.trees[s.order[i]]; ok {
			out = append(out, t)
		}
	}
	return out
}

func computeUCB1(node *mctsNode, parentVisits int, explorationC float64) float64 {
	if node == nil {
		return -1
	}
	if node.Visits == 0 {
		return 1e9
	}
	if explorationC <= 0 {
		explorationC = 1.15
	}
	pv := parentVisits
	if pv < 1 {
		pv = 1
	}
	exploit := node.MeanReward / 100.0
	explore := explorationC * math.Sqrt(math.Log(float64(pv))/float64(node.Visits))
	return exploit + explore
}

func backpropagateMCTS(tree *mctsTree, nodeID string, reward int) {
	if tree == nil {
		return
	}
	curID := nodeID
	for curID != "" {
		n, ok := tree.Nodes[curID]
		if !ok {
			break
		}
		n.Visits++
		n.TotalReward += float64(reward)
		n.MeanReward = n.TotalReward / float64(n.Visits)
		if reward > n.BestReward {
			n.BestReward = reward
		}
		curID = n.ParentID
	}
	root := tree.Nodes[tree.RootID]
	rootVisits := 1
	if root != nil && root.Visits > 0 {
		rootVisits = root.Visits
	}
	for _, n := range tree.Nodes {
		if n.ID == tree.RootID {
			continue
		}
		pv := rootVisits
		if p, ok := tree.Nodes[n.ParentID]; ok && p.Visits > 0 {
			pv = p.Visits
		}
		n.UCBScore = computeUCB1(n, pv, 1.15)
	}
}

func selectBestUCBNode(tree *mctsTree) *mctsNode {
	if tree == nil {
		return nil
	}
	var best *mctsNode
	bestScore := -1.0
	for _, n := range tree.Nodes {
		if n.ID == tree.RootID || n.Depth >= 3 || n.Status == "pending" {
			continue
		}
		pv := 1
		if p, ok := tree.Nodes[n.ParentID]; ok && p.Visits > 0 {
			pv = p.Visits
		}
		score := computeUCB1(n, pv, 1.15)
		n.UCBScore = score
		if best == nil || score > bestScore {
			best = n
			bestScore = score
		}
	}
	return best
}

func executeMCTSMode(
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
		if len(req.Workers) > 0 {
			return req.Workers[idx%len(req.Workers)]
		}
		if req.Coordinator != nil {
			return *req.Coordinator
		}
		return orchestratorModelSpec{Provider: "ollama", Model: "default"}
	}

	strategies := []struct {
		name string
		temp float64
		hint string
	}{
		{"minimal-surgical", 0.15, "Apply the smallest possible surgical change with zero unrelated edits."},
		{"architectural-clean", 0.35, "Design a clean, modular solution prioritizing readability and separation of concerns."},
		{"defensive-edge-first", 0.55, "Prioritize edge cases, validation guards, error handling, and backwards compatibility."},
	}

	branchCount := len(req.Workers)
	if branchCount < 2 {
		branchCount = 2
	}
	if branchCount > 3 {
		branchCount = 3
	}

	tree := &mctsTree{
		RunID:     runID,
		RootID:    "root",
		Nodes:     map[string]*mctsNode{"root": {ID: "root", Depth: 0, Strategy: "root", Hypothesis: headTailTrim(stagePrompt, 120, 40), Status: "done"}},
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}

	outcomesByNode := map[string]orchestratorWorkerOutcome{}
	var allOutcomes []orchestratorWorkerOutcome
	var bestReward int
	var bestNodeID string

	addBoard("MCTS Search", "orchestrator", "phase", fmt.Sprintf("Expanding %d initial patch hypotheses with UCB1 exploration + execution-grounded rewards.", branchCount))

	for i := 0; i < branchCount; i++ {
		if ctx.Err() != nil {
			break
		}
		st := strategies[i%len(strategies)]
		spec := pickSpec(i)
		tVal := st.temp
		spec.Temperature = &tVal
		nodeID := fmt.Sprintf("%sn1-%d", idPrefix, i+1)
		task := orchestratorSubtask{
			ID:     nodeID,
			Title:  fmt.Sprintf("MCTS [%s]", st.name),
			Role:   "implementer",
			Prompt: fmt.Sprintf("MCTS Hypothesis (%s): %s\n\nTask:\n%s", st.name, st.hint, stagePrompt),
		}
		wk := runOneWorker(task, spec, "agent", canIsolate, 1)
		rb := scoreCandidateOutcome(ctx, ws, wk)
		wk.RewardScore = rb.Total
		wk.RewardNotes = rb.Notes
		outcomesByNode[nodeID] = wk
		allOutcomes = append(allOutcomes, wk)
		setWorker(wk)

		status := "done"
		if wk.Status == "failed" {
			status = "failed"
		}
		node := &mctsNode{
			ID:            nodeID,
			ParentID:      "root",
			Depth:         1,
			Strategy:      st.name,
			Hypothesis:    st.hint,
			WorkerID:      wk.WorkerID,
			Model:         wk.Model.displayName(),
			VerifyPassed:  wk.VerifyPassed,
			Status:        status,
			DiffSummary:   wk.DiffSummary,
			OutputExcerpt: headTailTrim(stripThinkingBlocks(wk.Output), 160, 100),
		}
		tree.Nodes[nodeID] = node
		tree.Nodes["root"].Children = append(tree.Nodes["root"].Children, nodeID)
		backpropagateMCTS(tree, nodeID, rb.Total)
		tree.Iterations++

		if bestNodeID == "" || rb.Total > bestReward {
			bestReward = rb.Total
			bestNodeID = nodeID
			tree.BestNodeID = bestNodeID
		}
		sendEvent(map[string]any{"type": "mcts_node", "runId": runID, "node": node})
		addBoard(wk.Model.displayName(), "mcts", "score", fmt.Sprintf("Branch %s -> reward %d/100 (%s)", st.name, rb.Total, strings.Join(rb.Notes, ", ")))

		if wk.VerifyPassed != nil && *wk.VerifyPassed && rb.Total >= 88 {
			tree.EarlyStopped = true
			addBoard("MCTS Search", "orchestrator", "verify", fmt.Sprintf("Early stop: %s passed verification with %d/100 reward.", st.name, rb.Total))
			break
		}
	}

	// UCB1 Guided Expansion & Refinement
	for r := 1; !tree.EarlyStopped && r <= maxRounds && ctx.Err() == nil; r++ {
		parent := selectBestUCBNode(tree)
		if parent == nil {
			break
		}
		parentOut := outcomesByNode[parent.ID]
		spec := pickSpec(branchCount + r - 1)
		tVal := 0.2
		spec.Temperature = &tVal
		childID := fmt.Sprintf("%sn%d-%d", idPrefix, parent.Depth+1, r)
		feedback := strings.TrimSpace(parentOut.VerifyOutput)
		if feedback == "" {
			feedback = strings.Join(parentOut.RewardNotes, ", ")
		}
		task := orchestratorSubtask{
			ID:     childID,
			Title:  fmt.Sprintf("MCTS Refine (%s d%d)", parent.Strategy, parent.Depth+1),
			Role:   "implementer",
			Prompt: fmt.Sprintf("MCTS UCB1 Refinement (parent=%s, reward=%d/100, notes=%s).\nFix issues from previous attempt and keep all tests passing.\n\nOriginal task:\n%s\n\nParent output/verify:\n%s", parent.Strategy, parent.BestReward, strings.Join(parentOut.RewardNotes, ", "), stagePrompt, headTailTrim(feedback, 600, 400)),
		}
		addBoard("MCTS Search", "orchestrator", "phase", fmt.Sprintf("Refining UCB1 leader %s (UCB=%.2f, reward=%d/100) [iter %d/%d]", parent.Strategy, parent.UCBScore, parent.BestReward, r, maxRounds))
		wk := runOneWorker(task, spec, "agent", canIsolate, r+1)
		rb := scoreCandidateOutcome(ctx, ws, wk)
		wk.RewardScore = rb.Total
		wk.RewardNotes = rb.Notes
		outcomesByNode[childID] = wk
		allOutcomes = append(allOutcomes, wk)
		setWorker(wk)

		status := "done"
		if wk.Status == "failed" {
			status = "failed"
		}
		child := &mctsNode{
			ID:            childID,
			ParentID:      parent.ID,
			Depth:         parent.Depth + 1,
			Strategy:      parent.Strategy + " -> refine",
			Hypothesis:    "UCB1 guided refinement",
			WorkerID:      wk.WorkerID,
			Model:         wk.Model.displayName(),
			VerifyPassed:  wk.VerifyPassed,
			Status:        status,
			DiffSummary:   wk.DiffSummary,
			OutputExcerpt: headTailTrim(stripThinkingBlocks(wk.Output), 160, 100),
		}
		tree.Nodes[childID] = child
		parent.Children = append(parent.Children, childID)
		backpropagateMCTS(tree, childID, rb.Total)
		tree.Iterations++
		sendEvent(map[string]any{"type": "mcts_node", "runId": runID, "node": child})

		if rb.Total > bestReward {
			bestReward = rb.Total
			bestNodeID = childID
			tree.BestNodeID = bestNodeID
		}
		if wk.VerifyPassed != nil && *wk.VerifyPassed && rb.Total >= 88 {
			tree.EarlyStopped = true
			addBoard("MCTS Search", "orchestrator", "verify", fmt.Sprintf("Converged on %s with verified reward %d/100.", childID, rb.Total))
			break
		}
	}

	defaultMCTSTrees.put(tree)

	winner, ok := outcomesByNode[bestNodeID]
	if ok {
		winner.Winner = true
		if winner.VerifyPassed != nil && *winner.VerifyPassed {
			defaultReflexionStore.upsert(ws, reflexionLesson{
				Pattern:   "mcts",
				Mistake:   "Single-shot patches fail on edge cases",
				FixRule:   fmt.Sprintf("Use MCTS UCB1 exploration; winning strategy achieved %d/100", bestReward),
				VerifyCmd: winner.VerifyCmd,
				Model:     winner.Model.displayName(),
				Tags:      []string{"mcts", "search"},
			})
		}
		recordForgeTrajectory(ws, "mcts", stagePrompt, winner, allOutcomes)
	}

	summary := fmt.Sprintf(
		"### MCTS Tree Search Summary\n\n- **Nodes explored:** `%d` (early stop: `%v`)\n- **Best node:** `%s` (`%s`, reward **`%d/100`**)\n\n%s",
		len(tree.Nodes)-1,
		tree.EarlyStopped,
		bestNodeID,
		winner.Model.displayName(),
		bestReward,
		stripThinkingBlocks(winner.Output),
	)
	outSynth = summary
	outWinner = winner.WorkerID
	emitSynth(summary)
	sendEvent(map[string]any{"type": "mcts_complete", "runId": runID, "bestNodeId": bestNodeID, "bestReward": bestReward, "nodes": len(tree.Nodes) - 1})
	if winner.Status == "failed" {
		outErr = winner.Error
	}
	return outSynth, outWinner, outErr
}

func (s *Server) handleAgentMCTSTree(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	runID := strings.TrimSpace(r.URL.Query().Get("runId"))
	if runID == "" {
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "trees": defaultMCTSTrees.list()})
		return
	}
	tree, ok := defaultMCTSTrees.get(runID)
	if !ok {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "MCTS tree not found"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "tree": tree})
}
