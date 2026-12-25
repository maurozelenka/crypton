package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

func pruneOldToolOutputsWithRetainedTail(convo []agentMessage, numCtx, retainedTail int) ([]agentMessage, int, int) {
	if numCtx < 2048 {
		numCtx = 8192
	}
	if retainedTail <= 0 {
		retainedTail = 4
	}
	softBudgetChars := int(float64(numCtx*4) * 0.55)
	if convoCharLen(convo) <= softBudgetChars {
		return convo, 0, 0
	}

	var toolIdxs []int
	for i, m := range convo {
		if m.Role == "tool" {
			toolIdxs = append(toolIdxs, i)
		}
	}
	if len(toolIdxs) <= retainedTail {
		return convo, 0, 0
	}

	cutoff := len(toolIdxs) - retainedTail
	out := make([]agentMessage, len(convo))
	copy(out, convo)

	pruned := 0
	saved := 0
	for k := 0; k < cutoff; k++ {
		idx := toolIdxs[k]
		orig := out[idx].Content
		if len(orig) <= 1400 {
			continue
		}
		spillLine := ""
		for _, ln := range strings.Split(orig, "\n") {
			trimmed := strings.TrimSpace(ln)
			if strings.Contains(trimmed, "saved as out_") && strings.HasPrefix(trimmed, "[Full output") {
				spillLine = "\n" + trimmed
				break
			}
		}
		trimmed := headTailTrim(orig, 450, 450)
		if spillLine != "" && !strings.Contains(trimmed, "saved as out_") {
			trimmed += spillLine
		}
		if len(trimmed) < len(orig) {
			saved += len(orig) - len(trimmed)
			pruned++
			out[idx].Content = trimmed
		}
	}
	return out, pruned, saved
}

type doomLoopEntry struct {
	Tool     string
	Target   string
	ArgsHash string
	Failed   bool
	ErrSig   string
}

type doomLoopDetector struct {
	mu      sync.Mutex
	history []doomLoopEntry
	maxWin  int
	count   int
	lastPat string
}

func newDoomLoopDetector() *doomLoopDetector {
	return &doomLoopDetector{
		maxWin: 12,
	}
}

func isReadSearchTool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "read_file", "read_files", "file_outline", "list_files", "read_subtree", "glob_files",
		"search_files", "find_symbol", "find_references", "explore_codebase", "semantic_recall", "repo_map":
		return true
	default:
		return false
	}
}

func hashCompact(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:6])
}

