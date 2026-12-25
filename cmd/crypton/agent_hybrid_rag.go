package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

type ragCodeChunk struct {
	ID        string       `json:"id"`
	Path      string       `json:"path"`
	Symbol    string       `json:"symbol"`
	Kind      string       `json:"kind"`
	StartLine int          `json:"startLine"`
	EndLine   int          `json:"endLine"`
	Text      string       `json:"text"`
	Tokens    []string     `json:"-"`
	Vec       [256]float32 `json:"-"`
	Imports   []string     `json:"imports,omitempty"`
}

type ragSearchHit struct {
	Path        string  `json:"path"`
	Symbol      string  `json:"symbol"`
	Kind        string  `json:"kind"`
	StartLine   int     `json:"startLine"`
	EndLine     int     `json:"endLine"`
	RRFScore    float64 `json:"rrfScore"`
	BM25Score   float64 `json:"bm25Score"`
	VectorScore float64 `json:"vectorScore"`
	Via         string  `json:"via"` // hybrid | caller
	Snippet     string  `json:"snippet"`
}

type ragSearchResponse struct {
	Query         string         `json:"query"`
	Workspace     string         `json:"workspace"`
	TotalChunks   int            `json:"totalChunks"`
	IndexedFiles  int            `json:"indexedFiles"`
	EmbedEngine   string         `json:"embedEngine"`
	DurationMs    int64          `json:"durationMs"`
	Hits          []ragSearchHit `json:"hits"`
	PackedContext string         `json:"packedContext"`
}

type hybridRAGIndex struct {
	Workspace    string
	Chunks       []ragCodeChunk
	IndexedFiles int
	DF           map[string]int
	AvgDocLen    float64
	BuiltAt      time.Time
}

type hybridRAGCache struct {
	mu      sync.RWMutex
	entries map[string]*hybridRAGIndex
}

var defaultHybridRAGCache = &hybridRAGCache{
	entries: make(map[string]*hybridRAGIndex),
}

func (c *hybridRAGCache) invalidate(workspace string) {
	key := strings.ToLower(strings.TrimSpace(workspace))
	if key == "" {
		return
	}
	c.mu.Lock()
	delete(c.entries, key)
	c.mu.Unlock()
}

var (
	reRAGImport = regexp.MustCompile(`(?m)^\s*(?:import\s+["']([^"']+)["']|from\s+["']?([a-zA-Z0-9_./-]+)["']?\s+import)`)
	ragSkipExts = map[string]bool{
		".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".ico": true,
		".woff": true, ".woff2": true, ".ttf": true, ".pdf": true, ".zip": true, ".exe": true,
		".dll": true, ".gguf": true, ".mp4": true, ".webm": true, ".lock": true,
	}
	ragSkipDirs = map[string]bool{
		".git": true, "node_modules": true, "dist": true, "build": true, ".next": true,
		"coverage": true, "vendor": true, "__pycache__": true, ".crypton": true,
	}
)

func splitCodeIdentifiers(s string) []string {
	var rawParts []string
	var cur strings.Builder
	runes := []rune(s)
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			if cur.Len() > 0 {
				rawParts = append(rawParts, cur.String())
				cur.Reset()
			}
			continue
		}
		if cur.Len() > 0 && unicode.IsUpper(r) {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				rawParts = append(rawParts, cur.String())
				cur.Reset()
			}
		}
		cur.WriteRune(unicode.ToLower(r))
	}
	if cur.Len() > 0 {
		rawParts = append(rawParts, cur.String())
	}
	out := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		if len(p) >= 2 {
			out = append(out, p)
		}
	}
	return out
}

func computeDenseVector(tokens []string) [256]float32 {
	var vec [256]float32
	if len(tokens) == 0 {
		return vec
	}
	addFeat := func(feat string, weight float32) {
		sum := sha256.Sum256([]byte(feat))
		idx := int(binary.LittleEndian.Uint16(sum[0:2])) % 256
		sign := float32(1.0)
		if sum[2]&1 == 1 {
			sign = -1.0
		}
		vec[idx] += sign * weight
	}
	for i, tok := range tokens {
		addFeat("u:"+tok, 1.0)
		if i+1 < len(tokens) {
			addFeat("b:"+tok+"_"+tokens[i+1], 0.65)
		}
	}
	var normSq float64
	for _, v := range vec {
		normSq += float64(v * v)
	}
	if normSq > 0 {
		inv := float32(1.0 / math.Sqrt(normSq))
		for i := range vec {
			vec[i] *= inv
		}
	}
	return vec
}

