package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

var stateMu sync.Mutex

func cryptonStatePath() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cfgDir, "Crypton")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(dir, "state.json"), nil
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	statePath, err := cryptonStatePath()
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	switch r.Method {
	case http.MethodGet:
		stateMu.Lock()
		raw, err := os.ReadFile(statePath)
		stateMu.Unlock()
		if err != nil {
			if os.IsNotExist(err) {
				sendJSON(w, http.StatusOK, map[string]any{"empty": true})
				return
			}
			sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)

	case http.MethodPost:
		defer r.Body.Close()
		const maxStateBytes = 25 * 1024 * 1024
		raw, err := io.ReadAll(io.LimitReader(r.Body, maxStateBytes+1))
		if err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if len(raw) > maxStateBytes {
			sendJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "State too large"})
			return
		}
		if !json.Valid(raw) {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
			return
		}

		// Atomic write via temp file + rename so crashes never corrupt chats.
		stateMu.Lock()
		tmpPath := statePath + ".tmp"
		writeErr := os.WriteFile(tmpPath, raw, 0o600)
		if writeErr == nil {
			writeErr = os.Rename(tmpPath, statePath)
		}
		stateMu.Unlock()

		if writeErr != nil {
			sendJSON(w, http.StatusInternalServerError, map[string]string{"error": writeErr.Error()})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "path": statePath})

	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}
