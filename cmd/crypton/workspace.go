package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

var reGitHubRepo = regexp.MustCompile(`^(?:https?://github\.com/)?([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)

var skipDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	"__pycache__":  true,
	".next":        true,
	".venv":        true,
	"venv":         true,
	"target":       true,
}

func safeWorkspacePath(root, rel string) (string, error) {
	absRoot, err := filepath.Abs(strings.TrimSpace(root))
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absRoot)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("workspace folder does not exist")
	}
	cleanRel := strings.TrimSpace(rel)
	if cleanRel == "" || cleanRel == "." || cleanRel == "/" {
		return absRoot, nil
	}
	target := filepath.Join(absRoot, filepath.Clean(cleanRel))
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	relCheck, err := filepath.Rel(absRoot, absTarget)
	if err != nil || strings.HasPrefix(relCheck, "..") {
		return "", fmt.Errorf("access outside selected workspace is forbidden")
	}
	return absTarget, nil
}

func workspaceListFiles(root, subdir string) (string, string) {
	base, err := safeWorkspacePath(root, subdir)
	if err != nil {
		return "Error: " + err.Error(), "Invalid path"
	}
	absRoot, _ := filepath.Abs(root)
	var entries []string
	const maxEntries = 120

	_ = filepath.WalkDir(base, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if skipDirs[d.Name()] && path != base {
				return filepath.SkipDir
			}
			return nil
		}
		if len(entries) >= maxEntries {
			return filepath.SkipAll
		}
		rel, err := filepath.Rel(absRoot, path)
		if err == nil {
			entries = append(entries, filepath.ToSlash(rel))
		}
		return nil
	})

	if len(entries) == 0 {
		return "No files found in workspace.", "0 files"
	}
	return strings.Join(entries, "\n"), fmt.Sprintf("%d file(s)", len(entries))
}

func workspaceReadFile(root, relPath string) (string, string) {
	target, err := safeWorkspacePath(root, relPath)
	if err != nil {
		return "Error: " + err.Error(), "Invalid path"
	}
	info, err := os.Stat(target)
	if err != nil {
		return "Error: file not found", "Not found"
	}
	if info.IsDir() {
		return "Error: path is a directory, use list_files instead", "Is directory"
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return "Error reading file: " + err.Error(), "Read error"
	}
	// Reject obvious binary files (NUL byte in first 512 bytes)
	checkLen := len(data)
	if checkLen > 512 {
		checkLen = 512
	}
	for i := 0; i < checkLen; i++ {
		if data[i] == 0 {
			return "Error: binary file cannot be read as text", "Binary file"
		}
	}
	const maxChars = 12000
	text := string(data)
	truncated := false
	if len(text) > maxChars {
		text = text[:maxChars] + "\n... [truncated]"
		truncated = true
	}
	summary := fmt.Sprintf("%d bytes", len(data))
	if truncated {
		summary += " (truncated)"
	}
	return text, summary
}

func workspaceSearchFiles(root, query string) (string, string) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return "Error: empty search query", "Empty query"
	}
	absRoot, err := safeWorkspacePath(root, "")
	if err != nil {
		return "Error: " + err.Error(), "Invalid workspace"
	}

	var matches []string
	const maxMatches = 30

	_ = filepath.WalkDir(absRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if skipDirs[d.Name()] && path != absRoot {
				return filepath.SkipDir
			}
			return nil
		}
		if len(matches) >= maxMatches {
			return filepath.SkipAll
		}
		info, err := d.Info()
		if err != nil || info.Size() > 512*1024 {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()

		rel, _ := filepath.Rel(absRoot, path)
		relSlash := filepath.ToSlash(rel)
		scanner := bufio.NewScanner(f)
		lineNo := 0
		for scanner.Scan() {
			lineNo++
			line := scanner.Text()
			if strings.Contains(strings.ToLower(line), q) {
				trimmed := strings.TrimSpace(line)
				if len(trimmed) > 160 {
					trimmed = trimmed[:160] + "..."
				}
				matches = append(matches, fmt.Sprintf("%s:%d: %s", relSlash, lineNo, trimmed))
				if len(matches) >= maxMatches {
					return filepath.SkipAll
				}
			}
		}
		return nil
	})

	if len(matches) == 0 {
		return "No matches found for: " + query, "0 matches"
	}
	return strings.Join(matches, "\n"), fmt.Sprintf("%d match(es)", len(matches))
}

func (s *Server) handlePickFolder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()

	selected, err := pickFolderOS(ctx)
	if err != nil || selected == "" {
		sendJSON(w, http.StatusOK, map[string]any{"cancelled": true})
		return
	}

	clean := filepath.Clean(selected)
	sendJSON(w, http.StatusOK, map[string]any{
		"cancelled": false,
		"path":      clean,
		"name":      filepath.Base(clean),
	})
}

func (s *Server) handleWorkspaceTree(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Path string `json:"path"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Path) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing workspace path"})
		return
	}
	absRoot, err := safeWorkspacePath(body.Path, "")
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	files := make([]string, 0, 64)
	const maxFiles = 200
	_ = filepath.WalkDir(absRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if skipDirs[d.Name()] && path != absRoot {
				return filepath.SkipDir
			}
			return nil
		}
		if len(files) >= maxFiles {
			return filepath.SkipAll
		}
		if rel, err := filepath.Rel(absRoot, path); err == nil {
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	sendJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (s *Server) handleWorkspaceRead(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Root string `json:"root"`
		Path string `json:"path"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Root) == "" || strings.TrimSpace(body.Path) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing root or path"})
		return
	}
	content, summary := workspaceReadFile(body.Root, body.Path)
	if strings.HasPrefix(content, "Error:") {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": content})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"name":    filepath.Base(body.Path),
		"path":    body.Path,
		"content": content,
		"summary": summary,
	})
}

func workspaceWriteFile(root, relPath, content string) (string, string) {
	target, err := safeWorkspacePath(root, relPath)
	if err != nil {
		return "Error: " + err.Error(), "Invalid path"
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "Error creating directories: " + err.Error(), "Mkdir error"
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		return "Error writing file: " + err.Error(), "Write error"
	}
	lines := strings.Count(content, "\n") + 1
	return fmt.Sprintf("Successfully wrote %s (%d bytes, %d lines).", relPath, len(content), lines),
		fmt.Sprintf("Wrote %d lines", lines)
}

func workspaceRunCommand(ctx context.Context, root, command string) (string, string) {
	absRoot, err := safeWorkspacePath(root, "")
	if err != nil {
		return "Error: " + err.Error(), "Invalid workspace"
	}
	cmdStr := strings.TrimSpace(command)
	if cmdStr == "" {
		return "Error: empty command", "Empty command"
	}
	runCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(runCtx, "powershell", "-NoProfile", "-Command", cmdStr)
	} else {
		cmd = exec.CommandContext(runCtx, "sh", "-c", cmdStr)
	}
	cmd.Dir = absRoot

	var outBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &outBuf

	runErr := cmd.Run()
	output := outBuf.String()
	if len(output) > 12000 {
		output = output[:12000] + "\n... [output truncated]"
	}
	if runErr != nil {
		return fmt.Sprintf("Exit error: %v\nOutput:\n%s", runErr, output), "Exit non-zero"
	}
	if strings.TrimSpace(output) == "" {
		return "(Command exited with code 0, no output)", "Exit 0"
	}
	return output, "Exit 0"
}

func (s *Server) handleWorkspaceClone(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Repo string `json:"repo"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Repo) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing GitHub repository"})
		return
	}
	m := reGitHubRepo.FindStringSubmatch(strings.TrimSpace(body.Repo))
	if len(m) != 3 {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Use format owner/repo or https://github.com/owner/repo"})
		return
	}
	owner, repo := m[1], m[2]
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	reposDir := filepath.Join(cfgDir, "Crypton", "repos")
	if err := os.MkdirAll(reposDir, 0o755); err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	dest := filepath.Join(reposDir, owner+"__"+repo)
	if info, err := os.Stat(dest); err != nil || !info.IsDir() {
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		cloneURL := fmt.Sprintf("https://github.com/%s/%s.git", owner, repo)
		cmd := exec.CommandContext(ctx, "git", "clone", "--depth", "1", cloneURL, dest)
		out, err := cmd.CombinedOutput()
		if err != nil {
			sendJSON(w, http.StatusBadGateway, map[string]string{"error": "git clone failed: " + strings.TrimSpace(string(out))})
			return
		}
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"path": dest,
		"name": owner + "/" + repo,
	})
}
