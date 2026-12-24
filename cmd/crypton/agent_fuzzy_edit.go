package main

import (
	"strings"
)

// locateAndApplyEdit tries an exact unique substring match first, and falls back to a
// safe whitespace/indentation-tolerant unique line-block match (re-indenting replacement
// to preserve the file's real tabs/spaces).
func locateAndApplyEdit(content, old, replacement string) (updated string, matched bool, ambiguous bool) {
	pos := strings.Index(content, old)
	if pos >= 0 {
		if pos != strings.LastIndex(content, old) {
			return "", false, true
		}
		return content[:pos] + replacement + content[pos+len(old):], true, false
	}

	// Tier 2: line-trimmed unique match (safe against tabs vs spaces or minor indent drift).
	oldLines := splitLinesKeepSep(old)
	if len(oldLines) == 0 {
		return "", false, false
	}
	trimmedOld := make([]string, len(oldLines))
	nonEmptyCount := 0
	longestNonEmpty := 0
	for i, l := range oldLines {
		t := strings.TrimSpace(l.text)
		trimmedOld[i] = t
		if t != "" {
			nonEmptyCount++
			if len(t) > longestNonEmpty {
				longestNonEmpty = len(t)
			}
		}
	}
	// Safety floor: require either >= 2 non-empty lines or a distinctive single line (>= 12 chars).
	if nonEmptyCount == 0 || (nonEmptyCount == 1 && longestNonEmpty < 12) {
		return "", false, false
	}

	fileLines := splitLinesKeepSep(content)
	if len(oldLines) > len(fileLines) {
		return "", false, false
	}

	matchIdx := -1
	for i := 0; i <= len(fileLines)-len(oldLines); i++ {
		ok := true
		for j := 0; j < len(oldLines); j++ {
			if strings.TrimSpace(fileLines[i+j].text) != trimmedOld[j] {
				ok = false
				break
			}
		}
		if ok {
			if matchIdx >= 0 {
				return "", false, true
			}
			matchIdx = i
		}
	}
	if matchIdx < 0 {
		return "", false, false
	}

	// Compute byte range [startByte, endByte) of the matched block in content.
	startByte := fileLines[matchIdx].offset
	lastLine := fileLines[matchIdx+len(oldLines)-1]
	endByte := lastLine.offset + len(lastLine.text)
	// Preserve trailing newline behavior of old: if old ended with \n, include the line's sep.
	if strings.HasSuffix(old, "\n") {
		endByte += len(lastLine.sep)
	}

	// Detect base indentation AND inner indent unit (e.g. 4 spaces -> tab) from the matched block.
	fileIndent := ""
	oldIndent := ""
	foundBase := false
	fileInnerUnit := ""
	oldInnerUnit := ""
	for j := 0; j < len(oldLines); j++ {
		if trimmedOld[j] == "" {
			continue
		}
		fLead := leadingWhitespace(fileLines[matchIdx+j].text)
		oLead := leadingWhitespace(oldLines[j].text)
		if !foundBase {
			fileIndent = fLead
			oldIndent = oLead
			foundBase = true
			continue
		}
		if fileInnerUnit == "" && strings.HasPrefix(fLead, fileIndent) && strings.HasPrefix(oLead, oldIndent) {
			fExtra := fLead[len(fileIndent):]
			oExtra := oLead[len(oldIndent):]
			if fExtra != "" && oExtra != "" && fExtra != oExtra {
				fileInnerUnit = fExtra
				oldInnerUnit = oExtra
			}
		}
	}
	reindented := reindentBlockWithUnit(replacement, oldIndent, fileIndent, oldInnerUnit, fileInnerUnit)
	return content[:startByte] + reindented + content[endByte:], true, false
}

type lineSlice struct {
	offset int
	text   string // line content without \r\n or \n
	sep    string // "\r\n", "\n", or ""
}

func splitLinesKeepSep(s string) []lineSlice {
	var out []lineSlice
	offset := 0
	for offset < len(s) {
		nl := strings.IndexByte(s[offset:], '\n')
		if nl < 0 {
			out = append(out, lineSlice{offset: offset, text: s[offset:], sep: ""})
			break
		}
		end := offset + nl
		if end > offset && s[end-1] == '\r' {
			out = append(out, lineSlice{offset: offset, text: s[offset : end-1], sep: "\r\n"})
		} else {
			out = append(out, lineSlice{offset: offset, text: s[offset:end], sep: "\n"})
		}
		offset = end + 1
	}
	return out
}

func leadingWhitespace(s string) string {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return s[:i]
}

