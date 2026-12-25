package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

type pendingUserQuestion struct {
	ID            string   `json:"questionId"`
	TurnID        string   `json:"turnId"`
	Question      string   `json:"question"`
	Options       []string `json:"options,omitempty"`
	AllowFreeText bool     `json:"allowFreeText"`
	replyCh       chan string
}

type askUserBroker struct {
	mu      sync.Mutex
	pending map[string]*pendingUserQuestion
	timeout time.Duration
}

var defaultAskUserBroker = &askUserBroker{
	pending: make(map[string]*pendingUserQuestion),
	timeout: 120 * time.Second,
}

func (b *askUserBroker) create(turnID, question string, options []string, allowFreeText bool) *pendingUserQuestion {
	id := fmt.Sprintf("ask-%d", time.Now().UnixNano()/1e3)
	q := &pendingUserQuestion{
		ID:            id,
		TurnID:        turnID,
		Question:      strings.TrimSpace(question),
		Options:       options,
		AllowFreeText: allowFreeText,
		replyCh:       make(chan string, 1),
	}
	b.mu.Lock()
	b.pending[id] = q
	b.mu.Unlock()
	return q
}

func (b *askUserBroker) wait(ctx context.Context, q *pendingUserQuestion) (string, error) {
	defer func() {
		b.mu.Lock()
		delete(b.pending, q.ID)
		b.mu.Unlock()
	}()
	waitFor := b.timeout
	if waitFor <= 0 {
		waitFor = 120 * time.Second
	}
	timer := time.NewTimer(waitFor)
	defer timer.Stop()
	select {
	case ans := <-q.replyCh:
		return strings.TrimSpace(ans), nil
	case <-ctx.Done():
		return "", fmt.Errorf("question cancelled")
	case <-timer.C:
		return "", fmt.Errorf("timed out waiting for user answer")
	}
}

func (b *askUserBroker) answer(questionID, response string) bool {
	b.mu.Lock()
	q, ok := b.pending[strings.TrimSpace(questionID)]
	b.mu.Unlock()
	if !ok {
		return false
	}
	select {
	case q.replyCh <- response:
		return true
	default:
		return false
	}
}

func (b *askUserBroker) listPending() []pendingUserQuestion {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]pendingUserQuestion, 0, len(b.pending))
	for _, q := range b.pending {
		opts := make([]string, len(q.Options))
		copy(opts, q.Options)
		out = append(out, pendingUserQuestion{
			ID:            q.ID,
			TurnID:        q.TurnID,
			Question:      q.Question,
			Options:       opts,
			AllowFreeText: q.AllowFreeText,
		})
	}
	return out
}

func askUserToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "ask_user",
			"description": "Pause the agent turn and ask the user a focused clarifying question with optional clickable choices when real ambiguity blocks progress.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"question":        map[string]any{"type": "string", "description": "Clear, concise question for the user"},
					"options":         map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": "Optional quick-reply options"},
					"allow_free_text": map[string]any{"type": "boolean", "description": "Allow a custom text answer (default true)"},
				},
				"required": []string{"question"},
			},
		},
	}
}

func (s *Server) handleAgentAskUserAnswer(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		QuestionID string `json:"questionId"`
		Answer     string `json:"answer"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.QuestionID) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing questionId"})
		return
	}
	ok := defaultAskUserBroker.answer(body.QuestionID, body.Answer)
	if !ok {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Question expired or already answered"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true})
}
