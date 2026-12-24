//go:build windows

// Package hiddenconsole keeps the console programs the engine starts off the
// writer's screen.
package hiddenconsole

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// Apply gives cmd a console that has no window. The app is a GUI process with
// no console to inherit, so Windows would otherwise open a terminal window for
// every console program it starts. Whatever cmd starts shares the hidden
// console; DETACHED_PROCESS would leave cmd with none, and each console program
// it starts would open a window of its own.
//
// Use it only for commands that never ask a question on the console: nobody
// could see it, let alone answer.
func Apply(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
}
