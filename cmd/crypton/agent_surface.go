package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type surfaceRoute struct {
	Method        string   `json:"method"`
	Path          string   `json:"path"`
	Framework     string   `json:"framework"`
	File          string   `json:"file"`
	Line          int      `json:"line"`
	AuthSignals   []string `json:"authSignals,omitempty"`
	InputSignals  []string `json:"inputSignals,omitempty"`
	SinkSignals   []string `json:"sinkSignals,omitempty"`
	ReviewFlag    string   `json:"reviewFlag,omitempty"` // unguarded_sink | unguarded_route | guarded
}

type attackSurfaceReport struct {
	Workspace     string         `json:"workspace"`
	TotalRoutes   int            `json:"totalRoutes"`
	GuardedCount  int            `json:"guardedCount"`
	FlaggedCount  int            `json:"flaggedCount"`
	Routes        []surfaceRoute `json:"routes"`
	MermaidFlow   string         `json:"mermaidFlow"`
}

var (
	reGoHandleFunc  = regexp.MustCompile(`\b(?:mux|http|router|r)\s*\.\s*Handle(?:Func)?\s*\(\s*"([^"]+)"`)
	reGoFramework   = regexp.MustCompile(`\.\s*(GET|POST|PUT|DELETE|PATCH|Any|Handle)\s*\(\s*"([^"]+)"`)
	reJSRoute       = regexp.MustCompile(`\b(?:app|router|fastify|server)\s*\.\s*(get|post|put|delete|patch|all|use)\s*\(\s*['"]([^'"]+)['"]`)
	reNextAppRoute  = regexp.MustCompile(`export\s+(?:async\s+)?function\s+(GET|POST|PUT|DELETE|PATCH)\s*\(`)
	rePyRoute       = regexp.MustCompile(`@(?:app|router|bp)\s*\.\s*(route|get|post|put|delete|patch)\s*\(\s*['"]([^'"]+)['"]`)
	reAuthCue       = regexp.MustCompile(`(?i)\b(?:localRequest|auth|jwt|verifyToken|requireAuth|session|csrf|middleware|permission|role|rbac|policy|authorize|getServerSession|current_user)\b`)
	reInputCue      = regexp.MustCompile(`(?i)\b(?:readJSONBody|Query\(\)|FormValue|req\.body|req\.params|req\.query|request\.json|request\.args|request\.form|r\.URL|Body)\b`)
	reSinkCue       = regexp.MustCompile(`(?i)\b(?:exec\.Command|child_process|subprocess|os\.Open|os\.WriteFile|os\.Remove|db\.Query|db\.Exec|http\.Get|http\.NewRequest|eval\(|safeWorkspacePath|sql)\b`)
)

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func mapWorkspaceAttackSurface(ctx context.Context, workspaceRoot, subdir string) (attackSurfaceReport, error) {
	root := strings.TrimSpace(workspaceRoot)
	if root == "" {
		return attackSurfaceReport{}, fmt.Errorf("no workspace selected")
	}
	scanRoot := root
	if strings.TrimSpace(subdir) != "" {
		var err error
		scanRoot, err = safeWorkspacePath(root, subdir)
		if err != nil {
			return attackSurfaceReport{}, err
		}
	}

	var routes []surfaceRoute
	_ = filepath.WalkDir(scanRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != scanRoot && skipDirs[name] {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		switch ext {
		case ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".py":
		default:
			return nil
		}
		if strings.Contains(strings.ToLower(name), "_test.") || strings.Contains(strings.ToLower(name), ".test.") || strings.Contains(strings.ToLower(name), ".spec.") {
			return nil
		}
		if info, serr := d.Info(); serr == nil && info.Size() > 512*1024 {
			return nil
		}
		raw, rerr := os.ReadFile(p)
		if rerr != nil || bytes.IndexByte(raw[:min(len(raw), 512)], 0) >= 0 {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		relSlash := filepath.ToSlash(rel)
		lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")

		inspectWindow := func(lineIdx int) (auth, inp, sinks []string) {
			lo := max(0, lineIdx-3)
			hi := min(len(lines), lineIdx+24)
			window := strings.Join(lines[lo:hi], "\n")
			auth = uniqueStrings(reAuthCue.FindAllString(window, 6))
			inp = uniqueStrings(reInputCue.FindAllString(window, 6))
			sinks = uniqueStrings(reSinkCue.FindAllString(window, 6))
			return
		}

		for i, line := range lines {
			if len(routes) >= 200 {
				return filepath.SkipAll
			}
			var method, routePath, fw string
			switch ext {
			case ".go":
				if m := reGoHandleFunc.FindStringSubmatch(line); len(m) == 2 {
					method, routePath, fw = "ANY", m[1], "go/net-http"
				} else if m := reGoFramework.FindStringSubmatch(line); len(m) == 3 && strings.HasPrefix(m[2], "/") {
					method, routePath, fw = strings.ToUpper(m[1]), m[2], "go/router"
				}
			case ".ts", ".tsx", ".js", ".jsx", ".mjs":
				if m := reJSRoute.FindStringSubmatch(line); len(m) == 3 && strings.HasPrefix(m[2], "/") {
					method, routePath, fw = strings.ToUpper(m[1]), m[2], "node/express"
				} else if strings.Contains(relSlash, "/api/") && (strings.HasSuffix(relSlash, "route.ts") || strings.HasSuffix(relSlash, "route.js")) {
					if m := reNextAppRoute.FindStringSubmatch(line); len(m) == 2 {
						method, routePath, fw = m[1], "/"+strings.TrimSuffix(relSlash, "/route"+ext), "nextjs"
					}
				}
			case ".py":
				if m := rePyRoute.FindStringSubmatch(line); len(m) == 3 {
					meth := strings.ToUpper(m[1])
					if meth == "ROUTE" {
						meth = "ANY"
					}
					method, routePath, fw = meth, m[2], "python/web"
				}
			}
			if routePath == "" {
				continue
			}
			auth, inp, sinks := inspectWindow(i)
			flag := "guarded"
			if len(auth) == 0 && len(sinks) > 0 {
				flag = "unguarded_sink"
			} else if len(auth) == 0 {
				flag = "unguarded_route"
			}
			routes = append(routes, surfaceRoute{
				Method:       method,
				Path:         routePath,
				Framework:    fw,
				File:         relSlash,
				Line:         i + 1,
				AuthSignals:  auth,
				InputSignals: inp,
				SinkSignals:  sinks,
				ReviewFlag:   flag,
			})
		}
		return nil
	})

	sort.Slice(routes, func(i, j int) bool {
		if routes[i].Path != routes[j].Path {
			return routes[i].Path < routes[j].Path
		}
		return routes[i].File < routes[j].File
	})

	guarded, flagged := 0, 0
	for _, r := range routes {
		if r.ReviewFlag == "guarded" {
			guarded++
		} else {
			flagged++
		}
	}

	// Build concise STRIDE Mermaid trust-boundary diagram.
	var mb strings.Builder
	mb.WriteString("flowchart LR\n")
	mb.WriteString("  Client[\"Untrusted Client / Browser\"] -->|HTTP/WS| Edge[\"Trust Boundary: API Routes\"]\n")
	if len(routes) > 0 {
		shown := min(len(routes), 8)
		for i := 0; i < shown; i++ {
			r := routes[i]
			mb.WriteString(fmt.Sprintf("  Edge --> R%d[\"%s %s (%s)\"]\n", i+1, r.Method, r.Path, r.ReviewFlag))
		}
		if len(routes) > shown {
			mb.WriteString(fmt.Sprintf("  Edge --> RMore[\"+%d more routes\"]\n", len(routes)-shown))
		}
	}
	return attackSurfaceReport{
		Workspace:    root,
		TotalRoutes:  len(routes),
		GuardedCount: guarded,
		FlaggedCount: flagged,
		Routes:       routes,
		MermaidFlow:  strings.TrimRight(mb.String(), "\n"),
	}, nil
}

func formatAttackSurfaceText(rep attackSurfaceReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Attack Surface Map: %d route(s) discovered (%d with local auth signals, %d flagged for review).\n",
		rep.TotalRoutes, rep.GuardedCount, rep.FlaggedCount)
	if len(rep.Routes) == 0 {
		sb.WriteString("No HTTP/API routes matched built-in Go, Node/Express/Next.js, or Python/FastAPI/Flask patterns.")
		return sb.String()
	}
	sb.WriteString("\nRoute Authorization Matrix (verify middleware globally before concluding unguarded):\n")
	for _, r := range rep.Routes[:min(len(rep.Routes), 60)] {
		fmt.Fprintf(&sb, "- [%s] %s %s @ %s:%d (%s)", r.ReviewFlag, r.Method, r.Path, r.File, r.Line, r.Framework)
		if len(r.SinkSignals) > 0 {
			fmt.Fprintf(&sb, " | sinks: %s", strings.Join(r.SinkSignals, ","))
		}
		if len(r.AuthSignals) > 0 {
			fmt.Fprintf(&sb, " | auth cues: %s", strings.Join(r.AuthSignals, ","))
		}
		sb.WriteByte('\n')
	}
	if len(rep.Routes) > 60 {
		fmt.Fprintf(&sb, "... and %d more routes.\n", len(rep.Routes)-60)
	}
	sb.WriteString("\nMermaid Trust-Boundary Diagram:\n```mermaid\n" + rep.MermaidFlow + "\n```")
	return sb.String()
}

