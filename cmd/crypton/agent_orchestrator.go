package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type orchestratorModelSpec struct {
	ID            string `json:"id,omitempty"`
	Label         string `json:"label,omitempty"`
	Provider      string `json:"provider"`
	Model         string `json:"model"`
	BaseURL       string `json:"baseUrl,omitempty"`
	APIKey        string   `json:"apiKey,omitempty"`
	ThinkingLevel string   `json:"thinkingLevel,omitempty"`
	Temperature   *float64 `json:"temperature,omitempty"`
	Seed          *int     `json:"seed,omitempty"`
	Role          string   `json:"role,omitempty"`
}

func (m orchestratorModelSpec) displayName() string {
	if strings.TrimSpace(m.Label) != "" {
		return strings.TrimSpace(m.Label)
	}
	if strings.TrimSpace(m.Model) != "" {
		return strings.TrimSpace(m.Model)
	}
	return strings.TrimSpace(m.Provider)
}

func (m orchestratorModelSpec) normalizedProvider() string {
	p := strings.ToLower(strings.TrimSpace(m.Provider))
	if p == "" {
		return "ollama"
	}
	return p
}

func (m orchestratorModelSpec) effectiveModel() string {
	if m.normalizedProvider() == "antigravity-cli" {
		return resolveAntigravityModel(m.Model, m.ThinkingLevel)
	}
	return strings.TrimSpace(m.Model)
}

type orchestratorRequest struct {
	Mode             string                  `json:"mode"`
	Prompt           string                  `json:"prompt"`
	Messages         []incomingMessage       `json:"messages,omitempty"`
	WorkspacePath    string                  `json:"workspacePath"`
	Coordinator      *orchestratorModelSpec  `json:"coordinator,omitempty"`
	Workers          []orchestratorModelSpec `json:"workers,omitempty"`
	Reviewer         *orchestratorModelSpec  `json:"reviewer,omitempty"`
	Fallbacks        []orchestratorModelSpec `json:"fallbacks,omitempty"`
	IsolateWorktrees bool                    `json:"isolateWorktrees"`
	AutoVerify       bool                    `json:"autoVerify"`
	MaxRounds        int                     `json:"maxRounds,omitempty"`
	TimeoutSecs      int                     `json:"timeoutSecs,omitempty"`
	Stages           []orchestratorStageSpec `json:"stages,omitempty"`
	ApprovalMode     string                  `json:"approvalMode,omitempty"`
	NumCtx           int                     `json:"numCtx,omitempty"`
	System           string                  `json:"system,omitempty"`
	ProjectMemory    string                  `json:"projectMemory,omitempty"`
	CLIPaths         map[string]string       `json:"cliPaths,omitempty"`
	HybridCostCapUSD float64                 `json:"hybridCostCapUsd,omitempty"`
	LocalWorkersOnly bool                    `json:"localWorkersOnly,omitempty"`
}

type orchestratorCostReport struct {
	EstimatedCloudUSD float64 `json:"estimatedCloudUsd"`
	LocalCalls        int     `json:"localCalls"`
	CloudCalls        int     `json:"cloudCalls"`
	EstimatedSavedUSD float64 `json:"estimatedSavedUsd"`
	BudgetCapUSD      float64 `json:"budgetCapUsd,omitempty"`
	WithinBudget      bool    `json:"withinBudget"`
}

func estimateOrchestratorCostReport(rec orchestratorRunRecord, capUSD float64) *orchestratorCostReport {
	rep := &orchestratorCostReport{WithinBudget: true, BudgetCapUSD: capUSD}
	for _, wk := range rec.Workers {
		p := wk.Model.normalizedProvider()
		if p == "ollama" || p == "native" {
			rep.LocalCalls++
			rep.EstimatedSavedUSD += 0.03
		} else {
			rep.CloudCalls++
			rep.EstimatedCloudUSD += 0.03
		}
	}
	if capUSD > 0 && rep.EstimatedCloudUSD > capUSD {
		rep.WithinBudget = false
	}
	return rep
}

type orchestratorSubtask struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Role     string `json:"role"`
	Prompt   string `json:"prompt"`
	WorkerID string `json:"workerId,omitempty"`
}

type orchestratorWorkerOutcome struct {
	WorkerID     string                `json:"workerId"`
	Model        orchestratorModelSpec `json:"model"`
	Role         string                `json:"role"`
	TaskTitle    string                `json:"taskTitle"`
	TaskPrompt   string                `json:"taskPrompt"`
	Status       string                `json:"status"` // pending | running | done | failed | cancelled
	Output       string                `json:"output"`
	Error        string                `json:"error,omitempty"`
	DurationMs   int64                 `json:"durationMs"`
	ToolCalls    int                   `json:"toolCalls"`
	WorktreeName string                `json:"worktreeName,omitempty"`
	WorktreePath string                `json:"worktreePath,omitempty"`
	DiffPatch    string                `json:"diffPatch,omitempty"`
	DiffSummary  string                `json:"diffSummary,omitempty"`
	VerifyCmd    string                `json:"verifyCmd,omitempty"`
	VerifyPassed *bool                 `json:"verifyPassed,omitempty"`
	VerifyOutput string                `json:"verifyOutput,omitempty"`
	Round        int                   `json:"round,omitempty"`
	FailoverFrom string                `json:"failoverFrom,omitempty"`
	Winner       bool                  `json:"winner,omitempty"`
	Applied      bool     `json:"applied,omitempty"`
	Score        int      `json:"score,omitempty"`
	RewardScore  int      `json:"rewardScore,omitempty"`
	RewardNotes  []string `json:"rewardNotes,omitempty"`
	Generation   int      `json:"generation,omitempty"`
	Temperature  *float64 `json:"temperature,omitempty"`
}

type orchestratorConsensus struct {
	AgreementPct int            `json:"agreementPct"`
	Scores       map[string]int `json:"scores"`
	WinnerID     string         `json:"winnerId,omitempty"`
	Agreements   []string       `json:"agreements,omitempty"`
	Conflicts    []string       `json:"conflicts,omitempty"`
}

type orchestratorStageSpec struct {
	Mode      string `json:"mode"`
	Label     string `json:"label,omitempty"`
	MaxRounds int    `json:"maxRounds,omitempty"`
}

type orchestratorStageState struct {
	Index      int    `json:"index"`
	Mode       string `json:"mode"`
	Label      string `json:"label"`
	Status     string `json:"status"` // pending | running | done | failed
	DurationMs int64  `json:"durationMs"`
	Summary    string `json:"summary,omitempty"`
}

type orchestratorHardening struct {
	Rounds        int  `json:"rounds"`
	AttacksCaught int  `json:"attacksCaught"`
	Hardened      bool `json:"hardened"`
}

type orchestratorContractReport struct {
	Contract       string              `json:"contract"`
	Ownership      map[string][]string `json:"ownership,omitempty"`
	ContractPassed bool                `json:"contractPassed"`
	ConflictCount  int                 `json:"conflictCount"`
}

type orchestratorBoardMessage struct {
	ID      string `json:"id"`
	At      string `json:"at"`
	From    string `json:"from"`
	Role    string `json:"role"`
	Kind    string `json:"kind"` // status | plan | verdict | verify | failover | synthesis | error
	Content string `json:"content"`
}

type orchestratorRunRecord struct {
	RunID            string                      `json:"runId"`
	Mode             string                      `json:"mode"`
	Prompt           string                      `json:"prompt"`
	WorkspacePath    string                      `json:"workspacePath,omitempty"`
	Status           string                      `json:"status"` // running | completed | failed | cancelled
	StartedAt        string                      `json:"startedAt"`
	FinishedAt       string                      `json:"finishedAt,omitempty"`
	DurationMs       int64                       `json:"durationMs"`
	IsolateWorktrees bool                        `json:"isolateWorktrees"`
	AutoVerify       bool                        `json:"autoVerify"`
	Coordinator      orchestratorModelSpec       `json:"coordinator"`
	Plan             []orchestratorSubtask       `json:"plan,omitempty"`
	Workers          []orchestratorWorkerOutcome `json:"workers"`
	Board            []orchestratorBoardMessage  `json:"board"`
	Synthesis        string                      `json:"synthesis"`
	WinnerID         string                      `json:"winnerId,omitempty"`
	AppliedWorkerID  string                      `json:"appliedWorkerId,omitempty"`
	Consensus        *orchestratorConsensus      `json:"consensus,omitempty"`
	Stages           []orchestratorStageState     `json:"stages,omitempty"`
	Hardening        *orchestratorHardening       `json:"hardening,omitempty"`
	Contract         *orchestratorContractReport  `json:"contract,omitempty"`
	Routing          *orchestratorRoutingDecision `json:"routing,omitempty"`
	Evolution        *orchestratorEvolutionReport `json:"evolution,omitempty"`
	CostReport       *orchestratorCostReport      `json:"costReport,omitempty"`
	Error            string                       `json:"error,omitempty"`
}

type orchestratorActiveRun struct {
	record   orchestratorRunRecord
	cancel   context.CancelFunc
	steering []string
	onSteer  func(orchestratorBoardMessage)
}

type orchestratorStore struct {
	mu      sync.Mutex
	order   []string
	runs    map[string]*orchestratorActiveRun
	maxRuns int
}

var defaultOrchestrator = &orchestratorStore{
	runs:    make(map[string]*orchestratorActiveRun),
	maxRuns: 25,
}

