package main

import (
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
)

type voiceCleanupResult struct {
	Original string   `json:"original"`
	Cleaned  string   `json:"cleaned"`
	Resolved []string `json:"resolvedFiles,omitempty"`
}

var (
	reVoiceFillers   = regexp.MustCompile(`(?i)\b(um+|uh+|eh+|mmm+|o sea|este|bueno pues|you know|like literally)\b[,\s]*`)
	reVoiceSpaces    = regexp.MustCompile(`\s{2,}`)
	reVoiceCamelCase = regexp.MustCompile(`([a-z0-9])([A-Z])`)
)

func cleanVoiceTranscript(raw string, workspaceFiles []string) voiceCleanupResult {
	s := strings.TrimSpace(raw)
	if s == "" {
		return voiceCleanupResult{}
	}
	// Spoken punctuation (ES + EN)
	replacements := []struct{ from, to string }{
		{" nueva línea ", "\n"},
		{" nueva linea ", "\n"},
		{" new line ", "\n"},
		{" punto y coma", ";"},
		{" coma ", ", "},
		{" comma ", ", "},
		{" punto ", ". "},
		{" dot ", "."},
		{" slash ", "/"},
		{" barra ", "/"},
	}
	padded := " " + s + " "
	for _, rep := range replacements {
		re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(rep.from))
		padded = re.ReplaceAllString(padded, rep.to)
	}
	padded = reVoiceFillers.ReplaceAllString(padded, " ")
	padded = reVoiceSpaces.ReplaceAllString(padded, " ")
	cleaned := strings.TrimSpace(padded)

	// Resolve spoken filenames against indexed workspace files (case-insensitive basename match)
	var resolved []string
	lowerClean := strings.ToLower(cleaned)
	seen := map[string]bool{}
	for _, wf := range workspaceFiles {
		base := filepath.Base(wf)
		stem := strings.TrimSuffix(base, filepath.Ext(base))
		if len(stem) < 4 {
			continue
		}
		// Build spoken variant (e.g. "SwarmPanel" -> "swarm panel", "agent_todos" -> "agent todos")
		camelSpaced := reVoiceCamelCase.ReplaceAllString(stem, "$1 $2")
		spaced := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(camelSpaced, "_", " "), "-", " "))
		if strings.Contains(lowerClean, strings.ToLower(base)) || (len(spaced) >= 6 && strings.Contains(lowerClean, spaced)) {
			if !seen[wf] {
				seen[wf] = true
				resolved = append(resolved, wf)
			}
			if !strings.Contains(cleaned, base) && strings.Contains(lowerClean, spaced) {
				re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(spaced))
				cleaned = re.ReplaceAllString(cleaned, base)
			}
		}
		if len(resolved) >= 5 {
			break
		}
	}

	return voiceCleanupResult{
		Original: raw,
		Cleaned:  cleaned,
		Resolved: resolved,
	}
}

func (s *Server) handleVoiceCleanup(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	var body struct {
		Text      string `json:"text"`
		Workspace string `json:"workspace"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	var files []string
	if strings.TrimSpace(body.Workspace) != "" {
		if idx, err := s.index.scan(r.Context(), body.Workspace, false); err == nil {
			for _, f := range idx.Files {
				files = append(files, f)
			}
		}
	}
	sendJSON(w, http.StatusOK, cleanVoiceTranscript(body.Text, files))
}
