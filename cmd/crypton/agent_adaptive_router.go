package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type banditArmStats struct {
	Provider     string  `json:"provider"`
	Model        string  `json:"model"`
	Category     string  `json:"category"`
	Successes    int     `json:"successes"`
	Failures     int     `json:"failures"`
	UserUps      int     `json:"userUps"`
	UserDowns    int     `json:"userDowns"`
	TotalReward  float64 `json:"totalReward"`
	AvgReward    float64 `json:"avgReward"`
	AvgLatencyMs float64 `json:"avgLatencyMs"`
	TotalCostUSD float64 `json:"totalCostUsd"`
	LastUsedAt   string  `json:"lastUsedAt"`
}

type banditCandidate struct {
	Provider   string  `json:"provider"`
	Model      string  `json:"model"`
	Label      string  `json:"label"`
	IsLocal    bool    `json:"isLocal"`
	EstCostUSD float64 `json:"estCostUsd"`
}

type banditRankedCandidate struct {
	Candidate banditCandidate `json:"candidate"`
	Score     float64         `json:"score"`
	WinRate   float64         `json:"winRate"`
	Pulls     int             `json:"pulls"`
}

type banditDecision struct {
	Recommended banditCandidate         `json:"recommended"`
	Category    string                  `json:"category"`
	Sensitive   bool                    `json:"sensitive"`
	Rationale   string                  `json:"rationale"`
	Ranked      []banditRankedCandidate `json:"ranked"`
}

type banditRouterStore struct {
	mu     sync.Mutex
	path   string
	loaded bool
	arms   map[string]banditArmStats
}

var defaultBanditRouter = &banditRouterStore{
	arms: make(map[string]banditArmStats),
}

var reBanditSensitive = regexp.MustCompile(`(?i)(begin private key|sk-[a-z0-9]{16,}|ghp_[a-z0-9]{16,}|akia[0-9a-z]{16}|password\s*=|secret_key|\.env\b)`)

func classifyBanditTask(prompt string) (category string, sensitive bool) {
	lower := strings.ToLower(prompt)
	sensitive = reBanditSensitive.MatchString(prompt)
	switch {
	case strings.Contains(lower, "cve") || strings.Contains(lower, "owasp") || strings.Contains(lower, "xss") || strings.Contains(lower, "sqli") || strings.Contains(lower, "audit") || strings.Contains(lower, "vulnerab"):
		return "security_audit", sensitive
	case strings.Contains(lower, "react") || strings.Contains(lower, "tsx") || strings.Contains(lower, "css") || strings.Contains(lower, "tailwind") || strings.Contains(lower, "vite") || strings.Contains(lower, "component"):
		return "ts_frontend", sensitive
	case strings.Contains(lower, "golang") || strings.Contains(lower, ".go") || strings.Contains(lower, "goroutine") || strings.Contains(lower, "go test") || strings.Contains(lower, "go vet"):
		return "go_backend", sensitive
	case strings.Contains(lower, "python") || strings.Contains(lower, "pytest") || strings.Contains(lower, "torch") || strings.Contains(lower, "pandas") || strings.Contains(lower, ".py"):
		return "python_ml", sensitive
	case strings.Contains(lower, "debug") || strings.Contains(lower, "panic") || strings.Contains(lower, "stack trace") || strings.Contains(lower, "fix bug") || strings.Contains(lower, "error "):
		return "debugging", sensitive
	case strings.Contains(lower, "refactor") || strings.Contains(lower, "clean up") || strings.Contains(lower, "simplify") || strings.Contains(lower, "modular"):
		return "refactoring", sensitive
	case strings.Contains(lower, "architect") || strings.Contains(lower, "design") || strings.Contains(lower, "schema") || strings.Contains(lower, "migration"):
		return "architecture", sensitive
	default:
		return "general", sensitive
	}
}

func banditArmKey(provider, model, category string) string {
	return strings.ToLower(strings.TrimSpace(provider)) + "|" + strings.ToLower(strings.TrimSpace(model)) + "|" + strings.ToLower(strings.TrimSpace(category))
}

func (br *banditRouterStore) filePath() string {
	if br.path != "" {
		return br.path
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		return ""
	}
	return filepath.Join(cfgDir, "Crypton", "model_bandit.json")
}

func (br *banditRouterStore) loadLocked() {
	if br.loaded {
		return
	}
	br.loaded = true
	p := br.filePath()
	if p == "" {
		return
	}
	raw, _, err := readJSONWithBackupFallback(p)
	if err != nil {
		return
	}
	var saved map[string]banditArmStats
	if json.Unmarshal(raw, &saved) == nil && saved != nil {
		br.arms = saved
	}
}

func (br *banditRouterStore) saveLocked() {
	p := br.filePath()
	if p == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	data, err := json.MarshalIndent(br.arms, "", "  ")
	if err != nil {
		return
	}
	_ = atomicWriteJSONDurable(p, data)
}

