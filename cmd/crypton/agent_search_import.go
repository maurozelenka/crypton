package main

import (
	"encoding/json"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type threadSearchHit struct {
	ThreadID  string  `json:"threadId"`
	Title     string  `json:"title"`
	Snippet   string  `json:"snippet"`
	Score     float64 `json:"score"`
	UpdatedAt string  `json:"updatedAt,omitempty"`
}

type importedExternalSession struct {
	Source   string `json:"source"` // claude-code | codex-cli
	Path     string `json:"path"`
	Title    string `json:"title"`
	Size     int64  `json:"size"`
	Messages int    `json:"messages,omitempty"`
}

var reSearchWord = regexp.MustCompile(`[a-zA-Z0-9_]{2,}`)

func bm25ScoreText(queryTerms []string, text string) float64 {
	if len(queryTerms) == 0 || text == "" {
		return 0
	}
	lower := strings.ToLower(text)
	docLen := float64(len(strings.Fields(lower)) + 1)
	avgLen := 120.0
	k1, b := 1.2, 0.75
	score := 0.0
	for _, qt := range queryTerms {
		tf := float64(strings.Count(lower, qt))
		if tf == 0 {
			continue
		}
		denom := tf + k1*(1.0-b+b*(docLen/avgLen))
		score += (tf * (k1 + 1.0)) / denom
	}
	return math.Round(score*100) / 100
}

func searchThreadsFromJSON(raw []byte, query string, limit int) []threadSearchHit {
	if limit <= 0 {
		limit = 20
	}
	qTerms := reSearchWord.FindAllString(strings.ToLower(strings.TrimSpace(query)), -1)
	if len(qTerms) == 0 {
		return nil
	}
	var state struct {
		Threads []struct {
			ID        string `json:"id"`
			Title     string `json:"title"`
			UpdatedAt any    `json:"updatedAt"`
			Messages  []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		} `json:"threads"`
	}
	if json.Unmarshal(raw, &state) != nil {
		return nil
	}
	hits := []threadSearchHit{}
	for _, th := range state.Threads {
		var corpus strings.Builder
		corpus.WriteString(th.Title)
		corpus.WriteByte('\n')
		for _, m := range th.Messages {
			corpus.WriteString(m.Content)
			corpus.WriteByte('\n')
		}
		full := corpus.String()
		sc := bm25ScoreText(qTerms, th.Title)*2.0 + bm25ScoreText(qTerms, full)
		if sc <= 0 {
			continue
		}
		snippet := headTailTrim(strings.TrimSpace(full), 180, 60)
		idx := strings.Index(strings.ToLower(full), qTerms[0])
		if idx >= 0 {
			start := idx - 50
			if start < 0 {
				start = 0
			}
			end := idx + 140
			if end > len(full) {
				end = len(full)
			}
			snippet = strings.TrimSpace(full[start:end])
		}
		hits = append(hits, threadSearchHit{
			ThreadID: th.ID,
			Title:    th.Title,
			Snippet:  snippet,
			Score:    sc,
		})
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

func discoverExternalSessions() []importedExternalSession {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	var out []importedExternalSession
	scanDir := func(base, source string) {
		_ = filepath.WalkDir(base, func(p string, d os.DirEntry, werr error) error {
			if werr != nil || d.IsDir() || len(out) >= 40 {
				return nil
			}
			if !strings.HasSuffix(strings.ToLower(d.Name()), ".jsonl") {
				return nil
			}
			info, err := d.Info()
			if err != nil || info.Size() == 0 {
				return nil
			}
			out = append(out, importedExternalSession{
				Source: source,
				Path:   p,
				Title:  strings.TrimSuffix(d.Name(), ".jsonl"),
				Size:   info.Size(),
			})
			return nil
		})
	}
	scanDir(filepath.Join(home, ".claude", "projects"), "claude-code")
	scanDir(filepath.Join(home, ".codex", "sessions"), "codex-cli")
	return out
}

func parseExternalJSONLSession(path string) (title string, messages []incomingMessage, err error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", nil, err
	}
	title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	for _, ln := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(ln), &obj) != nil {
			continue
		}
		role, _ := obj["role"].(string)
		content := ""
		if msg, ok := obj["message"].(map[string]any); ok {
			if r, ok := msg["role"].(string); ok && role == "" {
				role = r
			}
			if c, ok := msg["content"].(string); ok {
				content = c
			}
		}
		if content == "" {
			if c, ok := obj["content"].(string); ok {
				content = c
			}
		}
		if role != "user" && role != "assistant" {
			continue
		}
		if strings.TrimSpace(content) == "" {
			continue
		}
		clean := redactTrajectoryText(content)
		if len(messages) == 0 && role == "user" {
			title = headTailTrim(strings.TrimSpace(clean), 60, 0)
		}
		messages = append(messages, incomingMessage{Role: role, Content: clean})
	}
	return title, messages, nil
}

func (s *Server) handleThreadsSearch(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		sendJSON(w, http.StatusOK, map[string]any{"hits": []threadSearchHit{}})
		return
	}
	statePath, err := cryptonStatePath()
	if err != nil {
		sendJSON(w, http.StatusOK, map[string]any{"hits": []threadSearchHit{}})
		return
	}
	raw, _, err := readJSONWithBackupFallback(statePath)
	if err != nil {
		sendJSON(w, http.StatusOK, map[string]any{"hits": []threadSearchHit{}})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"hits": searchThreadsFromJSON(raw, q, 20)})
}

func (s *Server) handleThreadsImportDiscover(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"sessions": discoverExternalSessions()})
}

func (s *Server) handleThreadsImport(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	var body struct {
		Path string `json:"path"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Path) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing path"})
		return
	}
	title, msgs, err := parseExternalJSONLSession(body.Path)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "title": title, "messages": msgs})
}
