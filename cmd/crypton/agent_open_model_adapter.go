package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var (
	reThinkingBlock      = regexp.MustCompile(`(?is)<(think|thought)>.*?</(think|thought)>`)
	reOpenXMLJSONTool    = regexp.MustCompile(`(?is)<tool_call>\s*(\{[\s\S]*?\})\s*</tool_call>`)
	reOpenXMLFuncBlock   = regexp.MustCompile(`(?is)<function\s*=\s*([a-zA-Z0-9_.-]+)\s*>([\s\S]*?)</function>`)
	reOpenXMLParam       = regexp.MustCompile(`(?is)<parameter\s*=\s*([a-zA-Z0-9_.-]+)\s*>([\s\S]*?)</parameter>`)
	reOpenLlamaFuncCall  = regexp.MustCompile(`(?is)(?:<\|python_tag\|>\s*(\{[\s\S]*?\})|<function_call>\s*(\{[\s\S]*?\})\s*</function_call>)`)
	reOpenDeepSeekBlock  = regexp.MustCompile(`(?s)(?:<｜tool▁call▁begin｜>|<tool_call_begin>)([\s\S]*?)(?:<｜tool▁call▁end｜>|<tool_call_end>)`)
	reOpenFencedToolJSON = regexp.MustCompile("(?is)```(?:tool_call|json)\\s*([\\s\\S]*?)```")
	reMistralToolCalls   = regexp.MustCompile(`\[TOOL_CALLS\]\s*`)
)

func isOpenWeightModel(provider, model string) bool {
	p := strings.ToLower(strings.TrimSpace(provider))
	if p == "native" || p == "ollama" {
		return true
	}
	m := strings.ToLower(strings.TrimSpace(model))
	for _, needle := range []string{
		"qwen", "deepseek", "llama", "mistral", "gemma", "muse",
		"kimi", "glm", "phi", "yi", "codestral", "starcoder",
		"mixtral", "devstral", "gpt-oss",
	} {
		if strings.Contains(m, needle) {
			return true
		}
	}
	return false
}

func stripThinkingBlocks(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return strings.TrimSpace(reThinkingBlock.ReplaceAllString(text, ""))
}

type rawParsedToolJSON struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
	Args      map[string]any `json:"args"`
	Params    map[string]any `json:"parameters"`
}

func makeOllamaToolReq(id, name string, args map[string]any) ollamaToolReq {
	if args == nil {
		args = map[string]any{}
	}
	args = normalizeToolCallArgs(name, args)
	var tc ollamaToolReq
	tc.ID = id
	tc.Type = "function"
	tc.Function.Name = name
	tc.Function.Arguments = args
	return tc
}

func parseOneToolJSON(rawJSON string, allowed map[string]bool, id string) (ollamaToolReq, bool) {
	var parsed rawParsedToolJSON
	if err := repairAndUnmarshalJSON(rawJSON, &parsed); err != nil {
		return ollamaToolReq{}, false
	}
	name := strings.TrimSpace(parsed.Name)
	if name == "" || !allowed[name] {
		return ollamaToolReq{}, false
	}
	args := parsed.Arguments
	if args == nil {
		args = parsed.Args
	}
	if args == nil {
		args = parsed.Params
	}
	return makeOllamaToolReq(id, name, args), true
}

func parseParamValue(raw string) any {
	val := strings.TrimPrefix(raw, "\r\n")
	val = strings.TrimPrefix(val, "\n")
	val = strings.TrimSuffix(val, "\r\n")
	val = strings.TrimSuffix(val, "\n")
	trimmed := strings.TrimSpace(val)
	if trimmed == "true" || trimmed == "false" || trimmed == "null" {
		var out any
		if json.Unmarshal([]byte(trimmed), &out) == nil {
			return out
		}
	}
	if len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
		var out any
		if json.Unmarshal([]byte(trimmed), &out) == nil {
			return out
		}
	}
	if len(trimmed) > 0 && (trimmed[0] == '-' || (trimmed[0] >= '0' && trimmed[0] <= '9')) {
		var num json.Number
		dec := json.NewDecoder(strings.NewReader(trimmed))
		dec.UseNumber()
		if err := dec.Decode(&num); err == nil && !dec.More() {
			if i, errI := num.Int64(); errI == nil {
				return i
			}
			if f, errF := num.Float64(); errF == nil {
				return f
			}
		}
	}
	return val
}

