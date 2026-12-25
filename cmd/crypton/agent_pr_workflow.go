package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var reSafeBranchName = regexp.MustCompile(`^[a-zA-Z0-9._/-]+$`)

type prCreateRequest struct {
	WorkspacePath string `json:"workspacePath"`
	Branch        string `json:"branch"`
	Base          string `json:"base"`
	Title         string `json:"title"`
	Body          string `json:"body"`
	CommitMessage string `json:"commitMessage,omitempty"`
	Patch         string `json:"patch,omitempty"`
	Push          bool   `json:"push,omitempty"`
	Provider      string `json:"provider,omitempty"` // github | gitlab
	Repo          string `json:"repo,omitempty"`     // owner/repo or project ID/path
	BaseURL       string `json:"baseUrl,omitempty"`
	Secret        string `json:"secret,omitempty"`
}

type prReviewComment struct {
	ID     int64  `json:"id"`
	Author string `json:"author"`
	Path   string `json:"path,omitempty"`
	Line   int    `json:"line,omitempty"`
	Body   string `json:"body"`
	URL    string `json:"url,omitempty"`
}

func fetchPRCommentsToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "fetch_pr_comments",
			"description": "Fetch Pull Request review comments from GitHub and build a structured fix prompt so the agent can resolve reviewer feedback.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"repo":      map[string]any{"type": "string", "description": "Repository in owner/repo format."},
					"pr_number": map[string]any{"type": "integer", "description": "Pull request number."},
					"secret":    map[string]any{"type": "string", "description": "Optional secret ref (e.g. secret:GITHUB_TOKEN)."},
					"base_url":  map[string]any{"type": "string", "description": "Optional API base URL (defaults to https://api.github.com)."},
				},
				"required": []string{"repo", "pr_number"},
			},
		},
	}
}

func validatePRBranchName(branch string) error {
	b := strings.TrimSpace(branch)
	if b == "" || !reSafeBranchName.MatchString(b) || strings.Contains(b, "..") || strings.HasPrefix(b, "-") || strings.HasPrefix(b, "/") || strings.HasSuffix(b, "/") {
		return fmt.Errorf("invalid branch name: %q", branch)
	}
	return nil
}

func createPRBranchAndCommit(ctx context.Context, workspace, branchName, commitMsg, patch string, push bool) (string, error) {
	if err := validatePRBranchName(branchName); err != nil {
		return "", err
	}
	c, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	runGit := func(args ...string) (string, error) {
		cmd := exec.CommandContext(c, "git", args...)
		cmd.Dir = workspace
		hideCmdWindow(cmd)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return string(out), fmt.Errorf("git %s: %s (%w)", strings.Join(args, " "), strings.TrimSpace(string(out)), err)
		}
		return strings.TrimSpace(string(out)), nil
	}
	if _, err := runGit("checkout", "-B", branchName); err != nil {
		return "", err
	}
	if strings.TrimSpace(patch) != "" {
		if err := applyPatchToWorkspace(c, workspace, patch); err != nil {
			return "", err
		}
	}
	if _, err := runGit("add", "-A"); err != nil {
		return "", err
	}
	msg := strings.TrimSpace(commitMsg)
	if msg == "" {
		msg = "feat: apply swarm changes on " + branchName
	}
	statusOut, _ := runGit("status", "--porcelain")
	if statusOut != "" {
		if _, err := runGit("commit", "-m", msg); err != nil {
			return "", err
		}
	}
	if push {
		if _, err := runGit("push", "-u", "origin", branchName); err != nil {
			return "", err
		}
	}
	sha, err := runGit("rev-parse", "--short", "HEAD")
	return sha, err
}

