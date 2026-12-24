package main

import (
	"strings"
	"testing"
)

func TestLocateAndApplyEditIndentationTolerant(t *testing.T) {
	file := "package main\n\nfunc greet() {\n\tname := \"world\"\n\tprintln(name)\n}\n"
	// Model sends 4 spaces instead of tabs.
	old := "    name := \"world\"\n    println(name)"
	replacement := "    name := \"crypton\"\n    println(name)"

	updated, ok, amb := locateAndApplyEdit(file, old, replacement)
	if !ok || amb {
		t.Fatalf("expected unique fuzzy match, ok=%v amb=%v", ok, amb)
	}
	if !strings.Contains(updated, "\tname := \"crypton\"\n\tprintln(name)") {
		t.Fatalf("expected tab indentation to be preserved, got:\n%q", updated)
	}
}

func TestLocateAndApplyEditRejectsAmbiguous(t *testing.T) {
	file := "func a() {\n\treturn nil\n}\nfunc b() {\n\treturn nil\n}\n"
	_, ok, amb := locateAndApplyEdit(file, "  return nil", "  return err")
	if ok || amb {
		// Single short line (<12 chars) is rejected as unsafe before scanning.
		t.Fatalf("expected short single-line fuzzy match to be rejected, ok=%v amb=%v", ok, amb)
	}
	_, ok2, amb2 := locateAndApplyEdit(file, "  return nil\n}", "  return err\n}")
	if ok2 || !amb2 {
		t.Fatalf("expected duplicate block to be flagged ambiguous, ok=%v amb=%v", ok2, amb2)
	}
}

func TestNormalizeToolCallArgsRepairsCommonAliases(t *testing.T) {
	ed := normalizeToolCallArgs("edit_file", map[string]any{
		"file_path":  "./src/app.go",
		"old_string": "foo",
		"new_string": "bar",
	})
	if ed["path"] != "src/app.go" || ed["old_text"] != "foo" || ed["new_text"] != "bar" {
		t.Fatalf("unexpected normalized edit_file args: %+v", ed)
	}

	cmd := normalizeToolCallArgs("run_command", map[string]any{"cmd": "go test ./..."})
	if cmd["command"] != "go test ./..." {
		t.Fatalf("unexpected normalized run_command args: %+v", cmd)
	}

	me := normalizeToolCallArgs("multi_edit", map[string]any{
		"filepath": "a.go",
		"edits": []any{
			map[string]any{"old_string": "x", "new_string": "y"},
		},
	})
	edits := me["edits"].([]any)
	first := edits[0].(map[string]any)
	if me["path"] != "a.go" || first["old_text"] != "x" || first["new_text"] != "y" {
		t.Fatalf("unexpected normalized multi_edit args: %+v", me)
	}
}
