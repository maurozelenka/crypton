package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHunkDiffParserSelectiveBuildAndCheckpointSafety(t *testing.T) {
	patch := `diff --git a/app.go b/app.go
index 1111111..2222222 100644
--- a/app.go
+++ b/app.go
@@ -1,3 +1,3 @@
 package main
-var a = 1
+var a = 2
@@ -10,3 +10,3 @@
 func ok() {
-return
+return // kept
`
	_, hunks := parseUnifiedDiffHunks(patch)
	if len(hunks) != 2 {
		t.Fatalf("expected 2 hunks, got %d", len(hunks))
	}
	selected := buildSelectiveHunkPatch(patch, []string{"h2"})
	if !strings.Contains(selected, "+return // kept") || strings.Contains(selected, "+var a = 2") {
		t.Fatalf("selective hunk patch mismatch:\n%s", selected)
	}
	safety := checkCheckpointRestoreSafety(context.Background(), t.TempDir(), nil)
	if !safety.Safe {
		t.Fatalf("expected non-git temp dir safe, got %+v", safety)
	}
}

func TestVoiceDictationCleanupBilingualAndFilenameMatch(t *testing.T) {
	files := []string{"cmd/crypton/agent.go", "client/src/project/SwarmPanel.tsx"}
	res := cleanVoiceTranscript("um eh revisa swarm panel coma y también agent dot go", files)
	if strings.Contains(strings.ToLower(res.Cleaned), " um ") || strings.Contains(strings.ToLower(res.Cleaned), " eh ") {
		t.Fatalf("fillers not stripped: %q", res.Cleaned)
	}
	if !strings.Contains(res.Cleaned, "SwarmPanel") || !strings.Contains(res.Cleaned, "agent.go") {
		t.Fatalf("expected resolved filenames in %q (resolved=%v)", res.Cleaned, res.Resolved)
	}
}

func TestIssueConnectorsGitHubLinearJiraMocks(t *testing.T) {
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/issues"):
			_ = json.NewEncoder(w).Encode([]map[string]any{{"number": 7, "title": "Fix bug", "state": "open", "html_url": "https://example.com/7"}})
		case strings.Contains(r.URL.Path, "/graphql"):
			_, _ = w.Write([]byte(`{"data":{"issues":{"nodes":[{"identifier":"LIN-1","title":"Linear Task","state":{"name":"Todo"},"url":"https://linear.app/1"}]}}}`))
		case strings.Contains(r.URL.Path, "/rest/api/3/search"):
			_, _ = w.Write([]byte(`{"issues":[{"key":"JIRA-9","fields":{"summary":"Jira Ticket","status":{"name":"Open"}}}]}`))
		}
	}))
	defer mock.Close()

	gh, err := fetchExternalIssues(context.Background(), "github", "owner/repo", mock.URL, "")
	if err != nil || len(gh) != 1 || gh[0].ID != "#7" {
		t.Fatalf("github connector failed: %+v err=%v", gh, err)
	}
	lin, err := fetchExternalIssues(context.Background(), "linear", "", mock.URL+"/graphql", "")
	if err != nil || len(lin) != 1 || lin[0].ID != "LIN-1" {
		t.Fatalf("linear connector failed: %+v err=%v", lin, err)
	}
	jira, err := fetchExternalIssues(context.Background(), "jira", "TEST", mock.URL, "")
	if err != nil || len(jira) != 1 || jira[0].ID != "JIRA-9" {
		t.Fatalf("jira connector failed: %+v err=%v", jira, err)
	}
}

func TestMobileRelayPairingDPoPProofAndRemoteApprove(t *testing.T) {
	sess := defaultMobileRelay.createPairing()
	token, secret, err := defaultMobileRelay.exchangeCode(sess.Code, "iphone-test")
	if err != nil || token == "" || secret == "" {
		t.Fatalf("mobile exchange failed: %v", err)
	}
	ts := time.Now().UTC().Format(time.RFC3339)
	proof := computeDPoPProof(secret, http.MethodGet, "/api/mobile/status", ts)
	if !defaultMobileRelay.verifyDPoP(token, http.MethodGet, "/api/mobile/status", ts, proof) {
		t.Fatalf("expected valid DPoP proof")
	}
	if defaultMobileRelay.verifyDPoP(token, http.MethodGet, "/api/mobile/status", ts, "badproof") {
		t.Fatalf("expected bad DPoP proof rejected")
	}
}

func TestWaveCPolishGatewayToolsAndFetchIssueToolDef(t *testing.T) {
	gw := &mcpGateway{
		path:  t.TempDir() + "/mcp.json",
		tools: make(map[string][]mcpGatewayToolInfo),
		oauth: make(map[string]string),
	}
	allowSrv := gw.upsertServer(mcpGatewayServer{Name: "Allow", Transport: "http", URL: "http://127.0.0.1:9", ToolPolicy: "allow", Enabled: true})
	denySrv := gw.upsertServer(mcpGatewayServer{Name: "Deny", Transport: "http", URL: "http://127.0.0.1:9", ToolPolicy: "deny", Enabled: true})
	gw.tools[allowSrv.ID] = []mcpGatewayToolInfo{{ServerID: allowSrv.ID, ServerName: "Allow", Name: "safe_tool", Policy: "allow"}}
	gw.tools[denySrv.ID] = []mcpGatewayToolInfo{{ServerID: denySrv.ID, ServerName: "Deny", Name: "blocked_tool", Policy: "deny"}}
	got := gw.listConnectedTools()
	if len(got) != 1 || got[0].Name != "safe_tool" {
		t.Fatalf("expected only safe_tool from enabled non-deny server, got %+v", got)
	}
	def := fetchIssueToolDef()
	fn, _ := def["function"].(map[string]any)
	if fn["name"] != "fetch_issue" {
		t.Fatalf("unexpected fetch_issue tool def: %+v", def)
	}
}
