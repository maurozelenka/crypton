package main

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

type circuitState string

const (
	circuitClosed   circuitState = "closed"
	circuitOpen     circuitState = "open"
	circuitHalfOpen circuitState = "half_open"
)

type providerCircuitEntry struct {
	Key            string       `json:"key"`
	Provider       string       `json:"provider"`
	Model          string       `json:"model"`
	State          circuitState `json:"state"`
	Failures       int          `json:"failures"`
	TotalFailures  int          `json:"totalFailures"`
	TotalSuccesses int          `json:"totalSuccesses"`
	OpenUntilUnix  int64        `json:"openUntilUnix,omitempty"`
	CooldownSecs   int          `json:"cooldownSecs,omitempty"`
	LastError      string       `json:"lastError,omitempty"`
	LastUpdated    int64        `json:"lastUpdated"`
}

// providerCircuitBreaker implements a resilient Closed -> Open -> Half-Open breaker
// per (provider, baseURL, model) endpoint so Crypton immediately fails over past rate-limited
// or down APIs instead of repeatedly waiting on dead endpoints across steps.
type providerCircuitBreaker struct {
	mu               sync.Mutex
	entries          map[string]*providerCircuitEntry
	failureThreshold int
	baseCooldown     time.Duration
	maxCooldown      time.Duration
	nowFn            func() time.Time
}

var defaultCircuitBreaker = newProviderCircuitBreaker(2, 20*time.Second, 120*time.Second)

func newProviderCircuitBreaker(threshold int, baseCooldown, maxCooldown time.Duration) *providerCircuitBreaker {
	if threshold < 1 {
		threshold = 2
	}
	if baseCooldown <= 0 {
		baseCooldown = 20 * time.Second
	}
	if maxCooldown < baseCooldown {
		maxCooldown = baseCooldown
	}
	return &providerCircuitBreaker{
		entries:          make(map[string]*providerCircuitEntry),
		failureThreshold: threshold,
		baseCooldown:     baseCooldown,
		maxCooldown:      maxCooldown,
		nowFn:            time.Now,
	}
}

func providerEndpointKey(provider, baseURL, model string) string {
	p := strings.ToLower(strings.TrimSpace(provider))
	b := strings.ToLower(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	m := strings.ToLower(strings.TrimSpace(model))
	if p == "" {
		p = "ollama"
	}
	return p + "|" + b + "|" + m
}

func (cb *providerCircuitBreaker) now() time.Time {
	if cb.nowFn != nil {
		return cb.nowFn()
	}
	return time.Now()
}

// allow checks whether a call to this endpoint should proceed or fast-skip to fallback.
func (cb *providerCircuitBreaker) allow(provider, baseURL, model string) (bool, string) {
	if cb == nil {
		return true, ""
	}
	key := providerEndpointKey(provider, baseURL, model)
	cb.mu.Lock()
	defer cb.mu.Unlock()
	e, ok := cb.entries[key]
	if !ok || e.State == circuitClosed {
		return true, ""
	}
	now := cb.now()
	if e.State == circuitOpen {
		if now.Unix() >= e.OpenUntilUnix {
			e.State = circuitHalfOpen
			e.LastUpdated = now.Unix()
			return true, ""
		}
		rem := e.OpenUntilUnix - now.Unix()
		return false, fmt.Sprintf("circuit open for %s (%ds cooldown remaining; last error: %s)", model, rem, e.LastError)
	}
	return true, ""
}

func (cb *providerCircuitBreaker) recordSuccess(provider, baseURL, model string) {
	if cb == nil {
		return
	}
	key := providerEndpointKey(provider, baseURL, model)
	cb.mu.Lock()
	defer cb.mu.Unlock()
	now := cb.now().Unix()
	e, ok := cb.entries[key]
	if !ok {
		e = &providerCircuitEntry{Key: key, Provider: provider, Model: model}
		cb.entries[key] = e
	}
	e.State = circuitClosed
	e.Failures = 0
	e.OpenUntilUnix = 0
	e.CooldownSecs = 0
	e.LastError = ""
	e.TotalSuccesses++
	e.LastUpdated = now
}

func (cb *providerCircuitBreaker) recordFailure(provider, baseURL, model, reason string) circuitState {
	if cb == nil {
		return circuitClosed
	}
	key := providerEndpointKey(provider, baseURL, model)
	cb.mu.Lock()
	defer cb.mu.Unlock()
	now := cb.now()
	e, ok := cb.entries[key]
	if !ok {
		e = &providerCircuitEntry{Key: key, Provider: provider, Model: model, State: circuitClosed}
		cb.entries[key] = e
	}
	e.Failures++
	e.TotalFailures++
	e.LastError = strings.TrimSpace(reason)
	e.LastUpdated = now.Unix()

	if e.State == circuitHalfOpen || e.Failures >= cb.failureThreshold {
		e.State = circuitOpen
		// Exponential cooldown backoff capped at maxCooldown.
		mult := 1 << min(4, max(0, e.Failures-cb.failureThreshold))
		cd := cb.baseCooldown * time.Duration(mult)
		if cd > cb.maxCooldown {
			cd = cb.maxCooldown
		}
		e.CooldownSecs = int(cd.Seconds())
		e.OpenUntilUnix = now.Add(cd).Unix()
	}
	return e.State
}

func (cb *providerCircuitBreaker) reset(key string) {
	if cb == nil {
		return
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()
	if strings.TrimSpace(key) == "" {
		clear(cb.entries)
		return
	}
	delete(cb.entries, key)
}

func (cb *providerCircuitBreaker) snapshot() []providerCircuitEntry {
	if cb == nil {
		return nil
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()
	nowUnix := cb.now().Unix()
	out := make([]providerCircuitEntry, 0, len(cb.entries))
	for _, e := range cb.entries {
		cp := *e
		if cp.State == circuitOpen && nowUnix >= cp.OpenUntilUnix {
			cp.State = circuitHalfOpen
		}
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// nextHealthy advances the fallback chain past any candidate whose circuit is currently Open.
func (f *fallbackChain) nextHealthy(cb *providerCircuitBreaker) (modelFallbackSpec, bool) {
	for {
		spec, ok := f.next()
		if !ok {
			return modelFallbackSpec{}, false
		}
		if cb == nil {
			return spec, true
		}
		if allowed, _ := cb.allow(spec.Provider, spec.BaseURL, spec.Model); allowed {
			return spec, true
		}
	}
}

func (s *Server) handleAgentProviderHealth(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		sendJSON(w, http.StatusOK, map[string]any{
			"endpoints": defaultCircuitBreaker.snapshot(),
		})
	case http.MethodPost:
		var body struct {
			Action string `json:"action"`
			Key    string `json:"key"`
		}
		_ = readJSONBody(r, &body)
		if strings.ToLower(strings.TrimSpace(body.Action)) == "reset" {
			defaultCircuitBreaker.reset(body.Key)
		}
		sendJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"endpoints": defaultCircuitBreaker.snapshot(),
		})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}
