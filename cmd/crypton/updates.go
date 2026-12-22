package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const appVersion = "v1.2.1"

func (e *NativeEngine) LoadedModel() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.exitedLocked() || e.cmd == nil || e.cmd.Process == nil || e.loadedPath == "" {
		return ""
	}
	return strings.TrimSuffix(filepath.Base(e.loadedPath), ".gguf")
}

var lanModeEnabled bool

func detectLocalLANIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil || ipNet.IP.IsLoopback() {
				continue
			}
			v4 := ipNet.IP.To4()
			if v4 == nil {
				continue
			}
			if v4[0] == 192 && v4[1] == 168 || v4[0] == 10 || (v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31) {
				return v4.String()
			}
		}
	}
	return ""
}

func (s *Server) handleNetworkInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ip := detectLocalLANIP()
	p := strings.TrimSpace(os.Getenv("PORT"))
	if p == "" {
		p = "3005"
	}
	lanURL := ""
	if ip != "" {
		lanURL = "http://" + ip + ":" + p
	}
	hostname, _ := os.Hostname()
	sendJSON(w, http.StatusOK, map[string]any{
		"lanEnabled": lanModeEnabled,
		"lanIp":      ip,
		"lanUrl":     lanURL,
		"hostname":   hostname,
	})
}

var (
	updateMu      sync.Mutex
	updateCached  map[string]any
	updateChecked time.Time
)

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}

	updateMu.Lock()
	if updateCached != nil && time.Since(updateChecked) < 10*time.Minute {
		res := updateCached
		updateMu.Unlock()
		sendJSON(w, http.StatusOK, res)
		return
	}
	updateMu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/maurozelenka/crypton/releases/latest", nil)
	if err != nil {
		sendJSON(w, http.StatusOK, map[string]any{"currentVersion": appVersion, "updateAvailable": false})
		return
	}
	req.Header.Set("User-Agent", "Crypton-Desktop")
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil || resp == nil {
		sendJSON(w, http.StatusOK, map[string]any{"currentVersion": appVersion, "updateAvailable": false})
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		sendJSON(w, http.StatusOK, map[string]any{"currentVersion": appVersion, "updateAvailable": false})
		return
	}

	var rel struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
		Name    string `json:"name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil || strings.TrimSpace(rel.TagName) == "" {
		sendJSON(w, http.StatusOK, map[string]any{"currentVersion": appVersion, "updateAvailable": false})
		return
	}

	latest := strings.TrimSpace(rel.TagName)
	updateAvailable := isNewerVersion(latest, appVersion)
	res := map[string]any{
		"currentVersion":  appVersion,
		"latestVersion":   latest,
		"updateAvailable": updateAvailable,
		"releaseUrl":      rel.HTMLURL,
		"releaseName":     rel.Name,
	}

	updateMu.Lock()
	updateCached = res
	updateChecked = time.Now()
	updateMu.Unlock()

	sendJSON(w, http.StatusOK, res)
}

func isNewerVersion(latest, current string) bool {
	parse := func(v string) [3]int {
		v = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(v)), "v")
		parts := strings.Split(v, ".")
		var out [3]int
		for i := 0; i < 3 && i < len(parts); i++ {
			n := 0
			for _, ch := range parts[i] {
				if ch >= '0' && ch <= '9' {
					n = n*10 + int(ch-'0')
				} else {
					break
				}
			}
			out[i] = n
		}
		return out
	}
	l := parse(latest)
	c := parse(current)
	for i := 0; i < 3; i++ {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}
