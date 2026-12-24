package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverAndLoadAgentSkillsWorkspaceOverrideAndBuiltins(t *testing.T) {
	ws := t.TempDir()
	skillsDir := filepath.Join(ws, ".crypton", "skills")
	if err := os.MkdirAll(skillsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	customSkill := "---\nname: api-auth-check\ndescription: Verify JWT and RBAC boundaries\n---\n# Steps\n1. Inspect middleware.\n"
	if err := os.WriteFile(filepath.Join(skillsDir, "api-auth-check.md"), []byte(customSkill), 0o600); err != nil {
		t.Fatal(err)
	}

	hint := skillCatalogHint(ws)
	for _, want := range []string{"api-auth-check (workspace)", "owasp-code-review (builtin)", "patch-and-verify (builtin)"} {
		if !strings.Contains(hint, want) {
			t.Fatalf("expected %q in skill catalog hint:\n%s", want, hint)
		}
	}

	body, summary := loadAgentSkill(ws, "api-auth-check")
	if summary != "Loaded api-auth-check" || !strings.Contains(body, "1. Inspect middleware.") {
		t.Fatalf("unexpected custom skill load (%q):\n%s", summary, body)
	}

	builtBody, builtSum := loadAgentSkill(ws, "owasp-code-review")
	if builtSum != "Loaded owasp-code-review" || !strings.Contains(builtBody, "CWE-284") {
		t.Fatalf("unexpected builtin skill load (%q):\n%s", builtSum, builtBody)
	}

	errBody, _ := loadAgentSkill(ws, "../etc/passwd")
	if !strings.HasPrefix(errBody, "Error:") {
		t.Fatalf("expected traversal skill name rejected, got: %q", errBody)
	}
}