func (br *banditRouterStore) recordOutcome(provider, model, category string, success bool, reward float64, latencyMs int64, costUSD float64) {
	if strings.TrimSpace(model) == "" {
		return
	}
	if category == "" {
		category = "general"
	}
	k := banditArmKey(provider, model, category)
	br.mu.Lock()
	defer br.mu.Unlock()
	br.loadLocked()
	arm := br.arms[k]
	arm.Provider = provider
	arm.Model = model
	arm.Category = category
	if success {
		arm.Successes++
	} else {
		arm.Failures++
	}
	totalPulls := arm.Successes + arm.Failures
	arm.TotalReward += reward
	arm.AvgReward = arm.TotalReward / float64(totalPulls)
	if latencyMs > 0 {
		arm.AvgLatencyMs = ((arm.AvgLatencyMs * float64(totalPulls-1)) + float64(latencyMs)) / float64(totalPulls)
	}
	arm.TotalCostUSD += costUSD
	arm.LastUsedAt = time.Now().UTC().Format(time.RFC3339)
	br.arms[k] = arm
	br.saveLocked()
}

func (br *banditRouterStore) recordFeedback(provider, model, prompt string, up bool) banditArmStats {
	cat, _ := classifyBanditTask(prompt)
	k := banditArmKey(provider, model, cat)
	br.mu.Lock()
	defer br.mu.Unlock()
	br.loadLocked()
	arm := br.arms[k]
	arm.Provider = provider
	arm.Model = model
	arm.Category = cat
	if up {
		arm.UserUps++
	} else {
		arm.UserDowns++
	}
	arm.LastUsedAt = time.Now().UTC().Format(time.RFC3339)
	br.arms[k] = arm
	br.saveLocked()
	return arm
}

func (br *banditRouterStore) stats() []banditArmStats {
	br.mu.Lock()
	defer br.mu.Unlock()
	br.loadLocked()
	out := make([]banditArmStats, 0, len(br.arms))
	for _, a := range br.arms {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			return out[i].Category < out[j].Category
		}
		return out[i].AvgReward > out[j].AvgReward
	})
	return out
}

func (br *banditRouterStore) recommend(prompt string, candidates []banditCandidate, preferLocal bool, maxCostUSD float64) banditDecision {
	cat, sensitive := classifyBanditTask(prompt)
	dec := banditDecision{
		Category:  cat,
		Sensitive: sensitive,
		Ranked:    []banditRankedCandidate{},
	}
	if len(candidates) == 0 {
		dec.Rationale = "No candidate models provided."
		return dec
	}

	br.mu.Lock()
	br.loadLocked()
	totalCatPulls := 0
	for _, c := range candidates {
		arm := br.arms[banditArmKey(c.Provider, c.Model, cat)]
		totalCatPulls += arm.Successes + arm.Failures + arm.UserUps + arm.UserDowns
	}

	ranked := make([]banditRankedCandidate, 0, len(candidates))
	for _, c := range candidates {
		arm := br.arms[banditArmKey(c.Provider, c.Model, cat)]
		wins := float64(arm.Successes + arm.UserUps)
		losses := float64(arm.Failures + arm.UserDowns)
		pulls := int(wins + losses)
		empiricalWin := (wins + 1.0) / (wins + losses + 2.0)
		explore := 0.35 * math.Sqrt(math.Log(float64(totalCatPulls+2))/float64(pulls+1))
		rewardBonus := (arm.AvgReward / 100.0) * 0.25
		localBonus := 0.0
		if sensitive && c.IsLocal {
			localBonus = 5.0
		} else if preferLocal && c.IsLocal {
			localBonus = 0.5
		}
		costPenalty := 0.0
		if maxCostUSD > 0 && c.EstCostUSD > maxCostUSD {
			costPenalty = 0.45
		}
		score := empiricalWin + explore + rewardBonus + localBonus - costPenalty
		ranked = append(ranked, banditRankedCandidate{
			Candidate: c,
			Score:     score,
			WinRate:   empiricalWin * 100.0,
			Pulls:     pulls,
		})
	}
	br.mu.Unlock()

	sort.Slice(ranked, func(i, j int) bool { return ranked[i].Score > ranked[j].Score })
	dec.Ranked = ranked
	dec.Recommended = ranked[0].Candidate
	reasons := []string{fmt.Sprintf("category=%s", cat), fmt.Sprintf("win=%.0f%%", ranked[0].WinRate), fmt.Sprintf("pulls=%d", ranked[0].Pulls)}
	if sensitive {
		reasons = append(reasons, "privacy-local-gate")
	} else if preferLocal && dec.Recommended.IsLocal {
		reasons = append(reasons, "prefer-local")
	}
	dec.Rationale = strings.Join(reasons, " · ")
	return dec
}

func (s *Server) handleAgentBanditStats(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "arms": defaultBanditRouter.stats()})
}

func (s *Server) handleAgentBanditRoute(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Prompt      string            `json:"prompt"`
		Candidates  []banditCandidate `json:"candidates"`
		PreferLocal bool              `json:"preferLocal"`
		MaxCostUSD  float64           `json:"maxCostUsd"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	dec := defaultBanditRouter.recommend(body.Prompt, body.Candidates, body.PreferLocal, body.MaxCostUSD)
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "decision": dec})
}

func (s *Server) handleAgentBanditFeedback(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Prompt   string `json:"prompt"`
		Up       bool   `json:"up"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Model) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing model"})
		return
	}
	arm := defaultBanditRouter.recordFeedback(body.Provider, body.Model, body.Prompt, body.Up)
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "arm": arm})
}
