//go:build windows

package main

import (
	"runtime"
	"sync"
	"syscall"
)

const (
	esContinuous     uintptr = 0x80000000
	esSystemRequired uintptr = 0x00000001
)

type keepAwakeReq struct {
	active bool
	reply  chan bool
}

var (
	keepAwakeInitOnce sync.Once
	keepAwakeReqCh    chan keepAwakeReq
)

// platformSetKeepAwake runs SetThreadExecutionState on a single OS-locked thread
// because Windows tracks ES_CONTINUOUS per thread; acquiring and releasing on the
// same locked thread ensures sleep is reliably re-enabled once work finishes.
func platformSetKeepAwake(active bool) bool {
	keepAwakeInitOnce.Do(func() {
		keepAwakeReqCh = make(chan keepAwakeReq)
		go func() {
			runtime.LockOSThread()
			proc := syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")
			for req := range keepAwakeReqCh {
				flags := esContinuous
				if req.active {
					flags |= esSystemRequired
				}
				ret, _, _ := proc.Call(flags)
				req.reply <- (ret != 0)
			}
		}()
	})
	reply := make(chan bool, 1)
	keepAwakeReqCh <- keepAwakeReq{active: active, reply: reply}
	return <-reply
}
