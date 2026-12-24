package main

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestFitPayloadTrimsOversizedSingleTurnTools(t *testing.T) {
	srv := &Server{
		httpClient: &http.Client{},
		engine:     &NativeEngine{},
	}
	bigTool := "HEADER\n" + strings.Repeat("build output line\n", 900) + "ERROR_AT_TAIL"
	payload := map[string]any{
		"messages": []map[string]any{
			{"role": "system", "content": "sys"},
			{"role": "user", "content": "fix build"},
			{"role": "assistant", "content": ""},
			{"role": "tool", "content": bigTool},
		},
	}
	used, err := srv.fitPayload(context.Background(), payload, inferencePlan{Context: 2048})
	if err != nil {
		t.Fatalf("expected fitPayload fallback to rescue oversized single-turn tool output, got err=%v", err)
	}
	if used <= 0 || used >= 2048 {
		t.Fatalf("unexpected token usage after trim: %d", used)
	}
	msgs := payload["messages"].([]map[string]any)
	trimmedTool, _ := msgs[3]["content"].(string)
	if !strings.Contains(trimmedTool, "ERROR_AT_TAIL") || len(trimmedTool) >= len(bigTool) {
		t.Fatalf("expected head+tail trimmed tool output preserving tail error, got len=%d", len(trimmedTool))
	}
}

func TestAgentStoresConcurrentStress(t *testing.T) {
	dir := t.TempDir()
	cache := &sourceReadCache{entries: make(map[string]cachedSource), maxSize: 16}
	guard := newAgentLoopGuard()
	ledger := newTurnLedger()
	reg := &activeRunRegistry{byID: make(map[string]*trackedRun), maxKeep: 10}
	sessions := newCLISessionStore(filepath.Join(dir, "cli_sessions.json"))
	journal := newTurnJournalStore(filepath.Join(dir, "turn_journal.json"))

	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			turnID := fmt.Sprintf("turn-%d", id)
			_, cancel := context.WithCancel(context.Background())
			defer cancel()

			reg.register(turnID, fmt.Sprintf("thr-%d", id), dir, "qwen3", "native", cancel)
			journal.begin(turnID, fmt.Sprintf("thr-%d", id), dir, "qwen3", "native", "stress task")
			for i := 0; i < 25; i++ {
				path := fmt.Sprintf("/ws/file_%d_%d.go", id, i%5)
				cache.put(path, int64(i), 100, "package main")
				_, _ = cache.get(path, int64(i), 100)

				args := fmt.Sprintf(`{"path":"%s"}`, path)
				_, _ = guard.checkBefore("edit_file", args)
				_ = guard.recordResult("edit_file", args, "Applied")
				ledger.recordTool("edit_file", map[string]any{"path": path}, "Applied")
				reg.recordEvent(turnID, map[string]any{"agent_event": "tool_result", "i": i})
				sessions.put("claude-cli", fmt.Sprintf("thr-%d", id), dir, fmt.Sprintf("sess-%d-%d", id, i))
				_ = sessions.get("claude-cli", fmt.Sprintf("thr-%d", id))
			}
			journal.finish(turnID, "completed", ledger)
			reg.finish(turnID)
		}(g)
	}
	wg.Wait()

	if len(reg.activeList()) != 0 {
		t.Fatalf("expected 0 active runs after stress test, got %d", len(reg.activeList()))
	}
	if len(journal.list("", "", 50)) != 16 {
		t.Fatalf("expected 16 journal entries, got %d", len(journal.list("", "", 50)))
	}
}
