package main

import (
	"encoding/json"
	"strings"
)

// repairAndUnmarshalJSON tries standard json.Unmarshal first, then repairs common
// local-LLM JSON defects: markdown fences, surrounding chatter, unescaped newlines
// inside string literals, trailing commas, and missing closing braces.
func repairAndUnmarshalJSON(raw string, dst any) error {
	trimmed := strings.TrimSpace(raw)
	if err := json.Unmarshal([]byte(trimmed), dst); err == nil {
		return nil
	}

	cleaned := stripMarkdownFences(trimmed)
	if start := strings.IndexByte(cleaned, '{'); start >= 0 {
		cleaned = cleaned[start:]
	}
	cleaned = escapeControlCharsInStrings(cleaned)
	cleaned = stripTrailingCommas(cleaned)
	cleaned = balanceClosingDelimiters(cleaned)

	if err := json.Unmarshal([]byte(cleaned), dst); err == nil {
		return nil
	}
	// Last attempt: trim any trailing garbage after the final '}'.
	if end := strings.LastIndexByte(cleaned, '}'); end >= 0 {
		if err := json.Unmarshal([]byte(cleaned[:end+1]), dst); err == nil {
			return nil
		}
	}
	return json.Unmarshal([]byte(trimmed), dst)
}

func stripMarkdownFences(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
	}
	return strings.TrimSpace(s)
}

func escapeControlCharsInStrings(s string) string {
	var sb strings.Builder
	sb.Grow(len(s) + 16)
	inStr := false
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			sb.WriteByte(c)
			escaped = false
			continue
		}
		if c == '\\' && inStr {
			sb.WriteByte(c)
			escaped = true
			continue
		}
		if c == '"' {
			inStr = !inStr
			sb.WriteByte(c)
			continue
		}
		if inStr {
			switch c {
			case '\n':
				sb.WriteString(`\n`)
				continue
			case '\r':
				sb.WriteString(`\r`)
				continue
			case '\t':
				sb.WriteString(`\t`)
				continue
			}
		}
		sb.WriteByte(c)
	}
	return sb.String()
}

func stripTrailingCommas(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	inStr := false
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			sb.WriteByte(c)
			escaped = false
			continue
		}
		if c == '\\' && inStr {
			sb.WriteByte(c)
			escaped = true
			continue
		}
		if c == '"' {
			inStr = !inStr
			sb.WriteByte(c)
			continue
		}
		if !inStr && c == ',' {
			j := i + 1
			for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\r' || s[j] == '\n') {
				j++
			}
			if j < len(s) && (s[j] == '}' || s[j] == ']') {
				continue
			}
		}
		sb.WriteByte(c)
	}
	return sb.String()
}

func balanceClosingDelimiters(s string) string {
	var stack []byte
	inStr := false
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			escaped = false
			continue
		}
		if c == '\\' && inStr {
			escaped = true
			continue
		}
		if c == '"' {
			inStr = !inStr
			continue
		}
		if inStr {
			continue
		}
		switch c {
		case '{':
			stack = append(stack, '}')
		case '[':
			stack = append(stack, ']')
		case '}', ']':
			if len(stack) > 0 && stack[len(stack)-1] == c {
				stack = stack[:len(stack)-1]
			}
		}
	}
	if len(stack) == 0 {
		return s
	}
	var sb strings.Builder
	sb.WriteString(s)
	for i := len(stack) - 1; i >= 0; i-- {
		sb.WriteByte(stack[i])
	}
	return sb.String()
}