func reindentBlockWithUnit(block, fromIndent, toIndent, oldUnit, fileUnit string) string {
	if fromIndent == toIndent && (oldUnit == "" || oldUnit == fileUnit) {
		return block
	}
	lines := splitLinesKeepSep(block)
	var sb strings.Builder
	for _, l := range lines {
		if strings.TrimSpace(l.text) == "" {
			sb.WriteString(l.text)
			sb.WriteString(l.sep)
			continue
		}
		lead := leadingWhitespace(l.text)
		rest := l.text[len(lead):]
		var newLead string
		if fromIndent != "" && strings.HasPrefix(lead, fromIndent) {
			extra := lead[len(fromIndent):]
			if oldUnit != "" && fileUnit != "" && strings.HasPrefix(extra, oldUnit) {
				extra = replaceLeadingUnits(extra, oldUnit, fileUnit)
			}
			newLead = toIndent + extra
		} else if fromIndent == "" {
			extra := lead
			if oldUnit != "" && fileUnit != "" && strings.HasPrefix(extra, oldUnit) {
				extra = replaceLeadingUnits(extra, oldUnit, fileUnit)
			}
			newLead = toIndent + extra
		} else {
			newLead = lead
		}
		sb.WriteString(newLead)
		sb.WriteString(rest)
		sb.WriteString(l.sep)
	}
	return sb.String()
}

func replaceLeadingUnits(s, oldUnit, newUnit string) string {
	var sb strings.Builder
	for strings.HasPrefix(s, oldUnit) {
		sb.WriteString(newUnit)
		s = s[len(oldUnit):]
	}
	sb.WriteString(s)
	return sb.String()
}

// normalizeToolCallArgs repairs common local-LLM argument key aliases (e.g. file_path -> path,
// old_string -> old_text, cmd -> command) so minor schema drift does not waste a retry step.
func normalizeToolCallArgs(toolName string, args map[string]any) map[string]any {
	if args == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(args))
	for k, v := range args {
		out[k] = v
	}
	alias := func(canonical string, alts ...string) {
		if _, exists := out[canonical]; exists {
			return
		}
		for _, a := range alts {
			if v, ok := out[a]; ok {
				out[canonical] = v
				return
			}
		}
	}

	switch toolName {
	case "read_file", "write_file", "edit_file", "multi_edit", "file_outline", "git_diff", "git_log":
		alias("path", "file_path", "filepath", "file", "filename", "target")
		if p, ok := out["path"].(string); ok {
			p = strings.TrimSpace(strings.Trim(p, `"'`))
			p = strings.TrimPrefix(p, "./")
			p = strings.TrimPrefix(p, `.\`)
			out["path"] = p
		}
		if toolName == "git_log" {
			alias("limit", "max_count", "count", "n")
		}
	case "run_command":
		alias("command", "cmd", "shell_command", "script")
	case "search_files", "find_symbol", "explore_codebase", "web_search":
		alias("query", "pattern", "q", "search", "symbol", "term")
	case "list_files":
		alias("subdir", "path", "dir", "directory")
	case "glob_files":
		alias("pattern", "glob", "query", "include")
		alias("subdir", "path", "dir", "directory")
		alias("limit", "max_files", "max_results")
	case "load_skill":
		alias("name", "skill", "skill_name", "id")
	case "read_tool_output":
		alias("id", "output_id", "outputId", "ref", "file_id")
		alias("query", "search", "filter", "pattern", "grep")
		alias("offset", "start_line", "from", "start")
		alias("limit", "lines", "max_lines", "count")
	}

	if toolName == "read_file" {
		alias("start_line", "start", "from_line", "line_start")
		alias("end_line", "end", "to_line", "line_end")
	}
	if toolName == "edit_file" {
		alias("old_text", "old_string", "search", "target", "before", "old")
		alias("new_text", "new_string", "replace", "replacement", "after", "new")
	}
	if toolName == "multi_edit" {
		if rawEdits, ok := out["edits"].([]any); ok {
			fixed := make([]any, len(rawEdits))
			for i, item := range rawEdits {
				m, mok := item.(map[string]any)
				if !mok {
					fixed[i] = item
					continue
				}
				cp := make(map[string]any, len(m))
				for k, v := range m {
					cp[k] = v
				}
				if _, ok := cp["old_text"]; !ok {
					for _, a := range []string{"old_string", "search", "target", "before", "old"} {
						if v, ok := cp[a]; ok {
							cp["old_text"] = v
							break
						}
					}
				}
				if _, ok := cp["new_text"]; !ok {
					for _, a := range []string{"new_string", "replace", "replacement", "after", "new"} {
						if v, ok := cp[a]; ok {
							cp["new_text"] = v
							break
						}
					}
				}
				fixed[i] = cp
			}
			out["edits"] = fixed
		}
	}
	return out
}