// --- Passive Defensive HTTP Header & TLS Posture Grader ---

type headerCheck struct {
	Header         string `json:"header"`
	Present        bool   `json:"present"`
	Value          string `json:"value,omitempty"`
	Status         string `json:"status"` // pass | warn | fail
	Recommendation string `json:"recommendation,omitempty"`
}

type httpPostureReport struct {
	URL            string        `json:"url"`
	StatusCode     int           `json:"statusCode"`
	Score          int           `json:"score"`
	Grade          string        `json:"grade"`
	TLSVersion     string        `json:"tlsVersion,omitempty"`
	TLSIssuer      string        `json:"tlsIssuer,omitempty"`
	CertDaysLeft   int           `json:"certDaysLeft,omitempty"`
	Checks         []headerCheck `json:"checks"`
	CookieWarnings []string      `json:"cookieWarnings,omitempty"`
	InfoLeaks      []string      `json:"infoLeaks,omitempty"`
}

func tlsVersionName(v uint16) string {
	switch v {
	case tls.VersionTLS13:
		return "TLS 1.3"
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS11:
		return "TLS 1.1 (deprecated)"
	case tls.VersionTLS10:
		return "TLS 1.0 (deprecated)"
	default:
		return ""
	}
}

func gradeScore(score int) string {
	switch {
	case score >= 95:
		return "A+"
	case score >= 85:
		return "A"
	case score >= 75:
		return "B"
	case score >= 60:
		return "C"
	case score >= 45:
		return "D"
	default:
		return "F"
	}
}