func (d *doomLoopDetector) record(tool, target, canonArgs, output string) (triggered bool, pattern, intervention string) {
	if d == nil {
		return false, "", ""
	}
	t := strings.ToLower(strings.TrimSpace(tool))
	tgt := strings.TrimSpace(target)
	failed := isToolFailure(output)
	errSig := ""
	if failed {
		line := strings.SplitN(strings.TrimSpace(output), "\n", 2)[0]
		if len(line) > 80 {
			line = line[:80]
		}
		errSig = line
	}
	entry := doomLoopEntry{
		Tool:     t,
		Target:   tgt,
		ArgsHash: hashCompact(canonArgs),
		Failed:   failed,
		ErrSig:   errSig,
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	d.history = append(d.history, entry)
	if len(d.history) > d.maxWin {
		d.history = d.history[len(d.history)-d.maxWin:]
	}
	n := len(d.history)

	// Pattern 1: identical_repeat (>= 3 identical tool/target/args in window)
	sameCount := 0
	for _, h := range d.history {
		if h.Tool == entry.Tool && h.Target == entry.Target && h.ArgsHash == entry.ArgsHash {
			sameCount++
		}
	}
	if sameCount >= 3 {
		d.count++
		d.lastPat = "identical_repeat"
		return true, "identical_repeat", fmt.Sprintf(
			"\n[Doom-loop guard (identical_repeat): '%s' on '%s' was called %d times with the same arguments. Stop repeating it, synthesize what you already learned, or choose a different approach.]",
			entry.Tool, entry.Target, sameCount,
		)
	}

	// Pattern 2: ping_pong (A, B, A, B in last 4 calls)
	if n >= 4 {
		a1, b1, a2, b2 := d.history[n-4], d.history[n-3], d.history[n-2], d.history[n-1]
		sig := func(e doomLoopEntry) string { return e.Tool + "|" + e.Target + "|" + e.ArgsHash }
		if sig(a1) == sig(a2) && sig(b1) == sig(b2) && sig(a1) != sig(b1) {
			d.count++
			d.lastPat = "ping_pong"
			return true, "ping_pong", fmt.Sprintf(
				"\n[Doom-loop guard (ping_pong): alternating loop detected between '%s' and '%s'. Break the cycle by stepping back and verifying your assumptions.]",
				a1.Tool, b1.Tool,
			)
		}
	}

	// Pattern 3: error_storm (>= 3 failures on same tool+target in last 6 calls)
	if failed {
		winStart := 0
		if n > 6 {
			winStart = n - 6
		}
		errCount := 0
		for _, h := range d.history[winStart:] {
			if h.Failed && h.Tool == entry.Tool && h.Target == entry.Target {
				errCount++
			}
		}
		if errCount >= 3 {
			d.count++
			d.lastPat = "error_storm"
			return true, "error_storm", fmt.Sprintf(
				"\n[Doom-loop guard (error_storm): %d failures on '%s' (%s) within the last 6 steps. Inspect the root cause or ask the user instead of retrying.]",
				errCount, entry.Tool, entry.Target,
			)
		}
	}

	// Pattern 4: read_spin (>= 8 consecutive read/search calls with >= 3 duplicates and 0 mutations/commands)
	if n >= 8 {
		tail := d.history[n-8:]
		allReads := true
		seen := map[string]int{}
		dups := 0
		for _, h := range tail {
			if !isReadSearchTool(h.Tool) {
				allReads = false
				break
			}
			k := h.Tool + "|" + h.Target
			seen[k]++
			if seen[k] > 1 {
				dups++
			}
		}
		if allReads && dups >= 3 {
			d.count++
			d.lastPat = "read_spin"
			return true, "read_spin", "\n[Doom-loop guard (read_spin): 8 consecutive read/search steps with repeated lookups and no forward action. Summarize findings or move directly to the edit/answer.]"
		}
	}

	return false, "", ""
}

type contextDiagnosticsSnapshot struct {
	ThreadID          string `json:"threadId"`
	PressurePct       int    `json:"pressurePct"`
	PrunedTools       int    `json:"prunedTools"`
	SavedChars        int    `json:"savedChars"`
	DoomLoopTriggers  int    `json:"doomLoopTriggers"`
	LastPattern       string `json:"lastPattern,omitempty"`
	BgCompactionReady bool   `json:"bgCompactionReady"`
	UpdatedAt         string `json:"updatedAt"`
}

type contextDiagnosticsStore struct {
	mu      sync.Mutex
	entries map[string]contextDiagnosticsSnapshot
}

var defaultContextDiagnostics = &contextDiagnosticsStore{
	entries: make(map[string]contextDiagnosticsSnapshot),
}

func (cs *contextDiagnosticsStore) update(threadID string, pressurePct, prunedAdd, savedAdd, doomAdd int, lastPat string, bgReady bool) {
	tid := strings.TrimSpace(threadID)
	if tid == "" {
		return
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cur := cs.entries[tid]
	cur.ThreadID = tid
	if pressurePct >= 0 {
		cur.PressurePct = pressurePct
	}
	cur.PrunedTools += prunedAdd
	cur.SavedChars += savedAdd
	cur.DoomLoopTriggers += doomAdd
	if lastPat != "" {
		cur.LastPattern = lastPat
	}
	cur.BgCompactionReady = bgReady
	cur.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	cs.entries[tid] = cur
}

func (cs *contextDiagnosticsStore) get(threadID string) (contextDiagnosticsSnapshot, bool) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	snap, ok := cs.entries[strings.TrimSpace(threadID)]
	return snap, ok
}

func (s *Server) handleAgentContextDiagnostics(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	tid := strings.TrimSpace(r.URL.Query().Get("threadId"))
	if tid == "" {
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "found": false})
		return
	}
	snap, ok := defaultContextDiagnostics.get(tid)
	if bgSnap, bgOK := defaultBgCompactor.status(tid); bgOK {
		snap.BgCompactionReady = bgSnap.Ready
		if !ok {
			snap.ThreadID = tid
			ok = true
		}
	}
	if !ok {
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "found": false})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "found": true, "diagnostics": snap})
}
