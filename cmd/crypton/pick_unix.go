//go:build !windows

package main

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
)

func pickFolderOS(ctx context.Context) (string, error) {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.CommandContext(ctx, "osascript", "-e", `POSIX path of (choose folder with prompt "Select a project folder for Crypton")`)
	} else {
		cmd = exec.CommandContext(ctx, "zenity", "--file-selection", "--directory", "--title=Select project folder for Crypton")
	}
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func pickGGUFFileOS(ctx context.Context) (string, error) {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.CommandContext(ctx, "osascript", "-e", `POSIX path of (choose file of type {"gguf"} with prompt "Select a local .gguf model file for Crypton")`)
	} else {
		cmd = exec.CommandContext(ctx, "zenity", "--file-selection", "--file-filter=*.gguf", "--title=Select local GGUF model for Crypton")
	}
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
