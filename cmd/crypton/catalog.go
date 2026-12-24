package main

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	catalogHTTPClient = &http.Client{Timeout: 10 * time.Second}
	catalogMemMu      sync.Mutex
	liveCatalogCache  = make(map[string]cachedLiveCatalog)
	syncedCatalogMem  []map[string]any
	syncedCatalogAt   time.Time
)

type cachedLiveCatalog struct {
	expiresAt time.Time
	models    []liveCatalogModel
}

const remoteCatalogURL = "https://raw.githubusercontent.com/maurozelenka/crypton/main/client/src/data/uncensored-catalog.json"

// trustedHFOrgs restricts live/synced uncensored GGUF discovery to vetted community quantizers
// to prevent supply-chain poisoned GGUF chat_template attacks.
var trustedHFOrgs = map[string]bool{
	"mradermacher":          true,
	"bartowski":             true,
	"unsloth":               true,
	"huihui-ai":             true,
	"openuncensored":        true,
	"atomicchat":            true,
	"ggml-org":              true,
	"lmstudio-community":    true,
	"maziyarpanahi":         true,
	"davidau":               true,
	"orenguteng":            true,
	"thebloke":              true,
	"qwen":                  true,
	"nousresearch":          true,
	"cognitivecomputations": true,
	"prithivmlmods":         true,
	"nokeepai":              true,
}

var blockedHFOrgs = map[string]bool{
	"ambreai": true,
}

func isTrustedHFRepo(repoID string) bool {
	parts := strings.SplitN(strings.TrimSpace(repoID), "/", 2)
	if len(parts) != 2 {
		return false
	}
	org := strings.ToLower(parts[0])
	if blockedHFOrgs[org] {
		return false
	}
	return trustedHFOrgs[org]
}

type liveCatalogModel struct {
	Name      string  `json:"name"`
	Label     string  `json:"label"`
	RawName   string  `json:"rawName"`
	Params    string  `json:"params"`
	Size      float64 `json:"size"`
	RAM       int     `json:"ram"`
	UGI       *int    `json:"ugi"`
	Score     int     `json:"score"`
	Answers   string  `json:"answers"`
	Thinking  bool    `json:"thinking"`
	Vision    bool    `json:"vision"`
	Tools     bool    `json:"tools"`
	BestPick  bool    `json:"bestPick"`
	Context   string  `json:"context,omitempty"`
	Family    string  `json:"family"`
	Live      bool    `json:"live"`
	Downloads int     `json:"downloads,omitempty"`
	UpdatedAt string  `json:"updatedAt,omitempty"`
}

var paramSizeRe = regexp.MustCompile(`(?i)\b(\d+(?:\.\d+)?)\s*b\b`)

func inferFamilyFromID(id string) string {
	l := strings.ToLower(id)
	switch {
	case strings.Contains(l, "qwen"):
		return "qwen"
	case strings.Contains(l, "gemma"):
		return "gemma"
	case strings.Contains(l, "deepseek"):
		return "deepseek"
	case strings.Contains(l, "mistral") || strings.Contains(l, "mixtral") || strings.Contains(l, "nemo") || strings.Contains(l, "ministral"):
		return "mistral"
	case strings.Contains(l, "gpt-oss") || strings.Contains(l, "openai"):
		return "openai"
	case strings.Contains(l, "llama") || strings.Contains(l, "dolphin"):
		return "llama"
	default:
		return "generic"
	}
}

func inferParamsAndSize(id string) (params string, sizeGb float64, ramGb int) {
	m := paramSizeRe.FindStringSubmatch(id)
	if len(m) >= 2 {
		if b, err := strconv.ParseFloat(m[1], 64); err == nil && b > 0 && b <= 1000 {
			if b == math.Trunc(b) {
				params = strconv.Itoa(int(b)) + "B"
			} else {
				params = strconv.FormatFloat(b, 'f', 1, 64) + "B"
			}
			// Q4_K_M is roughly 0.62 GB per billion parameters
			sizeGb = math.Round(b*0.62*10) / 10
			if sizeGb < 0.8 {
				sizeGb = 0.8
			}
			estRam := int(math.Ceil(sizeGb * 1.45))
			switch {
			case estRam <= 8:
				ramGb = 8
			case estRam <= 16:
				ramGb = 16
			case estRam <= 32:
				ramGb = 32
			case estRam <= 64:
				ramGb = 64
			default:
				ramGb = estRam
			}
			return params, sizeGb, ramGb
		}
	}
	// Detect known massive cloud-scale MoE models that omit parameter count in repo name
	l := strings.ToLower(id)
	if (strings.Contains(l, "deepseek-v4") || strings.Contains(l, "deepseek-v3") || strings.Contains(l, "kimi-k3") || strings.Contains(l, "kimi-k2")) &&
		!strings.Contains(l, "distill") && !strings.Contains(l, "qwen") && !strings.Contains(l, "llama") {
		return "MoE 400B+", 250, 256
	}
	return "GGUF", 0, 0
}

