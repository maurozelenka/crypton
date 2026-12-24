package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestFindingsStoreLifecycleAndMarkdownReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "findings.json")
	store := newFindingsStore(path)
	ws := "/lab/juiceshop"

	f1, err := store.add(securityFinding{
		Workspace:   ws,
		TurnID:      "turn-1",
		Title:       "SQL Injection in Login Route",
		Severity:    "critical",
		CWE:         "CWE-89",
		OWASP:       "A03:2021",
		File:        "routes/login.ts",
		Lines:       "34-41",
		Evidence:    "Raw string interpolation into SELECT query",
		Remediation: "Use parameterized bindings",
	})
	if err != nil {
		t.Fatalf("add failed: %v", err)
	}
	if !strings.HasPrefix(f1.ID, "FND-") || f1.Status != "open" {
		t.Fatalf("unexpected finding: %+v", f1)
	}

	_, err = store.add(securityFinding{
		Workspace: ws,
		Title:     "Missing X-Frame-Options header",
		Severity:  "low",
		CWE:       "CWE-1021",
		File:      "server.ts",
		Lines:     "12",
	})
	if err != nil {
		t.Fatal(err)
	}

	updated, err := store.updateStatus(f1.ID, "verified", "Parameterized query added and unit test passed")
	if err != nil {
		t.Fatalf("updateStatus failed: %v", err)
	}
	if updated.Status != "verified" {
		t.Fatalf("expected verified status, got %q", updated.Status)
	}

	// Reload from disk and verify severity ordering (critical before low).
	reloaded := newFindingsStore(path)
	list := reloaded.list(ws)
	if len(list) != 2 || list[0].Severity != "critical" || list[1].Severity != "low" {
		t.Fatalf("unexpected reloaded/sorted findings: %+v", list)
	}

	md := renderSecurityReportMarkdown(ws, list, nil, []auditLogEntry{{Decision: "allowed"}, {Decision: "blocked"}})
	for _, want := range []string{
		"# Crypton Security Assessment Report",
		"Critical: 1 | High: 0 | Medium: 0 | Low: 1",
		"Verified: 1",
		f1.ID,
		"CWE-89",
		"routes/login.ts:34-41",
		"Allowed: 1, Blocked: 1",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("missing %q in markdown report:\n%s", want, md)
		}
	}
}
