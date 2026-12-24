package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

type compactStats struct {
	DeduplicatedReads int
	TrimmedTools      int
	CompactedMessages int
	SavedChars        int
}

func convoCharLen(convo []agentMessage) int {
	total := 0
	for _, m := range convo {
		total += len(m.Content)
	}
	return total
}

func headTailTrim(s string, head, tail int) string {
	if len(s) <= head+tail+64 {
		return s
	}
	omitted := len(s) - head - tail
	return s[:head] + fmt.Sprintf("\n... [trimmed %d chars from earlier step; re-read if needed] ...\n", omitted) + s[len(s)-tail:]
}

// extractOutlineStub builds a compact declaration outline with line numbers from a
// read_file result (Freebuff compaction-working-set pattern) so the model can re-read
// specific line ranges instead of re-reading entire files after pruning.
func extractOutlineStub(content string, maxEntries int) string {
	if maxEntries <= 0 {
		maxEntries = 14
	}
	var entries []string
	for idx, rawLine := range strings.Split(content, "\n") {
		lineNum := idx + 1
		body := rawLine
		// Strip leading "123: " line prefix from readSourceRange if present.
		if colon := strings.Index(rawLine, ": "); colon > 0 && colon <= 6 {
			allDigits := true
			for k := 0; k < colon; k++ {
				if rawLine[k] < '0' || rawLine[k] > '9' {
					allDigits = false
					break
				}
			}
			if allDigits {
				n := 0
				for k := 0; k < colon; k++ {
					n = n*10 + int(rawLine[k]-'0')
				}
				lineNum = n
				body = rawLine[colon+2:]
			}
		}
		if m := declarations.FindStringSubmatch(body); m != nil {
			entries = append(entries, fmt.Sprintf("L%d %s %s", lineNum, m[1], m[2]))
			if len(entries) >= maxEntries {
				break
			}
		}
	}
	if len(entries) == 0 {
		return ""
	}
	return "Outline: " + strings.Join(entries, ", ")
}

// sanitizeStepToolCalls caps runaway responses (Freebuff stream-parser protection) and
// deduplicates identical consecutive read-only calls before execution.
func sanitizeStepToolCalls(calls []ollamaToolReq, maxPerStep int) []ollamaToolReq {
	if maxPerStep <= 0 {
		maxPerStep = 12
	}
	if len(calls) == 0 {
		return calls
	}
	out := make([]ollamaToolReq, 0, min(len(calls), maxPerStep))
	seenRead := make(map[string]bool)
	for _, tc := range calls {
		if len(out) >= maxPerStep {
			break
		}
		if !needsApproval(tc.Function.Name) {
			key := tc.Function.Name + ":" + fmt.Sprint(tc.Function.Arguments)
			if seenRead[key] {
				continue
			}
			seenRead[key] = true
		}
		out = append(out, tc)
	}
	return out
}

// buildToolCallMeta maps each tool_call_id to (toolName, targetPath).
func buildToolCallMeta(convo []agentMessage) map[string][2]string {
	meta := make(map[string][2]string)
	for _, m := range convo {
		if m.Role != "assistant" {
			continue
		}
		for _, tc := range m.ToolCalls {
			if tc.ID == "" {
				continue
			}
			target := ""
			if p, ok := tc.Function.Arguments["path"].(string); ok {
				target = strings.TrimSpace(p)
			} else if cmd, ok := tc.Function.Arguments["command"].(string); ok {
				target = strings.TrimSpace(cmd)
			} else if q, ok := tc.Function.Arguments["query"].(string); ok {
				target = strings.TrimSpace(q)
			}
			meta[tc.ID] = [2]string{tc.Function.Name, target}
		}
	}
	return meta
}

