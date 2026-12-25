package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
)

type mcpRPCRequest struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      any            `json:"id,omitempty"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params,omitempty"`
}

func mcpToolCatalog() []map[string]any {
	return []map[string]any{
		{
			"name":        "crypton_recommend_topology",
			"description": "Recommend the best Crypton multi-model topology or composite chain for a given task prompt.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"prompt":        map[string]any{"type": "string"},
					"workspacePath": map[string]any{"type": "string"},
					"workerCount":   map[string]any{"type": "integer"},
				},
				"required": []string{"prompt"},
			},
		},
		{
			"name":        "crypton_list_swarm_runs",
			"description": "List recent Crypton orchestrator/swarm runs with status, consensus scores, and winners.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspace": map[string]any{"type": "string"},
					"limit":     map[string]any{"type": "integer"},
				},
			},
		},
		{
			"name":        "crypton_steer_swarm",
			"description": "Inject a live steering directive into a running Crypton swarm without cancelling it.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"runId":   map[string]any{"type": "string"},
					"message": map[string]any{"type": "string"},
				},
				"required": []string{"runId", "message"},
			},
		},
		{
			"name":        "crypton_leaderboard",
			"description": "Get Crypton's empirical multi-model leaderboard ranked by win rate, council scores, and reliability.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspace": map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "crypton_explore_github_repo",
			"description": "Shallow-clone a public GitHub/GitLab HTTPS repo into an isolated temp folder to answer questions about it.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"repoUrl":  map[string]any{"type": "string"},
					"question": map[string]any{"type": "string"},
				},
				"required": []string{"repoUrl", "question"},
			},
		},
		{
			"name":        "crypton_list_schedules",
			"description": "List recurring autonomous agent tasks scheduled inside Crypton.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name":        "crypton_schedule_task",
			"description": "Create a recurring autonomous agent or swarm task in Crypton.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":          map[string]any{"type": "string"},
					"prompt":        map[string]any{"type": "string"},
					"mode":          map[string]any{"type": "string"},
					"everyMinutes":  map[string]any{"type": "integer"},
					"workspacePath": map[string]any{"type": "string"},
				},
				"required": []string{"name", "prompt", "everyMinutes"},
			},
		},
		{
			"name":        "crypton_workspace_memory",
			"description": "Read persisted facts from a Crypton workspace memory store.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspace": map[string]any{"type": "string"},
				},
				"required": []string{"workspace"},
			},
		},
		{
			"name":        "crypton_list_reflexion_lessons",
			"description": "List verified Reflexion lessons learned from prior recovery loops in this workspace.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspace": map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "crypton_export_trajectories",
			"description": "Export redacted DPO/SFT training trajectories captured from verified swarm runs.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspace": map[string]any{"type": "string"},
					"format":    map[string]any{"type": "string", "description": "dpo, sft, or jsonl"},
				},
			},
		},
	}
}

func (s *Server) handleNativeMCPConfig(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	p := strings.TrimSpace(os.Getenv("PORT"))
	if p == "" {
		p = "3005"
	}
	endpoint := "http://127.0.0.1:" + p + "/api/mcp"
	sendJSON(w, http.StatusOK, map[string]any{
		"name":     "crypton",
		"url":      endpoint,
		"protocol": "streamable-http-jsonrpc-2.0",
		"config": map[string]any{
			"mcpServers": map[string]any{
				"crypton": map[string]any{
					"url": endpoint,
				},
			},
		},
	})
}