type hfSearchItem struct {
	ID           string   `json:"id"`
	Downloads    int      `json:"downloads"`
	Likes        int      `json:"likes"`
	Tags         []string `json:"tags"`
	LastModified string   `json:"lastModified"`
}

func queryHFModels(ctx context.Context, search, sortBy string, limit int) ([]hfSearchItem, error) {
	u := "https://huggingface.co/api/models?filter=gguf&sort=" + url.QueryEscape(sortBy) +
		"&direction=-1&limit=" + strconv.Itoa(limit)
	if strings.TrimSpace(search) != "" {
		u += "&search=" + url.QueryEscape(strings.TrimSpace(search))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Crypton-Desktop/1.2")
	resp, err := catalogHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil
	}
	var items []hfSearchItem
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		return nil, err
	}
	return items, nil
}

func hfItemToCatalogModel(it hfSearchItem) liveCatalogModel {
	parts := strings.Split(it.ID, "/")
	rawName := it.ID
	if len(parts) == 2 {
		rawName = parts[1]
	}
	label := strings.TrimSuffix(rawName, "-GGUF")
	label = strings.TrimSuffix(label, "-gguf")
	params, sizeGb, ramGb := inferParamsAndSize(rawName)
	lower := strings.ToLower(rawName)
	thinking := strings.Contains(lower, "think") || strings.Contains(lower, "r1") || strings.Contains(lower, "qwq") || strings.Contains(lower, "qwen3")
	vision := strings.Contains(lower, "vision") || strings.Contains(lower, "-vl") || strings.Contains(lower, "vl-")
	tools := strings.Contains(lower, "qwen3") || strings.Contains(lower, "qwen4") || strings.Contains(lower, "gemma-4") || strings.Contains(lower, "mistral") || strings.Contains(lower, "coder") || strings.Contains(lower, "instruct")

	updatedAt := ""
	if len(it.LastModified) >= 10 {
		updatedAt = it.LastModified[:10]
	}

	return liveCatalogModel{
		Name:      "hf.co/" + it.ID + ":Q4_K_M",
		Label:     label,
		RawName:   rawName,
		Params:    params,
		Size:      sizeGb,
		RAM:       ramGb,
		UGI:       nil,
		Score:     80,
		Answers:   "",
		Thinking:  thinking,
		Vision:    vision,
		Tools:     tools,
		BestPick:  false,
		Family:    inferFamilyFromID(it.ID),
		Live:      true,
		Downloads: it.Downloads,
		UpdatedAt: updatedAt,
	}
}

