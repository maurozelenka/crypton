package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type reflexionLesson struct {
	ID        string   `json:"id"`
	Workspace string   `json:"workspace,omitempty"`
	Pattern   string   `json:"pattern"`
	Mistake   string   `json:"mistake"`
	FixRule   string   `json:"fixRule"`
	VerifyCmd string   `json:"verifyCmd,omitempty"`
	Model     string   `json:"model,omitempty"`
	Tags      []string `json:"tags,omitempty"`
	Wins      int      `json:"wins"`
	CreatedAt string   `json:"createdAt"`
	UpdatedAt string   `json:"updatedAt"`
}

type reflexionStore struct {
	mu      sync.Mutex
	loaded  map[string]bool
	byScope map[string][]reflexionLesson
}

var defaultReflexionStore = &reflexionStore{
	loaded:  make(map[string]bool),
	byScope: make(map[string][]reflexionLesson),
}

func reflexionFilePath(workspace string) string {
	ws := strings.TrimSpace(workspace)
	if ws != "" {
		return filepath.Join(ws, ".crypton", "reflexion_lessons.json")
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		return ""
	}
	return filepath.Join(cfgDir, "crypton", "reflexion_global.json")
}

func reflexionScopeKey(workspace string) string {
	return strings.ToLower(strings.TrimSpace(workspace))
}

func (rs *reflexionStore) loadLocked(workspace string) []reflexionLesson {
	key := reflexionScopeKey(workspace)
	if rs.loaded[key] {
		return rs.byScope[key]
	}
	rs.loaded[key] = true
	p := reflexionFilePath(workspace)
	if p == "" {
		return nil
	}
	raw, _, err := readJSONWithBackupFallback(p)
	if err != nil {
		return nil
	}
	var saved []reflexionLesson
	if json.Unmarshal(raw, &saved) == nil {
		rs.byScope[key] = saved
	}
	return rs.byScope[key]
}

func (rs *reflexionStore) saveLocked(workspace string) {
	p := reflexionFilePath(workspace)
	if p == "" {
		return
	}
	key := reflexionScopeKey(workspace)
	items := rs.byScope[key]
	raw, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	_ = atomicWriteJSONDurable(p, raw)
}

func (rs *reflexionStore) list(workspace string) []reflexionLesson {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	items := rs.loadLocked(workspace)
	cp := make([]reflexionLesson, len(items))
	copy(cp, items)
	return cp
}

func (rs *reflexionStore) upsert(workspace string, l reflexionLesson) reflexionLesson {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	items := rs.loadLocked(workspace)
	now := time.Now().UTC().Format(time.RFC3339)
	l.Workspace = strings.TrimSpace(workspace)
	l.Pattern = strings.TrimSpace(l.Pattern)
	l.Mistake = strings.TrimSpace(l.Mistake)
	l.FixRule = strings.TrimSpace(l.FixRule)
	if l.Wins <= 0 {
		l.Wins = 1
	}
	normPat := strings.ToLower(l.Pattern)
	normFix := strings.ToLower(l.FixRule)
	for i := range items {
		if strings.ToLower(items[i].Pattern) == normPat && strings.ToLower(items[i].FixRule) == normFix {
			items[i].Wins++
			items[i].UpdatedAt = now
			if l.Mistake != "" {
				items[i].Mistake = l.Mistake
			}
			if l.VerifyCmd != "" {
				items[i].VerifyCmd = l.VerifyCmd
			}
			rs.byScope[reflexionScopeKey(workspace)] = items
			rs.saveLocked(workspace)
			return items[i]
		}
	}
	if strings.TrimSpace(l.ID) == "" {
		l.ID = fmt.Sprintf("ref-%d", time.Now().UnixNano()/1e3)
	}
	if l.CreatedAt == "" {
		l.CreatedAt = now
	}
	l.UpdatedAt = now
	items = append([]reflexionLesson{l}, items...)
	if len(items) > 80 {
		sort.Slice(items, func(i, j int) bool {
			if items[i].Wins != items[j].Wins {
				return items[i].Wins > items[j].Wins
			}
			return items[i].UpdatedAt > items[j].UpdatedAt
		})
		items = items[:80]
	}
	rs.byScope[reflexionScopeKey(workspace)] = items
	rs.saveLocked(workspace)
	return l
}