func (s *Server) handleNativeMCP(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req mcpRPCRequest
	if err := readJSONBody(r, &req); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]any{
			"jsonrpc": "2.0",
			"id":      nil,
			"error":   map[string]any{"code": -32700, "message": "Parse error"},
		})
		return
	}

	reply := func(result any) {
		sendJSON(w, http.StatusOK, map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  result,
		})
	}
	fail := func(code int, msg string) {
		sendJSON(w, http.StatusOK, map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"error":   map[string]any{"code": code, "message": msg},
		})
	}
	strArg := func(args map[string]any, key string) string {
		if v, ok := args[key].(string); ok {
			return strings.TrimSpace(v)
		}
		return ""
	}
	intArg := func(args map[string]any, key string, def int) int {
		if v, ok := args[key].(float64); ok {
			return int(v)
		}
		return def
	}

	switch req.Method {
	case "initialize":
		reply(map[string]any{
			"protocolVersion": "2024-11-05",
			"serverInfo":      map[string]string{"name": "crypton-native-mcp", "version": "1.0.0"},
			"capabilities":    map[string]any{"tools": map[string]bool{"listChanged": false}},
		})
	case "notifications/initialized":
		w.WriteHeader(http.StatusNoContent)
	case "tools/list":
		reply(map[string]any{"tools": mcpToolCatalog()})
	case "tools/call":
		name, _ := req.Params["name"].(string)
		args, _ := req.Params["arguments"].(map[string]any)
		var out any
		var toolErr error
		switch name {
		case "crypton_recommend_topology":
			p := strArg(args, "prompt")
			ws := strArg(args, "workspacePath")
			wc := intArg(args, "workerCount", 2)
			out = chooseOptimalTopology(p, wc, isGitRepoWorkspace(r.Context(), ws))
		case "crypton_list_swarm_runs":
			out = map[string]any{"runs": defaultOrchestrator.list(strArg(args, "workspace"), intArg(args, "limit", 15))}
		case "crypton_steer_swarm":
			msg, ok := defaultOrchestrator.pushSteer(strArg(args, "runId"), strArg(args, "message"))
			if !ok {
				toolErr = fmt.Errorf("run not found")
			} else {
				out = map[string]any{"ok": true, "message": msg}
			}
		case "crypton_leaderboard":
			out = map[string]any{"rows": defaultLeaderboard.ranked(strArg(args, "workspace"))}
		case "crypton_explore_github_repo":
			out, toolErr = exploreGitHubRepo(r.Context(), strArg(args, "repoUrl"), strArg(args, "question"))
		case "crypton_list_schedules":
			out = map[string]any{"schedules": defaultScheduler.list()}
		case "crypton_schedule_task":
			saved := defaultScheduler.upsert(scheduledAgentTask{
				Name:          strArg(args, "name"),
				Prompt:        strArg(args, "prompt"),
				Mode:          strArg(args, "mode"),
				EveryMinutes:  intArg(args, "everyMinutes", 60),
				WorkspacePath: strArg(args, "workspacePath"),
				Enabled:       true,
			})
			out = map[string]any{"ok": true, "schedule": saved}
		case "crypton_workspace_memory":
			facts := loadWorkspaceMemoryFacts(strArg(args, "workspace"))
			out = map[string]any{"facts": facts}
		case "crypton_list_reflexion_lessons":
			out = map[string]any{"lessons": defaultReflexionStore.list(strArg(args, "workspace"))}
		case "crypton_export_trajectories":
			ws := strArg(args, "workspace")
			format := strings.ToLower(strArg(args, "format"))
			if format == "" {
				format = "dpo"
			}
			var data string
			switch format {
			case "sft":
				data = defaultTrajectoryStore.exportSFT(ws)
			case "jsonl":
				data = defaultTrajectoryStore.exportRawJSONL(ws)
			default:
				data = defaultTrajectoryStore.exportDPO(ws)
			}
			out = map[string]any{"format": format, "jsonl": data}
		default:
			fail(-32601, "Unknown MCP tool: "+name)
			return
		}
		if toolErr != nil {
			reply(map[string]any{
				"isError": true,
				"content": []map[string]string{{"type": "text", "text": toolErr.Error()}},
			})
			return
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		reply(map[string]any{
			"content": []map[string]string{{"type": "text", "text": string(b)}},
		})
	default:
		fail(-32601, "Method not found: "+req.Method)
	}
}
