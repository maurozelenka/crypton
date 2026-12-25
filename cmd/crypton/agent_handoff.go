package main

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

type handoffRequest struct {
	FromProvider string         `json:"fromProvider"`
	ToProvider   string         `json:"toProvider"`
	ToModel      string         `json:"toModel"`
	TargetNumCtx int            `json:"targetNumCtx"`
	Workspace    string         `json:"workspace"`
	ThreadID     string         `json:"threadId"`
	Messages     []agentMessage `json:"messages"`
}

type handoffPackage struct {
	FromProvider      string         `json:"fromProvider"`
	ToProvider        string         `json:"toProvider"`
	ToModel           string         `json:"toModel"`
	FoldedToolTurns   int            `json:"foldedToolTurns"`
	NormalizedIDs     int            `json:"normalizedIds"`
	EstimatedTokens   int            `json:"estimatedTokens"`
	FitsTargetContext bool           `json:"fitsTargetContext"`
	ContextDigest     string         `json:"contextDigest,omitempty"`
	Messages          []agentMessage `json:"messages"`
}

// buildCleanModelHandoff converts an active conversation across incompatible
// providers (e.g. cloud CLI <-> local open model) without orphaned tool_call IDs.
func buildCleanModelHandoff(req handoffRequest) handoffPackage {
	if req.TargetNumCtx < 2048 {
		req.TargetNumCtx = 8192
	}
	fromCLI := isCLIProvider(req.FromProvider)
	toCLI := isCLIProvider(req.ToProvider)
	incompatibleTools := fromCLI != toCLI || strings.ToLower(req.FromProvider) != strings.ToLower(req.ToProvider)

	out := make([]agentMessage, 0, len(req.Messages)+2)
	idMap := map[string]string{}
	seq := 0
	folded := 0

	var digestParts []string
	if mem := renderWorkspaceMemoryPromptDigest(req.Workspace); mem != "" {
		digestParts = append(digestParts, mem)
	}
	if td := defaultTodoStore.digest(req.ThreadID, req.Workspace); td != "" {
		digestParts = append(digestParts, td)
	}
	if rf := renderReflexionLessonsPromptDigest(req.Workspace, ""); rf != "" {
		digestParts = append(digestParts, rf)
	}
	ctxDigest := strings.Join(digestParts, "\n\n")
	if ctxDigest != "" {
		out = append(out, agentMessage{Role: "system", Content: ctxDigest})
	}

	for _, m := range req.Messages {
		clean := stripThinkingBlocks(m.Content)
		if incompatibleTools && (m.Role == "tool" || len(m.ToolCalls) > 0) {
			if len(m.ToolCalls) > 0 {
				var names []string
				for _, tc := range m.ToolCalls {
					names = append(names, tc.Function.Name)
				}
				summary := fmt.Sprintf("[Prior tool call(s): %s]", strings.Join(names, ", "))
				if clean != "" {
					summary = clean + "\n" + summary
				}
				out = append(out, agentMessage{Role: "assistant", Content: summary})
				folded++
			} else if m.Role == "tool" {
				out = append(out, agentMessage{
					Role:    "user",
					Content: "[Prior tool result]\n" + headTailTrim(clean, 400, 200),
				})
				folded++
			}
			continue
		}

		msg := agentMessage{
			Role:    m.Role,
			Content: clean,
			Images:  m.Images,
		}
		if len(m.ToolCalls) > 0 {
			newTCs := make([]ollamaToolReq, len(m.ToolCalls))
			for i, tc := range m.ToolCalls {
				newID := fmt.Sprintf("call_h_%d", seq)
				seq++
				if tc.ID != "" {
					idMap[tc.ID] = newID
				}
				tc.ID = newID
				newTCs[i] = tc
			}
			msg.ToolCalls = newTCs
		}
		if m.ToolCallID != "" {
			if mapped, ok := idMap[m.ToolCallID]; ok {
				msg.ToolCallID = mapped
			} else {
				// Orphaned tool result without matching call -> fold safely as user context
				out = append(out, agentMessage{Role: "user", Content: "[Prior tool output]\n" + headTailTrim(clean, 400, 200)})
				folded++
				continue
			}
		}
		out = append(out, msg)
	}

	chars := 0
	for _, m := range out {
		chars += len(m.Content) + 16
	}
	estTok := estimateTokensFromChars(chars)
	if estTok > int(float64(req.TargetNumCtx)*0.85) {
		out, _ = pruneAndCompactCacheAware(out, req.TargetNumCtx, ctxDigest, time.Time{}, 0)
		chars = 0
		for _, m := range out {
			chars += len(m.Content) + 16
		}
		estTok = estimateTokensFromChars(chars)
	}

	return handoffPackage{
		FromProvider:      req.FromProvider,
		ToProvider:        req.ToProvider,
		ToModel:           req.ToModel,
		FoldedToolTurns:   folded,
		NormalizedIDs:     seq,
		EstimatedTokens:   estTok,
		FitsTargetContext: estTok <= int(float64(req.TargetNumCtx)*0.9),
		ContextDigest:     ctxDigest,
		Messages:          out,
	}
}

func (s *Server) handleAgentHandoff(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req handoffRequest
	if err := readJSONBody(r, &req); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	sendJSON(w, http.StatusOK, buildCleanModelHandoff(req))
}
