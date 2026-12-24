package main

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func makeTestToolCall(id, name string, args map[string]any) ollamaToolReq {
	var tc ollamaToolReq
	tc.ID = id
	tc.Function.Name = name
	tc.Function.Arguments = args
	return tc
}

func TestPruneDeduplicatesStaleFileReads(t *testing.T) {
	bigFile := strings.Repeat("line of code\n", 120)
	convo := []agentMessage{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "fix app.go"},
		{
			Role:      "assistant",
			ToolCalls: []ollamaToolReq{makeTestToolCall("tc1", "read_file", map[string]any{"path": "app.go"})},
		},
		{Role: "tool", ToolCallID: "tc1", Content: bigFile},
		{
			Role:      "assistant",
			ToolCalls: []ollamaToolReq{makeTestToolCall("tc2", "edit_file", map[string]any{"path": "app.go"})},
		},
		{Role: "tool", ToolCallID: "tc2", Content: "Applied edit_file to app.go"},
		{Role: "assistant", Content: "checking result"},
		{Role: "user", Content: "looks good"},
		{Role: "assistant", Content: "done"},
		{Role: "user", Content: "next"},
	}

	out, stats := pruneAndCompactAgentConvo(convo, 16384)
	if stats.DeduplicatedReads != 1 {
		t.Fatalf("expected 1 deduplicated read, got %d", stats.DeduplicatedReads)
	}
	if !strings.Contains(out[3].Content, "superseded by a later step") {
		t.Fatalf("expected stale read stub, got %q", out[3].Content)
	}
}

func TestHeadTailTrimPreservesTrailingError(t *testing.T) {
	output := "BUILD START\n" + strings.Repeat("info: compiling module\n", 120) + "FATAL ERROR: undefined symbol fooBar"
	trimmed := headTailTrim(output, 200, 120)
	if !strings.Contains(trimmed, "BUILD START") {
		t.Fatal("expected head to be preserved")
	}
	if !strings.Contains(trimmed, "FATAL ERROR: undefined symbol fooBar") {
		t.Fatal("expected trailing error message to be preserved")
	}
	if len(trimmed) >= len(output) {
		t.Fatal("expected output to shrink")
	}
}

func TestAutoCompactFoldsMiddleTurnsWhenOverHardBudget(t *testing.T) {
	longText := strings.Repeat("analysis paragraph ", 180)
	convo := []agentMessage{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "refactor engine"},
		{
			Role:      "assistant",
			Content:   longText,
			ToolCalls: []ollamaToolReq{makeTestToolCall("a1", "read_file", map[string]any{"path": "engine.go"})},
		},
		{Role: "tool", ToolCallID: "a1", Content: longText},
		{Role: "assistant", Content: longText},
		{Role: "user", Content: "continue"},
		{Role: "assistant", Content: "step 4"},
		{Role: "user", Content: "step 5"},
		{Role: "assistant", Content: "step 6"},
		{Role: "user", Content: "step 7"},
		{Role: "assistant", Content: "step 8"},
		{Role: "user", Content: "latest"},
	}

	out, stats := pruneAndCompactAgentConvo(convo, 2048)
	if stats.CompactedMessages == 0 {
		t.Fatal("expected middle messages to be compacted under tight 2048 ctx budget")
	}
	if out[0].Content != "sys" || out[1].Content != "refactor engine" {
		t.Fatal("system and initial user goal must remain intact")
	}
	if out[len(out)-1].Content != "latest" {
		t.Fatal("latest user turn must remain intact")
	}
	if !strings.Contains(out[2].Content, "Auto-compacted") || !strings.Contains(out[2].Content, "engine.go") {
		t.Fatalf("expected structured digest with touched files, got %q", out[2].Content)
	}
}

func TestExecuteToolBatchesMixedParallelAndSequential(t *testing.T) {
	calls := []ollamaToolReq{
		makeTestToolCall("r1", "read_file", nil),
		makeTestToolCall("r2", "read_file", nil),
		makeTestToolCall("w1", "edit_file", nil),
		makeTestToolCall("r3", "search_files", nil),
		makeTestToolCall("r4", "list_dir", nil),
	}

	var inFlight int32
	var maxParallel int32
	isSafe := func(tc ollamaToolReq) bool { return tc.Function.Name != "edit_file" }
	results, ok := executeToolBatches(context.Background(), calls, isSafe, func(tc ollamaToolReq) agentMessage {
		cur := atomic.AddInt32(&inFlight, 1)
		for {
			prev := atomic.LoadInt32(&maxParallel)
			if cur <= prev || atomic.CompareAndSwapInt32(&maxParallel, prev, cur) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
		atomic.AddInt32(&inFlight, -1)
		return agentMessage{Role: "tool", ToolCallID: tc.ID, Content: tc.ID}
	})

	if !ok {
		t.Fatal("expected execution to succeed")
	}
	if len(results) != len(calls) {
		t.Fatalf("expected %d results, got %d", len(calls), len(results))
	}
	for i, tc := range calls {
		if results[i].ToolCallID != tc.ID {
			t.Fatalf("result %d out of order: got %s, want %s", i, results[i].ToolCallID, tc.ID)
		}
	}
	if maxParallel < 2 {
		t.Fatalf("expected concurrent execution for read-only batches, maxParallel=%d", maxParallel)
	}
}

func TestExtractOutlineStubAndSanitizeStepToolCalls(t *testing.T) {
	src := "Lines 1-40 of 40\n1: package main\n2: type Server struct{}\n15: func handleAgent() {}\n30: func runLoop() {}\n"
	outline := extractOutlineStub(src, 10)
	if !strings.Contains(outline, "L2 type Server") || !strings.Contains(outline, "L15 func handleAgent") || !strings.Contains(outline, "L30 func runLoop") {
		t.Fatalf("expected line-numbered declaration outline, got %q", outline)
	}

	// Simulate a runaway response with 20 tool calls including duplicate read_file calls.
	var calls []ollamaToolReq
	for i := 0; i < 5; i++ {
		calls = append(calls, makeTestToolCall("dup", "read_file", map[string]any{"path": "a.go"}))
	}
	for i := 0; i < 20; i++ {
		calls = append(calls, makeTestToolCall("r", "read_file", map[string]any{"path": "f" + string(rune('a'+i)) + ".go"}))
	}
	sanitized := sanitizeStepToolCalls(calls, 12)
	if len(sanitized) != 12 {
		t.Fatalf("expected runaway tool calls to be capped at 12, got %d", len(sanitized))
	}
	if sanitized[0].Function.Arguments["path"] != "a.go" || sanitized[1].Function.Arguments["path"] != "fa.go" {
		t.Fatalf("expected duplicate read_file(a.go) calls to be deduplicated, got %+v", sanitized[:2])
	}
}
