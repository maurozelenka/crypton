package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type gitBuffer struct {
	strings.Builder
	truncated bool
}

func (buf *gitBuffer) Write(p []byte) (int, error) {
	n := min(len(p), 512*1024-buf.Len())
	buf.Builder.Write(p[:n])
	if n < len(p) {
		buf.truncated = true
	}
	return len(p), nil
}
func gitOutput(ctx context.Context, root string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-pager", "--literal-pathspecs", "-c", "color.ui=false", "-c", "core.quotepath=false"}, args...)...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true")
	cmd.WaitDelay = 2 * time.Second
	hideCmdWindow(cmd)
	var out, diagnostics gitBuffer
	cmd.Stdout = &out
	cmd.Stderr = &diagnostics
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if diagnostics.Len() > 0 {
			return "", fmt.Errorf("%s", strings.TrimSpace(diagnostics.String()))
		}
		return "", err
	}
	if out.truncated {
		return "", fmt.Errorf("Git output exceeds 512 KiB. Review a smaller change")
	}
	return out.String(), nil
}

type gitEntry struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}
type gitState struct {
	Branch   string     `json:"branch"`
	Branches []string   `json:"branches"`
	Changes  []gitEntry `json:"changes"`
	Staged   string     `json:"staged"`
	Revision string     `json:"revision"`
	Ahead    int        `json:"ahead"`
	Behind   int        `json:"behind"`
}

func parseNumstat(raw string, stats map[string][2]int) {
	for _, line := range strings.Split(raw, "\n") {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 3 {
			continue
		}
		add, _ := strconv.Atoi(parts[0])
		del, _ := strconv.Atoi(parts[1])
		p := filepath.ToSlash(strings.TrimSpace(parts[2]))
		cur := stats[p]
		cur[0] += add
		cur[1] += del
		stats[p] = cur
	}
}

func countUntrackedFileLines(root, relPath string) int {
	absPath, err := safeWorkspacePath(root, relPath)
	if err != nil {
		return 0
	}
	info, err := os.Lstat(absPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 2*1024*1024 {
		return 0
	}
	f, err := os.Open(absPath)
	if err != nil {
		return 0
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 2*1024*1024))
	if err != nil || len(data) == 0 || bytes.IndexByte(data, 0) >= 0 {
		return 0
	}
	count := bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		count++
	}
	return count
}

var checkpointIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{4,64}$`)

// captureGitCheckpoint snapshots the current working tree (staged + unstaged)
// into refs/crypton/checkpoints/<turnID> without altering the user's index or HEAD.
func captureGitCheckpoint(ctx context.Context, root, turnID string) (string, error) {
	if !checkpointIDPattern.MatchString(turnID) {
		return "", fmt.Errorf("invalid checkpoint id")
	}
	gitLock.Lock()
	defer gitLock.Unlock()
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	inside, err := gitOutput(c, root, "rev-parse", "--is-inside-work-tree")
	if err != nil || strings.TrimSpace(inside) != "true" {
		return "", nil
	}
	oid, err := gitOutput(c, root, "stash", "create")
	if err != nil {
		return "", err
	}
	oid = strings.TrimSpace(oid)
	if oid == "" {
		oid, err = gitOutput(c, root, "rev-parse", "HEAD")
		if err != nil {
			return "", nil
		}
		oid = strings.TrimSpace(oid)
	}
	if oid == "" {
		return "", nil
	}
	if _, err := gitOutput(c, root, "update-ref", "refs/crypton/checkpoints/"+turnID, oid); err != nil {
		return "", err
	}
	return turnID, nil
}

var gitLock sync.Mutex

func projectGit(parent context.Context, b projectRequest) (any, error) {
	gitLock.Lock()
	defer gitLock.Unlock()
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	run := func(args ...string) (string, error) { return gitOutput(ctx, b.Root, args...) }
	prefix, err := run("rev-parse", "--show-prefix")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(prefix) != "" {
		return nil, fmt.Errorf("open the top-level Git folder to manage changes")
	}
	staged := func() (string, error) {
		return run("diff", "--cached", "--no-ext-diff", "--no-textconv", "--full-index", "--")
	}
	switch b.Action {
	case "status":
		var state gitState
		var (
			branch, names, raw, nsUnstaged, nsStaged, counts, stagedDiff string
			errBranch, errNames, errRaw, errStaged                       error
		)
		var wg sync.WaitGroup
		wg.Add(7)
		go func() { defer wg.Done(); branch, errBranch = run("branch", "--show-current") }()
		go func() { defer wg.Done(); names, errNames = run("for-each-ref", "--format=%(refname:short)", "refs/heads/") }()
		go func() {
			defer wg.Done()
			raw, errRaw = run("status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all")
		}()
		go func() { defer wg.Done(); nsUnstaged, _ = run("diff", "--numstat") }()
		go func() { defer wg.Done(); nsStaged, _ = run("diff", "--cached", "--numstat") }()
		go func() { defer wg.Done(); counts, _ = run("rev-list", "--left-right", "--count", "@{u}...HEAD") }()
		go func() { defer wg.Done(); stagedDiff, errStaged = staged() }()
		wg.Wait()

		if errBranch != nil {
			return nil, errBranch
		}
		if errNames != nil {
			return nil, errNames
		}
		if errRaw != nil {
			return nil, errRaw
		}
		if errStaged != nil {
			return nil, errStaged
		}
		state.Branch = strings.TrimSpace(branch)
		state.Branches = strings.Fields(names)
		numstats := map[string][2]int{}
		if nsUnstaged != "" {
			parseNumstat(nsUnstaged, numstats)
		}
		if nsStaged != "" {
			parseNumstat(nsStaged, numstats)
		}
		state.Changes = []gitEntry{}
		for _, row := range strings.Split(raw, "\x00") {
			if len(row) > 3 {
				p := row[3:]
				status := row[:2]
				st := numstats[filepath.ToSlash(p)]
				additions := st[0]
				if status == "??" && additions == 0 && st[1] == 0 {
					additions = countUntrackedFileLines(b.Root, p)
				}
				state.Changes = append(state.Changes, gitEntry{
					Path:      p,
					Status:    status,
					Additions: additions,
					Deletions: st[1],
				})
			}
		}
		if counts != "" {
			fields := strings.Fields(counts)
			if len(fields) == 2 {
				state.Behind, _ = strconv.Atoi(fields[0])
				state.Ahead, _ = strconv.Atoi(fields[1])
			}
		}
		state.Staged = stagedDiff
		state.Revision = revision(state.Branch + "\n" + state.Staged)
		return state, nil
	case "stage_all":
		_, err = run("add", "-A")
	case "discard":
		if !filepath.IsLocal(b.Path) || filepath.Clean(b.Path) == "." {
			return nil, fmt.Errorf("choose a single project file")
		}
		if info, e := os.Lstat(filepath.Join(b.Root, b.Path)); e == nil && info.IsDir() {
			return nil, fmt.Errorf("select a file, not a directory")
		}
		if _, e := run("ls-files", "--error-unmatch", "--", b.Path); e != nil {
			return nil, fmt.Errorf("cannot discard untracked file")
		}
		_, err = run("checkout", "--", b.Path)
	case "push":
		branch, e := run("branch", "--show-current")
		if e != nil {
			return nil, e
		}
		branch = strings.TrimSpace(branch)
		if branch == "" {
			return nil, fmt.Errorf("cannot push from detached HEAD")
		}
		out, e := run("push", "-u", "origin", branch)
		if e != nil {
			return nil, e
		}
		return map[string]any{"ok": true, "output": strings.TrimSpace(out)}, nil
	case "log":
		raw, e := run("log", "-n", "15", "--pretty=format:%H%x1f%h%x1f%s%x1f%ar%x1f%an")
		if e != nil {
			return map[string]any{"commits": []any{}}, nil
		}
		commits := make([]map[string]string, 0)
		for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
			if line == "" {
				continue
			}
			parts := strings.Split(line, "\x1f")
			if len(parts) < 5 {
				continue
			}
			commits = append(commits, map[string]string{
				"hash":      parts[0],
				"shortHash": parts[1],
				"subject":   parts[2],
				"date":      parts[3],
				"author":    parts[4],
			})
		}
		return map[string]any{"commits": commits}, nil
	case "worktrees":
		raw, e := run("worktree", "list", "--porcelain")
		if e != nil {
			return nil, e
		}
		worktrees := make([]map[string]string, 0)
		var cur map[string]string
		for _, line := range strings.Split(raw, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				if cur != nil {
					worktrees = append(worktrees, cur)
					cur = nil
				}
				continue
			}
			if strings.HasPrefix(line, "worktree ") {
				if cur != nil {
					worktrees = append(worktrees, cur)
				}
				cur = map[string]string{"path": strings.TrimPrefix(line, "worktree ")}
			} else if cur != nil && strings.HasPrefix(line, "HEAD ") {
				cur["head"] = strings.TrimPrefix(line, "HEAD ")
			} else if cur != nil && strings.HasPrefix(line, "branch ") {
				cur["branch"] = strings.TrimPrefix(strings.TrimPrefix(line, "branch "), "refs/heads/")
			}
		}
		if cur != nil {
			worktrees = append(worktrees, cur)
		}
		return map[string]any{"worktrees": worktrees}, nil
	case "worktree_add":
		if b.Value == "" || strings.HasPrefix(b.Value, "-") || strings.HasPrefix(b.Value, "@") {
			return nil, fmt.Errorf("invalid branch name")
		}
		if _, err = run("check-ref-format", "--branch", b.Value); err != nil {
			return nil, err
		}
		safeSuffix := strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
				return r
			}
			return '-'
		}, b.Value)
		dest := filepath.Join(filepath.Dir(b.Root), filepath.Base(b.Root)+"-wt-"+safeSuffix)
		if _, err = run("worktree", "add", "-b", b.Value, dest); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "path": dest, "name": filepath.Base(dest), "branch": b.Value}, nil
	case "pr_list":
		ghBin := findCLIBinary("gh")
		if ghBin == "" {
			return map[string]any{"available": false, "reason": "GitHub CLI (gh) not installed", "prs": []any{}}, nil
		}
		ghCtx, ghCancel := context.WithTimeout(parent, 15*time.Second)
		defer ghCancel()
		cmd := exec.CommandContext(ghCtx, ghBin, "pr", "list", "--limit", "12", "--json", "number,title,state,headRefName,url,author,updatedAt")
		cmd.Dir = b.Root
		hideCmdWindow(cmd)
		var out, stderr gitBuffer
		cmd.Stdout = &out
		cmd.Stderr = &stderr
		if e := cmd.Run(); e != nil {
			reason := strings.TrimSpace(stderr.String())
			if reason == "" {
				reason = e.Error()
			}
			return map[string]any{"available": false, "reason": reason, "prs": []any{}}, nil
		}
		var parsed []map[string]any
		if e := json.Unmarshal([]byte(out.String()), &parsed); e != nil {
			return map[string]any{"available": false, "reason": "Could not parse GitHub CLI output", "prs": []any{}}, nil
		}
		return map[string]any{"available": true, "prs": parsed}, nil
	case "checkpoint_restore":
		id := strings.TrimSpace(b.Value)
		if !checkpointIDPattern.MatchString(id) {
			return nil, fmt.Errorf("invalid checkpoint id")
		}
		ref := "refs/crypton/checkpoints/" + id
		if _, err = run("rev-parse", "--verify", ref); err != nil {
			return nil, fmt.Errorf("checkpoint not found")
		}
		if _, err = run("checkout", ref, "--", "."); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, nil
	case "pr_create":
		ghBin := findCLIBinary("gh")
		if ghBin == "" {
			return nil, fmt.Errorf("GitHub CLI (gh) not installed")
		}
		title := strings.TrimSpace(b.Value)
		if title == "" {
			return nil, fmt.Errorf("enter a PR title")
		}
		ghCtx, ghCancel := context.WithTimeout(parent, 25*time.Second)
		defer ghCancel()
		cmd := exec.CommandContext(ghCtx, ghBin, "pr", "create", "--title", title, "--body", b.Body)
		cmd.Dir = b.Root
		hideCmdWindow(cmd)
		var out, stderr gitBuffer
		cmd.Stdout = &out
		cmd.Stderr = &stderr
		if e := cmd.Run(); e != nil {
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = e.Error()
			}
			return nil, fmt.Errorf("%s", msg)
		}
		return map[string]any{"ok": true, "url": strings.TrimSpace(out.String())}, nil
	case "stage", "unstage", "diff":
		if !filepath.IsLocal(b.Path) || filepath.Clean(b.Path) == "." {
			return nil, fmt.Errorf("choose a single project file")
		}
		if info, err := os.Lstat(filepath.Join(b.Root, b.Path)); err == nil && info.IsDir() {
			return nil, fmt.Errorf("select a file, not a directory")
		}
		if b.Action == "stage" {
			_, err = run("add", "--", b.Path)
		} else if b.Action == "unstage" {
			if _, headErr := run("rev-parse", "--verify", "HEAD"); headErr == nil {
				_, err = run("restore", "--staged", "--", b.Path)
			} else {
				_, err = run("rm", "--cached", "--", b.Path)
			}
		} else {
			var diff string
			diff, err = run("diff", "--no-ext-diff", "--no-textconv", "--", b.Path)
			if err == nil && diff == "" {
				if _, trackedErr := run("ls-files", "--error-unmatch", "--", b.Path); trackedErr != nil {
					p, e := inspectSource(b.Root, b.Path)
					if e != nil {
						return nil, e
					}
					added := fileProposal{after: p.before}
					diff, err = added.preview()
				}
			}
			return map[string]string{"diff": diff}, err
		}
	case "branch", "switch":
		if b.Value == "" || strings.HasPrefix(b.Value, "-") || strings.HasPrefix(b.Value, "@") {
			return nil, fmt.Errorf("invalid branch name")
		}
		if _, err = run("check-ref-format", "--branch", b.Value); err != nil {
			return nil, err
		}
		if b.Action == "branch" {
			_, err = run("switch", "-c", b.Value)
		} else {
			_, err = run("switch", "--no-guess", b.Value)
		}
	case "commit":
		if strings.TrimSpace(b.Value) == "" {
			return nil, fmt.Errorf("enter a commit message")
		}
		branch, e := run("branch", "--show-current")
		if e != nil {
			return nil, e
		}
		diff, e := staged()
		if e != nil {
			return nil, e
		}
		if diff == "" || revision(strings.TrimSpace(branch)+"\n"+diff) != b.Revision {
			return nil, fmt.Errorf("staged changes changed. Refresh and review again")
		}
		_, err = run("commit", "-m", b.Value)
	default:
		return nil, fmt.Errorf("unsupported Git action")
	}
	return map[string]bool{"ok": err == nil}, err
}