func cloneOrchestratorRecord(r orchestratorRunRecord) orchestratorRunRecord {
	cp := r
	if r.Plan != nil {
		cp.Plan = append([]orchestratorSubtask(nil), r.Plan...)
	}
	if r.Board != nil {
		cp.Board = append([]orchestratorBoardMessage(nil), r.Board...)
	}
	if r.Stages != nil {
		cp.Stages = append([]orchestratorStageState(nil), r.Stages...)
	}
	if r.Evolution != nil {
		cp.Evolution = cloneOrchestratorEvolution(r.Evolution)
	}
	if r.Workers != nil {
		cp.Workers = make([]orchestratorWorkerOutcome, len(r.Workers))
		copy(cp.Workers, r.Workers)
		for i := range cp.Workers {
			if r.Workers[i].VerifyPassed != nil {
				v := *r.Workers[i].VerifyPassed
				cp.Workers[i].VerifyPassed = &v
			}
			if r.Workers[i].Temperature != nil {
				tv := *r.Workers[i].Temperature
				cp.Workers[i].Temperature = &tv
			}
			if r.Workers[i].RewardNotes != nil {
				cp.Workers[i].RewardNotes = append([]string(nil), r.Workers[i].RewardNotes...)
			}
		}
	}
	return cp
}

func (st *orchestratorStore) create(rec orchestratorRunRecord, cancel context.CancelFunc) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.runs[rec.RunID] = &orchestratorActiveRun{record: cloneOrchestratorRecord(rec), cancel: cancel}
	st.order = append([]string{rec.RunID}, st.order...)
	for len(st.order) > st.maxRuns {
		drop := st.order[len(st.order)-1]
		st.order = st.order[:len(st.order)-1]
		if existing, ok := st.runs[drop]; ok && existing.record.Status != "running" {
			delete(st.runs, drop)
		}
	}
}

func (st *orchestratorStore) update(runID string, fn func(*orchestratorRunRecord)) {
	st.mu.Lock()
	defer st.mu.Unlock()
	entry, ok := st.runs[runID]
	if !ok {
		return
	}
	fn(&entry.record)
}

func (st *orchestratorStore) finish(runID, status, errMsg string, started time.Time) orchestratorRunRecord {
	st.mu.Lock()
	defer st.mu.Unlock()
	entry, ok := st.runs[runID]
	if !ok {
		return orchestratorRunRecord{RunID: runID, Status: status, Error: errMsg}
	}
	entry.record.Status = status
	entry.record.Error = errMsg
	entry.record.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	entry.record.DurationMs = time.Since(started).Milliseconds()
	entry.record.CostReport = estimateOrchestratorCostReport(entry.record, 0)
	entry.cancel = nil
	entry.onSteer = nil
	return cloneOrchestratorRecord(entry.record)
}

func (st *orchestratorStore) setSteerHook(runID string, fn func(orchestratorBoardMessage)) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if entry, ok := st.runs[runID]; ok {
		entry.onSteer = fn
	}
}

func (st *orchestratorStore) pushSteer(runID, note string) (orchestratorBoardMessage, bool) {
	msg := orchestratorBoardMessage{
		ID:      fmt.Sprintf("steer-%d", time.Now().UnixNano()),
		At:      time.Now().UTC().Format(time.RFC3339),
		From:    "You",
		Role:    "user",
		Kind:    "steer",
		Content: note,
	}
	st.mu.Lock()
	entry, ok := st.runs[runID]
	if !ok {
		st.mu.Unlock()
		return orchestratorBoardMessage{}, false
	}
	entry.steering = append(entry.steering, note)
	entry.record.Board = append(entry.record.Board, msg)
	hook := entry.onSteer
	st.mu.Unlock()
	// Invoke hook outside st.mu to guarantee zero lock-ordering cycles with sseMu.
	if hook != nil {
		hook(msg)
	}
	return msg, true
}

func (st *orchestratorStore) steeringPromptSuffix(runID string) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	entry, ok := st.runs[runID]
	if !ok || len(entry.steering) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n[LIVE USER STEERING DIRECTIVE]\n")
	for _, note := range entry.steering {
		b.WriteString("- " + note + "\n")
	}
	b.WriteString("Prioritize these live instructions alongside the original request.")
	return b.String()
}

func (st *orchestratorStore) cancel(runID string) bool {
	st.mu.Lock()
	entry, ok := st.runs[runID]
	if !ok || entry.cancel == nil {
		st.mu.Unlock()
		return false
	}
	cancelFn := entry.cancel
	entry.record.Status = "cancelled"
	entry.cancel = nil
	st.mu.Unlock()
	cancelFn()
	return true
}

func (st *orchestratorStore) get(runID string) (orchestratorRunRecord, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	entry, ok := st.runs[runID]
	if !ok {
		return orchestratorRunRecord{}, false
	}
	return cloneOrchestratorRecord(entry.record), true
}

func (st *orchestratorStore) list(workspace string, limit int) []orchestratorRunRecord {
	st.mu.Lock()
	defer st.mu.Unlock()
	if limit <= 0 {
		limit = 20
	}
	ws := strings.ToLower(strings.TrimSpace(workspace))
	out := make([]orchestratorRunRecord, 0, len(st.order))
	for _, id := range st.order {
		entry, ok := st.runs[id]
		if !ok {
			continue
		}
		if ws != "" && strings.ToLower(strings.TrimSpace(entry.record.WorkspacePath)) != ws {
			continue
		}
		out = append(out, cloneOrchestratorRecord(entry.record))
		if len(out) >= limit {
			break
		}
	}
	return out
}

// swarmStreamWriter captures SSE frames emitted by Server.runAgent across all
// providers (CLIs, OpenAI-compatible APIs, Ollama, and native GGUF).
type swarmStreamWriter struct {
	mu         sync.Mutex
	header     http.Header
	statusCode int
	failed     bool
	errText    string
	content    strings.Builder
	pending    bytes.Buffer
	toolCalls  int
	onDelta    func(string)
	onTool     func(tool, summary string)
}

func newSwarmStreamWriter(onDelta func(string), onTool func(string, string)) *swarmStreamWriter {
	return &swarmStreamWriter{
		header:     http.Header{},
		statusCode: http.StatusOK,
		onDelta:    onDelta,
		onTool:     onTool,
	}
}

func (w *swarmStreamWriter) Header() http.Header { return w.header }
func (w *swarmStreamWriter) Flush()              {}
func (w *swarmStreamWriter) WriteHeader(code int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.statusCode = code
	if code >= 400 {
		w.failed = true
	}
}

