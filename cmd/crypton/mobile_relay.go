package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

func mobileAuthorized(r *http.Request) bool {
	if localRequest(r) {
		return true
	}
	auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	ts := r.Header.Get("X-DPoP-Timestamp")
	proof := r.Header.Get("X-DPoP-Proof")
	if auth == "" {
		auth = r.URL.Query().Get("token")
		ts = r.URL.Query().Get("ts")
		proof = r.URL.Query().Get("proof")
	}
	return defaultMobileRelay.verifyDPoP(auth, r.Method, r.URL.Path, ts, proof)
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
	if !mobileAuthorized(r) {
		sendJSON(w, http.StatusUnauthorized, map[string]string{"error": "Valid DPoP proof required"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"runs":      defaultOrchestrator.list("", 10),
		"questions": defaultAskUserBroker.listPending(),
		"metrics":   defaultObservability.metricsSnapshot(),
	})
}

func (s *Server) handleMobileQuestions(w http.ResponseWriter, r *http.Request) {
	if !mobileAuthorized(r) {
		sendJSON(w, http.StatusUnauthorized, map[string]string{"error": "Valid DPoP proof required"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"questions": defaultAskUserBroker.listPending()})
}

func (s *Server) handleMobileDiff(w http.ResponseWriter, r *http.Request) {
	if !mobileAuthorized(r) {
		sendJSON(w, http.StatusUnauthorized, map[string]string{"error": "Valid DPoP proof required"})
		return
	}
	runID := strings.TrimSpace(r.URL.Query().Get("runId"))
	if runID == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing runId"})
		return
	}
	rec, ok := defaultOrchestrator.get(runID)
	if !ok {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Run not found"})
		return
	}
	type workerDiff struct {
		WorkerID string `json:"workerId"`
		Label    string `json:"label"`
		Status   string `json:"status"`
		Summary  string `json:"summary"`
		Patch    string `json:"patch"`
	}
	diffs := make([]workerDiff, 0, len(rec.Workers))
	for _, wk := range rec.Workers {
		if strings.TrimSpace(wk.DiffPatch) == "" {
			continue
		}
		diffs = append(diffs, workerDiff{
			WorkerID: wk.WorkerID,
			Label:    wk.Model.displayName(),
			Status:   wk.Status,
			Summary:  wk.DiffSummary,
			Patch:    headTailTrim(wk.DiffPatch, 4000, 1000),
		})
	}
	sendJSON(w, http.StatusOK, map[string]any{"runId": runID, "diffs": diffs})
}

func (s *Server) handleMobileEvents(w http.ResponseWriter, r *http.Request) {
	if !mobileAuthorized(r) {
		sendJSON(w, http.StatusUnauthorized, map[string]string{"error": "Valid DPoP proof required"})
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": "Streaming unsupported"})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	sendSnap := func() {
		b, _ := json.Marshal(map[string]any{
			"runs":      defaultOrchestrator.list("", 8),
			"questions": defaultAskUserBroker.listPending(),
			"at":        time.Now().UTC().Format(time.RFC3339),
		})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		flusher.Flush()
	}
	sendSnap()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			sendSnap()
		}
	}
}

