package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

type browserHandoffDecision struct {
	Action      string `json:"action"` // resume | cancel
	Note        string `json:"note,omitempty"`
	CookiesJSON string `json:"cookiesJson,omitempty"`
}

type pendingBrowserHandoff struct {
	ID           string `json:"id"`
	TurnID       string `json:"turnId,omitempty"`
	ThreadID     string `json:"threadId,omitempty"`
	URL          string `json:"url"`
	Reason       string `json:"reason"`
	Instructions string `json:"instructions,omitempty"`
	CreatedAt    string `json:"createdAt"`
	replyCh      chan browserHandoffDecision
}

type browserHandoffBroker struct {
	mu      sync.Mutex
	pending map[string]*pendingBrowserHandoff
	timeout time.Duration
}

var defaultBrowserHandoff = &browserHandoffBroker{
	pending: make(map[string]*pendingBrowserHandoff),
	timeout: 5 * time.Minute,
}

func newBrowserHandoffID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("handoff-%d", time.Now().UnixNano())
	}
	return "handoff-" + hex.EncodeToString(b[:])
}

func (b *browserHandoffBroker) create(turnID, threadID, urlStr, reason, instructions string) *pendingBrowserHandoff {
	h := &pendingBrowserHandoff{
		ID:           newBrowserHandoffID(),
		TurnID:       strings.TrimSpace(turnID),
		ThreadID:     strings.TrimSpace(threadID),
		URL:          strings.TrimSpace(urlStr),
		Reason:       strings.TrimSpace(reason),
		Instructions: strings.TrimSpace(instructions),
		CreatedAt:    time.Now().UTC().Format(time.RFC3339),
		replyCh:      make(chan browserHandoffDecision, 1),
	}
	b.mu.Lock()
	b.pending[h.ID] = h
	b.mu.Unlock()
	return h
}

func (b *browserHandoffBroker) wait(ctx context.Context, h *pendingBrowserHandoff) (browserHandoffDecision, error) {
	defer func() {
		b.mu.Lock()
		delete(b.pending, h.ID)
		b.mu.Unlock()
	}()
	waitFor := b.timeout
	if waitFor <= 0 {
		waitFor = 5 * time.Minute
	}
	timer := time.NewTimer(waitFor)
	defer timer.Stop()
	select {
	case dec := <-h.replyCh:
		if dec.Action == "" {
			dec.Action = "resume"
		}
		return dec, nil
	case <-ctx.Done():
		return browserHandoffDecision{Action: "cancel"}, fmt.Errorf("browser handoff cancelled")
	case <-timer.C:
		return browserHandoffDecision{Action: "cancel"}, fmt.Errorf("timed out waiting for user browser handoff")
	}
}

func (b *browserHandoffBroker) resolve(id string, dec browserHandoffDecision) bool {
	b.mu.Lock()
	h, ok := b.pending[strings.TrimSpace(id)]
	b.mu.Unlock()
	if !ok {
		return false
	}
	dec.Action = strings.ToLower(strings.TrimSpace(dec.Action))
	if dec.Action != "cancel" {
		dec.Action = "resume"
	}
	select {
	case h.replyCh <- dec:
		return true
	default:
		return false
	}
}

func (b *browserHandoffBroker) listPending() []pendingBrowserHandoff {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]pendingBrowserHandoff, 0, len(b.pending))
	for _, h := range b.pending {
		out = append(out, pendingBrowserHandoff{
			ID:           h.ID,
			TurnID:       h.TurnID,
			ThreadID:     h.ThreadID,
			URL:          h.URL,
			Reason:       h.Reason,
			Instructions: h.Instructions,
			CreatedAt:    h.CreatedAt,
		})
	}
	return out
}

func browserHandoffToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "browser_handoff",
			"description": "Pause automation and hand the browser session over to the human user so they can manually complete login, 2FA, SSO, or anti-bot verification. Never attempt to bypass logins or anti-bot gates automatically.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"url":          map[string]any{"type": "string", "description": "URL the user should open and interact with"},
					"reason":       map[string]any{"type": "string", "description": "Short reason (e.g. 'Login required', '2FA verification', 'Human check')"},
					"instructions": map[string]any{"type": "string", "description": "Clear steps for the user before clicking Resume Agent"},
				},
				"required": []string{"url", "reason"},
			},
		},
	}
}

func (s *Server) handleAgentBrowserHandoffList(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"pending": defaultBrowserHandoff.listPending(),
	})
}

func (s *Server) handleAgentBrowserHandoffResolve(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		ID          string `json:"id"`
		Action      string `json:"action"`
		Note        string `json:"note"`
		CookiesJSON string `json:"cookiesJson"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.ID) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing handoff id"})
		return
	}
	cookiesInjected := false
	if rawCookies := strings.TrimSpace(body.CookiesJSON); rawCookies != "" {
		var cookies []map[string]any
		if json.Unmarshal([]byte(rawCookies), &cookies) == nil && len(cookies) > 0 {
			defaultBrowserAgent.mu.Lock()
			cl := defaultBrowserAgent.client
			defaultBrowserAgent.mu.Unlock()
			if cl != nil {
				ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
				_, err := cl.call(ctx, "Network.setCookies", map[string]any{"cookies": cookies})
				cancel()
				if err == nil {
					cookiesInjected = true
				}
			}
		}
	}
	ok := defaultBrowserHandoff.resolve(body.ID, browserHandoffDecision{
		Action:      body.Action,
		Note:        strings.TrimSpace(body.Note),
		CookiesJSON: strings.TrimSpace(body.CookiesJSON),
	})
	if !ok {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Handoff request expired or already resolved"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "cookiesInjected": cookiesInjected})
}
