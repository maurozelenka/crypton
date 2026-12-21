package main

import (
	"bytes"
	"os/exec"
	"testing"
	"time"
)

func TestLogTail(t *testing.T) {
	var tail logTail
	for _, chunk := range [][]byte{bytes.Repeat([]byte("x"), 8000), []byte("end")} {
		if n, err := tail.Write(chunk); n != len(chunk) || err != nil {
			t.Fatalf("write: %d %v", n, err)
		}
	}
	if len(tail) != 4096 || !bytes.HasSuffix(tail, []byte("end")) {
		t.Fatal("wrong diagnostics tail")
	}
}

func TestIdleRelease(t *testing.T) {
	t.Setenv("CRYPTON_MODEL_IDLE_TIMEOUT", "15ms")
	e := &NativeEngine{cmd: &exec.Cmd{}, users: 2, available: make(chan struct{})}
	defer e.Stop()
	ready := e.available
	e.releaseModel()
	if e.idle != nil {
		t.Fatal("unloading during active generation")
	}
	e.releaseModel()
	select {
	case <-ready:
	default:
		t.Fatal("blocked model switch")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		e.mu.Lock()
		stopped := e.cmd == nil
		e.mu.Unlock()
		if stopped {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("model remained loaded")
}

func TestIdleDisabled(t *testing.T) {
	t.Setenv("CRYPTON_MODEL_IDLE_TIMEOUT", "0")
	e := &NativeEngine{cmd: &exec.Cmd{}, users: 1, available: make(chan struct{})}
	defer e.Stop()
	e.releaseModel()
	if e.idle != nil {
		t.Fatal("idle timer should be disabled")
	}
}

func TestPressureIdle(t *testing.T) {
	t.Setenv("CRYPTON_MODEL_IDLE_TIMEOUT", "")
	if idleTimeout(true) != 90*time.Second || idleTimeout(false) != 10*time.Minute {
		t.Fatal("unexpected pressure timeout")
	}
	for _, d := range []time.Duration{0, 3 * time.Minute} {
		t.Setenv("CRYPTON_MODEL_IDLE_TIMEOUT", d.String())
		if idleTimeout(true) != d {
			t.Fatal("explicit timeout ignored")
		}
	}
}
