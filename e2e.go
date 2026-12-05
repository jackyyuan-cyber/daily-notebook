//go:build e2e

package main

// End-to-end builds can be driven from outside (MYGO_AUTOMATION=<socket>):
// GOFLAGS=-tags=e2e MYGO_AUTOMATION=/tmp/dn.sock bun run dev
import _ "github.com/egoist/mygo/plugins/automation"
