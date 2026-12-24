package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type memoryFact struct {
	ID        string `json:"id"`
	Category  string `json:"category"` // architecture | security_decision | false_positive | environment | convention
	Key       string `json:"key"`
	Value     string `json:"value"`
	Evidence  string `json:"evidence,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

var workspaceMemoryMu sync.Mutex

func normalizeMemoryCategory(cat string) string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "architecture", "security_decision", "false_positive", "environment", "convention":
		return strings.ToLower(strings.TrimSpace(cat))
	default:
		return "architecture"
	}
}

func workspaceMemoryFilePath(workspaceRoot string) (string, error) {
	dir, err := safeWorkspacePath(workspaceRoot, ".crypton")
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "memory.json"), nil
}

func loadWorkspaceMemoryFacts(workspaceRoot string) []memoryFact {
	if strings.TrimSpace(workspaceRoot) == "" {
		return nil
	}
	p, err := workspaceMemoryFilePath(workspaceRoot)
	if err != nil {
		return nil
	}
	workspaceMemoryMu.Lock()
	defer workspaceMemoryMu.Unlock()
	raw, _, err := readJSONWithBackupFallback(p)
	if err != nil {
		return nil
	}
	var facts []memoryFact
	if json.Unmarshal(raw, &facts) != nil {
		return nil
	}
	return facts
}

func upsertWorkspaceMemoryFact(workspaceRoot string, f memoryFact) (memoryFact, error) {
	if strings.TrimSpace(workspaceRoot) == "" {
		return memoryFact{}, fmt.Errorf("no workspace selected")
	}
	f.Key = strings.TrimSpace(f.Key)
	f.Value = strings.TrimSpace(f.Value)
	if f.Key == "" || f.Value == "" {
		return memoryFact{}, fmt.Errorf("remember_fact requires both key and value")
	}
	if len(f.Value) > 600 {
		f.Value = f.Value[:600]
	}
	f.Category = normalizeMemoryCategory(f.Category)
	f.Evidence = strings.TrimSpace(f.Evidence)
	if len(f.Evidence) > 240 {
		f.Evidence = f.Evidence[:240]
	}

	p, err := workspaceMemoryFilePath(workspaceRoot)
	if err != nil {
		return memoryFact{}, err
	}

	workspaceMemoryMu.Lock()
	defer workspaceMemoryMu.Unlock()

	var facts []memoryFact
	if raw, _, rerr := readJSONWithBackupFallback(p); rerr == nil {
		_ = json.Unmarshal(raw, &facts)
	}
	now := time.Now().Unix()
	updated := false
	for i := range facts {
		if strings.EqualFold(facts[i].Key, f.Key) && facts[i].Category == f.Category {
			facts[i].Value = f.Value
			if f.Evidence != "" {
				facts[i].Evidence = f.Evidence
			}
			facts[i].UpdatedAt = now
			f = facts[i]
			updated = true
			break
		}
	}
	if !updated {
		var nonce [3]byte
		_, _ = rand.Read(nonce[:])
		f.ID = "MEM-" + strings.ToUpper(hex.EncodeToString(nonce[:]))
		f.CreatedAt = now
		f.UpdatedAt = now
		facts = append(facts, f)
	}
	if len(facts) > 120 {
		sort.Slice(facts, func(i, j int) bool { return facts[i].UpdatedAt > facts[j].UpdatedAt })
		facts = facts[:120]
	}
	rawOut, err := json.MarshalIndent(facts, "", "  ")
	if err != nil {
		return memoryFact{}, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return memoryFact{}, err
	}
	if err := atomicWriteJSONDurable(p, rawOut); err != nil {
		return memoryFact{}, err
	}
	return f, nil
}

func deleteWorkspaceMemoryFact(workspaceRoot, id string) error {
	id = strings.ToUpper(strings.TrimSpace(id))
	if id == "" {
		return fmt.Errorf("missing memory id")
	}
	p, err := workspaceMemoryFilePath(workspaceRoot)
	if err != nil {
		return err
	}
	workspaceMemoryMu.Lock()
	defer workspaceMemoryMu.Unlock()
	raw, _, err := readJSONWithBackupFallback(p)
	if err != nil {
		return err
	}
	var facts []memoryFact
	if err := json.Unmarshal(raw, &facts); err != nil {
		return err
	}
	next := make([]memoryFact, 0, len(facts))
	found := false
	for _, f := range facts {
		if strings.EqualFold(f.ID, id) {
			found = true
			continue
		}
		next = append(next, f)
	}
	if !found {
		return fmt.Errorf("memory fact %q not found", id)
	}
	rawOut, _ := json.MarshalIndent(next, "", "  ")
	return atomicWriteJSONDurable(p, rawOut)
}

func recallWorkspaceMemoryText(workspaceRoot, query, category string) (string, string) {
	facts := loadWorkspaceMemoryFacts(workspaceRoot)
	if len(facts) == 0 {
		return "No persisted workspace memory facts found yet.", "0 facts"
	}
	q := strings.ToLower(strings.TrimSpace(query))
	cat := strings.ToLower(strings.TrimSpace(category))
	if cat == "all" {
		cat = ""
	}
	sort.Slice(facts, func(i, j int) bool { return facts[i].UpdatedAt > facts[j].UpdatedAt })

	var matched []memoryFact
	for _, f := range facts {
		if cat != "" && f.Category != cat {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(f.Key+" "+f.Value+" "+f.Evidence), q) {
			continue
		}
		matched = append(matched, f)
	}
	if len(matched) == 0 {
		return "No persisted workspace memory facts matched your filter.", "0 matches"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Persisted workspace memory (%d fact(s)):\n", len(matched))
	for _, f := range matched[:min(len(matched), 25)] {
		fmt.Fprintf(&sb, "- %s [%s] %s: %s", f.ID, f.Category, f.Key, f.Value)
		if f.Evidence != "" {
			fmt.Fprintf(&sb, " (ref: %s)", f.Evidence)
		}
		sb.WriteByte('\n')
	}
	return strings.TrimRight(sb.String(), "\n"), fmt.Sprintf("%d fact(s)", len(matched))
}

func renderWorkspaceMemoryPromptDigest(workspaceRoot string) string {
	facts := loadWorkspaceMemoryFacts(workspaceRoot)
	if len(facts) == 0 {
		return ""
	}
	sort.Slice(facts, func(i, j int) bool { return facts[i].UpdatedAt > facts[j].UpdatedAt })
	var sb strings.Builder
	sb.WriteString("Persistent workspace memory (.crypton/memory.json — verified across sessions):\n")
	for _, f := range facts[:min(len(facts), 12)] {
		line := fmt.Sprintf("- [%s] %s: %s\n", f.Category, f.Key, f.Value)
		if sb.Len()+len(line) > 1800 {
			break
		}
		sb.WriteString(line)
	}
	return strings.TrimRight(sb.String(), "\n")
}

func (s *Server) handleAgentMemory(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		facts := loadWorkspaceMemoryFacts(ws)
		sort.Slice(facts, func(i, j int) bool { return facts[i].UpdatedAt > facts[j].UpdatedAt })
		sendJSON(w, http.StatusOK, map[string]any{"facts": facts})
	case http.MethodPost:
		var body struct {
			Workspace string `json:"workspace"`
			Category  string `json:"category"`
			Key       string `json:"key"`
			Value     string `json:"value"`
			Evidence  string `json:"evidence"`
		}
		if err := readJSONBody(r, &body); err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request"})
			return
		}
		saved, err := upsertWorkspaceMemoryFact(body.Workspace, memoryFact{
			Category: body.Category,
			Key:      body.Key,
			Value:    body.Value,
			Evidence: body.Evidence,
		})
		if err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "fact": saved})
	case http.MethodDelete:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if err := deleteWorkspaceMemoryFact(ws, id); err != nil {
			sendJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		sendJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}
