package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type externalIssue struct {
	Provider string `json:"provider"` // github | linear | jira
	ID       string `json:"id"`
	Title    string `json:"title"`
	State    string `json:"state"`
	URL      string `json:"url,omitempty"`
	Body     string `json:"body,omitempty"`
}

func fetchExternalIssues(ctx context.Context, provider, target, baseURL, tokenRef string) ([]externalIssue, error) {
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	token := ""
	if strings.TrimSpace(tokenRef) != "" {
		var err error
		token, err = resolveSecretRef(c, tokenRef)
		if err != nil {
			return nil, err
		}
	}
	client := &http.Client{Timeout: 10 * time.Second}
	prov := strings.ToLower(strings.TrimSpace(provider))

	switch prov {
	case "github":
		apiBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
		if apiBase == "" {
			apiBase = "https://api.github.com"
		}
		endpoint := fmt.Sprintf("%s/repos/%s/issues?state=open&per_page=15", apiBase, target)
		req, err := http.NewRequestWithContext(c, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("github issues HTTP %d", resp.StatusCode)
		}
		var rows []struct {
			Number  int    `json:"number"`
			Title   string `json:"title"`
			State   string `json:"state"`
			HTMLURL string `json:"html_url"`
			Body    string `json:"body"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&rows); err != nil {
			return nil, err
		}
		out := make([]externalIssue, 0, len(rows))
		for _, r := range rows {
			out = append(out, externalIssue{
				Provider: "github",
				ID:       fmt.Sprintf("#%d", r.Number),
				Title:    r.Title,
				State:    r.State,
				URL:      r.HTMLURL,
				Body:     headTailTrim(r.Body, 300, 100),
			})
		}
		return out, nil

	case "linear":
		apiURL := strings.TrimSpace(baseURL)
		if apiURL == "" {
			apiURL = "https://api.linear.app/graphql"
		}
		gql, _ := json.Marshal(map[string]any{
			"query": `{ issues(first: 15) { nodes { identifier title state { name } url description } } }`,
		})
		req, err := http.NewRequestWithContext(c, http.MethodPost, apiURL, bytes.NewReader(gql))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", token)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("linear HTTP %d", resp.StatusCode)
		}
		var payload struct {
			Data struct {
				Issues struct {
					Nodes []struct {
						Identifier string `json:"identifier"`
						Title      string `json:"title"`
						URL        string `json:"url"`
						Desc       string `json:"description"`
						State      struct {
							Name string `json:"name"`
						} `json:"state"`
					} `json:"nodes"`
				} `json:"issues"`
			} `json:"data"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&payload); err != nil {
			return nil, err
		}
		out := make([]externalIssue, 0, len(payload.Data.Issues.Nodes))
		for _, n := range payload.Data.Issues.Nodes {
			out = append(out, externalIssue{
				Provider: "linear",
				ID:       n.Identifier,
				Title:    n.Title,
				State:    n.State.Name,
				URL:      n.URL,
				Body:     headTailTrim(n.Desc, 300, 100),
			})
		}
		return out, nil

	case "jira":
		apiBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
		if apiBase == "" {
			return nil, fmt.Errorf("jira baseUrl required")
		}
		jql := url.QueryEscape("project=" + target)
		req, err := http.NewRequestWithContext(c, http.MethodGet, apiBase+"/rest/api/3/search?maxResults=15&jql="+jql, nil)
		if err != nil {
			return nil, err
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("jira HTTP %d", resp.StatusCode)
		}
		var payload struct {
			Issues []struct {
				Key    string `json:"key"`
				Fields struct {
					Summary string `json:"summary"`
					Status  struct {
						Name string `json:"name"`
					} `json:"status"`
				} `json:"fields"`
			} `json:"issues"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&payload); err != nil {
			return nil, err
		}
		out := make([]externalIssue, 0, len(payload.Issues))
		for _, it := range payload.Issues {
			out = append(out, externalIssue{
				Provider: "jira",
				ID:       it.Key,
				Title:    it.Fields.Summary,
				State:    it.Fields.Status.Name,
			})
		}
		return out, nil

	default:
		return nil, fmt.Errorf("unsupported connector %q (valid: github, linear, jira)", provider)
	}
}

func (s *Server) handleConnectorsIssues(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	q := r.URL.Query()
	issues, err := fetchExternalIssues(r.Context(), q.Get("provider"), q.Get("target"), q.Get("baseUrl"), q.Get("secret"))
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"issues": issues})
}

func fetchIssueToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "fetch_issue",
			"description": "Fetch open issues from GitHub, Linear, or Jira using an optional secret reference from Crypton's DPAPI secret store.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"provider": map[string]any{"type": "string", "enum": []string{"github", "linear", "jira"}},
					"target":   map[string]string{"type": "string", "description": "owner/repo for github or project key for jira"},
					"base_url": map[string]string{"type": "string", "description": "Optional custom API base URL"},
					"secret":   map[string]string{"type": "string", "description": "Optional secret:<name> or op://... reference"},
				},
				"required": []string{"provider"},
			},
		},
	}
}
