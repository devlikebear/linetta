//go:build !windows

// Package hiddenconsole keeps the console programs the engine starts off the
// writer's screen.
package hiddenconsole

import "os/exec"

// Apply does nothing: only Windows opens a window for a console program.
func Apply(*exec.Cmd) {}
