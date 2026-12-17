package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type WebSource struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
}

var (
	reURL        = regexp.MustCompile(`https?://[^\s<>"'\)\]]+`)
	reScript     = regexp.MustCompile(`(?is)<(script|style|noscript|svg)[^>]*>.*?</(script|style|noscript|svg)>`)
	reTitleTag   = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reHTMLTags   = regexp.MustCompile(`(?s)<[^>]+>`)
	reWhitespace = regexp.MustCompile(`\s+`)
	reDDGLink    = regexp.MustCompile(`(?is)<a[^>]+class="[^"]*result__a[^"]*"[^>]+href="([^"]+)"[^>]*>(.*?)</a>`)
	reDDGSnippet = regexp.MustCompile(`(?is)<a[^>]+class="[^"]*result__snippet[^"]*"[^>]*>(.*?)</a>|<div[^>]+class="[^"]*result__snippet[^"]*"[^>]*>(.*?)</div>`)
)

func cleanHTMLText(s string) string {
	s = reScript.ReplaceAllString(s, " ")
	s = reHTMLTags.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = reWhitespace.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func unwrapDDGURL(raw string) string {
	raw = html.UnescapeString(strings.TrimSpace(raw))
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if uddg := parsed.Query().Get("uddg"); uddg != "" {
		if decoded, err := url.QueryUnescape(uddg); err == nil {
			return decoded
		}
		return uddg
	}
	return raw
}

func fetchURLSnippet(ctx context.Context, targetURL string) (WebSource, error) {
	client := &http.Client{Timeout: 8 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return WebSource{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain;q=0.9,*/*;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		return WebSource{}, err
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return WebSource{}, err
	}
	raw := string(bodyBytes)
	title := targetURL
	if m := reTitleTag.FindStringSubmatch(raw); len(m) > 1 {
		if t := cleanHTMLText(m[1]); t != "" {
			title = t
		}
	}
	text := cleanHTMLText(raw)
	if len(text) > 2200 {
		text = text[:2200] + "..."
	}
	return WebSource{Title: title, URL: targetURL, Snippet: text}, nil
}

func searchDuckDuckGo(ctx context.Context, query string, maxResults int) []WebSource {
	client := &http.Client{Timeout: 8 * time.Second}
	endpoint := "https://html.duckduckgo.com/html/?q=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9,es;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return nil
	}
	htmlBody := string(bodyBytes)

	links := reDDGLink.FindAllStringSubmatch(htmlBody, maxResults+2)
	snippets := reDDGSnippet.FindAllStringSubmatch(htmlBody, maxResults+2)

	results := make([]WebSource, 0, maxResults)
	seen := map[string]bool{}
	for i, m := range links {
		if len(results) >= maxResults {
			break
		}
		href := unwrapDDGURL(m[1])
		title := cleanHTMLText(m[2])
		if href == "" || title == "" || seen[href] || !isValidHTTPURL(href) {
			continue
		}
		seen[href] = true
		snip := ""
		if i < len(snippets) {
			if snippets[i][1] != "" {
				snip = cleanHTMLText(snippets[i][1])
			} else if snippets[i][2] != "" {
				snip = cleanHTMLText(snippets[i][2])
			}
		}
		results = append(results, WebSource{
			Title:   title,
			URL:     href,
			Snippet: snip,
		})
	}
	return results
}

func searchWikipediaFallback(ctx context.Context, query string, maxResults int) []WebSource {
	client := &http.Client{Timeout: 6 * time.Second}
	endpoint := fmt.Sprintf("https://en.wikipedia.org/w/api.php?action=opensearch&search=%s&limit=%d&namespace=0&format=json", url.QueryEscape(query), maxResults)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Crypton/1.0 (https://github.com/maurozelenka/crypton)")
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	var raw []json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil || len(raw) < 4 {
		return nil
	}
	var titles, descs, urls []string
	_ = json.Unmarshal(raw[1], &titles)
	_ = json.Unmarshal(raw[2], &descs)
	_ = json.Unmarshal(raw[3], &urls)

	out := make([]WebSource, 0, len(titles))
	for i := 0; i < len(titles) && i < len(urls); i++ {
		desc := ""
		if i < len(descs) {
			desc = descs[i]
		}
		out = append(out, WebSource{Title: titles[i], URL: urls[i], Snippet: desc})
	}
	return out
}

func (s *Server) handleWebSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Query      string `json:"query"`
		MaxResults int    `json:"maxResults"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Query) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing query"})
		return
	}
	maxRes := body.MaxResults
	if maxRes <= 0 || maxRes > 8 {
		maxRes = 5
	}

	query := strings.TrimSpace(body.Query)
	results := make([]WebSource, 0, maxRes)

	// 1. If the user pasted direct URLs, fetch their content first.
	foundURLs := reURL.FindAllString(query, 2)
	for _, u := range foundURLs {
		if src, err := fetchURLSnippet(r.Context(), u); err == nil {
			results = append(results, src)
		}
	}

	// 2. Run live web search if we still have room (strip raw URLs from search query).
	searchQuery := strings.TrimSpace(reURL.ReplaceAllString(query, ""))
	if searchQuery != "" && len(results) < maxRes {
		ddg := searchDuckDuckGo(r.Context(), searchQuery, maxRes-len(results))
		if len(ddg) == 0 {
			ddg = searchWikipediaFallback(r.Context(), searchQuery, maxRes-len(results))
		}
		results = append(results, ddg...)
	}

	var ctxBuilder strings.Builder
	if len(results) > 0 {
		fmt.Fprintf(&ctxBuilder, "Live web search results (UTC date: %s). Use these facts when relevant and cite sources inline as [1], [2], etc.:\n\n", time.Now().UTC().Format("2006-01-02"))
		for i, res := range results {
			fmt.Fprintf(&ctxBuilder, "[%d] %s (%s)\n%s\n\n", i+1, res.Title, res.URL, res.Snippet)
		}
	}

	sendJSON(w, http.StatusOK, map[string]any{
		"results": results,
		"context": strings.TrimSpace(ctxBuilder.String()),
	})
}
