package main

import (
	"context"
	"testing"
)

func TestActiveRunRegistryCancelAndReplay(t *testing.T) {
	reg := &activeRunRegistry{byID: make(map[string]*trackedRun), maxKeep: 5}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	reg.register("turn-1", "thr-1", "/repo", "qwen3", "native", cancel)
	reg.setStep("turn-1", 3)
	reg.recordEvent("turn-1", map[string]any{"agent_event": "tool_call", "tool": "read_file"})
	reg.recordEvent("turn-1", map[string]any{"agent_event": "tool_result", "tool": "read_file"})

	active := reg.activeList()
	if len(active) != 1 || active[0].TurnID != "turn-1" || active[0].Step != 3 {
		t.Fatalf("unexpected active list: %+v", active)
	}
	if !reg.cancel("turn-1") {
		t.Fatal("expected cancel to return true for running turn")
	}
	if ctx.Err() == nil {
		t.Fatal("expected run context to be cancelled")
	}
	reg.finish("turn-1")
	if len(reg.activeList()) != 0 {
		t.Fatal("expected no active runs after finish")
	}
	events, ok := reg.eventsFor("turn-1")
	if !ok || len(events) != 2 {
		t.Fatalf("expected 2 replayed events after finish, ok=%v len=%d", ok, len(events))
	}
}
