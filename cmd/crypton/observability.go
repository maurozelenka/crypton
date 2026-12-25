package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"
)

type telemetrySpan struct {
	TraceID    string         `json:"traceId"`
	SpanID     string         `json:"spanId"`
	Name       string         `json:"name"`
	Kind       string         `json:"kind"`
	DurationMs int64          `json:"durationMs"`
	Status     string         `json:"status"`
	Attrs      map[string]any `json:"attrs,omitempty"`
	StartedAt  string         `json:"startedAt"`
}

type observabilityService struct {
	mu           sync.Mutex
	spans        []telemetrySpan
	otlpEndpoint string
}

var defaultObservability = &observabilityService{}

func randomHexID(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (o *observabilityService) recordSpan(name, kind, status string, durationMs int64, attrs map[string]any) telemetrySpan {
	sp := telemetrySpan{
		TraceID:    randomHexID(16),
		SpanID:     randomHexID(8),
		Name:       name,
		Kind:       kind,
		DurationMs: durationMs,
		Status:     status,
		Attrs:      attrs,
		StartedAt:  time.Now().UTC().Format(time.RFC3339),
	}
	o.mu.Lock()
	o.spans = append(o.spans, sp)
	if len(o.spans) > 200 {
		o.spans = o.spans[len(o.spans)-200:]
	}
	endpoint := o.otlpEndpoint
	o.mu.Unlock()

	if endpoint != "" {
		go func(ep string, span telemetrySpan) {
			payload, _ := json.Marshal(map[string]any{
				"resourceSpans": []map[string]any{{
					"scopeSpans": []map[string]any{{
						"spans": []map[string]any{{
							"traceId": span.TraceID,
							"spanId":  span.SpanID,
							"name":    span.Name,
							"status":  map[string]string{"code": span.Status},
						}},
					}},
				}},
			})
			req, err := http.NewRequest(http.MethodPost, ep, bytes.NewReader(payload))
			if err != nil {
				return
			}
			req.Header.Set("Content-Type", "application/json")
			if resp, rerr := (&http.Client{Timeout: 4 * time.Second}).Do(req); rerr == nil {
				resp.Body.Close()
			}
		}(endpoint, sp)
	}
	return sp
}

func (o *observabilityService) tracesSnapshot(limit int) []telemetrySpan {
	o.mu.Lock()
	defer o.mu.Unlock()
	if limit <= 0 || limit > len(o.spans) {
		limit = len(o.spans)
	}
	start := len(o.spans) - limit
	cp := make([]telemetrySpan, limit)
	copy(cp, o.spans[start:])
	return cp
}

func (o *observabilityService) metricsSnapshot() map[string]any {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	totalGB, freeGB := detectMemoryGB()
	gpuName, vramGB := detectGPU()
	o.mu.Lock()
	spanCount := len(o.spans)
	otlp := o.otlpEndpoint
	o.mu.Unlock()
	return map[string]any{
		"goHeapMB":     ms.HeapAlloc / (1024 * 1024),
		"goroutines":   runtime.NumGoroutine(),
		"ramTotalGB":   totalGB,
		"ramFreeGB":    freeGB,
		"gpu":          gpuName,
		"vramTotalGB":  vramGB,
		"vramFreeGB":   detectFreeVRAMGB(),
		"recordedSpans": spanCount,
		"otlpEndpoint": otlp,
		"timestamp":    time.Now().UTC().Format(time.RFC3339),
	}
}

func (s *Server) handleObservabilityMetrics(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	sendJSON(w, http.StatusOK, defaultObservability.metricsSnapshot())
}

func (s *Server) handleObservabilityTraces(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"traces": defaultObservability.tracesSnapshot(50)})
}

func (s *Server) handleObservabilityOTLP(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	var body struct {
		Endpoint string `json:"endpoint"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	ep := strings.TrimSpace(body.Endpoint)
	if ep != "" && !isValidHTTPURL(ep) {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid OTLP endpoint URL"})
		return
	}
	defaultObservability.mu.Lock()
	defaultObservability.otlpEndpoint = ep
	defaultObservability.mu.Unlock()
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "endpoint": ep})
}
