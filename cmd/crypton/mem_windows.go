//go:build windows

package main

import (
	"context"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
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

var (
	gpuOnce     sync.Once
	cachedGPU   string
	cachedVRAM  int
)

func detectGPU() (name string, vramGb int) {
	gpuOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		// 1) Fast path: nvidia-smi for exact NVIDIA VRAM
		cmd := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=name,memory.total", "--format=csv,noheader,nounits")
		hideCmdWindow(cmd)
		if out, err := cmd.Output(); err == nil {
			line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
			parts := strings.Split(line, ",")
			if len(parts) >= 2 {
				cachedGPU = strings.TrimSpace(parts[0])
				if mb, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64); err == nil && mb > 0 {
					cachedVRAM = int(math.Round(mb / 1024.0))
				}
				return
			}
		}

		// 2) Fallback: Windows CIM video controller (AMD / Intel / integrated)
		ps := `Get-CimInstance Win32_VideoController | Sort-Object AdapterRAM -Descending | Select-Object -First 1 | ForEach-Object { "$($_.Name)|$([math]::Round($_.AdapterRAM / 1GB))" }`
		cmd2 := exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", ps)
		hideCmdWindow(cmd2)
		if out, err := cmd2.Output(); err == nil {
			line := strings.TrimSpace(string(out))
			parts := strings.Split(line, "|")
			if len(parts) >= 1 && strings.TrimSpace(parts[0]) != "" {
				cachedGPU = strings.TrimSpace(parts[0])
				if len(parts) >= 2 {
					if gb, err := strconv.Atoi(strings.TrimSpace(parts[1])); err == nil && gb > 0 {
						cachedVRAM = gb
					}
				}
			}
		}
	})
	return cachedGPU, cachedVRAM
}

func detectFreeVRAMGB() float64 {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=memory.free", "--format=csv,noheader,nounits")
	hideCmdWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	mb, err := strconv.ParseFloat(line, 64)
	if err != nil || mb <= 0 {
		return 0
	}
	return math.Round((mb/1024.0)*10) / 10
}