func (s *Server) handleCatalogLive(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	cacheKey := strings.ToLower(q)
	catalogMemMu.Lock()
	if cached, ok := liveCatalogCache[cacheKey]; ok && time.Now().Before(cached.expiresAt) {
		modelsCopy := append([]liveCatalogModel(nil), cached.models...)
		catalogMemMu.Unlock()
		sendJSON(w, http.StatusOK, map[string]any{"models": modelsCopy, "cached": true})
		return
	}
	catalogMemMu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()

	var rawItems []hfSearchItem
	if q != "" {
		items, err := queryHFModels(ctx, q, "downloads", 24)
		if err != nil {
			sendJSON(w, http.StatusOK, map[string]any{"models": []liveCatalogModel{}, "offline": true})
			return
		}
		rawItems = items
	} else {
		// Day-0 latest uncensored / abliterated / heretic GGUF releases fetched concurrently.
		type hfQuery struct {
			search string
			author string
		}
		queries := []hfQuery{
			{search: "abliterated", author: "mradermacher"},
			{search: "uncensored", author: "mradermacher"},
			{search: "heretic", author: "mradermacher"},
			{search: "abliterated", author: "huihui-ai"},
			{search: "", author: "OpenUncensored"},
			{search: "abliterated", author: "bartowski"},
		}
		buckets := make([][]hfSearchItem, len(queries))
		var wg sync.WaitGroup
		for i, qSpec := range queries {
			wg.Add(1)
			go func(idx int, spec hfQuery) {
				defer wg.Done()
				u := "https://huggingface.co/api/models?filter=gguf&sort=lastModified&direction=-1&limit=10&author=" + url.QueryEscape(spec.author)
				if spec.search != "" {
					u += "&search=" + url.QueryEscape(spec.search)
				}
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
				if err != nil {
					return
				}
				req.Header.Set("User-Agent", "Crypton-Desktop/1.2")
				resp, err := catalogHTTPClient.Do(req)
				if err != nil {
					return
				}
				defer resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					var items []hfSearchItem
					if json.NewDecoder(resp.Body).Decode(&items) == nil {
						buckets[idx] = items
					}
				}
			}(i, qSpec)
		}
		wg.Wait()

		seen := make(map[string]bool)
		for _, bucket := range buckets {
			for _, it := range bucket {
				if it.ID == "" || seen[it.ID] {
					continue
				}
				seen[it.ID] = true
				rawItems = append(rawItems, it)
			}
		}
	}

	out := make([]liveCatalogModel, 0, len(rawItems))
	seenOut := make(map[string]bool)
	for _, it := range rawItems {
		if it.ID == "" || seenOut[it.ID] {
			continue
		}
		if !isTrustedHFRepo(it.ID) {
			continue
		}
		lower := strings.ToLower(it.ID)
		if strings.Contains(lower, "mmproj") || strings.Contains(lower, "embed") {
			continue
		}
		seenOut[it.ID] = true
		out = append(out, hfItemToCatalogModel(it))
		if len(out) >= 30 {
			break
		}
	}
	if len(out) > 0 {
		catalogMemMu.Lock()
		if len(liveCatalogCache) >= 32 {
			clear(liveCatalogCache)
		}
		liveCatalogCache[cacheKey] = cachedLiveCatalog{
			expiresAt: time.Now().Add(5 * time.Minute),
			models:    append([]liveCatalogModel(nil), out...),
		}
		catalogMemMu.Unlock()
	}
	sendJSON(w, http.StatusOK, map[string]any{"models": out})
}

func catalogCachePath() (string, error) {
	base, err := cryptonBaseDataDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", err
	}
	return filepath.Join(base, "catalog-cache.json"), nil
}

// handleCatalogSynced returns the latest daily-synced catalog from GitHub (cached locally for offline use).
func (s *Server) handleCatalogSynced(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	catalogMemMu.Lock()
	if len(syncedCatalogMem) > 0 && time.Since(syncedCatalogAt) < 15*time.Minute {
		cached := syncedCatalogMem
		catalogMemMu.Unlock()
		sendJSON(w, http.StatusOK, map[string]any{"models": cached, "source": "memory"})
		return
	}
	catalogMemMu.Unlock()

	cachePath, _ := catalogCachePath()

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, remoteCatalogURL, nil)
	if err == nil {
		req.Header.Set("User-Agent", "Crypton-Desktop/1.2")
		if resp, err := catalogHTTPClient.Do(req); err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var parsed []map[string]any
				if err := json.NewDecoder(resp.Body).Decode(&parsed); err == nil && len(parsed) > 50 {
					catalogMemMu.Lock()
					syncedCatalogMem = parsed
					syncedCatalogAt = time.Now()
					catalogMemMu.Unlock()
					if cachePath != "" {
						if b, err := json.Marshal(parsed); err == nil {
							_ = os.WriteFile(cachePath+".tmp", b, 0o644)
							_ = os.Rename(cachePath+".tmp", cachePath)
						}
					}
					sendJSON(w, http.StatusOK, map[string]any{"models": parsed, "source": "remote"})
					return
				}
			}
		}
	}

	// Offline fallback: return local cached catalog if available
	if cachePath != "" {
		if raw, err := os.ReadFile(cachePath); err == nil {
			var parsed []map[string]any
			if json.Unmarshal(raw, &parsed) == nil && len(parsed) > 0 {
				sendJSON(w, http.StatusOK, map[string]any{"models": parsed, "source": "cache"})
				return
			}
		}
	}
	sendJSON(w, http.StatusOK, map[string]any{"models": []any{}, "source": "embedded"})
}
