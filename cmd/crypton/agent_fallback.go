package main

import (
	"net/http"
	"strings"
)

type modelFallbackSpec struct {
	Provider string `json:"provider"` // openai | ollama
	Model    string `json:"model"`
	BaseURL  string `json:"baseUrl,omitempty"`
	APIKey   string `json:"apiKey,omitempty"`
}

// fallbackChain manages ordered provider/model failover when a primary LLM endpoint
// fails with a network error, 429 quota/rate-limit, 402 billing, or 5xx outage.
type fallbackChain struct {
	candidates []modelFallbackSpec
	index      int
}

func newFallbackChain(specs []modelFallbackSpec) *fallbackChain {
	valid := make([]modelFallbackSpec, 0, len(specs))
	for _, s := range specs {
		s.Provider = strings.ToLower(strings.TrimSpace(s.Provider))
		s.Model = strings.TrimSpace(s.Model)
		s.BaseURL = strings.TrimSpace(s.BaseURL)
		s.APIKey = strings.TrimSpace(s.APIKey)
		if s.Model == "" {
			continue
		}
		if s.Provider == "" {
			if s.BaseURL != "" {
				s.Provider = "openai"
			} else {
				s.Provider = "ollama"
			}
		}
		if s.Provider == "openai" && !isValidHTTPURL(s.BaseURL) {
			continue
		}
		if s.Provider != "openai" && s.Provider != "ollama" {
			continue
		}
		valid = append(valid, s)
	}
	return &fallbackChain{candidates: valid}
}

func (f *fallbackChain) next() (modelFallbackSpec, bool) {
	if f == nil || f.index >= len(f.candidates) {
		return modelFallbackSpec{}, false
	}
	spec := f.candidates[f.index]
	f.index++
	return spec, true
}

func shouldTriggerModelFallback(statusCode int) bool {
	switch statusCode {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusTooManyRequests,
		http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return statusCode >= 500
	}
}
