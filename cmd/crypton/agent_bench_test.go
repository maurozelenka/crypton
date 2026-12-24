package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkPruneAndCompactAgentConvo(b *testing.B) {
	big := strings.Repeat("func example() { return 42 }\n", 80)
	convo := []agentMessage{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "refactor project"},
		{Role: "assistant", ToolCalls: []ollamaToolReq{makeTestToolCall("t1", "read_file", map[string]any{"path": "a.go"})}},
		{Role: "tool", ToolCallID: "t1", Content: big},
		{Role: "assistant", ToolCalls: []ollamaToolReq{makeTestToolCall("t2", "edit_file", map[string]any{"path": "a.go"})}},
		{Role: "tool", ToolCallID: "t2", Content: "Applied"},
		{Role: "assistant", Content: "step 3"},
		{Role: "user", Content: "next"},
		{Role: "assistant", Content: "step 4"},
		{Role: "user", Content: "latest"},
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = pruneAndCompactAgentConvo(convo, 4096)
	}
}

func BenchmarkLocateAndApplyEditFuzzy(b *testing.B) {
	file := strings.Repeat("func noop() {\n\treturn\n}\n", 100) + "func target() string {\n\treturn \"old\"\n}\n"
	old := "func target() string {\n    return \"old\"\n}"
	rep := "func target() string {\n    return \"new\"\n}"
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, ok, _ := locateAndApplyEdit(file, old, rep)
		if !ok {
			b.Fatal("expected match")
		}
	}
}

func BenchmarkGitignoreMatch(b *testing.B) {
	m := parseGitignore("*.log\n!important.log\nnode_modules/\ndist/\n**/generated/**\n/secret.env\n")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.Match("apps/web/generated/schema.ts", false)
		_ = m.Match("cmd/crypton/agent.go", false)
	}
}

func BenchmarkRepairAndUnmarshalJSON(b *testing.B) {
	raw := "```json\n{\"path\": \"cmd/crypton/agent.go\", \"old_text\": \"line1\nline2\",}\n```"
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var dst map[string]any
		if err := repairAndUnmarshalJSON(raw, &dst); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkWorkspaceFileOutlineGoAST(b *testing.B) {
	dir := b.TempDir()
	src := "package bench\n\ntype Service struct { Host string; Port int }\n" +
		strings.Repeat("func Helper(a int) int { return a + 1 }\n", 60)
	if err := os.WriteFile(filepath.Join(dir, "bench.go"), []byte(src), 0o600); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = workspaceFileOutline(dir, "bench.go")
	}
}

func BenchmarkCheckBalancedDelimitersTSX(b *testing.B) {
	tsx := strings.Repeat("export function Card({ title }: { title: string }) { const re = /[\\(\\{]/g; return <p>Don't break {title}</p>; }\n", 40)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if msg := checkBalancedDelimiters(tsx, false); msg != "" {
			b.Fatal(msg)
		}
	}
}

func BenchmarkRenderBudgetedFileTree(b *testing.B) {
	files := make([]string, 0, 160)
	for i := 0; i < 120; i++ {
		files = append(files, "assets/icons/icon_"+string(rune('a'+(i%26)))+".png")
	}
	for i := 0; i < 40; i++ {
		files = append(files, "cmd/crypton/module_"+string(rune('a'+(i%26)))+".go")
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = renderBudgetedFileTree(files, 1800)
	}
}

func BenchmarkMatchGlobPattern(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = matchGlobPattern("cmd/**/agent_*.{go,ts}", "cmd/crypton/agent_glob.go")
	}
}