func cosineSim256(a, b [256]float32) float64 {
	var dot float64
	for i := 0; i < 256; i++ {
		dot += float64(a[i]) * float64(b[i])
	}
	return dot
}

func chunkWorkspaceFile(relPath, content string) []ragCodeChunk {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	if len(lines) == 0 {
		return nil
	}
	var imports []string
	for _, m := range reRAGImport.FindAllStringSubmatch(content, 16) {
		imp := strings.TrimSpace(m[1])
		if imp == "" {
			imp = strings.TrimSpace(m[2])
		}
		if imp != "" {
			imports = append(imports, imp)
		}
	}

	type declStart struct {
		line int
		kind string
		name string
	}
	var starts []declStart
	for i, ln := range lines {
		if m := declarations.FindStringSubmatch(ln); m != nil {
			starts = append(starts, declStart{line: i, kind: m[1], name: m[2]})
		}
	}

	makeChunk := func(sym, kind string, sLine, eLine int) ragCodeChunk {
		if eLine > len(lines) {
			eLine = len(lines)
		}
		if sLine < 0 {
			sLine = 0
		}
		if eLine <= sLine {
			return ragCodeChunk{}
		}
		body := strings.Join(lines[sLine:eLine], "\n")
		if len(body) > 2200 {
			body = body[:2200]
		}
		toks := splitCodeIdentifiers(relPath + " " + sym + " " + body)
		return ragCodeChunk{
			ID:        fmt.Sprintf("%s:%d-%d", relPath, sLine+1, eLine),
			Path:      relPath,
			Symbol:    sym,
			Kind:      kind,
			StartLine: sLine + 1,
			EndLine:   eLine,
			Text:      body,
			Tokens:    toks,
			Vec:       computeDenseVector(toks),
			Imports:   imports,
		}
	}

	var chunks []ragCodeChunk
	if len(starts) > 0 {
		for i, st := range starts {
			end := len(lines)
			if i+1 < len(starts) {
				end = starts[i+1].line
			}
			if end-st.line > 90 {
				end = st.line + 90
			}
			c := makeChunk(st.name, st.kind, st.line, end)
			if len(c.Tokens) > 0 {
				chunks = append(chunks, c)
			}
		}
	} else {
		const winSize = 60
		const step = 45
		for s := 0; s < len(lines); s += step {
			end := s + winSize
			if end > len(lines) {
				end = len(lines)
			}
			sym := fmt.Sprintf("block_L%d", s+1)
			c := makeChunk(sym, "block", s, end)
			if len(c.Tokens) > 0 {
				chunks = append(chunks, c)
			}
			if end == len(lines) {
				break
			}
		}
	}
	return chunks
}

func (c *hybridRAGCache) getOrBuild(ctx context.Context, workspace string) *hybridRAGIndex {
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		return nil
	}
	key := strings.ToLower(ws)
	c.mu.RLock()
	if existing, ok := c.entries[key]; ok && time.Since(existing.BuiltAt) < 45*time.Second {
		c.mu.RUnlock()
		return existing
	}
	c.mu.RUnlock()

	var chunks []ragCodeChunk
	fileCount := 0
	const maxFiles = 320
	const maxBytes = 128 * 1024

	_ = filepath.WalkDir(ws, func(path string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return nil
		}
		if d.IsDir() {
			if ragSkipDirs[strings.ToLower(d.Name())] {
				return filepath.SkipDir
			}
			return nil
		}
		if fileCount >= maxFiles {
			return fs.SkipAll
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ragSkipExts[ext] || strings.HasSuffix(d.Name(), ".min.js") {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil || info.Size() == 0 || info.Size() > maxBytes {
			return nil
		}
		raw, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		rel, _ := filepath.Rel(ws, path)
		rel = filepath.ToSlash(rel)
		fileCount++
		chunks = append(chunks, chunkWorkspaceFile(rel, string(raw))...)
		return nil
	})

	df := make(map[string]int)
	totalLen := 0
	for _, ch := range chunks {
		totalLen += len(ch.Tokens)
		seen := map[string]bool{}
		for _, tok := range ch.Tokens {
			if !seen[tok] {
				seen[tok] = true
				df[tok]++
			}
		}
	}
	avgLen := 1.0
	if len(chunks) > 0 {
		avgLen = float64(totalLen) / float64(len(chunks))
		if avgLen < 1.0 {
			avgLen = 1.0
		}
	}
	idx := &hybridRAGIndex{
		Workspace:    ws,
		Chunks:       chunks,
		IndexedFiles: fileCount,
		DF:           df,
		AvgDocLen:    avgLen,
		BuiltAt:      time.Now(),
	}
	c.mu.Lock()
	c.entries[key] = idx
	c.mu.Unlock()
	return idx
}

