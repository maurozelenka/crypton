package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const autoModel = "@auto"
const mib = 1 << 20

type resources struct {
	ram, vram   int
	device, gpu string
	shared      bool
}
type inferencePlan struct {
	Model     string `json:"model"`
	Device    string `json:"device"`
	GPU       string `json:"gpu"`
	Layers    string `json:"layers"`
	Context   int    `json:"context"`
	Threads   int    `json:"threads"`
	Batch     int    `json:"batch"`
	Tight     bool   `json:"tight"`
	ShortIdle bool   `json:"shortIdle"`
	Recovery  bool   `json:"recovery"`
	requested int
	automatic bool
}

var deviceLine = regexp.MustCompile(`(?m)^\s*([\w.-]+): (.+) \((\d+) MiB, (\d+) MiB free\)`)
var integrated = regexp.MustCompile(`(?i)UHD|Iris|Intel.*HD Graphics|Radeon\s*(?:\(TM\))?\s*(?:\d{3}M )?Graphics|Apple |integrated`)

func bestDevice(out string) resources {
	var h resources
	for _, m := range deviceLine.FindAllStringSubmatch(out, -1) {
		free, _ := strconv.Atoi(m[4])
		shared := integrated.MatchString(m[2])
		if h.device == "" || (h.shared && !shared) || (shared == h.shared && free > h.vram) {
			h = resources{vram: free, device: m[1], gpu: m[2], shared: shared}
		}
	}
	return h
}

func inspectResources(ctx context.Context, bin string) resources {
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probe, bin, "--list-devices")
	cmd.Dir = filepath.Dir(bin)
	hideCmdWindow(cmd)
	out, _ := cmd.CombinedOutput()
	h := bestDevice(string(out))
	if strings.Contains(h.gpu, "NVIDIA") {
		if free := detectFreeVRAMGB(); free > 0 {
			h.vram = min(h.vram, int(free*1024))
		}
	}
	total, free := detectMemoryGB()
	h.ram = int(free * 1024)
	if runtime.GOOS == "darwin" && free == 0 {
		h.ram = total * 640
	}
	return h
}

func (h resources) budget() int {
	ram := max(0, h.ram-1024)
	if h.shared {
		return ram
	}
	return ram + max(0, h.vram-896)
}

// Prefer the largest installed model within budget. A single oversized
// model can still run through demand paging, so retain the smallest fallback.
func chooseModel(models []map[string]any, budget int) (string, error) {
	var best, small string
	var largest, smallest int64
	for _, m := range models {
		name, _ := m["name"].(string)
		size, _ := m["size"].(int64)
		if size <= 0 || name == "" {
			continue
		}
		if smallest == 0 || size < smallest {
			small, smallest = name, size
		}
		if size <= int64(budget)*mib && size > largest {
			best, largest = name, size
		}
	}
	if best != "" {
		return best, nil
	}
	if small == "" {
		return "", fmt.Errorf("install a GGUF model to use automatic selection")
	}
	return small, nil
}

// Read only the bounded metadata prefix. Unknown layouts use llama.cpp fit.
func blockCount(header []byte) int {
	key := []byte(".block_count")
	i := bytes.Index(header, key)
	if !bytes.HasPrefix(header, []byte("GGUF")) || i < 0 {
		return 0
	}
	tail := header[i+len(key):]
	if len(tail) < 8 || binary.LittleEndian.Uint32(tail) != 4 {
		return 0
	}
	n := binary.LittleEndian.Uint32(tail[4:])
	if n == 0 || n > 512 {
		return 0
	}
	return int(n)
}

func modelShape(path string) (int, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, 0, err
	}
	header, err := io.ReadAll(io.LimitReader(f, 128<<10))
	if err != nil {
		return 0, 0, err
	}
	return int((info.Size() + mib - 1) / mib), blockCount(header), nil
}

func planInference(h resources, size, blocks, requested int) inferencePlan {
	if requested < 2048 || requested > 65536 {
		requested = 8192
	}
	p := inferencePlan{Device: h.device, GPU: h.gpu, Layers: "auto", Context: requested, requested: requested, Threads: max(1, (runtime.NumCPU()+1)/2), Batch: 512}
	spare := h.budget() - size
	if spare < 2048 {
		p.Context = min(requested, 4096)
		p.Batch = 256
		p.Tight = true
	} else if spare < 4096 {
		p.Context = min(requested, 8192)
	}
	if h.device == "" {
		p.Device = "auto"
	} else if h.vram < 768 && !h.shared {
		p.Device = "none"
		p.Layers = "0"
	} else if blocks > 0 && !h.shared && size > 0 {
		// Leave headroom for the output layer, compute buffers, KV and the desktop.
		room := h.vram - 768 - p.Context/16
		if room >= size {
			p.Layers = "all"
		} else {
			p.Layers = strconv.Itoa(max(0, room*(blocks+1)/size))
		}
	}
	return p
}

func (p inferencePlan) args(path string) []string {
	n := strconv.Itoa
	budget := min(1536, p.Context/4)
	if p.Tight {
		budget = 64
	}
	args := []string{"-m", path, "--host", "127.0.0.1", "--port", n(nativeLlamaPort), "--jinja", "--parallel", "1",
		"-c", n(p.Context), "-ngl", p.Layers, "-t", n(p.Threads), "-tb", n(p.Threads), "-b", n(p.Batch), "-ub", n(p.Batch / 2),
		"-fa", "on", "--cache-type-k", "q8_0", "--cache-type-v", "q8_0", "--cache-ram", "0", "--ctx-checkpoints", "0",
		"--reasoning-budget", n(budget), "--no-reasoning-preserve"}
	if p.Device != "auto" {
		args = append(args, "--device", p.Device)
	}
	if p.Layers != "auto" {
		args = append(args, "--fit", "off")
	}
	return args
}
