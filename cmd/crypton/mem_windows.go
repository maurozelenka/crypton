//go:build windows

package main

import (
	"math"
	"syscall"
	"unsafe"
)

type memoryStatusEx struct {
	dwLength                uint32
	dwMemoryLoad            uint32
	ullTotalPhys            uint64
	ullAvailPhys            uint64
	ullTotalPageFile        uint64
	ullAvailPageFile        uint64
	ullTotalVirtual         uint64
	ullAvailVirtual         uint64
	ullAvailExtendedVirtual uint64
}

func detectMemoryGB() (totalGb int, freeGb float64) {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	proc := kernel32.NewProc("GlobalMemoryStatusEx")
	var stat memoryStatusEx
	stat.dwLength = uint32(unsafe.Sizeof(stat))
	ret, _, _ := proc.Call(uintptr(unsafe.Pointer(&stat)))
	if ret == 0 {
		return 16, 0
	}
	const gib = 1024.0 * 1024.0 * 1024.0
	totalGb = int(math.Round(float64(stat.ullTotalPhys) / gib))
	freeGb = math.Round((float64(stat.ullAvailPhys)/gib)*10) / 10
	return totalGb, freeGb
}
