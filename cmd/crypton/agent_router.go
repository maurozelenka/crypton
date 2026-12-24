package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Cache-aware prompt splitting (surpassing Freebuff & T3Code):
// Keep immutable instructions (identity, role guidance, workflow, toolchain, static project tree,
// workspace rules, skills catalog, RoE policy) in message[0] (the cacheable KV / API prefix),
// and isolate volatile per-turn context (git status, query-specific symbol hints, cross-session
// memory, specialist advisory reports) into a clean trailing context block so LLM prompt caches
// achieve high hit rates across multi-step loops and consecutive turns.

type splitSystemPrompt struct {
	StaticPrefix  string
	DynamicSuffix string
	PrefixHash    string
	StaticChars   int
	DynamicChars  int
}

func buildCacheFriendlySystemPrompt(staticParts, dynamicParts []string) splitSystemPrompt {
	cleanJoin := func(parts []string) string {
		var nonEmpty []string
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p != "" {
				nonEmpty = append(nonEmpty, p)
			}
		}
		return strings.Join(nonEmpty, "\n")
	}
	staticText := cleanJoin(staticParts)
	dynamicText := cleanJoin(dynamicParts)
	sum := sha256.Sum256([]byte(staticText))
	hashHex := hex.EncodeToString(sum[:8]) // 16 hex chars, collision-free for cache telemetry
	return splitSystemPrompt{
		StaticPrefix:  staticText,
		DynamicSuffix: dynamicText,
		PrefixHash:    hashHex,
		StaticChars:   len(staticText),
		DynamicChars:  len(dynamicText),
	}
}

func (p splitSystemPrompt) combinedSystemMessage() string {
	if p.DynamicSuffix == "" {
		return p.StaticPrefix
	}
	return p.StaticPrefix + "\n\n[Turn-Specific Dynamic Context]\n" + p.DynamicSuffix
}

// Ordered ascending reasoning effort ladder (inspired by Freebuff reasoning-effort.ts).
var reasoningEffortLadder = []string{"off", "minimal", "low", "medium", "high", "extra", "max"}