// pruneAndCompactAgentConvo applies Freebuff-inspired multi-pass context management:
//   - Pass 1: Deduplicate stale read_file / list_dir outputs superseded by later reads or edits to the same path.
//   - Pass 2: Head+tail trim old tool outputs when over soft budget (65% of numCtx), preserving trailing errors.
//   - Pass 3: Fold oldest middle turns into a structured digest if still over hard budget (78% of numCtx).
func pruneAndCompactAgentConvo(convo []agentMessage, numCtx int) ([]agentMessage, compactStats) {
	var stats compactStats
	if len(convo) <= 2 {
		return convo, stats
	}
	if numCtx <= 0 {
		numCtx = 8192
	}
	softBudget := int(float64(numCtx) * 4.0 * 0.65)
	if softBudget < 4000 {
		softBudget = 4000
	}
	hardBudget := int(float64(numCtx) * 4.0 * 0.78)
	if hardBudget < 5200 {
		hardBudget = 5200
	}

	out := make([]agentMessage, len(convo))
	copy(out, convo)

	beforeTotal := convoCharLen(out)
	meta := buildToolCallMeta(out)
	recentStart := len(out) - 4
	if recentStart < 2 {
		recentStart = 2
	}

	// Pass 1: Find the latest index where each path is read or mutated.
	latestTouch := make(map[string]int)
	for i, m := range out {
		if m.Role != "tool" || m.ToolCallID == "" {
			continue
		}
		info, ok := meta[m.ToolCallID]
		if !ok || info[1] == "" {
			continue
		}
		switch info[0] {
		case "read_file", "list_dir", "edit_file", "write_file", "multi_edit":
			latestTouch[info[1]] = i
		}
	}
	for i := 1; i < recentStart; i++ {
		if out[i].Role != "tool" || len(out[i].Content) <= 240 || out[i].ToolCallID == "" {
			continue
		}
		info, ok := meta[out[i].ToolCallID]
		if !ok || info[1] == "" {
			continue
		}
		if (info[0] == "read_file" || info[0] == "list_dir") && latestTouch[info[1]] > i {
			origLen := len(out[i].Content)
			stub := fmt.Sprintf("[pruned %d chars: %s on %s was superseded by a later step]", origLen, info[0], info[1])
			out[i].Content = stub
			stats.DeduplicatedReads++
			stats.SavedChars += origLen - len(stub)
		}
	}

	// Pass 2: Head+tail trim older tool results if over softBudget, preserving symbol outlines for reads.
	totalChars := convoCharLen(out)
	if totalChars > softBudget {
		for i := 1; i < recentStart && totalChars > softBudget; i++ {
			if out[i].Role != "tool" || len(out[i].Content) <= 700 {
				continue
			}
			origLen := len(out[i].Content)
			trimmed := headTailTrim(out[i].Content, 340, 260)
			if info, ok := meta[out[i].ToolCallID]; ok && (info[0] == "read_file" || info[0] == "read_files") {
				if outline := extractOutlineStub(out[i].Content, 12); outline != "" {
					trimmed = fmt.Sprintf("[pruned %s (%d chars) — %s]\n%s", info[1], origLen, outline, headTailTrim(out[i].Content, 200, 140))
				}
			}
			if len(trimmed) < origLen {
				out[i].Content = trimmed
				totalChars -= origLen - len(trimmed)
				stats.TrimmedTools++
				stats.SavedChars += origLen - len(trimmed)
			}
		}
	}

	// Pass 3: If still over hardBudget, fold oldest middle turns into a concise digest.
	if totalChars > hardBudget && len(out) > 8 {
		keepHead := 2 // system + initial user goal
		if out[0].Role != "system" {
			keepHead = 1
		}
		keepTailStart := len(out) - 6
		// Never start the kept tail on an orphan "tool" message; back up to its assistant tool_calls turn.
		for keepTailStart > keepHead && out[keepTailStart].Role == "tool" {
			keepTailStart--
		}
		if keepTailStart-keepHead >= 2 {
			middle := out[keepHead:keepTailStart]
			var summaryLines []string
			modifiedFiles := make(map[string]bool)
			inspectedFiles := make(map[string]bool)
			toolCounts := make(map[string]int)
			var userNotes []string
			lastError := ""
			for _, m := range middle {
				switch m.Role {
				case "user":
					note := strings.TrimSpace(m.Content)
					if note != "" {
						if len(note) > 220 {
							note = note[:220] + "..."
						}
						userNotes = append(userNotes, note)
					}
				case "tool":
					if isToolFailure(m.Content) {
						errLine := strings.TrimSpace(m.Content)
						if len(errLine) > 240 {
							errLine = errLine[:240] + "..."
						}
						lastError = errLine
					}
				case "assistant":
					for _, tc := range m.ToolCalls {
						toolCounts[tc.Function.Name]++
						if p, ok := tc.Function.Arguments["path"].(string); ok && strings.TrimSpace(p) != "" {
							clean := strings.TrimSpace(p)
							switch tc.Function.Name {
							case "edit_file", "write_file", "multi_edit":
								modifiedFiles[clean] = true
							default:
								inspectedFiles[clean] = true
							}
						}
					}
				}
			}
			if len(userNotes) > 0 {
				if len(userNotes) > 4 {
					userNotes = userNotes[len(userNotes)-4:]
				}
				summaryLines = append(summaryLines, "Earlier user instructions: "+strings.Join(userNotes, " | "))
			}
			if len(toolCounts) > 0 {
				parts := make([]string, 0, len(toolCounts))
				for name, count := range toolCounts {
					parts = append(parts, fmt.Sprintf("%s x%d", name, count))
				}
				summaryLines = append(summaryLines, "Tools run: "+strings.Join(parts, ", "))
			}
			if len(modifiedFiles) > 0 {
				files := make([]string, 0, len(modifiedFiles))
				for f := range modifiedFiles {
					files = append(files, f)
				}
				if len(files) > 12 {
					files = append(files[:12], fmt.Sprintf("... (+%d more)", len(files)-12))
				}
				summaryLines = append(summaryLines, "Files modified: "+strings.Join(files, ", "))
			}
			if len(inspectedFiles) > 0 {
				files := make([]string, 0, len(inspectedFiles))
				for f := range inspectedFiles {
					if !modifiedFiles[f] {
						files = append(files, f)
					}
				}
				if len(files) > 10 {
					files = append(files[:10], fmt.Sprintf("... (+%d more)", len(files)-10))
				}
				if len(files) > 0 {
					summaryLines = append(summaryLines, "Files inspected: "+strings.Join(files, ", "))
				}
			}
			if lastError != "" {
				summaryLines = append(summaryLines, "Latest error seen: "+lastError)
			}
			digest := fmt.Sprintf("[Auto-compacted %d earlier agent messages to stay within context window]", len(middle))
			if len(summaryLines) > 0 {
				digest += "\n" + strings.Join(summaryLines, "\n")
			}

			compacted := make([]agentMessage, 0, keepHead+1+(len(out)-keepTailStart))
			compacted = append(compacted, out[:keepHead]...)
			compacted = append(compacted, agentMessage{Role: "system", Content: digest})
			compacted = append(compacted, out[keepTailStart:]...)
			stats.CompactedMessages = len(middle)
			out = compacted
		}
	}

	afterTotal := convoCharLen(out)
	if beforeTotal > afterTotal {
		stats.SavedChars = beforeTotal - afterTotal
	}
	return out, stats
}

