package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCyberDomainsSpecializationsAndSkillsIntegrity(t *testing.T) {
	domains := discoverCyberDomains("")
	if len(domains) != 6 {
		t.Fatalf("expected 6 cybersecurity domains, got %d", len(domains))
	}
	wantDomains := []string{"code", "red", "blue", "purple", "cti", "grc"}
	totalSpecs := 0
	for i, want := range wantDomains {
		if domains[i].ID != want {
			t.Fatalf("domain[%d] = %q, want %q", i, domains[i].ID, want)
		}
		if len(domains[i].Specializations) < 2 {
			t.Fatalf("domain %q should have at least 2 specializations, got %d", want, len(domains[i].Specializations))
		}
		for _, spec := range domains[i].Specializations {
			totalSpecs++
			if spec.Label == "" || spec.FrameworkRef == "" {
				t.Fatalf("specialization %s/%s missing label or frameworkRef", want, spec.ID)
			}
			if len(spec.Shortcuts) != 4 {
				t.Fatalf("specialization %s/%s expected 4 shortcuts, got %d", want, spec.ID, len(spec.Shortcuts))
			}
			for _, sk := range spec.DefaultSkills {
				body, sum := loadAgentSkill("", sk)
				if strings.HasPrefix(body, "Error:") {
					t.Fatalf("specialization %s/%s references missing skill %q: %s (%s)", want, spec.ID, sk, body, sum)
				}
			}
		}
	}
	if totalSpecs != 19 {
		t.Fatalf("expected 19 built-in specializations, got %d", totalSpecs)
	}
}

