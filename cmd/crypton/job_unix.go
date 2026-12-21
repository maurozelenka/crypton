//go:build !windows

package main

import "os/exec"

func supervise(*exec.Cmd) (func(), error) { return func() {}, nil }