func (w *swarmStreamWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.statusCode >= 400 {
		w.failed = true
		if len(w.errText) < 512 {
			w.errText = strings.TrimSpace(w.errText + string(p))
		}
		return len(p), nil
	}
	w.pending.Write(p)
	for {
		raw := w.pending.Bytes()
		idx := bytes.IndexByte(raw, '\n')
		if idx < 0 {
			break
		}
		line := string(w.pending.Next(idx + 1))
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "data: ") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "data: "))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var ev struct {
			Error      string `json:"error"`
			AgentEvent string `json:"agent_event"`
			Tool       string `json:"tool"`
			Summary    string `json:"summary"`
			Message    struct {
				Content string `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal([]byte(payload), &ev); err != nil {
			continue
		}
		if strings.TrimSpace(ev.Error) != "" {
			w.failed = true
			w.errText = strings.TrimSpace(ev.Error)
			continue
		}
		if ev.AgentEvent == "tool_call" {
			w.toolCalls++
			if w.onTool != nil {
				w.onTool(ev.Tool, ev.Summary)
			}
			continue
		}
		if ev.Message.Content != "" {
			w.content.WriteString(ev.Message.Content)
			if w.onDelta != nil {
				w.onDelta(ev.Message.Content)
			}
		}
	}
	return len(p), nil
}

func (w *swarmStreamWriter) result() (text string, errMsg string, toolCalls int, failed bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	text = strings.TrimSpace(w.content.String())
	toolCalls = w.toolCalls
	failed = w.failed
	errMsg = strings.TrimSpace(w.errText)
	if !failed && text != "" {
		for _, prefix := range []string{"API error:", "Agent error:", "Ollama error:", "Engine error:", "Provider error:", "HTTP 4", "HTTP 5"} {
			if strings.HasPrefix(text, prefix) {
				failed = true
				errMsg = text
				break
			}
		}
	}
	return text, errMsg, toolCalls, failed
}

func (s *Server) runOrchestratorAgentStep(
	ctx context.Context,
	baseReq *http.Request,
	spec orchestratorModelSpec,
	mode string,
	workspace string,
	system string,
	prompt string,
	req orchestratorRequest,
	onDelta func(string),
	onTool func(tool, summary string),
) (string, int, error) {
	prov := spec.normalizedProvider()
	model := spec.effectiveModel()
	if model == "" {
		return "", 0, fmt.Errorf("missing model for provider %s", prov)
	}
	useCB := !isCLIProvider(prov) && prov != "native"
	cbBase := spec.BaseURL
	if prov == "ollama" && cbBase == "" {
		cbBase = ollamaBase
	}
	if useCB {
		if ok, reason := defaultCircuitBreaker.allow(prov, cbBase, model); !ok {
			return "", 0, fmt.Errorf("circuit open for %s (%s): %s", spec.displayName(), prov, reason)
		}
	}
	maxSteps := 8
	if mode == "plan" {
		maxSteps = 4
	}
	numCtx := req.NumCtx
	if numCtx < 2048 {
		numCtx = 8192
	}
	agentReq := agentRequest{
		Model:         model,
		Provider:      prov,
		BaseURL:       spec.BaseURL,
		APIKey:        spec.APIKey,
		ThinkingLevel: spec.ThinkingLevel,
		Temperature:   spec.Temperature,
		Seed:          spec.Seed,
		NumCtx:        numCtx,
		MaxSteps:      maxSteps,
		Mode:          mode,
		WorkspacePath: workspace,
		ApprovalMode:  req.ApprovalMode,
		System:        system,
		Memory:        req.ProjectMemory,
		CLIPaths:      req.CLIPaths,
		internal:      mode == "plan" && !isCLIProvider(prov),
		Messages:      []incomingMessage{{Role: "user", Content: prompt}},
	}
	if agentReq.ApprovalMode == "" {
		if mode == "plan" {
			agentReq.ApprovalMode = "ask"
		} else {
			agentReq.ApprovalMode = "auto_edits"
		}
	}
	sw := newSwarmStreamWriter(onDelta, onTool)
	s.runAgent(sw, baseReq.WithContext(ctx), agentReq)
	if err := ctx.Err(); err != nil {
		return "", 0, err
	}
	out, errText, toolCalls, failed := sw.result()
	if failed || out == "" {
		msg := errText
		if msg == "" {
			msg = fmt.Sprintf("%s returned empty response", spec.displayName())
		}
		if useCB {
			defaultCircuitBreaker.recordFailure(prov, cbBase, model, msg)
		}
		return "", toolCalls, fmt.Errorf("%s", msg)
	}
	if useCB {
		defaultCircuitBreaker.recordSuccess(prov, cbBase, model)
	}
	return out, toolCalls, nil
}

func (s *Server) runWorkerWithFailover(
	ctx context.Context,
	baseReq *http.Request,
	primary orchestratorModelSpec,
	fallbacks []orchestratorModelSpec,
	mode string,
	workspace string,
	system string,
	prompt string,
	req orchestratorRequest,
	onDelta func(string),
	onTool func(tool, summary string),
	onHandoff func(from, to orchestratorModelSpec, reason string),
) (text string, usedSpec orchestratorModelSpec, failoverFrom string, toolCalls int, err error) {
	candidates := make([]orchestratorModelSpec, 0, 1+len(fallbacks))
	seen := map[string]bool{}
	add := func(m orchestratorModelSpec) {
		k := providerEndpointKey(m.normalizedProvider(), m.BaseURL, m.effectiveModel())
		if m.effectiveModel() == "" || seen[k] {
			return
		}
		seen[k] = true
		candidates = append(candidates, m)
	}
	add(primary)
	for _, fb := range fallbacks {
		add(fb)
	}
	var lastErr error
	for i, cand := range candidates {
		if ctx.Err() != nil {
			return "", cand, failoverFrom, toolCalls, ctx.Err()
		}
		out, tc, runErr := s.runOrchestratorAgentStep(ctx, baseReq, cand, mode, workspace, system, prompt, req, onDelta, onTool)
		toolCalls += tc
		if runErr == nil {
			return out, cand, failoverFrom, toolCalls, nil
		}
		lastErr = runErr
		if i+1 < len(candidates) {
			if failoverFrom == "" {
				failoverFrom = cand.displayName()
			}
			if onHandoff != nil {
				onHandoff(cand, candidates[i+1], runErr.Error())
			}
		}
	}
	return "", primary, failoverFrom, toolCalls, lastErr
}

var reJSONArrayBlock = regexp.MustCompile(`(?s)\[[\s\S]*\]`)

func parseCoordinatorSubtasks(raw string, workers []orchestratorModelSpec, fallbackPrompt string) []orchestratorSubtask {
	type rawTask struct {
		Title  string `json:"title"`
		Role   string `json:"role"`
		Prompt string `json:"prompt"`
	}
	var parsed []rawTask
	if match := reJSONArrayBlock.FindString(raw); match != "" {
		if err := repairAndUnmarshalJSON(match, &parsed); err != nil {
			_ = json.Unmarshal([]byte(match), &parsed)
		}
	}
	out := make([]orchestratorSubtask, 0, len(workers))
	for i, item := range parsed {
		if i >= len(workers) {
			break
		}
		p := strings.TrimSpace(item.Prompt)
		if p == "" {
			continue
		}
		title := strings.TrimSpace(item.Title)
		if title == "" {
			title = fmt.Sprintf("Subtask %d", i+1)
		}
		role := strings.TrimSpace(item.Role)
		if role == "" {
			role = workers[i].Role
		}
		if role == "" {
			role = "developer"
		}
		wID := workers[i].ID
		if wID == "" {
			wID = fmt.Sprintf("w%d", i+1)
		}
		out = append(out, orchestratorSubtask{
			ID:       fmt.Sprintf("t%d", i+1),
			Title:    title,
			Role:     role,
			Prompt:   p,
			WorkerID: wID,
		})
	}
	if len(out) == 0 {
		for i, w := range workers {
			role := strings.TrimSpace(w.Role)
			if role == "" {
				if i == 0 {
					role = "architect"
				} else if i == 1 {
					role = "implementer"
				} else {
					role = "reviewer"
				}
			}
			wID := w.ID
			if wID == "" {
				wID = fmt.Sprintf("w%d", i+1)
			}
			out = append(out, orchestratorSubtask{
				ID:       fmt.Sprintf("t%d", i+1),
				Title:    fmt.Sprintf("%s angle", strings.Title(role)),
				Role:     role,
				Prompt:   fmt.Sprintf("Focus on the %s perspective for the following request:\n%s", role, fallbackPrompt),
				WorkerID: wID,
			})
		}
	}
	return out
}

func isGitRepoWorkspace(ctx context.Context, workspace string) bool {
	if strings.TrimSpace(workspace) == "" {
		return false
	}
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := gitOutput(c, workspace, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

func applyPatchToWorkspace(ctx context.Context, workspace, patch string) error {
	cleanPatch := strings.TrimSpace(patch)
	if cleanPatch == "" {
		return fmt.Errorf("patch is empty")
	}
	if !strings.HasSuffix(cleanPatch, "\n") {
		cleanPatch += "\n"
	}
	c, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	// Always validate with --check before modifying the workspace.
	checkCmd := exec.CommandContext(c, "git", "apply", "--check", "-")
	checkCmd.Dir = workspace
	checkCmd.Stdin = strings.NewReader(cleanPatch)
	if out, err := checkCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("patch check failed: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	applyCmd := exec.CommandContext(c, "git", "apply", "-")
	applyCmd.Dir = workspace
	applyCmd.Stdin = strings.NewReader(cleanPatch)
	if out, err := applyCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("patch apply failed: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func makeWorktreeSafeName(runID, workerID string) string {
	raw := fmt.Sprintf("sw-%s-%s", runID, workerID)
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
		if b.Len() >= 44 {
			break
		}
	}
	res := b.String()
	if res == "" {
		res = "sw-worker"
	}
	return res
}

func extractVerdict(reviewText string) string {
	upper := strings.ToUpper(reviewText)
	if strings.Contains(upper, "VERDICT: APPROVE") || strings.Contains(upper, "VERDICT:APPROVE") {
		return "APPROVE"
	}
	if strings.Contains(upper, "VERDICT: REVISE") || strings.Contains(upper, "VERDICT:REVISE") {
		return "REVISE"
	}
	return "REVISE"
}

func chooseRaceWinner(workers []orchestratorWorkerOutcome) string {
	bestIdx := -1
	bestScore := -1
	for i, wk := range workers {
		if wk.Status != "done" || strings.TrimSpace(wk.Output) == "" {
			continue
		}
		score := wk.RewardScore
		if score == 0 {
			score = 10
			if wk.VerifyPassed != nil && *wk.VerifyPassed {
				score += 100
			} else if wk.VerifyPassed != nil && !*wk.VerifyPassed {
				score -= 20
			}
			if strings.TrimSpace(wk.DiffPatch) != "" {
				score += 20
			}
			if wk.DurationMs > 0 {
				score += 5
			}
		}
		if bestIdx == -1 || score > bestScore || (score == bestScore && len(wk.Output) < len(workers[bestIdx].Output)) {
			bestIdx = i
			bestScore = score
		}
	}
	if bestIdx < 0 {
		return ""
	}
	return workers[bestIdx].WorkerID
}

func (s *Server) handleAgentOrchestrate(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req orchestratorRequest
	if err := readJSONBody(r, &req); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	req.Mode = strings.ToLower(strings.TrimSpace(req.Mode))
	if req.Mode == "" {
		req.Mode = "orchestrator"
	}
	switch req.Mode {
	case "auto", "orchestrator", "cross_review", "race", "council", "red_blue", "spec_swarm", "autopilot", "best_of_n", "cascade", "tdd", "mcts", "pipeline":
	default:
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Unsupported mode: " + req.Mode})
		return
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" && len(req.Messages) > 0 {
		prompt = strings.TrimSpace(req.Messages[len(req.Messages)-1].Content)
	}
	if prompt == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing prompt"})
		return
	}
	if req.Coordinator == nil || strings.TrimSpace(req.Coordinator.Model) == "" {
		if len(req.Workers) > 0 {
			cp := req.Workers[0]
			req.Coordinator = &cp
		} else {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing coordinator or worker model"})
			return
		}
	}
	if len(req.Workers) == 0 {
		req.Workers = []orchestratorModelSpec{*req.Coordinator}
	}
	for i := range req.Workers {
		if strings.TrimSpace(req.Workers[i].ID) == "" {
			req.Workers[i].ID = fmt.Sprintf("w%d", i+1)
		}
	}
	if req.MaxRounds <= 0 {
		req.MaxRounds = 3
	}
	if req.MaxRounds > 5 {
		req.MaxRounds = 5
	}

	ws := strings.TrimSpace(req.WorkspacePath)
	canIsolate := req.IsolateWorktrees && isGitRepoWorkspace(r.Context(), ws)
	runID := fmt.Sprintf("run-%d", time.Now().UnixNano()/1e6)
	started := time.Now()
	runCtx, cancel := context.WithCancel(r.Context())
	if req.TimeoutSecs > 0 {
		secs := req.TimeoutSecs
		if secs < 15 {
			secs = 15
		}
		if secs > 600 {
			secs = 600
		}
		runCtx, cancel = context.WithTimeout(r.Context(), time.Duration(secs)*time.Second)
	}
	defer cancel()

	var routing *orchestratorRoutingDecision
	effectiveMode := req.Mode
	if req.Mode == "auto" {
		dec := chooseOptimalTopology(prompt, len(req.Workers), canIsolate)
		routing = &dec
		effectiveMode = dec.ChosenMode
		if len(dec.ChosenStages) > 0 {
			req.Stages = dec.ChosenStages
		}
	}

	record := orchestratorRunRecord{
		RunID:            runID,
		Mode:             effectiveMode,
		Prompt:           prompt,
		WorkspacePath:    ws,
		Status:           "running",
		StartedAt:        started.UTC().Format(time.RFC3339),
		IsolateWorktrees: canIsolate,
		AutoVerify:       req.AutoVerify,
		Coordinator:      *req.Coordinator,
		Workers:          []orchestratorWorkerOutcome{},
		Board:            []orchestratorBoardMessage{},
		Routing:          routing,
	}
	defaultOrchestrator.create(record, cancel)
	if ws != "" {
		defaultEventStore.append(ws, runID, "started", "", map[string]any{"mode": effectiveMode})
	}

	setSSEHeaders(w)
	flusher, _ := w.(http.Flusher)
	var sseMu sync.Mutex
	stopKeepalive := startSSEKeepalive(runCtx, w, flusher, &sseMu, 10*time.Second)
	defer stopKeepalive()

	sendEvent := func(payload map[string]any) {
		sseMu.Lock()
		defer sseMu.Unlock()
		payload["runId"] = runID
		emitSSE(w, flusher, payload)
	}
	defaultOrchestrator.setSteerHook(runID, func(msg orchestratorBoardMessage) {
		sendEvent(map[string]any{"orchestrator_event": "board", "message": msg})
	})
	defer defaultOrchestrator.setSteerHook(runID, nil)
	addBoard := func(from, role, kind, content string) {
		msg := orchestratorBoardMessage{
			ID:      fmt.Sprintf("b-%d", time.Now().UnixNano()),
			At:      time.Now().UTC().Format(time.RFC3339),
			From:    from,
			Role:    role,
			Kind:    kind,
			Content: content,
		}
		defaultOrchestrator.update(runID, func(rec *orchestratorRunRecord) {
			rec.Board = append(rec.Board, msg)
		})
		sendEvent(map[string]any{"orchestrator_event": "board", "message": msg})
	}
	setWorker := func(wk orchestratorWorkerOutcome) {
		defaultOrchestrator.update(runID, func(rec *orchestratorRunRecord) {
			found := false
			for i := range rec.Workers {
				if rec.Workers[i].WorkerID == wk.WorkerID {
					rec.Workers[i] = wk
					found = true
					break
				}
			}
			if !found {
				rec.Workers = append(rec.Workers, wk)
			}
		})
		sendEvent(map[string]any{"orchestrator_event": "worker_state", "worker": wk})
	}

	sendEvent(map[string]any{
		"orchestrator_event": "started",
		"run":                record,
	})
	if routing != nil {
		sendEvent(map[string]any{"orchestrator_event": "routing_decision", "routing": routing})
		addBoard("Meta-Router", "router", "plan", fmt.Sprintf("Auto-selected %s (%d%%): %s", routing.ChosenMode, routing.Confidence, routing.Reason))
	}
	addBoard(req.Coordinator.displayName(), "coordinator", "status", fmt.Sprintf("Started %s swarm with %d worker(s).", effectiveMode, len(req.Workers)))

	runOneWorker := func(task orchestratorSubtask, spec orchestratorModelSpec, agentMode string, isolate bool, round int) orchestratorWorkerOutcome {
		wStart := time.Now()
		wk := orchestratorWorkerOutcome{
			WorkerID:    task.WorkerID,
			Model:       spec,
			Role:        task.Role,
			TaskTitle:   task.Title,
			TaskPrompt:  task.Prompt,
			Status:      "running",
			Round:       round,
			Generation:  round,
			Temperature: spec.Temperature,
		}
		workerWS := ws
		if isolate && canIsolate && agentMode == "agent" {
			wtName := makeWorktreeSafeName(runID, task.WorkerID)
			if entry, err := createIsolatedWorktree(runCtx, ws, wtName, "HEAD"); err == nil {
				workerWS = entry.Path
				wk.WorktreeName = entry.Name
				wk.WorktreePath = entry.Path
			} else {
				addBoard(spec.displayName(), task.Role, "status", "Worktree isolation unavailable; running directly: "+err.Error())
			}
		}
		setWorker(wk)

		sys := strings.TrimSpace(req.System)
		roleLine := fmt.Sprintf("You are the %s agent inside a Crypton %s team. Focus strictly on your assigned task and stay concise.", task.Role, req.Mode)
		if sys != "" {
			sys = roleLine + "\n\n" + sys
		} else {
			sys = roleLine
		}

		effectivePrompt := task.Prompt + defaultOrchestrator.steeringPromptSuffix(runID)
		out, used, fbFrom, tc, err := s.runWorkerWithFailover(
			runCtx, r, spec, req.Fallbacks, agentMode, workerWS, sys, effectivePrompt, req,
			func(delta string) {
				sendEvent(map[string]any{"orchestrator_event": "worker_delta", "workerId": wk.WorkerID, "delta": delta})
			},
			func(tool, summary string) {
				sendEvent(map[string]any{"orchestrator_event": "worker_tool", "workerId": wk.WorkerID, "tool": tool, "summary": summary})
			},
			func(from, to orchestratorModelSpec, reason string) {
				addBoard(from.displayName(), task.Role, "failover", fmt.Sprintf("Handed off to %s (%s)", to.displayName(), reason))
			},
		)
		wk.Model = used
		wk.FailoverFrom = fbFrom
		wk.ToolCalls = tc
		wk.DurationMs = time.Since(wStart).Milliseconds()
		if err != nil {
			if runCtx.Err() != nil {
				wk.Status = "cancelled"
			} else {
				wk.Status = "failed"
			}
			wk.Error = err.Error()
			setWorker(wk)
			return wk
		}
		wk.Output = out
		wk.Status = "done"

		if wk.WorktreeName != "" {
			if st, patch, derr := diffIsolatedWorktree(runCtx, ws, wk.WorktreeName); derr == nil {
				wk.DiffSummary = st
				wk.DiffPatch = patch
			}
		}
		if req.AutoVerify && workerWS != "" && agentMode == "agent" {
			var modFiles []string
			if strings.TrimSpace(wk.DiffPatch) != "" {
				for p := range parseUnifiedDiffFiles(wk.DiffPatch) {
					modFiles = append(modFiles, p)
				}
			}
			if vCmd := selectAutoVerifyCommandForWorkspace(workerWS, modFiles); vCmd != "" {
				wk.VerifyCmd = vCmd
				vOut, vSummary := runLiveCommandWithTimeouts(runCtx, workerWS, vCmd, 90*time.Second, 30*time.Second, nil)
				passed := !strings.Contains(strings.ToLower(vSummary), "exit ") || strings.Contains(strings.ToLower(vSummary), "exit 0")
				if strings.HasPrefix(vOut, "Error:") {
					passed = false
				}
				wk.VerifyPassed = &passed
				wk.VerifyOutput = headTailTrim(vOut, 1200, 1200)
				addBoard(used.displayName(), task.Role, "verify", fmt.Sprintf("Auto-verify `%s`: %s", vCmd, map[bool]string{true: "PASS", false: "FAIL"}[passed]))
			}
		}
		reward := scoreCandidateOutcome(runCtx, ws, wk)
		wk.RewardScore = reward.Total
		wk.RewardNotes = reward.Notes
		setWorker(wk)
		return wk
	}

	var executeMode func(mode, stagePrompt, idPrefix string, maxRounds int, streamSynth bool) (out, winner, errMsg string)
	executeMode = func(mode, stagePrompt, idPrefix string, maxRounds int, streamSynth bool) (string, string, string) {
		var outSynth, outWinner, outErr string
		emitSynth := func(delta string) {
			if streamSynth && delta != "" {
				sendEvent(map[string]any{"orchestrator_event": "synthesis_delta", "delta": delta})
			}
		}
		switch mode {
		case "orchestrator":
			planPrompt := fmt.Sprintf(
				"You are the Coordinator. Split this user request into exactly %d focused, parallel subtasks for your worker team.\n"+
					"Reply ONLY with a JSON array of objects containing keys: title, role, prompt.\n\nUser request:\n%s",
				len(req.Workers), stagePrompt,
			)
			planRaw, _, planErr := s.runOrchestratorAgentStep(runCtx, r, *req.Coordinator, "plan", ws, "Return only valid JSON array.", planPrompt, req, nil, nil)
			if planErr != nil {
				addBoard(req.Coordinator.displayName(), "coordinator", "status", "Planner fallback engaged: "+planErr.Error())
			}
			subtasks := parseCoordinatorSubtasks(planRaw, req.Workers, stagePrompt)
			for i := range subtasks {
				subtasks[i].ID = idPrefix + subtasks[i].ID
				subtasks[i].WorkerID = idPrefix + subtasks[i].WorkerID
			}
			defaultOrchestrator.update(runID, func(rec *orchestratorRunRecord) { rec.Plan = subtasks })
			sendEvent(map[string]any{"orchestrator_event": "plan", "plan": subtasks})
			addBoard(req.Coordinator.displayName(), "coordinator", "plan", fmt.Sprintf("Planned %d parallel subtask(s).", len(subtasks)))

			workerMode := "plan"
			if ws != "" && canIsolate {
				workerMode = "agent"
			}
			results := make([]orchestratorWorkerOutcome, len(subtasks))
			var wg sync.WaitGroup
			for i, st := range subtasks {
				wg.Add(1)
				go func(idx int, task orchestratorSubtask, spec orchestratorModelSpec) {
					defer wg.Done()
					results[idx] = runOneWorker(task, spec, workerMode, canIsolate, 1)
				}(i, st, req.Workers[i])
			}
			wg.Wait()

			var digest strings.Builder
			digest.WriteString("Synthesize the following parallel worker reports into a single clear, actionable final answer for the user.\n\nOriginal request:\n")
			digest.WriteString(stagePrompt + "\n\nWorker reports:\n")
			for _, res := range results {
				fmt.Fprintf(&digest, "\n--- %s (%s, status=%s) ---\n%s\n", res.Model.displayName(), res.Role, res.Status, headTailTrim(res.Output, 2500, 1200))
				if res.Error != "" {
					fmt.Fprintf(&digest, "Error: %s\n", res.Error)
				}
				if res.DiffSummary != "" {
					fmt.Fprintf(&digest, "Diff status: %s\n", res.DiffSummary)
				}
			}
			synthText, _, synthErr := s.runOrchestratorAgentStep(runCtx, r, *req.Coordinator, "plan", ws, "You are the Coordinator synthesizing team outputs.", digest.String(), req, emitSynth, nil)
			if synthErr != nil {
				outErr = synthErr.Error()
			} else {
				outSynth = synthText
				addBoard(req.Coordinator.displayName(), "coordinator", "synthesis", "Final synthesis complete.")
			}

		case "cross_review":
			author := req.Workers[0]
			reviewer := *req.Coordinator
			if req.Reviewer != nil && strings.TrimSpace(req.Reviewer.Model) != "" {
				reviewer = *req.Reviewer
			} else if len(req.Workers) > 1 {
				reviewer = req.Workers[1]
			}
			authorTask := orchestratorSubtask{ID: idPrefix + "author-1", Title: "Initial draft", Role: "author", Prompt: stagePrompt, WorkerID: idPrefix + author.ID}
			authorOut := runOneWorker(authorTask, author, "plan", false, 1)
			if authorOut.Status != "done" {
				outErr = authorOut.Error
				break
			}
			verdict := "APPROVE"
			lastReview := ""
			for round := 1; round <= maxRounds; round++ {
				revID := fmt.Sprintf("%sreview-r%d", idPrefix, round)
				revPrompt := fmt.Sprintf(
					"Review the solution below critically for bugs, security issues, missing edge cases, and clarity.\n"+
						"Start your reply with EXACTLY either 'VERDICT: APPROVE' or 'VERDICT: REVISE'.\n\nOriginal request:\n%s\n\nCandidate solution:\n%s",
					stagePrompt, authorOut.Output,
				)
				revTask := orchestratorSubtask{ID: revID, Title: fmt.Sprintf("Review round %d", round), Role: "reviewer", Prompt: revPrompt, WorkerID: revID}
				revOut := runOneWorker(revTask, reviewer, "plan", false, round)
				if revOut.Status != "done" {
					outErr = revOut.Error
					break
				}
				lastReview = revOut.Output
				verdict = extractVerdict(revOut.Output)
				addBoard(revOut.Model.displayName(), "reviewer", "verdict", fmt.Sprintf("Round %d verdict: %s", round, verdict))
				if verdict == "APPROVE" || round >= maxRounds {
					break
				}
				polishID := fmt.Sprintf("%sauthor-r%d", idPrefix, round+1)
				polishPrompt := fmt.Sprintf(
					"Revise your previous solution addressing every point from the reviewer.\n\nOriginal request:\n%s\n\nPrevious draft:\n%s\n\nReviewer feedback:\n%s",
					stagePrompt, authorOut.Output, revOut.Output,
				)
				polishTask := orchestratorSubtask{ID: polishID, Title: fmt.Sprintf("Revision round %d", round+1), Role: "author", Prompt: polishPrompt, WorkerID: polishID}
				authorOut = runOneWorker(polishTask, author, "plan", false, round+1)
				if authorOut.Status != "done" {
					outErr = authorOut.Error
					break
				}
			}
			outSynth = authorOut.Output
			if lastReview != "" {
				outSynth = authorOut.Output + "\n\n---\n### Peer Review (" + verdict + ")\n" + lastReview
			}
			emitSynth(outSynth)
			addBoard(reviewer.displayName(), "reviewer", "synthesis", fmt.Sprintf("Cross-review finished with verdict: %s.", verdict))

		case "red_blue":
			builder := req.Workers[0]
			breaker := *req.Coordinator
			if req.Reviewer != nil && strings.TrimSpace(req.Reviewer.Model) != "" {
				breaker = *req.Reviewer
			} else if len(req.Workers) > 1 {
				breaker = req.Workers[1]
			}
			buildTask := orchestratorSubtask{ID: idPrefix + "blue-r1", Title: "Blue build", Role: "builder", Prompt: stagePrompt, WorkerID: idPrefix + "blue-r1"}
			blueOut := runOneWorker(buildTask, builder, "plan", false, 1)
			if blueOut.Status != "done" {
				outErr = blueOut.Error
				break
			}
			attacksCaught := 0
			hardened := false
			roundsRun := 0
			lastRed := ""
			for round := 1; round <= maxRounds; round++ {
				roundsRun = round
				redID := fmt.Sprintf("%sred-r%d", idPrefix, round)
				redPrompt := fmt.Sprintf(
					"You are an adversarial QA & reliability breaker testing the solution below for edge cases, race conditions, null/boundary failures, and defensive security flaws.\n"+
						"If no material flaws remain, start your reply with 'HARDENED: PASS'.\n"+
						"Otherwise start with 'BREAKS_FOUND: <number>' and list concrete failing cases and exact mitigations.\n\nOriginal request:\n%s\n\nSolution:\n%s",
					stagePrompt, blueOut.Output,
				)
				redTask := orchestratorSubtask{ID: redID, Title: fmt.Sprintf("Red attack round %d", round), Role: "breaker", Prompt: redPrompt, WorkerID: redID}
				redOut := runOneWorker(redTask, breaker, "plan", false, round)
				if redOut.Status != "done" {
					outErr = redOut.Error
					break
				}
				lastRed = redOut.Output
				breaks := parseBreaksCount(redOut.Output)
				if breaks == 0 && strings.Contains(strings.ToUpper(redOut.Output), "HARDENED: PASS") {
					hardened = true
					addBoard(redOut.Model.displayName(), "breaker", "verdict", fmt.Sprintf("Round %d: HARDENED PASS.", round))
					break
				}
				if breaks == 0 {
					breaks = 1
				}
				attacksCaught += breaks
				addBoard(redOut.Model.displayName(), "breaker", "verdict", fmt.Sprintf("Round %d: %d break(s) found.", round, breaks))
				if round >= maxRounds {
					break
				}
				fixID := fmt.Sprintf("%sblue-r%d", idPrefix, round+1)
				fixPrompt := fmt.Sprintf(
					"Harden your previous solution to eliminate every failure case found by the adversarial breaker.\n\nOriginal request:\n%s\n\nPrevious solution:\n%s\n\nBreaker findings:\n%s",
					stagePrompt, blueOut.Output, redOut.Output,
				)
				fixTask := orchestratorSubtask{ID: fixID, Title: fmt.Sprintf("Blue harden round %d", round+1), Role: "builder", Prompt: fixPrompt, WorkerID: fixID}
				blueOut = runOneWorker(fixTask, builder, "plan", false, round+1)
				if blueOut.Status != "done" {
					outErr = blueOut.Error
					break
				}
			}
			hReport := &orchestratorHardening{Rounds: roundsRun, AttacksCaught: attacksCaught, Hardened: hardened}
			defaultOrchestrator.update(runID, func(rec *orchestratorRunRecord) { rec.Hardening = hReport })
			sendEvent(map[string]any{"orchestrator_event": "hardening", "hardening": hReport})
			outSynth = blueOut.Output
			if lastRed != "" {
				statusLabel := "PARTIAL"
				if hardened {
					statusLabel = "HARDENED"
				}
				outSynth = blueOut.Output + fmt.Sprintf("\n\n---\n### Red/Blue Hardening (%s · %d issue(s) caught in %d round(s))\n%s", statusLabel, attacksCaught, roundsRun, lastRed)
			}
			emitSynth(outSynth)

		case "spec_swarm":
			specPrompt := fmt.Sprintf(
				"You are the Architect. Freeze a clean shared contract and split this request into %d strictly DISJOINT file-ownership tasks.\n"+
					"Reply ONLY with JSON: {\"contract\":\"...\",\"tasks\":[{\"title\":\"...\",\"role\":\"...\",\"files\":[\"path/a.go\"],\"prompt\":\"...\"}]}\n\nUser request:\n%s",
				len(req.Workers), stagePrompt,
			)
			specRaw, _, _ := s.runOrchestratorAgentStep(runCtx, r, *req.Coordinator, "plan", ws, "Return only valid JSON.", specPrompt, req, nil, nil)
			contractText, tasks, ownership := parseSpecContract(specRaw, req.Workers, stagePrompt, idPrefix)
			addBoard(req.Coordinator.displayName(), "architect", "plan", fmt.Sprintf("Frozen contract with %d disjoint task(s).", len(tasks)))

			workerMode := "plan"
			if ws != "" && canIsolate {
				workerMode = "agent"
			}
			results := make([]orchestratorWorkerOutcome, len(tasks))
			var wg sync.WaitGroup
			for i, st := range tasks {
				wg.Add(1)
				go func(idx int, task orchestratorSubtask, spec orchestratorModelSpec) {
					defer wg.Done()
					results[idx] = runOneWorker(task, spec, workerMode, canIsolate, 1)
				}(i, st, req.Workers[i])
			}
			wg.Wait()

			byFile := map[string]int{}
			for _, res := range results {
				if strings.TrimSpace(res.DiffPatch) == "" {
					continue
				}
				for p := range parseUnifiedDiffFiles(res.DiffPatch) {
					byFile[p]++
				}
			}
			conflictCount := 0
			for _, cnt := range byFile {
				if cnt >= 2 {
					conflictCount++
				}
			}
			var verifyPrompt strings.Builder
			fmt.Fprintf(&verifyPrompt, "Verify whether the worker outputs below satisfy this frozen contract.\nStart your reply with EXACTLY 'CONTRACT: PASS' or 'CONTRACT: FAIL', then provide the unified final answer.\n\nContract:\n%s\n\nOriginal request:\n%s\n", contractText, stagePrompt)
			for _, res := range results {
				fmt.Fprintf(&verifyPrompt, "\n--- %s (%s) ---\n%s\n", res.Model.displayName(), res.Role, headTailTrim(res.Output, 2200, 900))
			}
			verRaw, _, verErr := s.runOrchestratorAgentStep(runCtx, r, *req.Coordinator, "plan", ws, "Verify contract conformance and synthesize.", verifyPrompt.String(), req, emitSynth, nil)
			passed := conflictCount == 0 && strings.Contains(strings.ToUpper(verRaw), "CONTRACT: PASS")
			if verErr != nil {
				outErr = verErr.Error()
			} else {
				outSynth = verRaw
			}
			cReport := &orchestratorContractReport{
				Contract:       contractText,
				Ownership:      ownership,
				ContractPassed: passed,
				ConflictCount:  conflictCount,
			}
			defaultOrchestrator.update(runID, func(rec *orchestratorRunRecord) { rec.Contract = cReport })
			sendEvent(map[string]any{"orchestrator_event": "contract", "contract": cReport})
			addBoard(req.Coordinator.displayName(), "architect", "verdict", fmt.Sprintf("Contract check: %s (%d file conflict(s)).", map[bool]string{true: "PASS", false: "REVIEW"}[passed], conflictCount))

		case "race":
			raceMode := "plan"
			if ws != "" && canIsolate {
				raceMode = "agent"
			}
			results := make([]orchestratorWorkerOutcome, len(req.Workers))
			var wg sync.WaitGroup
			for i, spec := range req.Workers {
				wg.Add(1)
				go func(idx int, sp orchestratorModelSpec) {
					defer wg.Done()
					task := orchestratorSubtask{
						ID:       fmt.Sprintf("%srace-%d", idPrefix, idx+1),
						Title:    "Candidate " + sp.displayName(),
						Role:     "competitor",
						Prompt:   stagePrompt,
						WorkerID: idPrefix + sp.ID,
					}
					results[idx] = runOneWorker(task, sp, raceMode, canIsolate, 1)
				}(i, spec)
			}
			wg.Wait()

			outWinner = chooseRaceWinner(results)
			for i := range results {
				if results[i].WorkerID == outWinner {
					results[i].Winner = true
					setWorker(results[i])
					outSynth = results[i].Output
					addBoard(results[i].Model.displayName(), "winner", "synthesis", fmt.Sprintf("Recommended winner: %s (%s).", results[i].Model.displayName(), results[i].WorkerID))
					break
				}
			}
			if outWinner == "" {
				outErr = "all race candidates failed"
			} else {
				emitSynth(outSynth)
			}

		case "council":
			results := make([]orchestratorWorkerOutcome, len(req.Workers))
			var wg sync.WaitGroup
			for i, spec := range req.Workers {
				wg.Add(1)
				go func(idx int, sp orchestratorModelSpec) {
					defer wg.Done()
					task := orchestratorSubtask{
						ID:       fmt.Sprintf("%scouncil-%d", idPrefix, idx+1),
						Title:    "Blind draft " + string(rune('A'+idx)),
						Role:     "juror",
						Prompt:   stagePrompt,
						WorkerID: idPrefix + sp.ID,
					}
					results[idx] = runOneWorker(task, sp, "plan", false, 1)
				}(i, spec)
			}
			wg.Wait()

			type candRef struct {
				label    string
				workerID string
				output   string
			}
			cands := make([]candRef, 0, len(results))
			for _, res := range results {
				if res.Status == "done" && strings.TrimSpace(res.Output) != "" {
					cands = append(cands, candRef{
						label:    fmt.Sprintf("Candidate %c", 'A'+len(cands)),
						workerID: res.WorkerID,
						output:   res.Output,
					})
				}
			}
			if len(cands) == 0 {
				outErr = "all council members failed"
				break
			}

			var ballotPrompt strings.Builder
			ballotPrompt.WriteString("You are an impartial peer judge evaluating anonymized answers to the prompt below.\n")
			ballotPrompt.WriteString("Reply ONLY with JSON in this exact shape:\n")
			ballotPrompt.WriteString(`{"scores":{"Candidate A":8,"Candidate B":6},"agreements":["shared point"],"conflicts":["disagreement"]}`)
			ballotPrompt.WriteString("\n\nOriginal prompt:\n" + stagePrompt + "\n\nCandidates:\n")
			for _, c := range cands {
				fmt.Fprintf(&ballotPrompt, "\n### %s\n%s\n", c.label, headTailTrim(c.output, 2200, 800))
			}
			judges := req.Workers
			if len(judges) == 0 {
				judges = []orchestratorModelSpec{*req.Coordinator}
			}
			ballots := make([]councilBallot, len(judges))
			var bwg sync.WaitGroup
			for i, judge := range judges {
				bwg.Add(1)
				go func(idx int, j orchestratorModelSpec) {
					defer bwg.Done()
					raw, _, err := s.runOrchestratorAgentStep(runCtx, r, j, "plan", ws, "Return only valid JSON.", ballotPrompt.String(), req, nil, nil)
					if err == nil {
						ballots[idx] = parseCouncilBallot(raw)
					}
				}(i, judge)
			}
			bwg.Wait()

			scoreSums := map[string]int{}
			scoreCounts := map[string]int{}
			agreements := []string{}
			conflicts := []string{}
			seenAgree := map[string]bool{}
			seenConflict := map[string]bool{}
			for _, b := range ballots {
				for _, c := range cands {
					if sc, ok := b.Scores[c.label]; ok {
						scoreSums[c.workerID] += sc
						scoreCounts[c.workerID]++
					}
				}
				for _, a := range b.Agreements {
					t := strings.TrimSpace(a)
					if t != "" && !seenAgree[t] && len(agreements) < 5 {
						seenAgree[t] = true
						agreements = append(agreements, t)
					}
				}
				for _, cf := range b.Conflicts {
					t := strings.TrimSpace(cf)
					if t != "" && !seenConflict[t] && len(conflicts) < 5 {
						seenConflict[t] = true
						conflicts = append(conflicts, t)
					}
				}
			}
			avgScores := map[string]int{}
			minScore, maxScore := 10, 0
			bestID := cands[0].workerID
			bestScore := -1
			for _, c := range cands {
				avg := 7
				if n := scoreCounts[c.workerID]; n > 0 {
					avg = int(float64(scoreSums[c.workerID])/float64(n) + 0.5)
				}
				if avg < 0 {
					avg = 0
				}
				if avg > 10 {
					avg = 10
				}
				avgScores[c.workerID] = avg
				if avg < minScore {
					minScore = avg
				}
				if avg > maxScore {
					maxScore = avg
				}
				if avg > bestScore {
					bestScore = avg
					bestID = c.workerID
				}
			}
			spread := 0
			if maxScore >= minScore {
				spread = maxScore - minScore
			}
			agreementPct := 100 - spread*12
			if agreementPct < 10 {
				agreementPct = 10
			}
			if agreementPct > 100 {
				agreementPct = 100
			}
			outWinner = bestID
			for i := range results {
				if sc, ok := avgScores[results[i].WorkerID]; ok {
					results[i].Score = sc
				}
				if results[i].WorkerID == outWinner {
					results[i].Winner = true
				}
				setWorker(results[i])
			}
			consensus := &orchestratorConsensus{
				AgreementPct: agreementPct,
				Scores:       avgScores,
				WinnerID:     outWinner,
				Agreements:   agreements,
				Conflicts:    conflicts,
			}
			defaultOrchestrator.update(runID, func(rec *orchestratorRunRecord) { rec.Consensus = consensus })
			sendEvent(map[string]any{"orchestrator_event": "consensus", "consensus": consensus})
			addBoard(req.Coordinator.displayName(), "council", "verdict", fmt.Sprintf("Blind council consensus: %d%% agreement (winner: %s, score %d/10).", agreementPct, outWinner, bestScore))

			var synthPrompt strings.Builder
			synthPrompt.WriteString("Synthesize the final answer using the blind council outputs and peer scores below. Highlight consensus and cleanly resolve any conflicts.\n\nOriginal request:\n" + stagePrompt + "\n")
			for _, res := range results {
				if res.Status == "done" {
					fmt.Fprintf(&synthPrompt, "\n--- %s (score=%d/10) ---\n%s\n", res.Model.displayName(), res.Score, headTailTrim(res.Output, 2200, 1000))
				}
			}
			synthText, _, synthErr := s.runOrchestratorAgentStep(runCtx, r, *req.Coordinator, "plan", ws, "You are the Council Chair synthesizing blind juror reports.", synthPrompt.String(), req, emitSynth, nil)
			if synthErr != nil {
				for _, c := range cands {
					if c.workerID == outWinner {
						outSynth = c.output
						break
					}
				}
			} else {
				outSynth = synthText
				addBoard(req.Coordinator.displayName(), "council", "synthesis", "Council synthesis complete.")
			}

		case "autopilot":
			primary := req.Workers[0]
			curPrompt := stagePrompt
			autoMode := "plan"
			if ws != "" {
				autoMode = "agent"
			}
			var lastOut orchestratorWorkerOutcome
			for round := 1; round <= maxRounds; round++ {
				wID := fmt.Sprintf("%sauto-r%d", idPrefix, round)
				task := orchestratorSubtask{
					ID:       wID,
					Title:    fmt.Sprintf("Autopilot round %d", round),
					Role:     "autopilot",
					Prompt:   curPrompt,
					WorkerID: wID,
				}
				lastOut = runOneWorker(task, primary, autoMode, false, round)
				if lastOut.Status != "done" {
					outErr = lastOut.Error
					break
				}
				if lastOut.VerifyPassed == nil || *lastOut.VerifyPassed {
					addBoard(lastOut.Model.displayName(), "autopilot", "synthesis", fmt.Sprintf("Autopilot completed on round %d.", round))
					break
				}
				if round < maxRounds {
					curPrompt = fmt.Sprintf(
						"Verification command `%s` failed after your last change.\nFix the issue and keep changes minimal.\n\nOriginal request:\n%s\n\nVerification output:\n%s",
						lastOut.VerifyCmd, stagePrompt, lastOut.VerifyOutput,
					)
					addBoard(lastOut.Model.displayName(), "autopilot", "verify", fmt.Sprintf("Round %d verification failed; retrying (round %d/%d).", round, round+1, maxRounds))
				}
			}
			if lastOut.Output != "" {
				outSynth = lastOut.Output
				emitSynth(outSynth)
			}

		case "best_of_n":
			outSynth, outWinner, outErr = executeBestOfNMode(
				runCtx, runID, ws, canIsolate, req, stagePrompt, idPrefix, maxRounds,
				runOneWorker, setWorker, addBoard, sendEvent, emitSynth,
			)

		case "cascade":
			outSynth, outWinner, outErr = executeCascadeMode(
				runCtx, runID, ws, canIsolate, req, stagePrompt, idPrefix,
				runOneWorker, setWorker, addBoard, sendEvent, emitSynth,
			)

		case "tdd":
			outSynth, outWinner, outErr = executeTDDMode(
				runCtx, runID, ws, canIsolate, req, stagePrompt, idPrefix, maxRounds,
				runOneWorker, setWorker, addBoard, sendEvent, emitSynth,
			)

		case "mcts":
			outSynth, outWinner, outErr = executeMCTSMode(
				runCtx, runID, ws, canIsolate, req, stagePrompt, idPrefix, maxRounds,
				runOneWorker, setWorker, addBoard, sendEvent, emitSynth,
			)
		}
		return outSynth, outWinner, outErr
	}

	var synthesis, winnerID, finalErr string
	if effectiveMode == "pipeline" {
		stages := req.Stages
		if len(stages) == 0 {
			stages = []orchestratorStageSpec{
				{Mode: "council", Label: "Blind Council"},
				{Mode: "red_blue", Label: "Red/Blue Harden"},
			}
		}
		if len(stages) > 4 {
			stages = stages[:4]
		}
		stageStates := make([]orchestratorStageState, len(stages))
		for i, st := range stages {
			m := strings.ToLower(strings.TrimSpace(st.Mode))
			if m == "" || m == "pipeline" || m == "single" {
				m = "orchestrator"
			}
			lbl := strings.TrimSpace(st.Label)
			if lbl == "" {
				lbl = strings.ReplaceAll(m, "_", " ")
			}
			stageStates[i] = orchestratorStageState{Index: i, Mode: m, Label: lbl, Status: "pending"}
		}
		defaultOrchestrator.update(runID, func(rec *orchestratorRunRecord) { rec.Stages = append([]orchestratorStageState(nil), stageStates...) })
		sendEvent(map[string]any{"orchestrator_event": "stages", "stages": stageStates})

		prevOut := ""
		prevLabel := ""
		for i, st := range stageStates {
			stStart := time.Now()
			stageStates[i].Status = "running"
			defaultOrchestrator.update(runID, func(rec *orchestratorRunRecord) { rec.Stages = append([]orchestratorStageState(nil), stageStates...) })
			sendEvent(map[string]any{"orchestrator_event": "stage_state", "stage": stageStates[i]})
			addBoard(req.Coordinator.displayName(), "pipeline", "status", fmt.Sprintf("Stage %d/%d started: %s.", i+1, len(stageStates), st.Label))

			stPrompt := prompt
			if i > 0 && strings.TrimSpace(prevOut) != "" {
				stPrompt = fmt.Sprintf("Original request:\n%s\n\nOutput from previous stage (%s):\n%s\n\nProceed with the %s stage.", prompt, prevLabel, headTailTrim(prevOut, 4000, 1500), st.Label)
			}
			stRounds := req.MaxRounds
			if stages[i].MaxRounds > 0 && stages[i].MaxRounds <= 5 {
				stRounds = stages[i].MaxRounds
			}
			sOut, sWinner, sErr := executeMode(st.Mode, stPrompt, fmt.Sprintf("s%d-", i+1), stRounds, i == len(stageStates)-1)
			stageStates[i].DurationMs = time.Since(stStart).Milliseconds()
			if sErr != "" && sOut == "" {
				stageStates[i].Status = "failed"
				stageStates[i].Summary = sErr
				finalErr = sErr
				defaultOrchestrator.update(runID, func(rec *orchestratorRunRecord) { rec.Stages = append([]orchestratorStageState(nil), stageStates...) })
				sendEvent(map[string]any{"orchestrator_event": "stage_state", "stage": stageStates[i]})
				break
			}
			stageStates[i].Status = "done"
			stageStates[i].Summary = fmt.Sprintf("Completed in %.1fs", float64(stageStates[i].DurationMs)/1000)
			defaultOrchestrator.update(runID, func(rec *orchestratorRunRecord) { rec.Stages = append([]orchestratorStageState(nil), stageStates...) })
			sendEvent(map[string]any{"orchestrator_event": "stage_state", "stage": stageStates[i]})
			prevOut = sOut
			prevLabel = st.Label
			synthesis = sOut
			if sWinner != "" {
				winnerID = sWinner
			}
		}
	} else {
		synthesis, winnerID, finalErr = executeMode(effectiveMode, prompt, "", req.MaxRounds, true)
	}

	defaultOrchestrator.update(runID, func(rec *orchestratorRunRecord) {
		rec.Synthesis = synthesis
		rec.WinnerID = winnerID
	})
	finalStatus := "completed"
	if runCtx.Err() != nil {
		finalStatus = "cancelled"
	} else if finalErr != "" && synthesis == "" {
		finalStatus = "failed"
	}
	doneRec := defaultOrchestrator.finish(runID, finalStatus, finalErr, started)
	if ws != "" {
		defaultEventStore.append(ws, runID, finalStatus, "", map[string]any{"durationMs": doneRec.DurationMs})
	}
	defaultObservability.recordSpan("orchestrator."+effectiveMode, "swarm", finalStatus, doneRec.DurationMs, map[string]any{"workers": len(doneRec.Workers)})
	defaultLeaderboard.recordRun(doneRec, ws)
	defaultOrchestrator.persist(doneRec)
	sendEvent(map[string]any{"orchestrator_event": "completed", "run": doneRec})
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
}

func (s *Server) handleAgentOrchestrateRuns(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := r.URL.Query().Get("workspace")
	defaultOrchestrator.loadFromDisk(ws)
	runs := defaultOrchestrator.list(ws, 20)
	sendJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleAgentOrchestrateCancel(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		RunID string `json:"runId"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.RunID) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing runId"})
		return
	}
	ok := defaultOrchestrator.cancel(strings.TrimSpace(body.RunID))
	sendJSON(w, http.StatusOK, map[string]any{"ok": ok, "runId": body.RunID})
}

