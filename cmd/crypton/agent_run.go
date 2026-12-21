package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

func needsApproval(name string) bool {
	return name == "edit_file" || name == "write_file" || name == "run_command"
}

func toolsForProject(hasProject, plan bool) ([]map[string]any, map[string]bool) {
	tools := append([]map[string]any{}, cryptonAgentTools...)
	if hasProject {
		for _, t := range workspaceAgentTools {
			name := t["function"].(map[string]any)["name"].(string)
			if !plan || !needsApproval(name) {
				tools = append(tools, t)
			}
		}
	}
	allowed := make(map[string]bool, len(tools))
	for _, t := range tools {
		allowed[t["function"].(map[string]any)["name"].(string)] = true
	}
	return tools, allowed
}

type agentRun struct {
	index        projectIndex
	mcp          string
	external     map[string]string
	edits        *editHistory
	root         string
	allowed      map[string]bool
	approvalMode string
	turnID       string
	checkpointed *bool
	emitMu       *sync.Mutex
	writer       http.ResponseWriter
	flusher      http.Flusher
}

func (a agentRun) emit(event map[string]any) {
	if a.emitMu != nil {
		a.emitMu.Lock()
		defer a.emitMu.Unlock()
	}
	emitSSE(a.writer, a.flusher, event)
}

func (a agentRun) call(ctx context.Context, tc ollamaToolReq) agentMessage {
	name, args := tc.Function.Name, tc.Function.Arguments
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return agentMessage{Role: "tool", ToolCallID: tc.ID, Content: "Unable to create request ID"}
	}
	id := fmt.Sprintf("%x", nonce)
	target, _ := args["path"].(string)
	if name == "run_command" {
		target, _ = args["command"].(string)
	}
	canUndo := false
	finish := func(text, summary string, failed, rejected bool, sources []WebSource) agentMessage {
		output := text
		if len(output) > 12500 {
			output = output[:12500] + "\n... [truncated]"
		}
		a.emit(map[string]any{"agent_event": "tool_result", "canUndo": canUndo, "id": id, "tool": name, "target": target, "summary": summary, "output": output, "failed": failed, "rejected": rejected, "sources": sources})
		return agentMessage{Role: "tool", ToolCallID: tc.ID, Content: text}
	}
	start := func(label string) {
		a.emit(map[string]any{"agent_event": "tool_call", "id": id, "tool": name, "target": target, "args": label})
	}
	fail := func(err error) agentMessage {
		start(target)
		return finish("Error: "+err.Error(), "Blocked", true, false, nil)
	}
	if !a.allowed[name] {
		return fail(fmt.Errorf("%s is unavailable in this mode. Do not retry", name))
	}
	if name == "find_symbol" {
		q, _ := args["query"].(string)
		start(q)
		matches := a.index.relevant(q, 30)
		if matches == "" {
			matches = "No matching declarations. Try search_files."
		}
		return finish(matches, "Index searched", false, false, nil)
	}
	external := a.external[name]
	if !needsApproval(name) && external == "" {
		encoded, _ := json.Marshal(args)
		start(string(encoded))
		text, summary, sources := executeAgentTool(ctx, a.root, name, args)
		return finish(text, summary, strings.HasPrefix(text, "Error:"), false, sources)
	}
	var proposal *fileProposal
	preview := target
	if external != "" {
		target = external + " @ " + a.mcp
		data, _ := json.MarshalIndent(args, "", "  ")
		preview = target + "\n" + string(data)
		if len(preview) > 65536 {
			return fail(fmt.Errorf("MCP arguments too large to review"))
		}
	} else if name != "run_command" {
		var err error
		proposal, err = proposeFile(a.root, name, args)
		if err != nil {
			return fail(err)
		}
		preview, err = proposal.preview()
		if err != nil {
			return fail(err)
		}
	} else if strings.TrimSpace(target) == "" {
		return fail(fmt.Errorf("empty command"))
	}
	autoApproved := a.approvalMode == "full" ||
		(a.approvalMode == "auto_edits" && (name == "edit_file" || name == "write_file"))
	if !autoApproved {
		ch := make(chan bool, 1)
		pendingApprovals.Store(id, ch)
		defer pendingApprovals.Delete(id)
		a.emit(map[string]any{"agent_event": "approval_request", "id": id, "tool": name, "target": target, "workspace": a.root, "args": target, "preview": preview})
		timer := time.NewTimer(5 * time.Minute)
		defer timer.Stop()
		select {
		case approved := <-ch:
			if !approved {
				return finish("Rejected by user. Do not retry unless asked.", "Rejected", false, true, nil)
			}
		case <-ctx.Done():
			return agentMessage{Role: "tool", ToolCallID: tc.ID, Content: "Cancelled"}
		case <-timer.C:
			return finish("Approval expired. Do not retry unless asked.", "Expired", false, true, nil)
		}
	}
	a.emit(map[string]any{"agent_event": "tool_approved", "id": id, "tool": name})
	if external == "" && a.root != "" && a.checkpointed != nil && a.turnID != "" {
		a.emitMu.Lock()
		alreadyCP := *a.checkpointed
		if !alreadyCP {
			*a.checkpointed = true
		}
		a.emitMu.Unlock()
		if !alreadyCP {
			if cpID, cpErr := captureGitCheckpoint(ctx, a.root, a.turnID); cpErr == nil && cpID != "" {
				a.emit(map[string]any{"agent_event": "checkpoint", "id": cpID, "workspace": a.root})
			}
		}
	}
	if external != "" {
		text, err := callMCP(ctx, a.mcp, external, args)
		if err != nil {
			return finish(err.Error(), "MCP failed", true, false, nil)
		}
		return finish(text, "MCP completed", false, false, nil)
	}
	if proposal != nil {
		if err := proposal.commit(ctx); err != nil {
			return finish("Error: "+err.Error(), "Not applied", true, false, nil)
		}
		if proposal.exists && a.edits != nil {
			a.edits.remember(id, *proposal)
			canUndo = true
		}
		return finish(fmt.Sprintf("Applied %s to %s (%d bytes).", name, target, len(proposal.after)), "Applied", false, false, nil)
	}
	text, summary := runLiveCommand(ctx, a.root, target, func(chunk string) {
		a.emit(map[string]any{"agent_event": "tool_output", "id": id, "tool": name, "output": chunk})
	})
	return finish(text, summary, summary != "Exit 0", false, nil)
}
