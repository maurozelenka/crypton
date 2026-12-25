package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type goalCriterion struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Met      bool   `json:"met"`
	Evidence string `json:"evidence,omitempty"`
}

type goalVerdict struct {
	Achieved         bool     `json:"achieved"`
	Confidence       int      `json:"confidence"`
	Summary          string   `json:"summary"`
	MetCriteria      []string `json:"metCriteria"`
	MissingCriteria  []string `json:"missingCriteria"`
	NextActionPrompt string   `json:"nextActionPrompt,omitempty"`
	VerifyExitCode   *int     `json:"verifyExitCode,omitempty"`
	VerifyOutput     string   `json:"verifyOutput,omitempty"`
	EvaluatedAt      string   `json:"evaluatedAt"`
}

type agentGoal struct {
	ID               string          `json:"id"`
	Workspace        string          `json:"workspace,omitempty"`
	ThreadID         string          `json:"threadId,omitempty"`
	Title            string          `json:"title"`
	Criteria         []goalCriterion `json:"criteria"`
	VerifyCommand    string          `json:"verifyCommand,omitempty"`
	MaxAutoContinues int             `json:"maxAutoContinues"`
	Iteration        int             `json:"iteration"`
	Status           string          `json:"status"` // active | achieved | paused | failed
	LastVerdict      *goalVerdict    `json:"lastVerdict,omitempty"`
	CreatedAt        string          `json:"createdAt"`
	UpdatedAt        string          `json:"updatedAt"`
}

type goalStore struct {
	mu    sync.Mutex
	inMem map[string][]agentGoal
}

var defaultGoalStore = &goalStore{
	inMem: make(map[string][]agentGoal),
}

func newGoalID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("goal-%d", time.Now().UnixNano())
	}
	return "goal-" + hex.EncodeToString(b[:])
}

func goalFilePath(workspace string) string {
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		return ""
	}
	return filepath.Join(ws, ".crypton", "goals.json")
}

func (gs *goalStore) loadLocked(workspace string) []agentGoal {
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		return append([]agentGoal(nil), gs.inMem["__global__"]...)
	}
	p := goalFilePath(ws)
	raw, _, err := readJSONWithBackupFallback(p)
	if err != nil {
		return nil
	}
	var list []agentGoal
	if json.Unmarshal(raw, &list) != nil {
		return nil
	}
	return list
}

func (gs *goalStore) saveLocked(workspace string, goals []agentGoal) error {
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		gs.inMem["__global__"] = append([]agentGoal(nil), goals...)
		return nil
	}
	p := goalFilePath(ws)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(goals, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteJSONDurable(p, data)
}

func (gs *goalStore) list(workspace, threadID string) []agentGoal {
	gs.mu.Lock()
	defer gs.mu.Unlock()
	all := gs.loadLocked(workspace)
	tid := strings.TrimSpace(threadID)
	if tid == "" {
		return all
	}
	out := make([]agentGoal, 0, len(all))
	for _, g := range all {
		if g.ThreadID == "" || g.ThreadID == tid {
			out = append(out, g)
		}
	}
	return out
}

func (gs *goalStore) upsert(g agentGoal) (agentGoal, error) {
	gs.mu.Lock()
	defer gs.mu.Unlock()
	now := time.Now().UTC().Format(time.RFC3339)
	if strings.TrimSpace(g.ID) == "" {
		g.ID = newGoalID()
	}
	if g.MaxAutoContinues <= 0 {
		g.MaxAutoContinues = 4
	}
	if g.MaxAutoContinues > 20 {
		g.MaxAutoContinues = 20
	}
	if g.Status == "" {
		g.Status = "active"
	}
	if g.CreatedAt == "" {
		g.CreatedAt = now
	}
	g.UpdatedAt = now
	for i := range g.Criteria {
		if g.Criteria[i].ID == "" {
			g.Criteria[i].ID = fmt.Sprintf("c%d", i+1)
		}
		g.Criteria[i].Text = strings.TrimSpace(g.Criteria[i].Text)
	}
	list := gs.loadLocked(g.Workspace)
	found := false
	for i := range list {
		if list[i].ID == g.ID {
			list[i] = g
			found = true
			break
		}
	}
	if !found {
		list = append([]agentGoal{g}, list...)
	}
	if err := gs.saveLocked(g.Workspace, list); err != nil {
		return g, err
	}
	return g, nil
}