func inspectHTTPPosture(ctx context.Context, rawURL string) (httpPostureReport, error) {
	clean := strings.TrimSpace(rawURL)
	if !isValidHTTPURL(clean) {
		return httpPostureReport{}, fmt.Errorf("inspect_http_posture requires a valid http:// or https:// URL")
	}
	u, err := url.Parse(clean)
	if err != nil {
		return httpPostureReport{}, err
	}
	host := strings.ToLower(u.Hostname())
	isLoopback := host == "localhost" || host == "127.0.0.1" || host == "::1"

	transport := &http.Transport{
		TLSHandshakeTimeout: 8 * time.Second,
		DisableKeepAlives:   true,
	}
	// Enforce SSRF protection for non-loopback targets (blocks private LAN / cloud metadata IPs).
	if !isLoopback {
		transport.DialContext = safePublicDialContext
	}
	client := &http.Client{
		Timeout:   12 * time.Second,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, clean, nil)
	if err != nil {
		return httpPostureReport{}, err
	}
	req.Header.Set("User-Agent", "Crypton-Defensive-Posture-Inspector/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return httpPostureReport{}, err
	}
	// Drain at most 4 KiB and close cleanly — purely passive header/TLS inspection.
	_, _ = bufio.NewReaderSize(resp.Body, 4096).Discard(4096)
	resp.Body.Close()

	rep := httpPostureReport{
		URL:        resp.Request.URL.String(),
		StatusCode: resp.StatusCode,
		Score:      100,
	}
	isHTTPS := strings.EqualFold(resp.Request.URL.Scheme, "https")
	if isHTTPS && resp.TLS != nil {
		rep.TLSVersion = tlsVersionName(resp.TLS.Version)
		if resp.TLS.Version < tls.VersionTLS12 {
			rep.Score -= 25
		}
		if len(resp.TLS.PeerCertificates) > 0 {
			cert := resp.TLS.PeerCertificates[0]
			rep.TLSIssuer = cert.Issuer.CommonName
			rep.CertDaysLeft = int(time.Until(cert.NotAfter).Hours() / 24)
			if rep.CertDaysLeft < 14 {
				rep.Score -= 10
			}
		}
	} else if !isLoopback {
		rep.Score -= 20
	}

	type wantHeader struct {
		name      string
		penalty   int
		httpsOnly bool
		rec       string
	}
	wants := []wantHeader{
		{"Content-Security-Policy", 20, false, "Add a strict Content-Security-Policy (default-src 'self'; object-src 'none'; frame-ancestors 'none')."},
		{"X-Content-Type-Options", 10, false, "Set X-Content-Type-Options: nosniff to prevent MIME sniffing."},
		{"Strict-Transport-Security", 15, true, "Set Strict-Transport-Security: max-age=31536000; includeSubDomains over HTTPS."},
		{"X-Frame-Options", 10, false, "Set X-Frame-Options: DENY (or CSP frame-ancestors) to prevent clickjacking."},
		{"Referrer-Policy", 8, false, "Set Referrer-Policy: strict-origin-when-cross-origin or no-referrer."},
		{"Permissions-Policy", 7, false, "Restrict unused browser features via Permissions-Policy (camera=(), microphone=(), geolocation=())."},
		{"Cross-Origin-Opener-Policy", 5, false, "Set Cross-Origin-Opener-Policy: same-origin to isolate browsing contexts."},
	}
	for _, wh := range wants {
		val := strings.TrimSpace(resp.Header.Get(wh.name))
		if val != "" {
			rep.Checks = append(rep.Checks, headerCheck{Header: wh.name, Present: true, Value: val, Status: "pass"})
			continue
		}
		if wh.httpsOnly && !isHTTPS {
			rep.Checks = append(rep.Checks, headerCheck{Header: wh.name, Present: false, Status: "warn", Recommendation: "Serve over HTTPS and enable HSTS in production."})
			continue
		}
		rep.Score -= wh.penalty
		rep.Checks = append(rep.Checks, headerCheck{Header: wh.name, Present: false, Status: "fail", Recommendation: wh.rec})
	}

	if acao := strings.TrimSpace(resp.Header.Get("Access-Control-Allow-Origin")); acao == "*" {
		rep.InfoLeaks = append(rep.InfoLeaks, "Permissive wildcard CORS: Access-Control-Allow-Origin: *")
		rep.Score -= 5
	}
	for _, leakHdr := range []string{"Server", "X-Powered-By", "X-AspNet-Version"} {
		if v := strings.TrimSpace(resp.Header.Get(leakHdr)); v != "" {
			rep.InfoLeaks = append(rep.InfoLeaks, fmt.Sprintf("%s: %s (discloses server stack)", leakHdr, v))
			rep.Score -= 3
		}
	}
	for _, sc := range resp.Header.Values("Set-Cookie") {
		low := strings.ToLower(sc)
		name := strings.SplitN(sc, "=", 2)[0]
		var missing []string
		if !strings.Contains(low, "httponly") {
			missing = append(missing, "HttpOnly")
		}
		if isHTTPS && !strings.Contains(low, "secure") {
			missing = append(missing, "Secure")
		}
		if !strings.Contains(low, "samesite") {
			missing = append(missing, "SameSite")
		}
		if len(missing) > 0 {
			rep.CookieWarnings = append(rep.CookieWarnings, fmt.Sprintf("Cookie %q missing: %s", strings.TrimSpace(name), strings.Join(missing, ", ")))
			rep.Score -= 5
		}
	}
	if rep.Score < 0 {
		rep.Score = 0
	}
	rep.Grade = gradeScore(rep.Score)
	return rep, nil
}

