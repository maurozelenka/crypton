package main

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode"
)

func sanitizeNotifyText(s string, maxLen int) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			b.WriteByte(' ')
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
		if b.Len() >= maxLen {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

func sendOSNotification(ctx context.Context, title, body string) (bool, error) {
	if os.Getenv("CRYPTON_DISABLE_DESKTOP_NOTIFY") == "1" {
		return false, nil
	}
	cleanTitle := sanitizeNotifyText(title, 80)
	cleanBody := sanitizeNotifyText(body, 220)
	if cleanTitle == "" {
		cleanTitle = "Crypton"
	}
	if cleanBody == "" {
		return false, nil
	}

	switch runtime.GOOS {
	case "windows":
		psScript := `Add-Type -AssemblyName System.Windows.Forms; Add-Type -AssemblyName System.Drawing; $n = New-Object System.Windows.Forms.NotifyIcon; $n.Icon = [System.Drawing.SystemIcons]::Information; $n.BalloonTipTitle = $env:CRYPTON_NOTIFY_TITLE; $n.BalloonTipText = $env:CRYPTON_NOTIFY_BODY; $n.Visible = $true; $n.ShowBalloonTip(4000); Start-Sleep -Milliseconds 4500; $n.Dispose()`
		cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript)
		cmd.Env = append(os.Environ(),
			"CRYPTON_NOTIFY_TITLE="+cleanTitle,
			"CRYPTON_NOTIFY_BODY="+cleanBody,
		)
		hideCmdWindow(cmd)
		if err := cmd.Start(); err != nil {
			return false, err
		}
		go func() {
			done := make(chan struct{})
			go func() {
				_ = cmd.Wait()
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				if cmd.Process != nil {
					_ = cmd.Process.Kill()
				}
			}
		}()
		return true, nil
	case "darwin":
		script := `display notification (system attribute "CRYPTON_NOTIFY_BODY") with title (system attribute "CRYPTON_NOTIFY_TITLE")`
		cmd := exec.CommandContext(ctx, "osascript", "-e", script)
		cmd.Env = append(os.Environ(),
			"CRYPTON_NOTIFY_TITLE="+cleanTitle,
			"CRYPTON_NOTIFY_BODY="+cleanBody,
		)
		if err := cmd.Start(); err != nil {
			return false, err
		}
		go func() { _ = cmd.Wait() }()
		return true, nil
	default:
		if _, err := exec.LookPath("notify-send"); err != nil {
			return false, nil
		}
		cmd := exec.CommandContext(ctx, "notify-send", cleanTitle, cleanBody)
		if err := cmd.Start(); err != nil {
			return false, err
		}
		go func() { _ = cmd.Wait() }()
		return true, nil
	}
}

func (s *Server) handleSystemNotify(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	delivered, err := sendOSNotification(r.Context(), body.Title, body.Body)
	if err != nil {
		sendJSON(w, http.StatusOK, map[string]any{"ok": false, "delivered": false, "error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "delivered": delivered})
}