func (rs *reflexionStore) delete(workspace, id string) bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	key := reflexionScopeKey(workspace)
	items := rs.loadLocked(workspace)
	for i := range items {
		if items[i].ID == id {
			rs.byScope[key] = append(items[:i], items[i+1:]...)
			rs.saveLocked(workspace)
			return true
		}
	}
	return false
}

var reLessonToken = regexp.MustCompile(`[a-zA-Z0-9_.-]{3,}`)

func extractLessonTags(text string) []string {
	seen := map[string]bool{}
	var tags []string
	for _, tok := range reLessonToken.FindAllString(strings.ToLower(text), -1) {
		switch tok {
		case "the", "and", "for", "with", "that", "this", "from", "para", "con", "los", "las", "una", "error", "failed":
			continue
		}
		if seen[tok] {
			continue
		}
		seen[tok] = true
		tags = append(tags, tok)
		if len(tags) >= 8 {
			break
		}
	}
	return tags
}

func distillLessonFromRecovery(workspace, prompt, model, verifyCmd, failedErr, winningSummary string) reflexionLesson {
	pattern := headTailTrim(strings.TrimSpace(prompt), 120, 40)
	mistake := headTailTrim(strings.TrimSpace(failedErr), 140, 80)
	if mistake == "" {
		mistake = "Initial attempt failed verification or quality gate."
	}
	fixRule := headTailTrim(strings.TrimSpace(winningSummary), 180, 60)
	if fixRule == "" {
		fixRule = "Re-check failing verification output and apply a minimal targeted fix before finishing."
	}
	lesson := reflexionLesson{
		Pattern:   pattern,
		Mistake:   mistake,
		FixRule:   fixRule,
		VerifyCmd: strings.TrimSpace(verifyCmd),
		Model:     strings.TrimSpace(model),
		Tags:      extractLessonTags(prompt + " " + failedErr),
		Wins:      1,
	}
	return defaultReflexionStore.upsert(workspace, lesson)
}

func renderReflexionLessonsPromptDigest(workspace, task string) string {
	lessons := defaultReflexionStore.list(workspace)
	if len(lessons) == 0 {
		return ""
	}
	taskLower := strings.ToLower(task)
	taskTokens := map[string]bool{}
	for _, tok := range reLessonToken.FindAllString(taskLower, -1) {
		taskTokens[tok] = true
	}
	type scoredLesson struct {
		lesson reflexionLesson
		score  int
	}
	scored := make([]scoredLesson, 0, len(lessons))
	for _, l := range lessons {
		sc := l.Wins
		for _, tag := range l.Tags {
			if taskTokens[tag] {
				sc += 4
			}
		}
		for _, tok := range reLessonToken.FindAllString(strings.ToLower(l.Pattern), -1) {
			if taskTokens[tok] {
				sc += 2
			}
		}
		scored = append(scored, scoredLesson{lesson: l, score: sc})
	}
	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].lesson.UpdatedAt > scored[j].lesson.UpdatedAt
	})
	var sb strings.Builder
	sb.WriteString("[VERIFIED WORKSPACE LESSONS - AVOID PAST MISTAKES]\n")
	added := 0
	for _, item := range scored {
		if added >= 4 {
			break
		}
		line := fmt.Sprintf("- Avoid: %s | Rule: %s", item.lesson.Mistake, item.lesson.FixRule)
		if item.lesson.VerifyCmd != "" {
			line += fmt.Sprintf(" (verify: `%s`)", item.lesson.VerifyCmd)
		}
		line += "\n"
		if sb.Len()+len(line) > 1400 {
			break
		}
		sb.WriteString(line)
		added++
	}
	if added == 0 {
		return ""
	}
	return strings.TrimRight(sb.String(), "\n")
}

