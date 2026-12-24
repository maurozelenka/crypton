package main

import (
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
)

type shellInfo struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Path  string `json:"path"`
}

type ptySession interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	Resize(cols, rows int) error
	Close() error
}

func clampInt(v, lo, hi, fallback int) int {
	if v <= 0 {
		return fallback
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (s *Server) handleTerminalShells(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	defaultCwd, err := os.UserHomeDir()
	if err != nil || defaultCwd == "" {
		defaultCwd, _ = os.Getwd()
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"shells":     availableShells(),
		"defaultCwd": defaultCwd,
	})
}

var terminalUpgrader = websocket.Upgrader{
	ReadBufferSize:  8192,
	WriteBufferSize: 8192,
	CheckOrigin: func(r *http.Request) bool {
		return localRequest(r)
	},
}

type terminalClientMsg struct {
	Type string `json:"type"`
	Data string `json:"data"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		http.Error(w, "Local requests only", http.StatusForbidden)
		return
	}
	q := r.URL.Query()
	shellID := strings.TrimSpace(q.Get("shell"))
	cwd := strings.TrimSpace(q.Get("cwd"))
	cols, _ := strconv.Atoi(q.Get("cols"))
	rows, _ := strconv.Atoi(q.Get("rows"))

	conn, err := terminalUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	const (
		ptyReadTimeout = 90 * time.Second
		ptyPingPeriod  = 30 * time.Second
	)
	conn.SetReadLimit(1 << 20)
	_ = conn.SetReadDeadline(time.Now().Add(ptyReadTimeout))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(ptyReadTimeout))
		return nil
	})
	defer conn.Close()

	session, err := startPTY(shellID, cwd, cols, rows)
	if err != nil {
		_ = conn.WriteMessage(websocket.TextMessage, []byte("\r\n[Failed to start shell: "+err.Error()+"]\r\n"))
		return
	}

	var closeOnce sync.Once
	shutdown := func() {
		closeOnce.Do(func() {
			_ = session.Close()
			_ = conn.Close()
		})
	}
	defer shutdown()

	var wsWriteMu sync.Mutex
	writeText := func(data []byte) error {
		wsWriteMu.Lock()
		defer wsWriteMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
		return conn.WriteMessage(websocket.TextMessage, data)
	}

	pingStop := make(chan struct{})
	var pingOnce sync.Once
	stopPing := func() { pingOnce.Do(func() { close(pingStop) }) }
	defer stopPing()
	go func() {
		ticker := time.NewTicker(ptyPingPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-pingStop:
				return
			case <-ticker.C:
				wsWriteMu.Lock()
				_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				err := conn.WriteMessage(websocket.PingMessage, nil)
				wsWriteMu.Unlock()
				if err != nil {
					shutdown()
					return
				}
			}
		}
	}()

	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		var carry []byte
		for {
			n, readErr := session.Read(buf)
			if n > 0 {
				chunk := append(carry, buf[:n]...)
				cut := len(chunk)
				for i := len(chunk) - 1; i >= 0 && i >= len(chunk)-utf8.UTFMax; i-- {
					if utf8.RuneStart(chunk[i]) {
						if !utf8.FullRune(chunk[i:]) {
							cut = i
						}
						break
					}
				}
				if cut > 0 {
					if err := writeText(chunk[:cut]); err != nil {
						shutdown()
						return
					}
				}
				carry = append([]byte(nil), chunk[cut:]...)
			}
			if readErr != nil {
				if len(carry) > 0 {
					_ = writeText(carry)
				}
				exitJSON, _ := json.Marshal(map[string]string{"type": "exit"})
				_ = writeText(exitJSON)
				shutdown()
				return
			}
		}
	}()

	for {
		msgType, raw, readErr := conn.ReadMessage()
		if readErr != nil {
			shutdown()
			break
		}
		_ = conn.SetReadDeadline(time.Now().Add(ptyReadTimeout))
		if msgType != websocket.TextMessage && msgType != websocket.BinaryMessage {
			continue
		}
		var msg terminalClientMsg
		if json.Unmarshal(raw, &msg) == nil && msg.Type != "" {
			switch msg.Type {
			case "input":
				if msg.Data != "" {
					if _, err := session.Write([]byte(msg.Data)); err != nil {
						shutdown()
						return
					}
				}
			case "resize":
				if msg.Cols > 0 && msg.Rows > 0 {
					_ = session.Resize(clampInt(msg.Cols, 20, 400, 100), clampInt(msg.Rows, 5, 120, 28))
				}
			}
			continue
		}
		if len(raw) > 0 {
			if _, err := session.Write(raw); err != nil {
				shutdown()
				return
			}
		}
	}
	<-done
}