func TestResolveAgentProfileAndCustomWorkspaceRoles(t *testing.T) {
	red := resolveAgentProfile("RED")
	if red.ID != "red" || !strings.Contains(red.SystemGuidance, "OWASP Top 10") {
		t.Fatalf("unexpected red profile: %+v", red)
	}
	blue := resolveAgentProfile("blue")
	if blue.ID != "blue" || !strings.Contains(blue.SystemGuidance, "list_findings") {
		t.Fatalf("unexpected blue profile: %+v", blue)
	}
	fallback := resolveAgentProfile("unknown")
	if fallback.ID != "code" {
		t.Fatalf("expected unknown profile to fall back to code, got %q", fallback.ID)
	}

	ws := t.TempDir()
	roleDir := filepath.Join(ws, ".crypton", "roles")
	if err := os.MkdirAll(roleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	customRole := `{
		"id": "soc-custom",
		"domain": "blue",
		"label": "Custom SOC Analyst",
		"shortDesc": "Custom workspace SOC role",
		"frameworkRef": "Custom SOC",
		"readOnly": true,
		"defaultTemp": 0.2,
		"workflowPrompt": "Analyze custom telemetry."
	}`
	if err := os.WriteFile(filepath.Join(roleDir, "soc-custom.json"), []byte(customRole), 0o600); err != nil {
		t.Fatal(err)
	}

	dom, spec := resolveDomainAndSpecialization(ws, "blue", "soc-custom")
	if dom.ID != "blue" || spec.ID != "soc-custom" || spec.Source != "workspace" || !spec.ReadOnly {
		t.Fatalf("custom workspace role failed to resolve: dom=%+v spec=%+v", dom, spec)
	}

	srv := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/agent/profiles?workspace="+ws, nil)
	rec := httptest.NewRecorder()
	srv.handleAgentProfiles(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var payload struct {
		Profiles []agentProfileSpec `json:"profiles"`
		Domains  []agentDomainSpec  `json:"domains"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if len(payload.Profiles) != 6 || len(payload.Domains) != 6 {
		t.Fatalf("expected 6 profiles and 6 domains, got %d / %d", len(payload.Profiles), len(payload.Domains))
	}
	foundCustom := false
	for _, d := range payload.Domains {
		if d.ID == "blue" {
			for _, sp := range d.Specializations {
				if sp.ID == "soc-custom" {
					foundCustom = true
				}
			}
		}
	}
	if !foundCustom {
		t.Fatalf("expected custom workspace role in /api/agent/profiles response")
	}
}

func TestRoleReadOnlyEnforcementAndUIAndFindingsTools(t *testing.T) {
	// Verify read-only audit roles strip mutating tools while keeping inspection/UI/findings tools.
	_, redSpec := resolveDomainAndSpecialization("", "red", "appsec-web-api")
	if !redSpec.ReadOnly {
		t.Fatalf("expected red/appsec-web-api to be readOnly")
	}
	_, redAllowed := toolsForProject(true, redSpec.ReadOnly)
	for _, blocked := range []string{"edit_file", "write_file", "multi_edit", "patch_files", "run_command"} {
		if redAllowed[blocked] {
			t.Fatalf("read-only red role must NOT expose mutating tool %q", blocked)
		}
	}
	for _, kept := range []string{"read_file", "list_findings", "record_finding", "open_code", "open_web"} {
		if !redAllowed[kept] {
			t.Fatalf("read-only red role should expose %q", kept)
		}
	}

	_, bluePatch := resolveDomainAndSpecialization("", "blue", "patch-remediation")
	if bluePatch.ReadOnly || !bluePatch.AutoVerify {
		t.Fatalf("expected blue/patch-remediation to be writable + autoVerify, got %+v", bluePatch)
	}
	_, blueAllowed := toolsForProject(true, bluePatch.ReadOnly)
	if !blueAllowed["edit_file"] || !blueAllowed["run_command"] || !blueAllowed["list_findings"] {
		t.Fatalf("expected blue/patch-remediation to allow edit_file, run_command, and list_findings")
	}

	// Prepare isolated temp workspace + findings store.
	ws := t.TempDir()
	sampleFile := filepath.Join(ws, "main.go")
	if err := os.WriteFile(sampleFile, []byte("package main\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	origFindings := defaultFindings
	defaultFindings = newFindingsStore(filepath.Join(ws, "findings.json"))
	defer func() { defaultFindings = origFindings }()

	rec := httptest.NewRecorder()
	run := agentRun{
		root:    ws,
		allowed: redAllowed,
		writer:  rec,
	}

	// 1. record_finding + list_findings roundtrip.
	addMsg := run.call(context.Background(), ollamaToolReq{
		ID: "c1",
		Function: struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}{
			Name: "record_finding",
			Arguments: map[string]any{
				"title":    "Unchecked redirect",
				"severity": "high",
				"cwe":      "CWE-601",
				"file":     "main.go",
				"lines":    "2",
			},
		},
	})
	if strings.HasPrefix(addMsg.Content, "Error:") {
		t.Fatalf("record_finding failed: %s", addMsg.Content)
	}

	listMsg := run.call(context.Background(), ollamaToolReq{
		ID: "c2",
		Function: struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}{
			Name:      "list_findings",
			Arguments: map[string]any{"status": "open", "severity": "high"},
		},
	})
	if !strings.Contains(listMsg.Content, "Unchecked redirect") || !strings.Contains(listMsg.Content, "CWE-601") {
		t.Fatalf("list_findings did not return recorded finding: %s", listMsg.Content)
	}

	// 2. open_code valid file + traversal rejection.
	openCodeMsg := run.call(context.Background(), ollamaToolReq{
		ID: "c3",
		Function: struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}{
			Name:      "open_code",
			Arguments: map[string]any{"path": "main.go", "line": float64(2), "end_line": float64(2)},
		},
	})
	if strings.HasPrefix(openCodeMsg.Content, "Error:") || !strings.Contains(rec.Body.String(), `"agent_event":"ui_open"`) || !strings.Contains(rec.Body.String(), `"kind":"code"`) {
		t.Fatalf("open_code failed: msg=%s body=%s", openCodeMsg.Content, rec.Body.String())
	}

	badCodeMsg := run.call(context.Background(), ollamaToolReq{
		ID: "c4",
		Function: struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}{
			Name:      "open_code",
			Arguments: map[string]any{"path": "../outside.txt"},
		},
	})
	if !strings.HasPrefix(badCodeMsg.Content, "Error:") {
		t.Fatalf("expected traversal open_code to fail, got: %s", badCodeMsg.Content)
	}

	// 3. open_web valid URL + unsafe scheme rejection + offline policy enforcement.
	openWebMsg := run.call(context.Background(), ollamaToolReq{
		ID: "c5",
		Function: struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}{
			Name:      "open_web",
			Arguments: map[string]any{"url": "http://127.0.0.1:5173", "title": "Local App"},
		},
	})
	if strings.HasPrefix(openWebMsg.Content, "Error:") || !strings.Contains(rec.Body.String(), `"kind":"web"`) {
		t.Fatalf("open_web failed: msg=%s body=%s", openWebMsg.Content, rec.Body.String())
	}

	badSchemeMsg := run.call(context.Background(), ollamaToolReq{
		ID: "c6",
		Function: struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}{
			Name:      "open_web",
			Arguments: map[string]any{"url": "javascript:alert(1)"},
		},
	})
	if !strings.HasPrefix(badSchemeMsg.Content, "Error:") {
		t.Fatalf("expected javascript: open_web to fail, got: %s", badSchemeMsg.Content)
	}

	// Air-gapped policy allows loopback open_web but blocks external open_web.
	airgap := EngagementPolicy{Enabled: true, Name: "offline-lab", AllowNetwork: false}
	if ok, _ := airgap.evaluateTool("open_web", map[string]any{"url": "http://127.0.0.1:5173"}); !ok {
		t.Fatalf("expected loopback open_web to be allowed under offline policy")
	}
	if ok, _ := airgap.evaluateTool("open_web", map[string]any{"url": "https://example.com"}); ok {
		t.Fatalf("expected external open_web to be blocked under offline policy")
	}
}