// executeToolBatches runs consecutive parallel-safe (read-only) tool calls concurrently
// while preserving strict sequential execution for mutating or approval-gated calls.
func executeToolBatches(
	ctx context.Context,
	calls []ollamaToolReq,
	isParallelSafe func(ollamaToolReq) bool,
	exec func(ollamaToolReq) agentMessage,
) ([]agentMessage, bool) {
	results := make([]agentMessage, 0, len(calls))
	i := 0
	for i < len(calls) {
		if ctx.Err() != nil {
			return results, false
		}
		if !isParallelSafe(calls[i]) {
			results = append(results, exec(calls[i]))
			i++
			continue
		}
		// Collect a contiguous run of parallel-safe calls.
		j := i + 1
		for j < len(calls) && isParallelSafe(calls[j]) {
			j++
		}
		batchLen := j - i
		if batchLen == 1 {
			results = append(results, exec(calls[i]))
		} else {
			batchResults := make([]agentMessage, batchLen)
			var wg sync.WaitGroup
			for k := 0; k < batchLen; k++ {
				wg.Add(1)
				go func(idx int, call ollamaToolReq) {
					defer wg.Done()
					batchResults[idx] = exec(call)
				}(k, calls[i+k])
			}
			wg.Wait()
			if ctx.Err() != nil {
				return results, false
			}
			results = append(results, batchResults...)
		}
		i = j
	}
	return results, true
}