func (s *Server) handleMobileApprove(w http.ResponseWriter, r *http.Request) {
	if !mobileAuthorized(r) {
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
	_, _ = w.Write([]byte(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Crypton Mobile Relay</title>
<style>
  :root { color-scheme: dark; }
  body { background:#09090c; color:#f4f4f5; font-family:ui-sans-serif,system-ui,sans-serif; padding:18px; margin:0; font-size:14px; }
  header { display:flex; align-items:center; justify-content:space-between; border-bottom:1px solid #27272a; padding-bottom:12px; margin-bottom:14px; }
  h1 { font-size:16px; margin:0; font-weight:600; }
  .dot { width:8px; height:8px; border-radius:99px; background:#52525b; display:inline-block; }
  .dot.live { background:#34d399; }
  .row { border-bottom:1px solid #1f1f23; padding:12px 0; }
  .muted { color:#a1a1aa; font-size:12px; }
  input, button { background:#18181b; color:#fafafa; border:1px solid #27272a; border-radius:8px; padding:8px 10px; font-size:13px; }
  button { cursor:pointer; }
  button.primary { background:#e11d48; border-color:#e11d48; }
  pre { background:#050507; border:1px solid #1f1f23; padding:10px; border-radius:8px; overflow:auto; font-size:11px; color:#d4d4d8; white-space:pre-wrap; }
  .opts { display:flex; flex-wrap:wrap; gap:6px; margin-top:8px; }
</style>
</head>
<body>
<header><h1>Crypton Mobile</h1><span><span id="dot" class="dot"></span> <span id="state" class="muted">Connecting</span></span></header>
<div id="pairBox" class="row">
  <div class="muted" style="margin-bottom:6px">Enter 6-char pairing code from Swarm Studio &rarr; Forge (loopback works directly):</div>
  <div style="display:flex;gap:8px"><input id="code" placeholder="A1B2C3" style="flex:1"><button class="primary" onclick="pair()">Pair</button></div>
</div>
<section id="questions"></section>
<section id="runs"></section>
<script>
let tok = localStorage.getItem('crypton_mob_tok') || '';
let sec = localStorage.getItem('crypton_mob_sec') || '';
async function sign(method, path) {
  if (!tok || !sec) return {};
  const ts = String(Math.floor(Date.now()/1000));
  const enc = new TextEncoder();
  const key = await crypto.subtle.importKey('raw', enc.encode(sec), {name:'HMAC', hash:'SHA-256'}, false, ['sign']);
  const sig = await crypto.subtle.sign('HMAC', key, enc.encode(method.toUpperCase()+'\n'+path+'\n'+ts));
  const hex = Array.from(new Uint8Array(sig)).map(b=>b.toString(16).padStart(2,'0')).join('');
  return { Authorization:'Bearer '+tok, 'X-DPoP-Timestamp':ts, 'X-DPoP-Proof':hex };
}
async function pair() {
  const code = document.getElementById('code').value.trim();
  const r = await fetch('/api/mobile/token',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({code,deviceId:'mobile-web'})});
  const d = await r.json();
  if (r.ok) { tok=d.token; sec=d.dpopSecret; localStorage.setItem('crypton_mob_tok',tok); localStorage.setItem('crypton_mob_sec',sec); refresh(); }
  else alert(d.error || 'Pairing failed');
}
async function answerQ(id, ans) {
  const h = await sign('POST','/api/mobile/approve');
  await fetch('/api/mobile/approve',{method:'POST',headers:{'Content-Type':'application/json',...h},body:JSON.stringify({questionId:id,answer:ans})});
  refresh();
}
async function showDiff(runId) {
  const el = document.getElementById('diff-'+runId);
  if (el.innerHTML) { el.innerHTML=''; return; }
  const h = await sign('GET','/api/mobile/diff');
  const r = await fetch('/api/mobile/diff?runId='+encodeURIComponent(runId),{headers:h});
  const d = await r.json();
  el.innerHTML = (d.diffs||[]).map(x=>'<div class="muted">'+x.label+' '+x.summary+'</div><pre>'+x.patch.replace(/</g,'&lt;')+'</pre>').join('') || '<div class="muted">No diffs recorded.</div>';
}
async function refresh() {
  try {
    const h = await sign('GET','/api/mobile/status');
    const r = await fetch('/api/mobile/status',{headers:h});
    if (!r.ok) { document.getElementById('state').textContent='Pair required'; document.getElementById('dot').className='dot'; return; }
    const d = await r.json();
    document.getElementById('state').textContent='Live';
    document.getElementById('dot').className='dot live';
    document.getElementById('pairBox').style.display = (d.runs||[]).length >= 0 ? 'none' : 'block';
    const qs = d.questions || [];
    document.getElementById('questions').innerHTML = qs.map(q=>'<div class="row"><strong>Question:</strong> '+q.question+'<div class="opts">'+(q.options||['Approve','Deny']).map(o=>'<button onclick="answerQ(\''+q.questionId+'\',\''+o.replace(/'/g,'')+'\')">'+o+'</button>').join('')+'</div></div>').join('');
    document.getElementById('runs').innerHTML = (d.runs||[]).map(run=>'<div class="row"><div style="display:flex;justify-content:space-between"><strong>'+run.mode+'</strong><span class="muted">'+run.status+'</span></div><div class="muted">'+(run.prompt||'').slice(0,120)+'</div><div style="margin-top:6px"><button onclick="showDiff(\''+run.runId+'\')">Toggle diffs</button></div><div id="diff-'+run.runId+'"></div></div>').join('') || '<div class="row muted">No swarm runs yet.</div>';
  } catch (e) { document.getElementById('state').textContent='Offline'; }
}
refresh();
setInterval(refresh, 3000);
</script>
</body>
</html>`))
}
