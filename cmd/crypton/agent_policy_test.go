package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestEngagementPolicyEnforcesPathsNetworkReadOnlyAndCommands(t *testing.T) {
	pol := EngagementPolicy{
		Enabled:                true,
		Name:                   "JuiceShop Lab Audit",
		AllowNetwork:           false,
		AllowedPaths:           []string{"src/**", "routes/**"},
		DeniedPaths:            []string{"**/.env*", "**/*.pem"},
		AllowedCommandPrefixes: []string{"go test", "npm test"},
		DeniedCommandPatterns:  []string{"rm -rf", "curl "},
	}

	if ok, _ := pol.evaluateTool("read_file", map[string]any{"path": "src/auth.ts"}); !ok {
		t.Fatal("expected allowed path src/auth.ts to pass")
	}
	if ok, reason := pol.evaluateTool("read_file", map[string]any{"path": "src/.env.local"}); ok || !strings.Contains(reason, "denied") {
		t.Fatalf("expected denied secret file blocked, got ok=%v reason=%q", ok, reason)
	}
	if ok, reason := pol.evaluateTool("read_file", map[string]any{"path": "config/prod.yaml"}); ok || !strings.Contains(reason, "outside allowed") {
		t.Fatalf("expected out-of-scope path blocked, got ok=%v reason=%q", ok, reason)
	}
	if ok, reason := pol.evaluateTool("web_search", map[string]any{"query": "test"}); ok || !strings.Contains(reason, "network") {
		t.Fatalf("expected network tool blocked when AllowNetwork=false, got ok=%v reason=%q", ok, reason)
	}
	if ok, _ := pol.evaluateTool("run_command", map[string]any{"command": "go test ./..."}); !ok {
		t.Fatal("expected allowlisted command prefix to pass")
	}
	if ok, reason := pol.evaluateTool("run_command", map[string]any{"command": "go test ./... && rm -rf /"}); ok || !strings.Contains(reason, "denied policy pattern") {
		t.Fatalf("expected denied command pattern blocked, got ok=%v reason=%q", ok, reason)
	}
	if ok, reason := pol.evaluateTool("run_command", map[string]any{"command": "python script.py"}); ok || !strings.Contains(reason, "allowedCommandPrefixes") {
		t.Fatalf("expected non-allowlisted command blocked, got ok=%v reason=%q", ok, reason)
	}

	ro := pol
	ro.ReadOnly = true
	if ok, reason := ro.evaluateTool("edit_file", map[string]any{"path": "src/auth.ts"}); ok || !strings.Contains(reason, "read-only") {
		t.Fatalf("expected read-only policy to block edit_file, got ok=%v reason=%q", ok, reason)
	}
}

func TestWorkspacePolicySaveLoadAndAuditStorePersistence(t *testing.T) {
	ws := t.TempDir()
	pol := EngagementPolicy{
		Enabled:      true,
		Name:         "TFM Lab",
		AllowNetwork: false,
		DeniedPaths:  []string{"**/.env*"},
	}
	if err := saveWorkspacePolicy(ws, pol); err != nil {
		t.Fatalf("saveWorkspacePolicy failed: %v", err)
	}
	loaded := loadWorkspacePolicy(ws)
	if !loaded.Enabled || loaded.Name != "TFM Lab" || len(loaded.DeniedPaths) != 1 {
		t.Fatalf("unexpected reloaded policy: %+v", loaded)
	}

	auditPath := filepath.Join(t.TempDir(), "audit.json")
	store := newPolicyAuditStore(auditPath)
	store.record(auditLogEntry{TurnID: "t1", Workspace: ws, Tool: "read_file", Target: ".env", Decision: "blocked", Reason: "denied"})
	store.record(auditLogEntry{TurnID: "t1", Workspace: ws, Tool: "read_file", Target: "main.go", Decision: "allowed"})

	reloaded := newPolicyAuditStore(auditPath)
	items := reloaded.list(ws, 10)
	if len(items) != 2 || items[0].Target != "main.go" || items[1].Decision != "blocked" {
		t.Fatalf("unexpected persisted audit entries: %+v", items)
	}
}
