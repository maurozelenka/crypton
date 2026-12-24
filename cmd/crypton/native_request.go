package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func (e *NativeEngine) describe(w http.ResponseWriter) string {
	p := e.currentPlan()
	w.Header().Set("X-Crypton-Model", url.PathEscape(p.Model))
	w.Header().Set("X-Crypton-Context", fmt.Sprint(p.Context))
	return p.Model
}

// Ask the loaded tokenizer to count the rendered template, including tools.
func (s *Server) tokenCount(ctx context.Context, payload map[string]any) int {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	post := func(path string, data, out any) bool {
		b, _ := json.Marshal(data)
		req, _ := http.NewRequestWithContext(ctx, "POST", strings.TrimSuffix(s.engine.BaseURL(), "/v1")+path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.httpClient.Do(req)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		return resp.StatusCode == 200 && json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out) == nil
	}
	var rendered struct{ Prompt string }
	var tokens struct{ Tokens []int }
	if post("/apply-template", payload, &rendered) && rendered.Prompt != "" && post("/tokenize", map[string]any{"content": rendered.Prompt, "parse_special": true}, &tokens) && len(tokens.Tokens) > 0 {
		return len(tokens.Tokens)
	}
	b, _ := json.Marshal(payload)
	return len(b)/3 + 64
}

// Search complete turns, never isolated messages. This keeps system instructions,
// the current request and tool call/result pairs together, with logarithmically
// many tokenizer round trips even for a long imported history.
func (s *Server) fitPayload(ctx context.Context, payload map[string]any, p inferencePlan) (int, error) {
	if p.Context == 0 {
		return 0, nil
	}
	msgs, ok := payload["messages"].([]map[string]any)
	if !ok {
		return 0, fmt.Errorf("invalid native messages")
	}
	first := 0
	for first < len(msgs) && msgs[first]["role"] == "system" {
		first++
	}
	starts := []int{first}
	for i := first + 1; i < len(msgs); i++ {
		if msgs[i]["role"] == "user" {
			starts = append(starts, i)
		}
	}
	low, high, idx := 0, len(starts)-1, 0
	best, used := -1, 0
	for low <= high {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		payload["messages"] = append(msgs[:first:first], msgs[starts[idx]:]...)
		count := s.tokenCount(ctx, payload)
		left := p.Context - count - 64
		if left >= min(768, p.Context/4) || idx == len(starts)-1 && left >= 128 {
			best, used = idx, count
			high = idx - 1
		} else {
			low = idx + 1
		}
		idx = low + (high-low)/2
	}
	if best < 0 {
		// Fallback for a single oversized agent turn: trim long tool outputs head+tail before failing.
		trimmed := make([]map[string]any, 0, first+len(msgs)-starts[len(starts)-1])
		for _, m := range append(msgs[:first:first], msgs[starts[len(starts)-1]:]...) {
			cp := make(map[string]any, len(m))
			for k, v := range m {
				cp[k] = v
			}
			if cp["role"] == "tool" {
				if content, ok := cp["content"].(string); ok && len(content) > 600 {
					cp["content"] = headTailTrim(content, 240, 200)
				}
			}
			trimmed = append(trimmed, cp)
		}
		payload["messages"] = trimmed
		count := s.tokenCount(ctx, payload)
		if p.Context-count-64 >= 128 {
			limit := p.Context - count - 64
			if cap, ok := payload["max_tokens"].(int); ok {
				limit = min(cap, limit)
			}
			payload["max_tokens"] = limit
			return count, nil
		}
		return 0, fmt.Errorf("the latest request exceeds the active %d-token context. Shorten the request or attached project data", p.Context)
	}
	payload["messages"] = append(msgs[:first:first], msgs[starts[best]:]...)
	limit := p.Context - used - 64
	if cap, ok := payload["max_tokens"].(int); ok {
		limit = min(cap, limit)
	}
	payload["max_tokens"] = limit
	return used, nil
}

type watchedStream struct {
	io.Reader
	body   io.ReadCloser
	timer  *time.Timer
	cancel context.CancelFunc
}

func (b *watchedStream) Read(buf []byte) (int, error) {
	n, err := b.Reader.Read(buf)
	if n > 0 {
		b.timer.Reset(60 * time.Second)
	}
	return n, err
}
func (b *watchedStream) Close() error {
	b.timer.Stop()
	b.cancel()
	return b.body.Close()
}

func (s *Server) openStream(parent context.Context, payload map[string]any, wait time.Duration) (*http.Response, error) {
	ctx, cancel := context.WithCancel(parent)
	timer := time.AfterFunc(wait, cancel)
	data, _ := json.Marshal(payload)
	req, _ := http.NewRequestWithContext(ctx, "POST", s.engine.BaseURL()+"/chat/completions", bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpClient.Do(req)
	if err == nil {
		reader := bufio.NewReader(resp.Body)
		if resp.StatusCode == 200 {
			_, err = reader.Peek(1)
		}
		if err == nil {
			resp.Body = &watchedStream{reader, resp.Body, timer, cancel}
			return resp, nil
		}
		resp.Body.Close()
	}
	timer.Stop()
	defer cancel()
	if ctx.Err() != nil && parent.Err() == nil {
		return nil, fmt.Errorf("no response from the model within %s", wait)
	}
	return nil, err
}

// One restart before any stream data is exposed. Never replay a tool call.
func (s *Server) nativeCompletion(ctx context.Context, payload map[string]any) (*http.Response, error) {
	e := s.engine
	p := e.currentPlan()
	if p.Tight {
		if _, ok := payload["reasoning_effort"]; !ok {
			payload["reasoning_effort"] = "low"
		}
	}
	used, err := s.fitPayload(ctx, payload, p)
	if err != nil {
		return nil, err
	}
	wait := time.Duration(min(300, 90+used/10)) * time.Second
	resp, err := s.openStream(ctx, payload, wait)
	if err == nil || ctx.Err() != nil || p.Recovery || p.Model == "" {
		return resp, err
	}
	e.mu.Lock()
	path := e.loadedPath
	bin, binErr := llamaServerBinaryPath()
	if e.users != 1 || path == "" || binErr != nil {
		e.mu.Unlock()
		return nil, err
	}
	e.stopLocked()
	p.Recovery = true
	p.Batch = 128
	err = e.startLocked(ctx, bin, path, p)
	e.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return s.openStream(ctx, payload, wait)
}
