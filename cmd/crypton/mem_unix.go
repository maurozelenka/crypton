//go:build !windows

package main

import (
	"bufio"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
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