func clampReasoningEffortForModel(requested, provider, model string) string {
	req := strings.ToLower(strings.TrimSpace(requested))
	if req == "" {
		return ""
	}
	if req == "xhigh" {
		req = "extra"
	}
	if req == "ultra" {
		req = "max"
	}
	idx := -1
	for i, r := range reasoningEffortLadder {
		if r == req {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ""
	}
	if req == "off" {
		return "off"
	}
	lowerModel := strings.ToLower(model)
	// Native GGUF and Ollama accept off/low/medium/high/extra cleanly via applyThinkingToNative.
	if provider == "native" || provider == "ollama" {
		if idx > 5 { // clamp max -> extra
			return "extra"
		}
		return reasoningEffortLadder[idx]
	}
	// OpenAI-compatible reasoning models accept low/medium/high (or minimal on newer models).
	if isReasoningModelID(lowerModel) {
		if idx < 2 {
			return "low"
		}
		if idx > 4 {
			return "high"
		}
		return reasoningEffortLadder[idx]
	}
	return ""
}

type adaptiveRouterPlan struct {
	Complexity           string  `json:"complexity"` // "quick" | "standard" | "deep"
	RecommendedMaxSteps  int     `json:"recommendedMaxSteps"`
	EffectiveMaxSteps    int     `json:"effectiveMaxSteps"`
	EffectiveEffort      string  `json:"effectiveEffort,omitempty"`
	CompactionRatio      float64 `json:"compactionRatio"`
	PrefixHash           string  `json:"prefixHash"`
	PrefixCacheHit       bool    `json:"prefixCacheHit"`
	StaticPrefixTokens   int     `json:"staticPrefixTokens"`
	DynamicContextTokens int     `json:"dynamicContextTokens"`
}

func classifyTaskComplexity(task, domainID, specID string, fileCount int) string {
	lower := strings.ToLower(strings.TrimSpace(task))
	deepSignals := []string{
		"audit", "audita", "auditor", "full ", "complete ", "completo", "refactor",
		"threat model", "stride", "compliance", "iso 27001", "nis2", "ens",
		"dfir", "incident", "triage", "purple", "red team", "pentest", "architecture",
		"pipeline", "remediate", "all files", "todos los archivos", "migrat", "cve", "sbom",
	}
	for _, sig := range deepSignals {
		if strings.Contains(lower, sig) {
			return "deep"
		}
	}
	if domainID == "red" || domainID == "blue" || domainID == "purple" || domainID == "cti" || domainID == "grc" {
		if len(lower) > 90 || fileCount > 40 {
			return "deep"
		}
		return "standard"
	}
	if len(lower) < 70 && !strings.Contains(lower, "fix") && !strings.Contains(lower, "implement") &&
		!strings.Contains(lower, "create") && !strings.Contains(lower, "build") &&
		!strings.Contains(lower, "edit") && !strings.Contains(lower, "test") {
		return "quick"
	}
	if len(lower) > 280 || (fileCount > 120 && strings.Contains(lower, "multi")) {
		return "deep"
	}
	return "standard"
}

func routeAdaptiveTurnBudget(
	task, domainID, specID, provider, model, requestedEffort string,
	requestedMaxSteps, fileCount int,
	prompt splitSystemPrompt,
	cacheHit bool,
) adaptiveRouterPlan {
	complexity := classifyTaskComplexity(task, domainID, specID, fileCount)
	recSteps := 8
	compactRatio := 0.80
	switch complexity {
	case "quick":
		recSteps = 4
		compactRatio = 0.85
	case "standard":
		recSteps = 8
		compactRatio = 0.80
	case "deep":
		recSteps = 14
		compactRatio = 0.74
	}
	// Honor explicit user maxSteps if provided; otherwise apply adaptive recommendation.
	effSteps := requestedMaxSteps
	if effSteps < 1 || effSteps > 20 {
		effSteps = recSteps
	}
	effEffort := clampReasoningEffortForModel(requestedEffort, provider, model)
	if effEffort == "" && complexity == "deep" && isReasoningModelID(strings.ToLower(model)) {
		effEffort = "high"
	}
	return adaptiveRouterPlan{
		Complexity:           complexity,
		RecommendedMaxSteps:  recSteps,
		EffectiveMaxSteps:    effSteps,
		EffectiveEffort:      effEffort,
		CompactionRatio:      compactRatio,
		PrefixHash:           prompt.PrefixHash,
		PrefixCacheHit:       cacheHit,
		StaticPrefixTokens:   estimateTokensFromChars(prompt.StaticChars),
		DynamicContextTokens: estimateTokensFromChars(prompt.DynamicChars),
	}
}

func estimateTokensFromChars(chars int) int {
	if chars <= 0 {
		return 0
	}
	return (chars + 3) / 4
}

// Persistent cross-session token, prompt-cache, and latency telemetry store (~/.crypton/telemetry.json).
type modelTelemetryBucket struct {
	Turns          int   `json:"turns"`
	EstInputTokens int64 `json:"estInputTokens"`
	EstOutTokens   int64 `json:"estOutTokens"`
	SavedTokens    int64 `json:"savedCompactionTokens"`
	CacheHits      int   `json:"cacheHits"`
	CacheMisses    int   `json:"cacheMisses"`
	TotalMs        int64 `json:"totalMs"`
}

type telemetrySnapshot struct {
	Schema                string                          `json:"schema"`
	UpdatedAt             string                          `json:"updatedAt"`
	TotalTurns            int                             `json:"totalTurns"`
	TotalSteps            int                             `json:"totalSteps"`
	EstInputTokens        int64                           `json:"estInputTokens"`
	EstOutputTokens       int64                           `json:"estOutputTokens"`
	SavedCompactionTokens int64                           `json:"savedCompactionTokens"`
	PrefixCacheHits       int                             `json:"prefixCacheHits"`
	PrefixCacheMisses     int                             `json:"prefixCacheMisses"`
	PrefixCacheHitRatePct int                             `json:"prefixCacheHitRatePct"`
	TotalToolsRun         int                             `json:"totalToolsRun"`
	TotalToolErrors       int                             `json:"totalToolErrors"`
	AvgTurnMs             int64                           `json:"avgTurnMs"`
	TotalDurationMs       int64                           `json:"totalDurationMs"`
	ByModel               map[string]modelTelemetryBucket `json:"byModel"`
	ByDomain              map[string]int                  `json:"byDomain"`
}

type turnTelemetrySample struct {
	Model          string
	Provider       string
	Domain         string
	Steps          int
	EstInputTokens int64
	EstOutTokens   int64
	SavedChars     int
	PrefixCacheHit bool
	ToolsRun       int
	ToolErrors     int
	DurationMs     int64
}

type persistentTelemetryStore struct {
	mu          sync.Mutex
	path        string
	loaded      bool
	data        telemetrySnapshot
	lastPrefix  map[string]string // key: workspace|model -> last static prefixHash
}

var defaultTelemetry = &persistentTelemetryStore{
	lastPrefix: make(map[string]string),
}

func newPersistentTelemetryStore(path string) *persistentTelemetryStore {
	return &persistentTelemetryStore{
		path:       path,
		lastPrefix: make(map[string]string),
	}
}

func (ts *persistentTelemetryStore) resolvePath() string {
	if ts.path != "" {
		return ts.path
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".crypton", "telemetry.json")
}

func (ts *persistentTelemetryStore) loadLocked() {
	if ts.loaded {
		return
	}
	ts.loaded = true
	ts.data = telemetrySnapshot{
		Schema:   "crypton.telemetry.v1",
		ByModel:  make(map[string]modelTelemetryBucket),
		ByDomain: make(map[string]int),
	}
	p := ts.resolvePath()
	if p == "" {
		return
	}
	var disk telemetrySnapshot
	if raw, _, err := readJSONWithBackupFallback(p); err == nil && json.Unmarshal(raw, &disk) == nil && disk.TotalTurns >= 0 {
		if disk.ByModel == nil {
			disk.ByModel = make(map[string]modelTelemetryBucket)
		}
		if disk.ByDomain == nil {
			disk.ByDomain = make(map[string]int)
		}
		disk.Schema = "crypton.telemetry.v1"
		ts.data = disk
	}
}

// checkAndRememberPrefix returns true if this workspace+model has already sent the exact
// same static system prompt prefix hash on a prior turn (predicting KV/prompt cache hit).
func (ts *persistentTelemetryStore) checkAndRememberPrefix(workspace, model, prefixHash string) bool {
	if ts == nil || prefixHash == "" {
		return false
	}
	key := strings.ToLower(strings.TrimSpace(workspace)) + "|" + strings.ToLower(strings.TrimSpace(model))
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.lastPrefix == nil {
		ts.lastPrefix = make(map[string]string)
	}
	hit := ts.lastPrefix[key] == prefixHash
	ts.lastPrefix[key] = prefixHash
	return hit
}

func (ts *persistentTelemetryStore) recordTurn(sample turnTelemetrySample) {
	if ts == nil {
		return
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.loadLocked()

	savedTok := int64(estimateTokensFromChars(sample.SavedChars))
	ts.data.TotalTurns++
	ts.data.TotalSteps += max(1, sample.Steps)
	ts.data.EstInputTokens += sample.EstInputTokens
	ts.data.EstOutputTokens += sample.EstOutTokens
	ts.data.SavedCompactionTokens += savedTok
	if sample.PrefixCacheHit {
		ts.data.PrefixCacheHits++
	} else {
		ts.data.PrefixCacheMisses++
	}
	totalCache := ts.data.PrefixCacheHits + ts.data.PrefixCacheMisses
	if totalCache > 0 {
		ts.data.PrefixCacheHitRatePct = (ts.data.PrefixCacheHits * 100) / totalCache
	}
	ts.data.TotalToolsRun += sample.ToolsRun
	ts.data.TotalToolErrors += sample.ToolErrors
	ts.data.TotalDurationMs += max(int64(0), sample.DurationMs)
	if ts.data.TotalTurns > 0 {
		ts.data.AvgTurnMs = ts.data.TotalDurationMs / int64(ts.data.TotalTurns)
	}
	ts.data.UpdatedAt = time.Now().UTC().Format(time.RFC3339)

	modelKey := strings.TrimSpace(sample.Model)
	if modelKey == "" {
		modelKey = "unknown"
	}
	b := ts.data.ByModel[modelKey]
	b.Turns++
	b.EstInputTokens += sample.EstInputTokens
	b.EstOutTokens += sample.EstOutTokens
	b.SavedTokens += savedTok
	if sample.PrefixCacheHit {
		b.CacheHits++
	} else {
		b.CacheMisses++
	}
	b.TotalMs += max(int64(0), sample.DurationMs)
	ts.data.ByModel[modelKey] = b

	domKey := strings.TrimSpace(sample.Domain)
	if domKey == "" {
		domKey = "code"
	}
	ts.data.ByDomain[domKey]++

	if p := ts.resolvePath(); p != "" {
		if raw, err := json.MarshalIndent(ts.data, "", "  "); err == nil {
			_ = atomicWriteJSONDurable(p, raw)
		}
	}
}

func (ts *persistentTelemetryStore) summary() telemetrySnapshot {
	if ts == nil {
		return telemetrySnapshot{Schema: "crypton.telemetry.v1"}
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.loadLocked()
	out := ts.data
	out.ByModel = make(map[string]modelTelemetryBucket, len(ts.data.ByModel))
	for k, v := range ts.data.ByModel {
		out.ByModel[k] = v
	}
	out.ByDomain = make(map[string]int, len(ts.data.ByDomain))
	for k, v := range ts.data.ByDomain {
		out.ByDomain[k] = v
	}
	return out
}

func (s *Server) handleAgentTelemetrySummary(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	sendJSON(w, http.StatusOK, defaultTelemetry.summary())
}