func createRemotePullRequest(ctx context.Context, req prCreateRequest) (string, error) {
	c, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	token := ""
	if strings.TrimSpace(req.Secret) != "" {
		var err error
		token, err = resolveSecretRef(c, req.Secret)
		if err != nil {
			return "", err
		}
	}
	prov := strings.ToLower(strings.TrimSpace(req.Provider))
	if prov == "" {
		prov = "github"
	}
	baseBranch := strings.TrimSpace(req.Base)
	if baseBranch == "" {
		baseBranch = "main"
	}
	client := &http.Client{Timeout: 15 * time.Second}
	switch prov {
	case "github":
		apiBase := strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
		if apiBase == "" {
			apiBase = "https://api.github.com"
		}
		endpoint := fmt.Sprintf("%s/repos/%s/pulls", apiBase, strings.TrimSpace(req.Repo))
		payload, _ := json.Marshal(map[string]any{
			"title": req.Title,
			"head":  req.Branch,
			"base":  baseBranch,
			"body":  req.Body,
		})
		hr, err := http.NewRequestWithContext(c, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return "", err
		}
		hr.Header.Set("Content-Type", "application/json")
		hr.Header.Set("Accept", "application/vnd.github+json")
		if token != "" {
			hr.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(hr)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
		if resp.StatusCode >= 400 {
			return "", fmt.Errorf("github PR HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		var out struct {
			HTMLURL string `json:"html_url"`
		}
		_ = json.Unmarshal(raw, &out)
		return out.HTMLURL, nil
	case "gitlab":
		apiBase := strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
		if apiBase == "" {
			apiBase = "https://gitlab.com"
		}
		endpoint := fmt.Sprintf("%s/api/v4/projects/%s/merge_requests", apiBase, url.PathEscape(strings.TrimSpace(req.Repo)))
		payload, _ := json.Marshal(map[string]any{
			"source_branch": req.Branch,
			"target_branch": baseBranch,
			"title":         req.Title,
			"description":   req.Body,
		})
		hr, err := http.NewRequestWithContext(c, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return "", err
		}
		hr.Header.Set("Content-Type", "application/json")
		if token != "" {
			hr.Header.Set("PRIVATE-TOKEN", token)
		}
		resp, err := client.Do(hr)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
		if resp.StatusCode >= 400 {
			return "", fmt.Errorf("gitlab MR HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		var out struct {
			WebURL string `json:"web_url"`
		}
		_ = json.Unmarshal(raw, &out)
		return out.WebURL, nil
	default:
		return "", fmt.Errorf("unsupported PR provider: %s", prov)
	}
}

func fetchPRReviewComments(ctx context.Context, repo string, prNumber int, baseURL, tokenRef string) ([]prReviewComment, string, error) {
	c, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	token := ""
	if strings.TrimSpace(tokenRef) != "" {
		var err error
		token, err = resolveSecretRef(c, tokenRef)
		if err != nil {
			return nil, "", err
		}
	}
	apiBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if apiBase == "" {
		apiBase = "https://api.github.com"
	}
	endpoint := fmt.Sprintf("%s/repos/%s/pulls/%d/comments?per_page=50", apiBase, strings.TrimSpace(repo), prNumber)
	hr, err := http.NewRequestWithContext(c, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, "", err
	}
	hr.Header.Set("Accept", "application/vnd.github+json")
	if token != "" {
		hr.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := (&http.Client{Timeout: 12 * time.Second}).Do(hr)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("github PR comments HTTP %d", resp.StatusCode)
	}
	var rows []struct {
		ID      int64  `json:"id"`
		Path    string `json:"path"`
		Line    int    `json:"line"`
		Body    string `json:"body"`
		HTMLURL string `json:"html_url"`
		User    struct {
			Login string `json:"login"`
		} `json:"user"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&rows); err != nil {
		return nil, "", err
	}
	comments := make([]prReviewComment, 0, len(rows))
	var prompt strings.Builder
	fmt.Fprintf(&prompt, "Resolve the following %d review comment(s) on %s#%d:\n", len(rows), repo, prNumber)
	for i, r := range rows {
		comments = append(comments, prReviewComment{
			ID:     r.ID,
			Author: r.User.Login,
			Path:   r.Path,
			Line:   r.Line,
			Body:   r.Body,
			URL:    r.HTMLURL,
		})
		fmt.Fprintf(&prompt, "%d. [%s:%d] (%s): %s\n", i+1, r.Path, r.Line, r.User.Login, strings.TrimSpace(r.Body))
	}
	return comments, prompt.String(), nil
}

func (s *Server) handleAgentPRCreate(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req prCreateRequest
	if err := readJSONBody(r, &req); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	if strings.TrimSpace(req.WorkspacePath) == "" || strings.TrimSpace(req.Branch) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspacePath or branch"})
		return
	}
	sha, err := createPRBranchAndCommit(r.Context(), req.WorkspacePath, req.Branch, req.CommitMessage, req.Patch, req.Push)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	prURL := ""
	if strings.TrimSpace(req.Repo) != "" {
		if u, rerr := createRemotePullRequest(r.Context(), req); rerr != nil {
			sendJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "commit": sha, "branch": req.Branch, "error": rerr.Error()})
			return
		} else {
			prURL = u
		}
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"branch": req.Branch,
		"commit": sha,
		"prUrl":  prURL,
	})
}

func parseGitRemoteURL(rawURL string) (provider, repo string) {
	s := strings.TrimSpace(rawURL)
	s = strings.TrimSuffix(s, ".git")
	if s == "" {
		return "", ""
	}
	var host, path string
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil {
			host = strings.ToLower(u.Hostname())
			path = strings.Trim(u.Path, "/")
		}
	} else if idx := strings.Index(s, "@"); idx >= 0 {
		rest := s[idx+1:]
		if colon := strings.Index(rest, ":"); colon >= 0 {
			host = strings.ToLower(rest[:colon])
			path = strings.Trim(rest[colon+1:], "/")
		}
	}
	if path == "" {
		return "", ""
	}
	switch {
	case strings.Contains(host, "github"):
		return "github", path
	case strings.Contains(host, "gitlab"):
		return "gitlab", path
	default:
		return "", path
	}
}

func detectWorkspaceGitRemote(ctx context.Context, workspace string) (provider, repo, rawURL string) {
	if strings.TrimSpace(workspace) == "" {
		return "", "", ""
	}
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(c, "git", "remote", "get-url", "origin")
	cmd.Dir = workspace
	hideCmdWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return "", "", ""
	}
	rawURL = strings.TrimSpace(string(out))
	provider, repo = parseGitRemoteURL(rawURL)
	return provider, repo, rawURL
}

func replyToPRReviewComment(ctx context.Context, provider, repo string, prNumber int, commentID int64, body, baseURL, tokenRef string) error {
	c, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	token := ""
	if strings.TrimSpace(tokenRef) != "" {
		var err error
		token, err = resolveSecretRef(c, tokenRef)
		if err != nil {
			return err
		}
	}
	if strings.ToLower(strings.TrimSpace(provider)) == "gitlab" {
		apiBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
		if apiBase == "" {
			apiBase = "https://gitlab.com"
		}
		endpoint := fmt.Sprintf("%s/api/v4/projects/%s/merge_requests/%d/notes", apiBase, url.PathEscape(repo), prNumber)
		payload, _ := json.Marshal(map[string]any{"body": body})
		hr, err := http.NewRequestWithContext(c, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		hr.Header.Set("Content-Type", "application/json")
		if token != "" {
			hr.Header.Set("PRIVATE-TOKEN", token)
		}
		resp, err := (&http.Client{Timeout: 12 * time.Second}).Do(hr)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return fmt.Errorf("gitlab reply HTTP %d", resp.StatusCode)
		}
		return nil
	}
	apiBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if apiBase == "" {
		apiBase = "https://api.github.com"
	}
	endpoint := fmt.Sprintf("%s/repos/%s/pulls/%d/comments/%d/replies", apiBase, repo, prNumber, commentID)
	payload, _ := json.Marshal(map[string]any{"body": body})
	hr, err := http.NewRequestWithContext(c, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "application/vnd.github+json")
	if token != "" {
		hr.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := (&http.Client{Timeout: 12 * time.Second}).Do(hr)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("github reply HTTP %d", resp.StatusCode)
	}
	return nil
}

func (s *Server) handleAgentPRDetect(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	prov, repo, rawURL := detectWorkspaceGitRemote(r.Context(), ws)
	sendJSON(w, http.StatusOK, map[string]any{
		"ok":       repo != "",
		"provider": prov,
		"repo":     repo,
		"remote":   rawURL,
	})
}

func (s *Server) handleAgentPRReply(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Provider  string `json:"provider"`
		Repo      string `json:"repo"`
		PRNumber  int    `json:"prNumber"`
		CommentID int64  `json:"commentId"`
		Body      string `json:"body"`
		BaseURL   string `json:"baseUrl"`
		Secret    string `json:"secret"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Repo) == "" || body.PRNumber <= 0 || strings.TrimSpace(body.Body) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing repo, prNumber, or body"})
		return
	}
	if err := replyToPRReviewComment(r.Context(), body.Provider, body.Repo, body.PRNumber, body.CommentID, body.Body, body.BaseURL, body.Secret); err != nil {
		sendJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAgentPRComments(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Repo     string `json:"repo"`
		PRNumber int    `json:"prNumber"`
		BaseURL  string `json:"baseUrl"`
		Secret   string `json:"secret"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Repo) == "" || body.PRNumber <= 0 {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing repo or prNumber"})
		return
	}
	comments, fixPrompt, err := fetchPRReviewComments(r.Context(), body.Repo, body.PRNumber, body.BaseURL, body.Secret)
	if err != nil {
		sendJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"comments":  comments,
		"fixPrompt": fixPrompt,
	})
}