func formatHTTPPostureText(rep httpPostureReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "HTTP Defensive Posture for %s (HTTP %d): Grade %s (%d/100)\n", rep.URL, rep.StatusCode, rep.Grade, rep.Score)
	if rep.TLSVersion != "" {
		fmt.Fprintf(&sb, "TLS: %s | Issuer: %s | Cert days left: %d\n", rep.TLSVersion, rep.TLSIssuer, rep.CertDaysLeft)
	}
	sb.WriteString("\nSecurity Headers:\n")
	for _, c := range rep.Checks {
		if c.Present {
			fmt.Fprintf(&sb, "- [PASS] %s: %s\n", c.Header, c.Value)
		} else {
			fmt.Fprintf(&sb, "- [%s] %s missing -> %s\n", strings.ToUpper(c.Status), c.Header, c.Recommendation)
		}
	}
	if len(rep.CookieWarnings) > 0 {
		sb.WriteString("\nCookie Flags:\n")
		for _, cw := range rep.CookieWarnings {
			sb.WriteString("- " + cw + "\n")
		}
	}
	if len(rep.InfoLeaks) > 0 {
		sb.WriteString("\nStack / CORS Notes:\n")
		for _, il := range rep.InfoLeaks {
			sb.WriteString("- " + il + "\n")
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}

func (s *Server) handleAgentSurface(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	subdir := strings.TrimSpace(r.URL.Query().Get("subdir"))
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	rep, err := mapWorkspaceAttackSurface(ctx, ws, subdir)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, rep)
}

func (s *Server) handleAgentPosture(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		URL string `json:"url"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.URL) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing url"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	rep, err := inspectHTTPPosture(ctx, body.URL)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, rep)
}
