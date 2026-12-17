package crypton

import "embed"

// DistFS embeds the compiled Vite frontend bundle directly into the Go binary
// so Crypton can be distributed as a single standalone desktop executable.
//
//go:embed all:client/dist
var DistFS embed.FS