func parseJSONObjectOrArray(raw string, allowed map[string]bool, step int, prefix string) ([]ollamaToolReq, int) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, 0
	}
	if s[0] == '[' {
		endIdx := matchBalancedJSONEnd(s, '[', ']')
		if endIdx < 0 {
			return nil, 0
		}
		slice := s[:endIdx+1]
		var arr []rawParsedToolJSON
		if err := repairAndUnmarshalJSON(slice, &arr); err != nil {
			return nil, 0
		}
		var calls []ollamaToolReq
		for i, item := range arr {
			name := strings.TrimSpace(item.Name)
			if name == "" || !allowed[name] {
				continue
			}
			args := item.Arguments
			if args == nil {
				args = item.Args
			}
			if args == nil {
				args = item.Params
			}
			calls = append(calls, makeOllamaToolReq(fmt.Sprintf("%s_%d_%d", prefix, step, i), name, args))
		}
		if len(calls) > 0 {
			return calls, endIdx + 1
		}
		return nil, 0
	}
	if s[0] == '{' {
		endIdx := matchBalancedJSONEnd(s, '{', '}')
		if endIdx < 0 {
			return nil, 0
		}
		slice := s[:endIdx+1]
		if tc, ok := parseOneToolJSON(slice, allowed, fmt.Sprintf("%s_%d_0", prefix, step)); ok {
			return []ollamaToolReq{tc}, endIdx + 1
		}
	}
	return nil, 0
}