// Trajectory store for DPO/SFT fine-tuning export.
type trajectoryRecord struct {
	ID             string `json:"id"`
	Timestamp      string `json:"timestamp"`
	Mode           string `json:"mode"`
	Workspace      string `json:"workspace,omitempty"`
	Prompt         string `json:"prompt"`
	ChosenModel    string `json:"chosenModel"`
	ChosenOutput   string `json:"chosenOutput"`
	ChosenDiff     string `json:"chosenDiff,omitempty"`
	ChosenScore    int    `json:"chosenScore"`
	RejectedModel  string `json:"rejectedModel,omitempty"`
	RejectedOutput string `json:"rejectedOutput,omitempty"`
	RejectedScore  int    `json:"rejectedScore,omitempty"`
	Verified       bool   `json:"verified"`
}

var (
	reTrajSecretSK     = regexp.MustCompile(`sk-[A-Za-z0-9_-]{16,}`)
	reTrajSecretGHP    = regexp.MustCompile(`ghp_[A-Za-z0-9]{16,}`)
	reTrajSecretBearer = regexp.MustCompile(`(?i)Bearer\s+[A-Za-z0-9._\-]{16,}`)
	reTrajSecretAWS    = regexp.MustCompile(`AKIA[0-9A-Z]{16}`)
	reTrajSecretPEM    = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`)
)

func redactTrajectoryText(s string) string {
	if s == "" {
		return ""
	}
	s = reTrajSecretPEM.ReplaceAllString(s, "[REDACTED_PRIVATE_KEY]")
	s = reTrajSecretSK.ReplaceAllString(s, "[REDACTED_API_KEY]")
	s = reTrajSecretGHP.ReplaceAllString(s, "[REDACTED_GH_TOKEN]")
	s = reTrajSecretBearer.ReplaceAllString(s, "Bearer [REDACTED]")
	s = reTrajSecretAWS.ReplaceAllString(s, "[REDACTED_AWS_KEY]")
	return s
}

type trajectoryStore struct {
	mu sync.Mutex
}

var defaultTrajectoryStore = &trajectoryStore{}

func trajectoryFilePath(workspace string) string {
	ws := strings.TrimSpace(workspace)
	if ws != "" {
		return filepath.Join(ws, ".crypton", "trajectories.jsonl")
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		return ""
	}
	return filepath.Join(cfgDir, "crypton", "trajectories.jsonl")
}

func (ts *trajectoryStore) record(workspace string, rec trajectoryRecord) {
	p := trajectoryFilePath(workspace)
	if p == "" {
		return
	}
	if rec.ID == "" {
		rec.ID = fmt.Sprintf("tr-%d", time.Now().UnixNano()/1e3)
	}
	if rec.Timestamp == "" {
		rec.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	rec.Workspace = strings.TrimSpace(workspace)
	rec.Prompt = redactTrajectoryText(rec.Prompt)
	rec.ChosenOutput = redactTrajectoryText(rec.ChosenOutput)
	rec.ChosenDiff = redactTrajectoryText(rec.ChosenDiff)
	rec.RejectedOutput = redactTrajectoryText(rec.RejectedOutput)

	ts.mu.Lock()
	defer ts.mu.Unlock()
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	var lines []string
	if raw, err := os.ReadFile(p); err == nil {
		for _, ln := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
			if strings.TrimSpace(ln) != "" {
				lines = append(lines, ln)
			}
		}
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return
	}
	lines = append(lines, string(b))
	if len(lines) > 500 {
		lines = lines[len(lines)-500:]
	}
	_ = atomicWriteJSONDurable(p, []byte(strings.Join(lines, "\n")+"\n"))
}

func (ts *trajectoryStore) list(workspace string) []trajectoryRecord {
	p := trajectoryFilePath(workspace)
	if p == "" {
		return nil
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var out []trajectoryRecord
	for _, ln := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		var rec trajectoryRecord
		if json.Unmarshal([]byte(ln), &rec) == nil {
			out = append(out, rec)
		}
	}
	return out
}

func (ts *trajectoryStore) exportDPO(workspace string) string {
	recs := ts.list(workspace)
	var sb strings.Builder
	for _, r := range recs {
		if strings.TrimSpace(r.ChosenOutput) == "" || strings.TrimSpace(r.RejectedOutput) == "" {
			continue
		}
		b, err := json.Marshal(map[string]any{
			"prompt":   r.Prompt,
			"chosen":   r.ChosenOutput,
			"rejected": r.RejectedOutput,
			"metadata": map[string]any{
				"id":            r.ID,
				"mode":          r.Mode,
				"chosenModel":   r.ChosenModel,
				"chosenScore":   r.ChosenScore,
				"rejectedModel": r.RejectedModel,
				"rejectedScore": r.RejectedScore,
				"verified":      r.Verified,
				"timestamp":     r.Timestamp,
			},
		})
		if err == nil {
			sb.Write(b)
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

func (ts *trajectoryStore) exportSFT(workspace string) string {
	recs := ts.list(workspace)
	var sb strings.Builder
	for _, r := range recs {
		if strings.TrimSpace(r.ChosenOutput) == "" || (!r.Verified && r.ChosenScore < 65) {
			continue
		}
		b, err := json.Marshal(map[string]any{
			"messages": []map[string]string{
				{"role": "user", "content": r.Prompt},
				{"role": "assistant", "content": r.ChosenOutput},
			},
			"metadata": map[string]any{
				"id":       r.ID,
				"mode":     r.Mode,
				"model":    r.ChosenModel,
				"score":    r.ChosenScore,
				"verified": r.Verified,
			},
		})
		if err == nil {
			sb.Write(b)
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

func (ts *trajectoryStore) exportRawJSONL(workspace string) string {
	recs := ts.list(workspace)
	var sb strings.Builder
	for _, r := range recs {
		if b, err := json.Marshal(r); err == nil {
			sb.Write(b)
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

func (s *Server) handleAgentReflexion(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		sendJSON(w, http.StatusOK, map[string]any{"lessons": defaultReflexionStore.list(ws)})
	case http.MethodPost:
		var body struct {
			Workspace string   `json:"workspace"`
			Pattern   string   `json:"pattern"`
			Mistake   string   `json:"mistake"`
			FixRule   string   `json:"fixRule"`
			VerifyCmd string   `json:"verifyCmd"`
			Model     string   `json:"model"`
			Tags      []string `json:"tags"`
		}
		if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.FixRule) == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing fixRule"})
			return
		}
		if strings.TrimSpace(body.Pattern) == "" {
			body.Pattern = body.FixRule
		}
		saved := defaultReflexionStore.upsert(body.Workspace, reflexionLesson{
			Pattern:   body.Pattern,
			Mistake:   body.Mistake,
			FixRule:   body.FixRule,
			VerifyCmd: body.VerifyCmd,
			Model:     body.Model,
			Tags:      body.Tags,
		})
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "lesson": saved})
	case http.MethodDelete:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing id"})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": defaultReflexionStore.delete(ws, id)})
	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func (s *Server) handleAgentTrajectories(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	recs := defaultTrajectoryStore.list(ws)
	dpoPairs := 0
	verified := 0
	for _, rec := range recs {
		if strings.TrimSpace(rec.ChosenOutput) != "" && strings.TrimSpace(rec.RejectedOutput) != "" {
			dpoPairs++
		}
		if rec.Verified {
			verified++
		}
	}
	recent := recs
	if len(recent) > 10 {
		recent = recent[len(recent)-10:]
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"count":         len(recs),
		"dpoPairs":      dpoPairs,
		"verifiedCount": verified,
		"recent":        recent,
	})
}

func (s *Server) handleAgentTrajectoriesExport(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "dpo"
	}
	var payload string
	switch format {
	case "dpo":
		payload = defaultTrajectoryStore.exportDPO(ws)
	case "sft":
		payload = defaultTrajectoryStore.exportSFT(ws)
	case "jsonl":
		payload = defaultTrajectoryStore.exportRawJSONL(ws)
	default:
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Unsupported format; use dpo, sft, or jsonl"})
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="crypton-%s.jsonl"`, format))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(payload))
}
