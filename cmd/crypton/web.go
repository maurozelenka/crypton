package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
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

type webCacheEntry struct {
	expiresAt time.Time
	source    WebSource
	results   []WebSource
}

var (
	webCacheMu sync.Mutex
	webCache   = make(map[string]webCacheEntry)
)

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

func isPrivateOrLocalHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return isBlockedIP(ip)
	}
	return false
}

func isSafePublicHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false
	}
	return !isPrivateOrLocalHost(u.Hostname())
}

// safePublicDialContext resolves hostnames before connecting and refuses any private,
// loopback, link-local, or multicast IP, preventing DNS-rebinding SSRF bypasses.
func safePublicDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if isPrivateOrLocalHost(host) {
		return nil, fmt.Errorf("blocked connection to non-public host %q", host)
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedIP(ip) {
			return nil, fmt.Errorf("blocked connection to non-public IP %s", ip)
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("host %q resolved to no addresses", host)
	}
	for _, ipa := range ips {
		if isBlockedIP(ipa.IP) {
			return nil, fmt.Errorf("blocked connection to host %q resolving to non-public IP %s", host, ipa.IP)
		}
	}
	// Dial the first validated literal IP directly so DNS cannot rebind between check and connect.
	return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
}

var sharedWebClient = &http.Client{
	Timeout: 8 * time.Second,
	Transport: &http.Transport{
		DialContext:           safePublicDialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 6 * time.Second,
		MaxIdleConns:          16,
		IdleConnTimeout:       60 * time.Second,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("too many redirects")
		}
		if !isSafePublicHTTPURL(req.URL.String()) {
			return fmt.Errorf("redirect to private or local address blocked")
		}
		return nil
	},
}

func fetchURLSnippet(ctx context.Context, targetURL string) (WebSource, error) {
	if !isSafePublicHTTPURL(targetURL) {
		return WebSource{}, fmt.Errorf("blocked non-public URL")
	}
	cacheKey := "url:" + targetURL
	webCacheMu.Lock()
	if e, ok := webCache[cacheKey]; ok && time.Now().Before(e.expiresAt) {
		webCacheMu.Unlock()
		return e.source, nil
	}
	webCacheMu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return WebSource{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain;q=0.9,*/*;q=0.8")

	resp, err := sharedWebClient.Do(req)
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
	src := WebSource{Title: title, URL: targetURL, Snippet: text}
	webCacheMu.Lock()
	if len(webCache) >= 64 {
		clear(webCache)
	}
	webCache[cacheKey] = webCacheEntry{expiresAt: time.Now().Add(3 * time.Minute), source: src}
	webCacheMu.Unlock()
	return src, nil
}

func searchDuckDuckGo(ctx context.Context, query string, maxResults int) []WebSource {
	cacheKey := fmt.Sprintf("ddg:%d:%s", maxResults, strings.ToLower(strings.TrimSpace(query)))
	webCacheMu.Lock()
	if e, ok := webCache[cacheKey]; ok && time.Now().Before(e.expiresAt) {
		out := append([]WebSource(nil), e.results...)
		webCacheMu.Unlock()
		return out
	}
	webCacheMu.Unlock()

	endpoint := "https://html.duckduckgo.com/html/?q=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9,es;q=0.8")

	resp, err := sharedWebClient.Do(req)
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
	if len(results) > 0 {
		webCacheMu.Lock()
		if len(webCache) >= 64 {
			clear(webCache)
		}
		webCache[cacheKey] = webCacheEntry{expiresAt: time.Now().Add(3 * time.Minute), results: append([]WebSource(nil), results...)}
		webCacheMu.Unlock()
	}
	return results
}

func searchWikipediaFallback(ctx context.Context, query string, maxResults int) []WebSource {
	endpoint := fmt.Sprintf("https://en.wikipedia.org/w/api.php?action=opensearch&search=%s&limit=%d&namespace=0&format=json", url.QueryEscape(query), maxResults)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Crypton/1.0 (https://github.com/maurozelenka/crypton)")
	resp, err := sharedWebClient.Do(req)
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
