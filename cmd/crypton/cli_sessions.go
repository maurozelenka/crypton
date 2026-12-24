package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type cliSessionEntry struct {
	SessionID string `json:"sessionId"`
	Provider  string `json:"provider"`
	Workspace string `json:"workspace,omitempty"`
	UpdatedAt int64  `json:"updatedAt"`
}

// cliSessionStore persists CLI provider session IDs on disk (~/.crypton/cli_sessions.json)
// so multi-turn Claude Code, Codex, and Antigravity threads resume cleanly across restarts.
type cliSessionStore struct {
	mu      sync.Mutex
	path    string
	loaded  bool
	entries map[string]cliSessionEntry
	maxSize int
}

var defaultCLISessions = newCLISessionStore("")

func newCLISessionStore(customPath string) *cliSessionStore {
	p := customPath
	if p == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			p = filepath.Join(home, ".crypton", "cli_sessions.json")
		}
	}
	return &cliSessionStore{
		path:    p,
		entries: make(map[string]cliSessionEntry),
		maxSize: 200,
	}
}

func cliSessionKey(provider, threadID string) string {
	return strings.TrimSpace(provider) + "::" + strings.TrimSpace(threadID)
}

func (s *cliSessionStore) loadLocked() {
	if s.loaded || s.path == "" {
		return
	}
	s.loaded = true
	data, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var saved map[string]cliSessionEntry
	if err := json.Unmarshal(data, &saved); err == nil && saved != nil {
		s.entries = saved
	}
}

func (s *cliSessionStore) saveLocked() {
	if s.path == "" {
		return
	}
	if len(s.entries) > s.maxSize {
		type kv struct {
			k string
			t int64
		}
		all := make([]kv, 0, len(s.entries))
		for k, v := range s.entries {
			all = append(all, kv{k: k, t: v.UpdatedAt})
		}
		sort.Slice(all, func(i, j int) bool { return all[i].t > all[j].t })
		for _, drop := range all[s.maxSize:] {
			delete(s.entries, drop.k)
		}
	}
	_ = os.MkdirAll(filepath.Dir(s.path), 0o700)
	raw, err := json.MarshalIndent(s.entries, "", "  ")
	if err != nil {
		return
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err == nil {
		_ = os.Rename(tmp, s.path)
	}
}

func (s *cliSessionStore) get(provider, threadID string) string {
	if s == nil || strings.TrimSpace(provider) == "" || strings.TrimSpace(threadID) == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	return s.entries[cliSessionKey(provider, threadID)].SessionID
}

func (s *cliSessionStore) delete(provider, threadID string) {
	if s == nil || strings.TrimSpace(provider) == "" || strings.TrimSpace(threadID) == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	key := cliSessionKey(provider, threadID)
	if _, ok := s.entries[key]; ok {
		delete(s.entries, key)
		s.saveLocked()
	}
}

func (s *cliSessionStore) put(provider, threadID, workspace, sessionID string) {
	if s == nil || strings.TrimSpace(provider) == "" || strings.TrimSpace(threadID) == "" || strings.TrimSpace(sessionID) == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	s.entries[cliSessionKey(provider, threadID)] = cliSessionEntry{
		SessionID: strings.TrimSpace(sessionID),
		Provider:  strings.TrimSpace(provider),
		Workspace: strings.TrimSpace(workspace),
		UpdatedAt: time.Now().Unix(),
	}
	s.saveLocked()
}
