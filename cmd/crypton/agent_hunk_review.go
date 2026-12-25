package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

type diffHunk struct {
	ID        string `json:"id"`
	File      string `json:"file"`
	Header    string `json:"header"`
	Content   string `json:"content"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

func parseUnifiedDiffHunks(patch string) (fileHeaders map[string]string, hunks []diffHunk) {
	fileHeaders = map[string]string{}
	curFile := ""
	var curHeaderLines []string
	var curHunk *diffHunk
	hunkIdx := 0

	flushHunk := func() {
		if curHunk != nil {
			hunks = append(hunks, *curHunk)
			curHunk = nil
		}
	}

	for _, rawLine := range strings.Split(strings.ReplaceAll(patch, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(rawLine, "diff --git ") {
			flushHunk()
			curHeaderLines = []string{rawLine}
			parts := strings.Fields(rawLine)
			if len(parts) >= 4 {
				curFile = strings.TrimPrefix(parts[3], "b/")
			}
			continue
		}
		if strings.HasPrefix(rawLine, "index ") || strings.HasPrefix(rawLine, "--- ") || strings.HasPrefix(rawLine, "+++ ") {
			if strings.HasPrefix(rawLine, "+++ b/") {
				curFile = strings.TrimSpace(strings.TrimPrefix(rawLine, "+++ b/"))
			}
			curHeaderLines = append(curHeaderLines, rawLine)
			if strings.HasPrefix(rawLine, "+++ ") && curFile != "" {
				fileHeaders[curFile] = strings.Join(curHeaderLines, "\n") + "\n"
			}
			continue
		}
		if strings.HasPrefix(rawLine, "@@ ") {
			flushHunk()
			hunkIdx++
			if curFile != "" && fileHeaders[curFile] == "" && len(curHeaderLines) > 0 {
				fileHeaders[curFile] = strings.Join(curHeaderLines, "\n") + "\n"
			}
			curHunk = &diffHunk{
				ID:      fmt.Sprintf("h%d", hunkIdx),
				File:    curFile,
				Header:  rawLine,
				Content: rawLine + "\n",
			}
			continue
		}
		if curHunk != nil {
			curHunk.Content += rawLine + "\n"
			if strings.HasPrefix(rawLine, "+") && !strings.HasPrefix(rawLine, "+++") {
				curHunk.Additions++
			} else if strings.HasPrefix(rawLine, "-") && !strings.HasPrefix(rawLine, "---") {
				curHunk.Deletions++
			}
		}
	}
	flushHunk()
	return fileHeaders, hunks
}

func buildSelectiveHunkPatch(patch string, acceptedIDs []string) string {
	headers, hunks := parseUnifiedDiffHunks(patch)
	allow := map[string]bool{}
	for _, id := range acceptedIDs {
		allow[strings.TrimSpace(id)] = true
	}
	var order []string
	grouped := map[string][]diffHunk{}
	for _, h := range hunks {
		if !allow[h.ID] {
			continue
		}
		if _, ok := grouped[h.File]; !ok {
			order = append(order, h.File)
		}
		grouped[h.File] = append(grouped[h.File], h)
	}
	var sb strings.Builder
	for _, f := range order {
		if hdr, ok := headers[f]; ok {
			sb.WriteString(hdr)
		}
		for _, h := range grouped[f] {
			sb.WriteString(h.Content)
		}
	}
	return sb.String()
}

type checkpointSafetyReport struct {
	Safe       bool     `json:"safe"`
	DirtyFiles []string `json:"dirtyFiles,omitempty"`
	Reason     string   `json:"reason,omitempty"`
}

func checkCheckpointRestoreSafety(ctx context.Context, workspace string, targetFiles []string) checkpointSafetyReport {
	if !isGitRepoWorkspace(ctx, workspace) {
		return checkpointSafetyReport{Safe: true, Reason: "Non-git workspace; relying on snapshot backup"}
	}
	st, err := gitOutput(ctx, workspace, "status", "--porcelain")
	if err != nil {
		return checkpointSafetyReport{Safe: false, Reason: "Could not inspect git status"}
	}
	dirtyMap := map[string]bool{}
	for _, ln := range strings.Split(strings.ReplaceAll(st, "\r\n", "\n"), "\n") {
		if len(ln) >= 4 {
			dirtyMap[strings.TrimSpace(ln[3:])] = true
		}
	}
	var conflicts []string
	if len(targetFiles) == 0 {
		for f := range dirtyMap {
			conflicts = append(conflicts, f)
		}
	} else {
		for _, tf := range targetFiles {
			if dirtyMap[strings.TrimSpace(tf)] {
				conflicts = append(conflicts, tf)
			}
		}
	}
	if len(conflicts) > 0 {
		return checkpointSafetyReport{
			Safe:       false,
			DirtyFiles: conflicts,
			Reason:     fmt.Sprintf("%d file(s) have uncommitted local edits that restore could overwrite", len(conflicts)),
		}
	}
	return checkpointSafetyReport{Safe: true, Reason: "No dirty file conflicts detected"}
}

func (s *Server) handleAgentDiffHunks(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	var body struct {
		Patch string `json:"patch"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	_, hunks := parseUnifiedDiffHunks(body.Patch)
	sendJSON(w, http.StatusOK, map[string]any{"hunks": hunks})
}

func (s *Server) handleAgentDiffApplyHunks(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	var body struct {
		Workspace   string   `json:"workspace"`
		Patch       string   `json:"patch"`
		AcceptedIDs []string `json:"acceptedIds"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Workspace) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace or patch"})
		return
	}
	selected := buildSelectiveHunkPatch(body.Patch, body.AcceptedIDs)
	if strings.TrimSpace(selected) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "No hunks selected"})
		return
	}
	if err := applyPatchToWorkspace(r.Context(), body.Workspace, selected); err != nil {
		sendJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	dpoRecorded := false
	_, allHunks := parseUnifiedDiffHunks(body.Patch)
	acceptedSet := make(map[string]bool, len(body.AcceptedIDs))
	for _, id := range body.AcceptedIDs {
		acceptedSet[id] = true
	}
	var rejectedIDs []string
	for _, hk := range allHunks {
		if !acceptedSet[hk.ID] {
			rejectedIDs = append(rejectedIDs, hk.ID)
		}
	}
	if len(rejectedIDs) > 0 {
		rejectedPatch := buildSelectiveHunkPatch(body.Patch, rejectedIDs)
		if strings.TrimSpace(rejectedPatch) != "" {
			defaultTrajectoryStore.record(body.Workspace, trajectoryRecord{
				Mode:           "hunk_review",
				Prompt:         "Selective hunk review preference",
				ChosenModel:    "user-accepted",
				ChosenOutput:   selected,
				ChosenDiff:     selected,
				ChosenScore:    100,
				RejectedModel:  "user-rejected",
				RejectedOutput: rejectedPatch,
				RejectedScore:  0,
				Verified:       true,
			})
			dpoRecorded = true
		}
	}
	s.index.invalidate(body.Workspace)
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "appliedHunks": len(body.AcceptedIDs), "rejectedHunks": len(rejectedIDs), "dpoRecorded": dpoRecorded})
}

func (s *Server) handleCheckpointSafetyCheck(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	var body struct {
		Workspace string   `json:"workspace"`
		Files     []string `json:"files"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	sendJSON(w, http.StatusOK, checkCheckpointRestoreSafety(r.Context(), body.Workspace, body.Files))
}