func (s *Server) handleAgentOrchestrateApply(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		RunID    string `json:"runId"`
		WorkerID string `json:"workerId"`
		Cleanup  bool   `json:"cleanup"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.RunID) == "" || strings.TrimSpace(body.WorkerID) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing runId or workerId"})
		return
	}
	rec, ok := defaultOrchestrator.get(strings.TrimSpace(body.RunID))
	if !ok {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Orchestrator run not found"})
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
	if strings.TrimSpace(rec.WorkspacePath) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Run has no workspace path"})
		return
	}
	if err := applyPatchToWorkspace(r.Context(), rec.WorkspacePath, target.DiffPatch); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	cleaned := []string{}
	if body.Cleanup {
		for _, wk := range rec.Workers {
			if wk.WorktreeName != "" {
				if err := removeIsolatedWorktree(r.Context(), rec.WorkspacePath, wk.WorktreeName, true); err == nil {
					cleaned = append(cleaned, wk.WorktreeName)
				}
			}
		}
	}
	defaultOrchestrator.update(rec.RunID, func(cur *orchestratorRunRecord) {
		cur.AppliedWorkerID = body.WorkerID
		for i := range cur.Workers {
			if cur.Workers[i].WorkerID == body.WorkerID {
				cur.Workers[i].Applied = true
			}
		}
	})
	s.index.invalidate(filepath.Clean(rec.WorkspacePath))
	updated, _ := defaultOrchestrator.get(rec.RunID)
	defaultOrchestrator.persist(updated)
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "cleanedWorktrees": cleaned, "run": updated})
}

func (s *Server) handleAgentOrchestratePresets(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ready := []orchestratorModelSpec{}
	authedCLIs := []cliProviderInfo{}
	for _, cli := range cliProviderCatalog() {
		if !cli.Installed || !cli.Authenticated || len(cli.Models) == 0 {
			continue
		}
		authedCLIs = append(authedCLIs, cli)
		m := cli.Models[0]
		ready = append(ready, orchestratorModelSpec{
			ID:       cli.ID,
			Label:    m.Label,
			Provider: cli.ID,
			Model:    m.ID,
			Role:     "developer",
		})
	}
	// If fewer than 3 authenticated CLI lead models are available, pull a 2nd distinct model from them
	// before falling back to local GGUF models.
	if len(ready) < 3 {
		for _, cli := range authedCLIs {
			if len(cli.Models) < 2 {
				continue
			}
			m := cli.Models[1]
			ready = append(ready, orchestratorModelSpec{
				ID:       cli.ID + "-2",
				Label:    m.Label,
				Provider: cli.ID,
				Model:    m.ID,
				Role:     "developer",
			})
			if len(ready) >= 3 {
				break
			}
		}
	}
	if s.engine != nil {
		if localModels, err := s.engine.ListModels(); err == nil {
			for _, lm := range localModels {
				name, _ := lm["name"].(string)
				if strings.TrimSpace(name) == "" {
					continue
				}
				ready = append(ready, orchestratorModelSpec{
					ID:       "native-" + name,
					Label:    name,
					Provider: "native",
					Model:    name,
					Role:     "developer",
				})
				if len(ready) >= 8 {
					break
				}
			}
		}
	}
	modes := []map[string]string{
		{"id": "single", "label": "Single", "description": "Standard single-model assistant or coding agent"},
		{"id": "auto", "label": "Auto", "description": "Automatically selects the best topology or chain per prompt"},
		{"id": "orchestrator", "label": "Orchestrator", "description": "Coordinator plans subtasks, workers run in parallel, coordinator synthesizes"},
		{"id": "cross_review", "label": "Cross-Review", "description": "Author drafts, reviewer verifies with APPROVE/REVISE and auto-polish"},
		{"id": "race", "label": "Race", "description": "Multiple models solve in parallel; compare diffs and apply the winner"},
		{"id": "council", "label": "Blind Council", "description": "Anonymous parallel drafts scored by peer jury with consensus matrix"},
		{"id": "red_blue", "label": "Red / Blue", "description": "Adversarial builder vs breaker hardening loop"},
		{"id": "spec_swarm", "label": "Spec Swarm", "description": "Frozen shared contract with disjoint file-ownership build"},
		{"id": "best_of_n", "label": "Best-of-N Evolve", "description": "Diverse temp/seed sampling + verified evolutionary Generation 2"},
		{"id": "cascade", "label": "Adaptive Cascade", "description": "Fast draft gated by auto-verify; escalate only on failure"},
		{"id": "tdd", "label": "TDD Red-Green-Refactor", "description": "Write failing tests first, implement minimal passing code, refactor safely"},
		{"id": "mcts", "label": "MCTS Tree", "description": "Monte Carlo Tree Search with UCB1 selection and execution-grounded rewards"},
		{"id": "autopilot", "label": "Autopilot", "description": "Edit, auto-verify, and self-heal loop with automatic model failover"},
		{"id": "pipeline", "label": "Chain Pipeline", "description": "Compose 2 to 4 topologies sequentially"},
	}
	sendJSON(w, http.StatusOK, map[string]any{"modes": modes, "ready": ready})
}

var reBreaksFound = regexp.MustCompile(`(?i)BREAKS_FOUND\s*:\s*(\d+)`)

func parseBreaksCount(text string) int {
	m := reBreaksFound.FindStringSubmatch(text)
	if len(m) < 2 {
		return 0
	}
	var n int
	_, _ = fmt.Sscanf(m[1], "%d", &n)
	return n
}

func parseSpecContract(raw string, workers []orchestratorModelSpec, fallbackPrompt, idPrefix string) (string, []orchestratorSubtask, map[string][]string) {
	type rawSpecTask struct {
		Title  string   `json:"title"`
		Role   string   `json:"role"`
		Files  []string `json:"files"`
		Prompt string   `json:"prompt"`
	}
	type rawSpec struct {
		Contract string        `json:"contract"`
		Tasks    []rawSpecTask `json:"tasks"`
	}
	var parsed rawSpec
	if match := reJSONObjectBlock.FindString(raw); match != "" {
		if err := repairAndUnmarshalJSON(match, &parsed); err != nil {
			_ = json.Unmarshal([]byte(match), &parsed)
		}
	}
	contract := strings.TrimSpace(parsed.Contract)
	if contract == "" {
		contract = "Keep interfaces minimal, backward-compatible, and cleanly scoped per assigned module."
	}
	ownership := map[string][]string{}
	tasks := make([]orchestratorSubtask, 0, len(workers))
	for i, w := range workers {
		wID := idPrefix + w.ID
		var t rawSpecTask
		if i < len(parsed.Tasks) {
			t = parsed.Tasks[i]
		}
		title := strings.TrimSpace(t.Title)
		if title == "" {
			title = fmt.Sprintf("Contract slice %d", i+1)
		}
		role := strings.TrimSpace(t.Role)
		if role == "" {
			role = w.Role
		}
		if role == "" {
			role = "implementer"
		}
		if len(t.Files) > 0 {
			ownership[wID] = t.Files
		}
		p := strings.TrimSpace(t.Prompt)
		if p == "" {
			p = fmt.Sprintf("Implement your disjoint slice of this contract:\n%s\n\nRequest:\n%s", contract, fallbackPrompt)
		} else {
			p = fmt.Sprintf("Frozen Contract:\n%s\n\nOwned files: %s\n\nTask:\n%s", contract, strings.Join(t.Files, ", "), p)
		}
		tasks = append(tasks, orchestratorSubtask{
			ID:       fmt.Sprintf("%sspec-%d", idPrefix, i+1),
			Title:    title,
			Role:     role,
			Prompt:   p,
			WorkerID: wID,
		})
	}
	return contract, tasks, ownership
}

type councilBallot struct {
	Scores     map[string]int `json:"scores"`
	Agreements []string       `json:"agreements"`
	Conflicts  []string       `json:"conflicts"`
}

var reJSONObjectBlock = regexp.MustCompile(`(?s)\{[\s\S]*\}`)

func parseCouncilBallot(raw string) councilBallot {
	var b councilBallot
	match := reJSONObjectBlock.FindString(raw)
	if match == "" {
		return b
	}
	if err := repairAndUnmarshalJSON(match, &b); err != nil {
		_ = json.Unmarshal([]byte(match), &b)
	}
	return b
}

func parseUnifiedDiffFiles(patch string) map[string][2]int {
	files := map[string][2]int{}
	cur := ""
	for _, rawLine := range strings.Split(strings.ReplaceAll(patch, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(rawLine, "diff --git ") {
			parts := strings.Fields(rawLine)
			if len(parts) >= 4 {
				cur = strings.TrimPrefix(parts[3], "b/")
				if _, ok := files[cur]; !ok {
					files[cur] = [2]int{0, 0}
				}
			}
			continue
		}
		if strings.HasPrefix(rawLine, "+++ b/") {
			cur = strings.TrimSpace(strings.TrimPrefix(rawLine, "+++ b/"))
			if _, ok := files[cur]; !ok {
				files[cur] = [2]int{0, 0}
			}
			continue
		}
		if cur == "" || strings.HasPrefix(rawLine, "+++") || strings.HasPrefix(rawLine, "---") {
			continue
		}
		if strings.HasPrefix(rawLine, "+") {
			st := files[cur]
			st[0]++
			files[cur] = st
		} else if strings.HasPrefix(rawLine, "-") {
			st := files[cur]
			st[1]++
			files[cur] = st
		}
	}
	return files
}

func (s *Server) handleAgentOrchestrateCompare(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		RunID string `json:"runId"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.RunID) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing runId"})
		return
	}
	rec, ok := defaultOrchestrator.get(strings.TrimSpace(body.RunID))
	if !ok {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Orchestrator run not found"})
		return
	}
	type workerTouch struct {
		WorkerID  string `json:"workerId"`
		Label     string `json:"label"`
		Additions int    `json:"additions"`
		Deletions int    `json:"deletions"`
	}
	type fileOverlap struct {
		Path     string        `json:"path"`
		Workers  []workerTouch `json:"workers"`
		Conflict bool          `json:"conflict"`
	}
	byFile := map[string][]workerTouch{}
	for _, wk := range rec.Workers {
		if strings.TrimSpace(wk.DiffPatch) == "" {
			continue
		}
		touched := parseUnifiedDiffFiles(wk.DiffPatch)
		for p, counts := range touched {
			byFile[p] = append(byFile[p], workerTouch{
				WorkerID:  wk.WorkerID,
				Label:     wk.Model.displayName(),
				Additions: counts[0],
				Deletions: counts[1],
			})
		}
	}
	files := make([]fileOverlap, 0, len(byFile))
	conflictCount := 0
	for p, touches := range byFile {
		conflict := len(touches) >= 2
		if conflict {
			conflictCount++
		}
		files = append(files, fileOverlap{
			Path:     p,
			Workers:  touches,
			Conflict: conflict,
		})
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"runId":         rec.RunID,
		"files":         files,
		"conflictCount": conflictCount,
	})
}
