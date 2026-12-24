package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type gitWorktreeEntry struct {
	Path      string `json:"path"`
	Head      string `json:"head,omitempty"`
	Branch    string `json:"branch,omitempty"`
	IsBare    bool   `json:"isBare,omitempty"`
	Detached  bool   `json:"detached,omitempty"`
	IsPrimary bool   `json:"isPrimary,omitempty"`
	IsCrypton bool   `json:"isCrypton,omitempty"`
	Name      string `json:"name,omitempty"`
}

var validWorktreeNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$`)

func sanitizeWorktreeName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if !validWorktreeNameRe.MatchString(n) {
		return "", fmt.Errorf("invalid worktree name %q (use 1-48 alphanumeric, '-', or '_' characters)", name)
	}
	return n, nil
}

func cryptonWorktreesDir(workspaceRoot string) string {
	return filepath.Join(workspaceRoot, ".crypton", "worktrees")
}

// listGitWorktrees parses `git worktree list --porcelain` so both Crypton-managed
// sandboxes and user worktrees are visible and branch collisions are prevented.
func listGitWorktrees(ctx context.Context, workspaceRoot string) ([]gitWorktreeEntry, error) {
	root := strings.TrimSpace(workspaceRoot)
	if root == "" {
		return nil, fmt.Errorf("no workspace selected")
	}
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := gitOutput(c, root, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("git worktree list failed: %w", err)
	}
	absRoot, _ := filepath.Abs(root)
	managedDir, _ := filepath.Abs(cryptonWorktreesDir(root))
	normManaged := strings.ToLower(filepath.ToSlash(managedDir)) + "/"
	normRoot := strings.ToLower(filepath.ToSlash(absRoot))

	var entries []gitWorktreeEntry
	var cur *gitWorktreeEntry
	flush := func() {
		if cur == nil || cur.Path == "" {
			return
		}
		absP, _ := filepath.Abs(cur.Path)
		normP := strings.ToLower(filepath.ToSlash(absP))
		if normP == normRoot {
			cur.IsPrimary = true
		}
		if strings.HasPrefix(normP, normManaged) {
			cur.IsCrypton = true
			cur.Name = filepath.Base(absP)
		}
		entries = append(entries, *cur)
		cur = nil
	}

	for _, rawLine := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			flush()
			continue
		}
		switch {
		case strings.HasPrefix(line, "worktree "):
			flush()
			cur = &gitWorktreeEntry{Path: strings.TrimSpace(strings.TrimPrefix(line, "worktree "))}
		case cur != nil && strings.HasPrefix(line, "HEAD "):
			cur.Head = strings.TrimSpace(strings.TrimPrefix(line, "HEAD "))
		case cur != nil && strings.HasPrefix(line, "branch "):
			b := strings.TrimSpace(strings.TrimPrefix(line, "branch "))
			cur.Branch = strings.TrimPrefix(b, "refs/heads/")
		case cur != nil && line == "bare":
			cur.IsBare = true
		case cur != nil && line == "detached":
			cur.Detached = true
		}
	}
	flush()
	return entries, nil
}

// createIsolatedWorktree spawns a clean Git worktree sandbox under <workspace>/.crypton/worktrees/<name>
// on branch crypton/wt-<name>, guarding against duplicate branch checkouts (inspired by T3Code sharedCheckoutGuard).
func createIsolatedWorktree(ctx context.Context, workspaceRoot, rawName, baseRef string) (gitWorktreeEntry, error) {
	root := strings.TrimSpace(workspaceRoot)
	if root == "" {
		return gitWorktreeEntry{}, fmt.Errorf("no workspace selected")
	}
	name, err := sanitizeWorktreeName(rawName)
	if err != nil {
		return gitWorktreeEntry{}, err
	}
	cleanBase, err := sanitizeGitDiffRef(baseRef)
	if err != nil {
		return gitWorktreeEntry{}, err
	}
	if cleanBase == "" {
		cleanBase = "HEAD"
	}

	branchName := "crypton/wt-" + name
	existing, err := listGitWorktrees(ctx, root)
	if err != nil {
		return gitWorktreeEntry{}, err
	}
	for _, e := range existing {
		if e.Branch == branchName || (e.IsCrypton && strings.EqualFold(e.Name, name)) {
			return gitWorktreeEntry{}, fmt.Errorf("worktree or branch %q already exists at %s", branchName, e.Path)
		}
	}

	baseDir := cryptonWorktreesDir(root)
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return gitWorktreeEntry{}, err
	}
	wtPath := filepath.Join(baseDir, name)
	if _, statErr := os.Stat(wtPath); statErr == nil {
		return gitWorktreeEntry{}, fmt.Errorf("worktree directory %s already exists", wtPath)
	}

	c, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	// If the branch already exists locally, attach to it; otherwise create a fresh branch from cleanBase.
	if _, berr := gitOutput(c, root, "rev-parse", "--verify", "--quiet", "refs/heads/"+branchName); berr == nil {
		if _, err := gitOutput(c, root, "worktree", "add", wtPath, branchName); err != nil {
			return gitWorktreeEntry{}, fmt.Errorf("git worktree add failed: %w", err)
		}
	} else {
		if _, err := gitOutput(c, root, "worktree", "add", "-b", branchName, wtPath, cleanBase); err != nil {
			return gitWorktreeEntry{}, fmt.Errorf("git worktree add -b failed: %w", err)
		}
	}

	headSHA, _ := gitOutput(c, wtPath, "rev-parse", "--short", "HEAD")
	return gitWorktreeEntry{
		Path:      wtPath,
		Head:      strings.TrimSpace(headSHA),
		Branch:    branchName,
		IsCrypton: true,
		Name:      name,
	}, nil
}

func diffIsolatedWorktree(ctx context.Context, workspaceRoot, rawName string) (string, string, error) {
	name, err := sanitizeWorktreeName(rawName)
	if err != nil {
		return "", "", err
	}
	wtPath := filepath.Join(cryptonWorktreesDir(workspaceRoot), name)
	if _, err := os.Stat(wtPath); err != nil {
		return "", "", fmt.Errorf("worktree %q not found", name)
	}
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	statusOut, err := gitOutput(c, wtPath, "status", "-sb")
	if err != nil {
		return "", "", err
	}
	diffOut, _ := gitOutput(c, wtPath, "diff", "HEAD", "--no-ext-diff", "--no-textconv")
	if len(diffOut) > 32*1024 {
		diffOut = diffOut[:32*1024] + "\n... [worktree diff truncated at 32 KiB]"
	}
	return strings.TrimSpace(statusOut), strings.TrimSpace(diffOut), nil
}

func removeIsolatedWorktree(ctx context.Context, workspaceRoot, rawName string, force bool) error {
	name, err := sanitizeWorktreeName(rawName)
	if err != nil {
		return err
	}
	wtPath := filepath.Join(cryptonWorktreesDir(workspaceRoot), name)
	c, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, wtPath)
	if _, err := gitOutput(c, workspaceRoot, args...); err != nil {
		return fmt.Errorf("git worktree remove failed: %w", err)
	}
	// Cleanly prune orphaned branch if created by Crypton and unmerged force-delete only when requested.
	branchName := "crypton/wt-" + name
	if force {
		_, _ = gitOutput(c, workspaceRoot, "branch", "-D", branchName)
	} else {
		_, _ = gitOutput(c, workspaceRoot, "branch", "-d", branchName)
	}
	return nil
}

func (s *Server) handleAgentWorktrees(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		diffName := strings.TrimSpace(r.URL.Query().Get("diff"))
		if diffName != "" {
			st, patch, err := diffIsolatedWorktree(r.Context(), ws, diffName)
			if err != nil {
				sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			sendJSON(w, http.StatusOK, map[string]any{"name": diffName, "status": st, "patch": patch})
			return
		}
		entries, err := listGitWorktrees(r.Context(), ws)
		if err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"worktrees": entries})

	case http.MethodPost:
		var body struct {
			Workspace string `json:"workspace"`
			Name      string `json:"name"`
			BaseRef   string `json:"baseRef"`
		}
		if err := readJSONBody(r, &body); err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
			return
		}
		entry, err := createIsolatedWorktree(r.Context(), body.Workspace, body.Name, body.BaseRef)
		if err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"ok": true, "worktree": entry})

	case http.MethodDelete:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		name := strings.TrimSpace(r.URL.Query().Get("name"))
		force := r.URL.Query().Get("force") == "1" || r.URL.Query().Get("force") == "true"
		if err := removeIsolatedWorktree(r.Context(), ws, name, force); err != nil {
			sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		sendJSON(w, http.StatusOK, map[string]bool{"ok": true})

	default:
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}
