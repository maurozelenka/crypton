package main

import (
	"context"
	"fmt"
	"strings"
)

// patchBundle represents a validated, all-or-nothing multi-file edit transaction.
type patchBundle struct {
	root      string
	proposals []*fileProposal
}

func proposePatchFiles(root string, args map[string]any) (*patchBundle, error) {
	rawChanges, ok := args["changes"].([]any)
	if !ok || len(rawChanges) == 0 {
		return nil, fmt.Errorf("patch_files needs a non-empty changes array")
	}
	if len(rawChanges) > 10 {
		return nil, fmt.Errorf("patch_files supports at most 10 file changes per call")
	}

	// Group edits targeting the same file so multiple hunks in one file compose cleanly.
	byPath := make(map[string]*fileProposal)
	var order []string

	for i, item := range rawChanges {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("change #%d must be an object with path, old_text, new_text", i+1)
		}
		norm := normalizeToolCallArgs("edit_file", m)
		path, _ := norm["path"].(string)
		oldText, _ := norm["old_text"].(string)
		newText, hasNew := norm["new_text"].(string)
		if strings.TrimSpace(path) == "" || oldText == "" || !hasNew {
			return nil, fmt.Errorf("change #%d requires path, non-empty old_text, and new_text", i+1)
		}

		p, exists := byPath[path]
		if !exists {
			var err error
			p, err = inspectSource(root, path)
			if err != nil {
				return nil, fmt.Errorf("change #%d (%s): %w", i+1, path, err)
			}
			if !p.exists {
				return nil, fmt.Errorf("change #%d (%s): file does not exist", i+1, path)
			}
			p.after = p.before
			byPath[path] = p
			order = append(order, path)
		}

		working := p.after
		oldApply, newApply := oldText, newText
		if strings.Contains(working, "\r\n") {
			oldApply = windowsLines(oldApply)
			newApply = windowsLines(newApply)
		}
		updated, matched, ambiguous := locateAndApplyEdit(working, oldApply, newApply)
		if !matched {
			reason := "old_text not found" + nearestLineHint(working, oldApply)
			if ambiguous {
				reason = "old_text matched multiple locations"
			}
			return nil, fmt.Errorf("change #%d (%s): %s", i+1, path, reason)
		}
		p.after = updated
	}

	proposals := make([]*fileProposal, 0, len(order))
	for _, path := range order {
		p := byPath[path]
		if p.after == p.before {
			return nil, fmt.Errorf("%s: no changes to apply", path)
		}
		if len(p.after) > maxSourceBytes || strings.ContainsRune(p.after, 0) {
			return nil, fmt.Errorf("%s: invalid output text", path)
		}
		proposals = append(proposals, p)
	}
	return &patchBundle{root: root, proposals: proposals}, nil
}

func (b *patchBundle) preview() (string, error) {
	var sb strings.Builder
	for i, p := range b.proposals {
		diff, err := p.preview()
		if err != nil {
			return "", fmt.Errorf("%s: %w", p.path, err)
		}
		if i > 0 {
			sb.WriteString("\n\n")
		}
		fmt.Fprintf(&sb, "--- %s\n+++ %s\n%s", p.path, p.path, diff)
	}
	out := sb.String()
	if len(out) > 64<<10 {
		return "", fmt.Errorf("combined patch too large to review; split into smaller patch_files calls")
	}
	return out, nil
}

// commit applies every proposal and automatically rolls back already-committed files
// if any later file fails to write, preserving transactional atomicity.
func (b *patchBundle) commit(ctx context.Context) error {
	committed := make([]*fileProposal, 0, len(b.proposals))
	for _, p := range b.proposals {
		if err := p.commit(ctx); err != nil {
			// Roll back earlier files in reverse order.
			for j := len(committed) - 1; j >= 0; j-- {
				rev := *committed[j]
				rev.before, rev.after = rev.after, rev.before
				_ = rev.commit(context.Background())
			}
			return fmt.Errorf("%s: %w (earlier files in batch rolled back)", p.path, err)
		}
		committed = append(committed, p)
	}
	return nil
}

func (b *patchBundle) pathsSummary() string {
	paths := make([]string, len(b.proposals))
	for i, p := range b.proposals {
		paths[i] = p.path
	}
	return strings.Join(paths, ", ")
}
