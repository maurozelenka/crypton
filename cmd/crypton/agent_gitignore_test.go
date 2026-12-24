package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGitignoreMatcherRules(t *testing.T) {
	m := parseGitignore(`
# build artifacts
*.log
!important.log
/secret.env
cache/
**/generated/**
`)
	if !m.Match("debug.log", false) {
		t.Fatal("expected *.log to ignore debug.log")
	}
	if m.Match("important.log", false) {
		t.Fatal("expected !important.log negation to keep important.log")
	}
	if !m.Match("secret.env", false) {
		t.Fatal("expected anchored /secret.env to match root")
	}
	if m.Match("sub/secret.env", false) {
		t.Fatal("expected anchored /secret.env not to match nested file")
	}
	if !m.Match("cache", true) || !m.Match("cache/item.json", false) {
		t.Fatal("expected cache/ to ignore dir and nested files")
	}
	if !m.Match("pkg/generated/types.go", false) {
		t.Fatal("expected **/generated/** to ignore nested generated files")
	}
	if m.Match("pkg/main.go", false) {
		t.Fatal("expected normal source file not to be ignored")
	}
}

func TestLoadWorkspaceGitignoreReloadsOnChange(t *testing.T) {
	dir := t.TempDir()
	gi := filepath.Join(dir, ".gitignore")
	if err := os.WriteFile(gi, []byte("*.tmp\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m1 := loadWorkspaceGitignore(dir)
	if m1 == nil || !m1.Match("a.tmp", false) {
		t.Fatal("expected *.tmp to be ignored")
	}
	if err := os.WriteFile(gi, []byte("*.tmp\n*.bak\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m2 := loadWorkspaceGitignore(dir)
	if m2 == nil || !m2.Match("b.bak", false) {
		t.Fatal("expected updated .gitignore to ignore *.bak")
	}
}