func bm25ScoreChunk(queryTokens []string, ch ragCodeChunk, avgDocLen float64, df map[string]int, totalDocs int) float64 {
	if len(queryTokens) == 0 || len(ch.Tokens) == 0 || totalDocs == 0 {
		return 0
	}
	tf := make(map[string]int, len(ch.Tokens))
	for _, tok := range ch.Tokens {
		tf[tok]++
	}
	const k1 = 1.5
	const b = 0.75
	dl := float64(len(ch.Tokens))
	score := 0.0
	seen := map[string]bool{}
	for _, qt := range queryTokens {
		if seen[qt] {
			continue
		}
		seen[qt] = true
		f := float64(tf[qt])
		if f == 0 {
			continue
		}
		docFreq := float64(df[qt])
		idf := math.Log(1.0 + (float64(totalDocs)-docFreq+0.5)/(docFreq+0.5))
		num := f * (k1 + 1.0)
		den := f + k1*(1.0-b+b*(dl/avgDocLen))
		score += idf * (num / den)
	}
	return score
}

func packRAGHits(hits []ragSearchHit, maxTokens int) string {
	if len(hits) == 0 {
		return ""
	}
	if maxTokens <= 0 {
		maxTokens = 600
	}
	budget := maxTokens * 4
	var sb strings.Builder
	for _, h := range hits {
		entry := fmt.Sprintf("[%s:%d-%d | %s (%s)]\n%s\n\n", h.Path, h.StartLine, h.EndLine, h.Symbol, h.Via, h.Snippet)
		if sb.Len()+len(entry) > budget && sb.Len() > 0 {
			break
		}
		sb.WriteString(entry)
	}
	return strings.TrimSpace(sb.String())
}

func searchHybridCodeRAG(ctx context.Context, workspace, query string, topK, maxTokens int, includeCallers bool) ragSearchResponse {
	start := time.Now()
	if topK <= 0 {
		topK = 8
	}
	if topK > 24 {
		topK = 24
	}
	resp := ragSearchResponse{
		Query:       query,
		Workspace:   workspace,
		EmbedEngine: "offline-hash-256d+bm25+rrf",
		Hits:        []ragSearchHit{},
	}
	idx := defaultHybridRAGCache.getOrBuild(ctx, workspace)
	if idx == nil || len(idx.Chunks) == 0 {
		resp.DurationMs = time.Since(start).Milliseconds()
		return resp
	}
	resp.TotalChunks = len(idx.Chunks)
	resp.IndexedFiles = idx.IndexedFiles

	qTokens := splitCodeIdentifiers(query)
	qVec := computeDenseVector(qTokens)

	type scoredItem struct {
		idx  int
		bm25 float64
		vec  float64
		rrf  float64
	}
	items := make([]scoredItem, len(idx.Chunks))
	for i, ch := range idx.Chunks {
		items[i] = scoredItem{
			idx:  i,
			bm25: bm25ScoreChunk(qTokens, ch, idx.AvgDocLen, idx.DF, len(idx.Chunks)),
			vec:  cosineSim256(qVec, ch.Vec),
		}
	}

	// BM25 rank order
	bmOrder := make([]int, len(items))
	for i := range bmOrder {
		bmOrder[i] = i
	}
	sort.Slice(bmOrder, func(i, j int) bool { return items[bmOrder[i]].bm25 > items[bmOrder[j]].bm25 })
	for rank, idxPos := range bmOrder {
		if items[idxPos].bm25 > 0 {
			items[idxPos].rrf += 1.0 / float64(60+rank+1)
		}
	}

	// Vector rank order
	vecOrder := make([]int, len(items))
	for i := range vecOrder {
		vecOrder[i] = i
	}
	sort.Slice(vecOrder, func(i, j int) bool { return items[vecOrder[i]].vec > items[vecOrder[j]].vec })
	for rank, idxPos := range vecOrder {
		if items[idxPos].vec > 0.05 {
			items[idxPos].rrf += 1.0 / float64(60+rank+1)
		}
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].rrf != items[j].rrf {
			return items[i].rrf > items[j].rrf
		}
		return items[i].bm25 > items[j].bm25
	})

	used := map[string]bool{}
	var hits []ragSearchHit
	var topSymbols []string
	for _, it := range items {
		if len(hits) >= topK {
			break
		}
		if it.rrf <= 0 {
			break
		}
		ch := idx.Chunks[it.idx]
		used[ch.ID] = true
		snip := ch.Text
		if len(snip) > 420 {
			snip = snip[:420] + "\n..."
		}
		hits = append(hits, ragSearchHit{
			Path:        ch.Path,
			Symbol:      ch.Symbol,
			Kind:        ch.Kind,
			StartLine:   ch.StartLine,
			EndLine:     ch.EndLine,
			RRFScore:    it.rrf,
			BM25Score:   it.bm25,
			VectorScore: it.vec,
			Via:         "hybrid",
			Snippet:     snip,
		})
		if ch.Kind != "block" && len(ch.Symbol) >= 4 && len(topSymbols) < 3 {
			topSymbols = append(topSymbols, ch.Symbol)
		}
	}

	// 1-hop caller expansion (tag already-matched callers and append unranked callers)
	if includeCallers && len(topSymbols) > 0 {
		for hi := 1; hi < len(hits); hi++ {
			for _, sym := range topSymbols {
				if sym != hits[hi].Symbol && strings.Contains(hits[hi].Snippet, sym) {
					if !strings.Contains(hits[hi].Via, "caller") {
						hits[hi].Via = hits[hi].Via + "+caller"
					}
					break
				}
			}
		}
		addedCallers := 0
		for _, ch := range idx.Chunks {
			if used[ch.ID] || addedCallers >= 3 {
				continue
			}
			for _, sym := range topSymbols {
				if sym != ch.Symbol && strings.Contains(ch.Text, sym) {
					used[ch.ID] = true
					snip := ch.Text
					if len(snip) > 320 {
						snip = snip[:320] + "\n..."
					}
					hits = append(hits, ragSearchHit{
						Path:      ch.Path,
						Symbol:    ch.Symbol,
						Kind:      ch.Kind,
						StartLine: ch.StartLine,
						EndLine:   ch.EndLine,
						RRFScore:  0.008,
						Via:       "caller",
						Snippet:   snip,
					})
					addedCallers++
					break
				}
			}
		}
	}

	resp.Hits = hits
	resp.PackedContext = packRAGHits(hits, maxTokens)
	resp.DurationMs = time.Since(start).Milliseconds()
	return resp
}

func codeRAGToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "code_rag",
			"description": "Hybrid AST-chunked code retrieval combining BM25 lexical ranking, offline 256-dim dense embeddings, Reciprocal Rank Fusion (RRF), and 1-hop caller expansion.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":           map[string]any{"type": "string"},
					"max_tokens":      map[string]any{"type": "integer", "description": "Context packing budget in tokens (default 600)"},
					"include_callers": map[string]any{"type": "boolean", "description": "Include 1-hop caller chunks (default true)"},
				},
				"required": []string{"query"},
			},
		},
	}
}

func (s *Server) handleAgentRAGSearch(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	ws := ""
	q := ""
	topK := 8
	maxTok := 600
	callers := true
	if r.Method == http.MethodGet {
		ws = strings.TrimSpace(r.URL.Query().Get("workspace"))
		q = strings.TrimSpace(r.URL.Query().Get("q"))
	} else if r.Method == http.MethodPost {
		var body struct {
			Workspace      string `json:"workspace"`
			Query          string `json:"query"`
			TopK           int    `json:"topK"`
			MaxTokens      int    `json:"maxTokens"`
			IncludeCallers *bool  `json:"includeCallers"`
		}
		if err := readJSONBody(r, &body); err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
			return
		}
		ws = strings.TrimSpace(body.Workspace)
		q = strings.TrimSpace(body.Query)
		if body.TopK > 0 {
			topK = body.TopK
		}
		if body.MaxTokens > 0 {
			maxTok = body.MaxTokens
		}
		if body.IncludeCallers != nil {
			callers = *body.IncludeCallers
		}
	} else {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	if ws == "" || q == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "workspace and query are required"})
		return
	}
	res := searchHybridCodeRAG(r.Context(), ws, q, topK, maxTok, callers)
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})
}

func (s *Server) handleAgentRAGStatus(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	idx := defaultHybridRAGCache.getOrBuild(r.Context(), ws)
	if idx == nil {
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "indexedFiles": 0, "totalChunks": 0})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"workspace":    idx.Workspace,
		"indexedFiles": idx.IndexedFiles,
		"totalChunks":  len(idx.Chunks),
		"embedEngine":  "offline-hash-256d+bm25+rrf",
	})
}
