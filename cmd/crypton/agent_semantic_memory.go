package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const semanticVectorDim = 256

type semanticEntry struct {
	ID     string    `json:"id"`
	Source string    `json:"source"` // memory | reflexion | symbol | thread
	Title  string    `json:"title"`
	Text   string    `json:"text"`
	Vector []float32 `json:"vector"`
}

type semanticIndexFile struct {
	SchemaVersion int             `json:"schemaVersion"`
	UpdatedAt     string          `json:"updatedAt"`
	Entries       []semanticEntry `json:"entries"`
}

type semanticHit struct {
	ID     string  `json:"id"`
	Source string  `json:"source"`
	Title  string  `json:"title"`
	Text   string  `json:"text"`
	Score  float64 `json:"score"`
}

// embedTextLocal produces a deterministic 256-dim L2-normalized feature-hashed vector
// combining word tokens, word bigrams, and character trigrams (100% offline, zero external APIs).
func embedTextLocal(text string) []float32 {
	vec := make([]float32, semanticVectorDim)
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return vec
	}
	addFeature := func(feat string, weight float64) {
		h := fnv.New64a()
		_, _ = h.Write([]byte(feat))
		sum := h.Sum64()
		idx := int(sum % semanticVectorDim)
		sign := 1.0
		if (sum>>8)&1 == 1 {
			sign = -1.0
		}
		vec[idx] += float32(sign * weight)
	}
	words := strings.FieldsFunc(lower, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_')
	})
	for i, w := range words {
		if len(w) < 2 {
			continue
		}
		addFeature("w:"+w, 1.8)
		if i+1 < len(words) && len(words[i+1]) >= 2 {
			addFeature("b:"+w+"_"+words[i+1], 1.1)
		}
		if len(w) >= 3 {
			for j := 0; j+3 <= len(w) && j < 18; j++ {
				addFeature("c:"+w[j:j+3], 0.45)
			}
		}
	}
	var norm float64
	for _, v := range vec {
		norm += float64(v) * float64(v)
	}
	if norm > 0 {
		inv := float32(1.0 / math.Sqrt(norm))
		for i := range vec {
			vec[i] *= inv
		}
	}
	return vec
}

func cosineSimilarity(a, b []float32) float64 {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	if n == 0 {
		return 0
	}
	var dot, na, nb float64
	for i := 0; i < n; i++ {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// fetchOllamaEmbedding optionally calls local Ollama /api/embeddings when explicitly requested.
func fetchOllamaEmbedding(ctx context.Context, model, text string) ([]float32, error) {
	if strings.TrimSpace(model) == "" {
		return nil, fmt.Errorf("missing embedding model")
	}
	c, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	payload, _ := json.Marshal(map[string]any{"model": model, "prompt": text})
	req, err := http.NewRequestWithContext(c, http.MethodPost, ollamaBase+"/api/embeddings", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("ollama embeddings HTTP %d", resp.StatusCode)
	}
	var out struct {
		Embedding []float32 `json:"embedding"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Embedding, nil
}

func semanticIndexPath(workspace string) string {
	return filepath.Join(strings.TrimSpace(workspace), ".crypton", "semantic_index.json")
}

func (s *Server) buildAndCacheSemanticIndex(ctx context.Context, workspace string) semanticIndexFile {
	entries := make([]semanticEntry, 0, 64)
	ws := strings.TrimSpace(workspace)
	if ws != "" {
		for _, f := range loadWorkspaceMemoryFacts(ws) {
			txt := strings.TrimSpace(f.Category + " " + f.Key + " " + f.Value + " " + f.Evidence)
			entries = append(entries, semanticEntry{
				ID:     "mem:" + f.Key,
				Source: "memory",
				Title:  f.Key,
				Text:   headTailTrim(f.Value, 220, 60),
				Vector: embedTextLocal(txt),
			})
		}
		for _, ls := range defaultReflexionStore.list(ws) {
			txt := strings.TrimSpace(ls.Pattern + " " + ls.Mistake + " " + ls.FixRule + " " + strings.Join(ls.Tags, " "))
			entries = append(entries, semanticEntry{
				ID:     "ref:" + ls.ID,
				Source: "reflexion",
				Title:  ls.Mistake,
				Text:   headTailTrim(ls.FixRule, 220, 60),
				Vector: embedTextLocal(txt),
			})
		}
		if s != nil {
			if idx, err := s.index.scan(ctx, ws, false); err == nil {
				limit := len(idx.Symbols)
				if limit > 300 {
					limit = 300
				}
				for i := 0; i < limit; i++ {
					sym := idx.Symbols[i]
					txt := sym.Kind + " " + sym.Name + " " + sym.Path
					entries = append(entries, semanticEntry{
						ID:     fmt.Sprintf("sym:%s:%d:%s", sym.Path, sym.Line, sym.Name),
						Source: "symbol",
						Title:  sym.Name,
						Text:   fmt.Sprintf("%s in %s:%d", sym.Kind, sym.Path, sym.Line),
						Vector: embedTextLocal(txt),
					})
				}
			}
		}
	}
	idxFile := semanticIndexFile{
		SchemaVersion: 1,
		UpdatedAt:     time.Now().UTC().Format(time.RFC3339),
		Entries:       entries,
	}
	if ws != "" {
		if b, err := json.MarshalIndent(idxFile, "", "  "); err == nil {
			p := semanticIndexPath(ws)
			_ = os.MkdirAll(filepath.Dir(p), 0o700)
			_ = atomicWriteJSONDurable(p, b)
		}
	}
	return idxFile
}

func (s *Server) semanticSearchWorkspace(ctx context.Context, workspace, query string, topK int) []semanticHit {
	if topK <= 0 {
		topK = 8
	}
	if topK > 30 {
		topK = 30
	}
	qVec := embedTextLocal(query)
	idxFile := s.buildAndCacheSemanticIndex(ctx, workspace)
	hits := make([]semanticHit, 0, len(idxFile.Entries))
	for _, ent := range idxFile.Entries {
		sc := cosineSimilarity(qVec, ent.Vector)
		if sc <= 0.08 {
			continue
		}
		hits = append(hits, semanticHit{
			ID:     ent.ID,
			Source: ent.Source,
			Title:  ent.Title,
			Text:   ent.Text,
			Score:  math.Round(sc*1000) / 1000,
		})
	}
	sort.Slice(hits, func(i, j int) bool {
		return hits[i].Score > hits[j].Score
	})
	if len(hits) > topK {
		hits = hits[:topK]
	}
	return hits
}

func semanticRecallToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "semantic_recall",
			"description": "Search workspace memory facts, Reflexion lessons, and code symbols using local offline vector embeddings (zero external API calls).",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "Natural language query."},
					"top_k": map[string]any{"type": "integer", "description": "Max results (default 8)."},
				},
				"required": []string{"query"},
			},
		},
	}
}

func (s *Server) handleAgentSemanticSearch(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	workspace := strings.TrimSpace(r.URL.Query().Get("workspace"))
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing q"})
		return
	}
	hits := s.semanticSearchWorkspace(r.Context(), workspace, q, 12)
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "query": q, "hits": hits})
}
