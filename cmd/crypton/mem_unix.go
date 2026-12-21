//go:build !windows

package main

import (
	"bufio"
	"context"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

func detectMemoryGB() (totalGb int, freeGb float64) {
	if runtime.GOOS == "darwin" {
		out, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
		if err == nil {
			if bytes, err := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64); err == nil {
				const gib = 1024.0 * 1024.0 * 1024.0
				return int(math.Round(float64(bytes) / gib)), 0
			}
		}
		return 16, 0
	}

	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 16, 0
	}
	defer f.Close()

	var totalKb, availKb float64
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		val, err := strconv.ParseFloat(fields[1], 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			totalKb = val
		case "MemAvailable:":
			availKb = val
		}
	}
	if totalKb == 0 {
		return 16, 0
	}
	const kibPerGib = 1024.0 * 1024.0
	totalGb = int(math.Round(totalKb / kibPerGib))
	freeGb = math.Round((availKb/kibPerGib)*10) / 10
	return totalGb, freeGb
}

var (
	gpuOnce    sync.Once
	cachedGPU  string
	cachedVRAM int
)

func detectGPU() (name string, vramGb int) {
	gpuOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
			cachedGPU = "Apple Silicon (Metal)"
			return
		}
		cmd := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=name,memory.total", "--format=csv,noheader,nounits")
		if out, err := cmd.Output(); err == nil {
			line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
			parts := strings.Split(line, ",")
			if len(parts) >= 2 {
				cachedGPU = strings.TrimSpace(parts[0])
				if mb, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64); err == nil && mb > 0 {
					cachedVRAM = int(math.Round(mb / 1024.0))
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
