//go:build !windows

package main

func platformSetKeepAwake(_ bool) bool {
	return false
}
