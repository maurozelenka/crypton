package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestHybridProfile(t *testing.T) {
	h := bestDevice("Vulkan0: NVIDIA GeForce RTX 3060 Laptop GPU (5994 MiB, 5226 MiB free)\nVulkan1: Intel(R) UHD Graphics (8053 MiB, 7394 MiB free)")
	h.ram = 7100
	p := planInference(h, 10627, 52, 16384)
	if p.Device != "Vulkan0" || p.Context != 4096 || p.Layers != "20" || !p.Tight {
		t.Fatal(p)
	}
	shared := bestDevice("Vulkan1: Intel(R) UHD Graphics (8053 MiB, 7394 MiB free)")
	shared.ram = 7100
	if shared.budget() > 7100 {
		t.Fatal("double counting shared memory")
	}
	models := []map[string]any{{"name": "large", "size": int64(12000 * mib)}, {"name": "small", "size": int64(4000 * mib)}}
	for budget, want := range map[int]string{100: "small", 5000: "small", 13000: "large"} {
		if got, _ := chooseModel(models, budget); got != want {
			t.Fatal(got)
		}
	}
}

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCompactToolTurn(t *testing.T) {
	msgs := []map[string]any{{"role": "system"}}
	for n := 0; n < 500; n++ {
		msgs = append(msgs, map[string]any{"role": "user", "content": strings.Repeat("x", 700)}, map[string]any{"role": "assistant", "tool_calls": true}, map[string]any{"role": "tool"})
	}
	msgs = append(msgs, map[string]any{"role": "user", "content": "last"})
	calls := 0
	client := &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) { calls++; return nil, context.DeadlineExceeded })}
	s := Server{engine: &NativeEngine{}, httpClient: client}
	data := map[string]any{"messages": msgs, "max_tokens": 512}
	_, err := s.fitPayload(context.Background(), data, inferencePlan{Context: 2048})
	got := data["messages"].([]map[string]any)
	if err != nil || calls > 11 || len(got) >= len(msgs) || len(got) < 5 || got[0]["role"] != "system" || got[1]["role"] != "user" || got[len(got)-1]["content"] != "last" || data["max_tokens"] != 512 {
		t.Fatal(err, calls, len(got))
	}
}
func TestNativeFirstByteTimeout(t *testing.T) {
	s := Server{engine: &NativeEngine{}, httpClient: &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return nil, r.Context().Err() })}}
	if _, err := s.openStream(context.Background(), map[string]any{}, 10*time.Millisecond); err == nil || !strings.Contains(err.Error(), "no response") {
		t.Fatal(err)
	}
}
func TestNativeAutoSmoke(t *testing.T) {
	if os.Getenv("CRYPTON_TEST_AUTO") != "1" {
		t.Skip("requires installed GGUF and free port")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	s := Server{engine: &NativeEngine{}, httpClient: &http.Client{}}
	defer s.engine.Stop()
	r := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(`{"provider":"native","model":"@auto","numCtx":8192,"temperature":0,"messages":[{"role":"user","content":"Answer with only OK."}]}`)).WithContext(ctx)
	w := httptest.NewRecorder()
	if os.Getenv("CRYPTON_TEST_AGENT") == "1" {
		s.handleAgent(w, r)
	} else {
		s.handleChat(w, r)
	}
	t.Log(s.engine.currentPlan(), w.Code)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"content":"OK`) {
		t.Fatal(w.Body.String()[:min(600, w.Body.Len())])
	}
}