func matchBalancedJSONEnd(s string, openCh, closeCh byte) int {
	depth := 0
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
		if c == openCh {
			depth++
		} else if c == closeCh {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// parseUniversalOpenModelToolCalls extracts structured tool calls emitted as inline text
// by open-weight models across 6 common formats, returning the first format that yields
// at least one allowed tool call.
func parseUniversalOpenModelToolCalls(content string, allowed map[string]bool, step int) (cleaned string, calls []ollamaToolReq, format string) {
	if strings.TrimSpace(content) == "" || len(allowed) == 0 {
		return content, nil, ""
	}

	// 1. XML JSON: <tool_call>{...}</tool_call> (Qwen / Hermes / Muse)
	if strings.Contains(strings.ToLower(content), "<tool_call>") {
		matches := reOpenXMLJSONTool.FindAllStringSubmatchIndex(content, -1)
		var out []ollamaToolReq
		for i, loc := range matches {
			if tc, ok := parseOneToolJSON(content[loc[2]:loc[3]], allowed, fmt.Sprintf("inline_%d_%d", step, i)); ok {
				out = append(out, tc)
			}
		}
		if len(out) > 0 {
			return strings.TrimSpace(reOpenXMLJSONTool.ReplaceAllString(content, "")), out, "xml_json"
		}
	}

	// 2. XML Params: <function=NAME><parameter=KEY>VAL</parameter></function> (Qwen3-Coder)
	if strings.Contains(strings.ToLower(content), "<function=") {
		matches := reOpenXMLFuncBlock.FindAllStringSubmatchIndex(content, -1)
		var out []ollamaToolReq
		for i, loc := range matches {
			name := strings.TrimSpace(content[loc[2]:loc[3]])
			if !allowed[name] {
				continue
			}
			body := content[loc[4]:loc[5]]
			args := map[string]any{}
			for _, pm := range reOpenXMLParam.FindAllStringSubmatch(body, -1) {
				if len(pm) >= 3 {
					args[strings.TrimSpace(pm[1])] = parseParamValue(pm[2])
				}
			}
			out = append(out, makeOllamaToolReq(fmt.Sprintf("xmlp_%d_%d", step, i), name, args))
		}
		if len(out) > 0 {
			return strings.TrimSpace(reOpenXMLFuncBlock.ReplaceAllString(content, "")), out, "xml_params"
		}
	}

	// 3. Mistral: [TOOL_CALLS] [...] or {...}
	if strings.Contains(content, "[TOOL_CALLS]") {
		loc := reMistralToolCalls.FindStringIndex(content)
		if loc != nil {
			after := content[loc[1]:]
			wsOffset := len(after) - len(strings.TrimLeft(after, " \t\r\n"))
			parsed, consumed := parseJSONObjectOrArray(after[wsOffset:], allowed, step, "mistral")
			if len(parsed) > 0 {
				rest := strings.TrimSpace(content[:loc[0]] + content[loc[1]+wsOffset+consumed:])
				return rest, parsed, "mistral"
			}
		}
	}

	// 4. Llama: <|python_tag|>{...} or <function_call>{...}</function_call>
	if strings.Contains(content, "<|python_tag|>") || strings.Contains(strings.ToLower(content), "<function_call>") {
		matches := reOpenLlamaFuncCall.FindAllStringSubmatchIndex(content, -1)
		var out []ollamaToolReq
		for i, loc := range matches {
			raw := ""
			if loc[2] >= 0 && loc[3] >= 0 {
				raw = content[loc[2]:loc[3]]
			} else if loc[4] >= 0 && loc[5] >= 0 {
				raw = content[loc[4]:loc[5]]
			}
			if tc, ok := parseOneToolJSON(raw, allowed, fmt.Sprintf("llama_%d_%d", step, i)); ok {
				out = append(out, tc)
			}
		}
		if len(out) > 0 {
			return strings.TrimSpace(reOpenLlamaFuncCall.ReplaceAllString(content, "")), out, "llama"
		}
	}

	// 5. DeepSeek: <｜tool▁call▁begin｜>...<｜tool▁call▁end｜> (or ASCII)
	if strings.Contains(content, "tool▁call▁begin") || strings.Contains(content, "<tool_call_begin>") {
		matches := reOpenDeepSeekBlock.FindAllStringSubmatchIndex(content, -1)
		var out []ollamaToolReq
		for i, loc := range matches {
			inner := content[loc[2]:loc[3]]
			if start := strings.IndexByte(inner, '{'); start >= 0 {
				if tc, ok := parseOneToolJSON(inner[start:], allowed, fmt.Sprintf("ds_%d_%d", step, i)); ok {
					out = append(out, tc)
				}
			}
		}
		if len(out) > 0 {
			return strings.TrimSpace(reOpenDeepSeekBlock.ReplaceAllString(content, "")), out, "deepseek"
		}
	}

	// 6. Fenced JSON tool_call blocks: ONLY if strictly matching {"name":"<allowed>", ...}
	if strings.Contains(content, "```") {
		matches := reOpenFencedToolJSON.FindAllStringSubmatchIndex(content, -1)
		var out []ollamaToolReq
		var removeRanges [][2]int
		for i, loc := range matches {
			inner := strings.TrimSpace(content[loc[2]:loc[3]])
			if !strings.HasPrefix(inner, "{") {
				continue
			}
			var probe map[string]any
			if err := repairAndUnmarshalJSON(inner, &probe); err != nil {
				continue
			}
			// Require explicit name + (arguments|args|parameters) to avoid matching arbitrary JSON examples.
			_, hasArgs := probe["arguments"]
			if !hasArgs {
				_, hasArgs = probe["args"]
			}
			if !hasArgs {
				_, hasArgs = probe["parameters"]
			}
			if !hasArgs {
				continue
			}
			if tc, ok := parseOneToolJSON(inner, allowed, fmt.Sprintf("fence_%d_%d", step, i)); ok {
				out = append(out, tc)
				removeRanges = append(removeRanges, [2]int{loc[0], loc[1]})
			}
		}
		if len(out) > 0 {
			var b strings.Builder
			cursor := 0
			for _, rg := range removeRanges {
				b.WriteString(content[cursor:rg[0]])
				cursor = rg[1]
			}
			b.WriteString(content[cursor:])
			return strings.TrimSpace(b.String()), out, "fenced_json"
		}
	}

	return content, nil, ""
}
