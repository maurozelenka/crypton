package main

import (
	"os"
	"time"
)

// Retain only the most recent diagnostics during long inference sessions.
// Read after Cmd.Wait, when the stderr copy goroutine has exited.
type logTail []byte

func (b *logTail) Write(p []byte) (int, error) {
	const limit = 4096
	n := len(p)
	if n >= limit {
		*b = append((*b)[:0], p[n-limit:]...)
	} else {
		if excess := len(*b) + n - limit; excess > 0 {
			*b = (*b)[:copy(*b, (*b)[excess:])]
		}
		*b = append(*b, p...)
	}
	return n, nil
}

func idleTimeout(pressure bool) time.Duration {
	if d, err := time.ParseDuration(os.Getenv("CRYPTON_MODEL_IDLE_TIMEOUT")); err == nil && d >= 0 {
		return d
	}
	if pressure {
		return 90 * time.Second
	}
	return 10 * time.Minute
}

func (e *NativeEngine) cancelIdleLocked() {
	if e.idle != nil {
		e.idle.Stop()
		e.idle = nil
	}
}

// Callers hold a lease throughout chat, tool execution, and approval waits.
func (e *NativeEngine) releaseModel() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.releaseLocked()
}

func (e *NativeEngine) releaseLocked() {
	e.users--
	if e.users != 0 {
		return
	}
	close(e.available)
	e.available = nil
	pressure := false
	if e.plan.Tight {
		total, free := detectMemoryGB()
		pressure = total > 0 && free < 1
	}
	delay := idleTimeout(pressure)
	e.plan.ShortIdle = pressure && delay == 90*time.Second
	if e.cmd == nil || delay == 0 {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.idle == timer && e.users == 0 {
			e.stopLocked()
		}
	})
	e.idle = timer
}
