package main

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
)

func TestKeepAwakeManagerRefCountingAndConcurrency(t *testing.T) {
	var onCalls, offCalls atomic.Int32
	mgr := newKeepAwakeManager(func(active bool) bool {
		if active {
			onCalls.Add(1)
		} else {
			offCalls.Add(1)
		}
		return active
	})

	if mgr.isActive() {
		t.Fatal("expected inactive initially")
	}
	r1 := mgr.acquire()
	r2 := mgr.acquire()
	if !mgr.isActive() || onCalls.Load() != 1 || offCalls.Load() != 0 {
		t.Fatalf("expected single activation for 2 refs, on=%d off=%d active=%v", onCalls.Load(), offCalls.Load(), mgr.isActive())
	}
	// Double-calling r1 must be idempotent and NOT drop r2's ref.
	r1()
	r1()
	if !mgr.isActive() || offCalls.Load() != 0 {
		t.Fatal("expected still active while r2 is held")
	}
	r2()
	if mgr.isActive() || offCalls.Load() != 1 {
		t.Fatalf("expected deactivated after last release, on=%d off=%d active=%v", onCalls.Load(), offCalls.Load(), mgr.isActive())
	}

	// Concurrent acquire/release stress.
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 30; j++ {
				rel := mgr.acquire()
				rel()
			}
		}()
	}
	wg.Wait()
	if mgr.isActive() {
		t.Fatal("expected inactive after all concurrent leases released")
	}

	// Reset clears active leases immediately.
	_ = mgr.acquire()
	if !mgr.isActive() {
		t.Fatal("expected active before reset")
	}
	mgr.reset()
	if mgr.isActive() {
		t.Fatal("expected inactive after reset")
	}
}

func TestPlatformKeepAwakeWindowsSyscall(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows-only syscall test")
	}
	if !platformSetKeepAwake(true) {
		t.Fatal("expected SetThreadExecutionState(ES_CONTINUOUS|ES_SYSTEM_REQUIRED) to succeed")
	}
	if !platformSetKeepAwake(false) {
		t.Fatal("expected SetThreadExecutionState(ES_CONTINUOUS) release to succeed")
	}
}
