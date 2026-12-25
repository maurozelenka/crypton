package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var reRepoSlug = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func validatePublicRepoURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("repository URL is required")
	}
	if strings.ContainsAny(trimmed, " \t\n\r;&|`$<>'\"") {
		return "", fmt.Errorf("invalid characters in repository URL")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid repository URL: %w", err)
	}
	if u.Scheme != "https" {
		return "", fmt.Errorf("only https:// GitHub or GitLab repository URLs are allowed")
	}
	host := strings.ToLower(u.Hostname())
	if host != "github.com" && host != "gitlab.com" {
		return "", fmt.Errorf("unsupported host %q (allowed: github.com, gitlab.com)", host)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("credentials, query params, and fragments are not allowed in repository URL")
	}
	cleanPath := strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), "/")
	cleanPath = strings.TrimSuffix(cleanPath, ".git")
	if !reRepoSlug.MatchString(cleanPath) || strings.Contains(cleanPath, "..") {
		return "", fmt.Errorf("expected https://%s/<owner>/<repo>", host)
	}
	return fmt.Sprintf("https://%s/%s.git", host, cleanPath), nil
}

type librarianResult struct {
	RepoURL       string            `json:"repoUrl"`
	Question      string            `json:"question"`
	RelevantFiles []string          `json:"relevantFiles"`
	Snippets      map[string]string `json:"snippets"`
	Summary       string            `json:"summary"`
}

func exploreGitHubRepo(ctx context.Context, rawURL, question string) (librarianResult, error) {
	cleanURL, err := validatePublicRepoURL(rawURL)
	if err != nil {
		return librarianResult{}, err
	}
	tmpDir, err := os.MkdirTemp("", "crypton-lib-*")
	if err != nil {
		return librarianResult{}, err
	}
	defer os.RemoveAll(tmpDir)

	cloneCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cloneCtx, "git", "clone", "--depth", "1", "--single-branch", "--no-tags", cleanURL, tmpDir)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	hideCmdWindow(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return librarianResult{}, fmt.Errorf("shallow clone failed: %s (%w)", headTailTrim(string(out), 250, 250), err)
	}

	res := librarianResult{
		RepoURL:  cleanURL,
		Question: strings.TrimSpace(question),
		Snippets: map[string]string{},
	}

	// Capture top-level README / entry manifests if present.
	for _, name := range []string{"README.md", "package.json", "go.mod", "pyproject.toml", "Cargo.toml"} {
		p := filepath.Join(tmpDir, name)
		if info, e := os.Lstat(p); e == nil && info.Mode().IsRegular() && info.Size() <= 256*1024 {
			if raw, e2 := os.ReadFile(p); e2 == nil {
				res.Snippets[name] = headTailTrim(string(raw), 1800, 600)
				res.RelevantFiles = append(res.RelevantFiles, name)
			}
		}
	}

	if q := strings.TrimSpace(question); q != "" {
		if explored, e := exploreCodebase(cloneCtx, tmpDir, q, 6); e == "" && strings.TrimSpace(explored) != "" {
			res.Summary = headTailTrim(explored, 2200, 800)
		}
	}
	if res.Summary == "" {
		res.Summary = fmt.Sprintf("Shallow-cloned %s and inspected %d root manifest/readme file(s).", cleanURL, len(res.RelevantFiles))
	}
	return res, nil
}

func exploreGitHubRepoToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "explore_github_repo",
			"description": "Shallow-clone a public https://github.com/<owner>/<repo> (or gitlab.com) into an isolated temp folder, answer a question about its structure/files, and automatically clean up.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"repo_url": map[string]any{"type": "string", "description": "Public HTTPS GitHub/GitLab repository URL"},
					"question": map[string]any{"type": "string", "description": "What to find or analyze inside the repo"},
				},
				"required": []string{"repo_url", "question"},
			},
		},
	}
}

func (s *Server) handleAgentLibrarian(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		RepoURL  string `json:"repoUrl"`
		Question string `json:"question"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	res, err := exploreGitHubRepo(r.Context(), body.RepoURL, body.Question)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, res)
}
