package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

type mobilePairSession struct {
	Code      string    `json:"code"`
	DeviceID  string    `json:"deviceId,omitempty"`
	SecretKey string    `json:"-"`
	Token     string    `json:"-"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type mobileRelayManager struct {
	mu       sync.Mutex
	pairings map[string]*mobilePairSession // code -> session
	tokens   map[string]*mobilePairSession // token -> session
}

var defaultMobileRelay = &mobileRelayManager{
	pairings: make(map[string]*mobilePairSession),
	tokens:   make(map[string]*mobilePairSession),
}

func (m *mobileRelayManager) createPairing() *mobilePairSession {
	cb := make([]byte, 3)
	_, _ = rand.Read(cb)
	code := strings.ToUpper(hex.EncodeToString(cb))
	kb := make([]byte, 32)
	_, _ = rand.Read(kb)
	sess := &mobilePairSession{
		Code:      code,
		SecretKey: hex.EncodeToString(kb),
		ExpiresAt: time.Now().Add(10 * time.Minute),
	}
	m.mu.Lock()
	m.pairings[code] = sess
	m.mu.Unlock()
	return sess
}

func computeDPoPProof(secretKey, method, path, timestamp string) string {
	mac := hmac.New(sha256.New, []byte(secretKey))
	mac.Write([]byte(strings.ToUpper(method) + "\n" + path + "\n" + timestamp))
	return hex.EncodeToString(mac.Sum(nil))
}

func (m *mobileRelayManager) exchangeCode(code, deviceID string) (token string, secretKey string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sess, ok := m.pairings[strings.ToUpper(strings.TrimSpace(code))]
	if !ok || time.Now().After(sess.ExpiresAt) {
		return "", "", fmt.Errorf("invalid or expired pairing code")
	}
	tb := make([]byte, 24)
	_, _ = rand.Read(tb)
	token = "mob_" + hex.EncodeToString(tb)
	sess.DeviceID = strings.TrimSpace(deviceID)
	sess.Token = token
	delete(m.pairings, sess.Code)
	m.tokens[token] = sess
	return token, sess.SecretKey, nil
}

func (m *mobileRelayManager) verifyDPoP(token, method, path, timestamp, proof string) bool {
	m.mu.Lock()
	sess, ok := m.tokens[strings.TrimSpace(token)]
	m.mu.Unlock()
	if !ok {
		return false
	}
	expected := computeDPoPProof(sess.SecretKey, method, path, timestamp)
	return hmac.Equal([]byte(strings.ToLower(proof)), []byte(expected))
}

func (s *Server) handleMobilePair(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	sess := defaultMobileRelay.createPairing()
	sendJSON(w, http.StatusOK, map[string]any{
		"code":      sess.Code,
		"expiresAt": sess.ExpiresAt.UTC().Format(time.RFC3339),
		"mobileUrl": "/mobile",
	})
}

func (s *Server) handleMobileToken(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code     string `json:"code"`
		DeviceID string `json:"deviceId"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	token, secret, err := defaultMobileRelay.exchangeCode(body.Code, body.DeviceID)
	if err != nil {
		sendJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"token": token, "dpopSecret": secret})
}

func (s *Server) handleMobileStatus(w http.ResponseWriter, r *http.Request) {
	auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	ts := r.Header.Get("X-DPoP-Timestamp")
	proof := r.Header.Get("X-DPoP-Proof")
	if !localRequest(r) && !defaultMobileRelay.verifyDPoP(auth, r.Method, r.URL.Path, ts, proof) {
		sendJSON(w, http.StatusUnauthorized, map[string]string{"error": "Valid DPoP proof required"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"runs":    defaultOrchestrator.list("", 10),
		"metrics": defaultObservability.metricsSnapshot(),
	})
}

func (s *Server) handleMobileApprove(w http.ResponseWriter, r *http.Request) {
	auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	ts := r.Header.Get("X-DPoP-Timestamp")
	proof := r.Header.Get("X-DPoP-Proof")
	if !localRequest(r) && !defaultMobileRelay.verifyDPoP(auth, r.Method, r.URL.Path, ts, proof) {
		sendJSON(w, http.StatusUnauthorized, map[string]string{"error": "Valid DPoP proof required"})
		return
	}
	var body struct {
		QuestionID string `json:"questionId"`
		Answer     string `json:"answer"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	ok := defaultAskUserBroker.answer(body.QuestionID, body.Answer)
	sendJSON(w, http.StatusOK, map[string]any{"ok": ok})
}

func (s *Server) handleMobileDashboard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Crypton Mobile Relay</title><style>body{background:#09090c;color:#f4f4f5;font-family:system-ui,sans-serif;padding:20px;margin:0}h1{font-size:18px;margin:0 0 12px}.card{border-top:1px solid #27272a;padding:12px 0}code{color:#fda4af}</style></head><body><h1>Crypton Mobile Relay</h1><div id="out" class="card">Pair with a code from Swarm Studio &rarr; Forge to watch runs and approve questions with DPoP proof-of-possession.</div></body></html>`))
}