func (gs *goalStore) get(workspace, id string) (agentGoal, bool) {
	gs.mu.Lock()
	defer gs.mu.Unlock()
	for _, g := range gs.loadLocked(workspace) {
		if g.ID == strings.TrimSpace(id) {
			return g, true
		}
	}
	return agentGoal{}, false
}

func (gs *goalStore) delete(workspace, id string) bool {
	gs.mu.Lock()
	defer gs.mu.Unlock()
	list := gs.loadLocked(workspace)
	out := make([]agentGoal, 0, len(list))
	removed := false
	for _, g := range list {
		if g.ID == strings.TrimSpace(id) {
			removed = true
			continue
		}
		out = append(out, g)
	}
	if removed {
		_ = gs.saveLocked(workspace, out)
	}
	return removed
}

func extractGoalKeywords(text string) []string {
	stop := map[string]bool{
		"the": true, "and": true, "for": true, "with": true, "that": true, "this": true,
		"from": true, "into": true, "have": true, "must": true, "all": true, "are": true,
		"los": true, "las": true, "con": true, "para": true, "por": true, "que": true, "una": true,
	}
	replacer := strings.NewReplacer(",", " ", ".", " ", ":", " ", ";", " ", "(", " ", ")", " ", "`", " ", "'", " ", "\"", " ", "/", " ", "-", " ")
	parts := strings.Fields(strings.ToLower(replacer.Replace(text)))
	var out []string
	seen := map[string]bool{}
	for _, p := range parts {
		if len(p) >= 3 && !stop[p] && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func evaluateAgentGoal(ctx context.Context, goal agentGoal, latestOutput string) (agentGoal, goalVerdict, bool) {
	outLower := strings.ToLower(latestOutput)
	blockerFound := strings.Contains(outLower, "cannot proceed") ||
		strings.Contains(outLower, "not completed") ||
		strings.Contains(outLower, "failed to") ||
		strings.Contains(outLower, "build failed") ||
		strings.Contains(outLower, "test failed") ||
		strings.Contains(outLower, "todo") && strings.Contains(outLower, "remaining")

	var verifyExit *int
	verifyOutput := ""
	verifyPassed := true
	if strings.TrimSpace(goal.VerifyCommand) != "" && strings.TrimSpace(goal.Workspace) != "" {
		vCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		vOut, vSummary := runLiveCommand(vCtx, goal.Workspace, goal.VerifyCommand, nil)
		cancel()
		verifyOutput = headTailTrim(vOut, 800, 1200)
		code := 1
		if vSummary == "Exit 0" {
			code = 0
		} else if strings.HasPrefix(vSummary, "Exit ") {
			fmt.Sscanf(strings.TrimPrefix(vSummary, "Exit "), "%d", &code)
		}
		verifyExit = &code
		verifyPassed = code == 0
	}

	openTodos, openTodoTitles := defaultTodoStore.unfinishedCount(goal.ThreadID, goal.Workspace)

	metList := []string{}
	missingList := []string{}
	updatedCriteria := make([]goalCriterion, len(goal.Criteria))
	copy(updatedCriteria, goal.Criteria)

	for i := range updatedCriteria {
		c := &updatedCriteria[i]
		kws := extractGoalKeywords(c.Text)
		hits := 0
		for _, kw := range kws {
			if strings.Contains(outLower, kw) || strings.Contains(strings.ToLower(verifyOutput), kw) {
				hits++
			}
		}
		criterionMet := false
		if verifyExit != nil {
			criterionMet = verifyPassed && (!blockerFound || hits > 0)
			if verifyPassed {
				c.Evidence = fmt.Sprintf("verify command exited 0 (%d/%d keyword matches)", hits, len(kws))
			} else {
				c.Evidence = fmt.Sprintf("verify command exited %d", *verifyExit)
			}
		} else if len(kws) == 0 {
			criterionMet = strings.TrimSpace(latestOutput) != "" && !blockerFound
			c.Evidence = "checked output completion"
		} else {
			need := 1
			if len(kws) >= 4 {
				need = 2
			}
			criterionMet = hits >= need && !blockerFound
			c.Evidence = fmt.Sprintf("%d/%d keywords matched in latest output", hits, len(kws))
		}
		c.Met = criterionMet
		if criterionMet {
			metList = append(metList, c.Text)
		} else {
			missingList = append(missingList, c.Text)
		}
	}

	if len(updatedCriteria) == 0 {
		if verifyExit != nil {
			if verifyPassed {
				metList = append(metList, "verify command passed")
			} else {
				missingList = append(missingList, fmt.Sprintf("verify command exited %d", *verifyExit))
			}
		} else if strings.TrimSpace(latestOutput) != "" && !blockerFound {
			metList = append(metList, "task output completed without blockers")
		} else {
			missingList = append(missingList, "task still incomplete")
		}
	}

	if openTodos > 0 {
		missingList = append(missingList, fmt.Sprintf("%d unfinished TODO(s): %s", openTodos, strings.Join(openTodoTitles, "; ")))
	}

	achieved := len(missingList) == 0 && verifyPassed
	total := len(metList) + len(missingList)
	conf := 50
	if total > 0 {
		conf = int((float64(len(metList)) / float64(total)) * 100)
	}
	if verifyExit != nil {
		if verifyPassed && achieved {
			conf = 96
		} else if !verifyPassed && conf > 45 {
			conf = 45
		}
	}

	summary := ""
	nextPrompt := ""
	if achieved {
		summary = fmt.Sprintf("Goal achieved (%d/%d checks passed).", len(metList), total)
	} else {
		summary = fmt.Sprintf("Goal not yet achieved: %d missing item(s).", len(missingList))
		var nb strings.Builder
		fmt.Fprintf(&nb, "[Goal Auto-Continue · Iteration %d/%d] Goal: %s\n", goal.Iteration+1, goal.MaxAutoContinues, goal.Title)
		nb.WriteString("The autonomous judge determined these items are still missing:\n")
		for _, m := range missingList {
			fmt.Fprintf(&nb, "- %s\n", m)
		}
		if verifyExit != nil && !verifyPassed {
			fmt.Fprintf(&nb, "\nVerification command `%s` exited with %d:\n%s\n", goal.VerifyCommand, *verifyExit, headTailTrim(verifyOutput, 300, 500))
		}
		nb.WriteString("\nComplete the missing items now, verify with real commands/tests, and report concise evidence.")
		nextPrompt = nb.String()
	}

	verdict := goalVerdict{
		Achieved:         achieved,
		Confidence:       conf,
		Summary:          summary,
		MetCriteria:      metList,
		MissingCriteria:  missingList,
		NextActionPrompt: nextPrompt,
		VerifyExitCode:   verifyExit,
		VerifyOutput:     verifyOutput,
		EvaluatedAt:      time.Now().UTC().Format(time.RFC3339),
	}

	goal.Criteria = updatedCriteria
	goal.Iteration++
	goal.LastVerdict = &verdict
	goal.UpdatedAt = verdict.EvaluatedAt
	if achieved {
		goal.Status = "achieved"
	} else if goal.Iteration >= goal.MaxAutoContinues {
		goal.Status = "paused"
	} else {
		goal.Status = "active"
	}

	shouldContinue := !achieved && goal.Status == "active"
	return goal, verdict, shouldContinue
}

func setGoalToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "set_goal",
			"description": "Define or update a verifiable autonomous goal with acceptance criteria and an optional verification command for this thread.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title":              map[string]any{"type": "string"},
					"criteria":           map[string]any{"type": "array", "items": map[string]string{"type": "string"}},
					"verify_command":     map[string]any{"type": "string", "description": "Optional shell command that must exit 0 to pass"},
					"max_auto_continues": map[string]any{"type": "integer", "description": "Max automatic follow-up iterations (default 4, max 20)"},
				},
				"required": []string{"title"},
			},
		},
	}
}

func checkGoalToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "check_goal",
			"description": "Run the autonomous goal judge on the active goal to verify whether all acceptance criteria and optional verification commands pass.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"goal_id":       map[string]any{"type": "string"},
					"latest_output": map[string]any{"type": "string"},
				},
			},
		},
	}
}

func (s *Server) handleAgentGoals(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		tid := strings.TrimSpace(r.URL.Query().Get("threadId"))
		goals := defaultGoalStore.list(ws, tid)
		if goals == nil {
			goals = []agentGoal{}
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "goals": goals})
	case http.MethodPost:
		var body struct {
			ID               string   `json:"id"`
			Action           string   `json:"action"` // pause | resume | achieve
			Workspace        string   `json:"workspace"`
			ThreadID         string   `json:"threadId"`
			Title            string   `json:"title"`
			Criteria         []string `json:"criteria"`
			VerifyCommand    string   `json:"verifyCommand"`
			MaxAutoContinues int      `json:"maxAutoContinues"`
		}
		if err := readJSONBody(r, &body); err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
			return
		}
		if body.Action != "" && strings.TrimSpace(body.ID) != "" {
			g, ok := defaultGoalStore.get(body.Workspace, body.ID)
			if !ok {
				sendJSON(w, http.StatusNotFound, map[string]string{"error": "Goal not found"})
				return
			}
			switch strings.ToLower(strings.TrimSpace(body.Action)) {
			case "pause":
				g.Status = "paused"
			case "resume":
				g.Status = "active"
			case "achieve":
				g.Status = "achieved"
			default:
				sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Unknown action"})
				return
			}
			saved, err := defaultGoalStore.upsert(g)
			if err != nil {
				sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			sendJSON(w, http.StatusOK, map[string]any{"ok": true, "goal": saved})
			return
		}
		if strings.TrimSpace(body.Title) == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Goal title is required"})
			return
		}
		criteria := make([]goalCriterion, 0, len(body.Criteria))
		for i, c := range body.Criteria {
			ct := strings.TrimSpace(c)
			if ct != "" {
				criteria = append(criteria, goalCriterion{ID: fmt.Sprintf("c%d", i+1), Text: ct})
			}
		}
		saved, err := defaultGoalStore.upsert(agentGoal{
			ID:               body.ID,
			Workspace:        strings.TrimSpace(body.Workspace),
			ThreadID:         strings.TrimSpace(body.ThreadID),
			Title:            strings.TrimSpace(body.Title),
			Criteria:         criteria,
			VerifyCommand:    strings.TrimSpace(body.VerifyCommand),
			MaxAutoContinues: body.MaxAutoContinues,
			Status:           "active",
		})
		if err != nil {
			sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "goal": saved})
	case http.MethodDelete:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing goal id"})
			return
		}
		removed := defaultGoalStore.delete(ws, id)
		sendJSON(w, http.StatusOK, map[string]any{"ok": removed})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func (s *Server) handleAgentGoalsEvaluate(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		ID           string `json:"id"`
		Workspace    string `json:"workspace"`
		ThreadID     string `json:"threadId"`
		LatestOutput string `json:"latestOutput"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	var goal agentGoal
	var found bool
	if strings.TrimSpace(body.ID) != "" {
		goal, found = defaultGoalStore.get(body.Workspace, body.ID)
	} else {
		list := defaultGoalStore.list(body.Workspace, body.ThreadID)
		for _, g := range list {
			if g.Status == "active" {
				goal = g
				found = true
				break
			}
		}
	}
	if !found {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Active goal not found"})
		return
	}
	updated, verdict, shouldContinue := evaluateAgentGoal(r.Context(), goal, body.LatestOutput)
	saved, err := defaultGoalStore.upsert(updated)
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"goal":           saved,
		"verdict":        verdict,
		"shouldContinue": shouldContinue,
		"nextPrompt":     verdict.NextActionPrompt,
	})
}
