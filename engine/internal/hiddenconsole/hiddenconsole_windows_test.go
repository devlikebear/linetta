//go:build windows

package hiddenconsole

import (
	"os/exec"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

func TestApply_hidesTheConsoleAndKeepsOtherFlags(t *testing.T) {
	cmd := exec.Command("agy")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	Apply(cmd)

	flags := cmd.SysProcAttr.CreationFlags
	if flags&windows.CREATE_NO_WINDOW == 0 || flags&windows.CREATE_NEW_PROCESS_GROUP == 0 {
		t.Errorf("CreationFlags %#x, want CREATE_NO_WINDOW added to CREATE_NEW_PROCESS_GROUP", flags)
	}
	// Windows ignores CREATE_NO_WINDOW when DETACHED_PROCESS is also set.
	if flags&windows.DETACHED_PROCESS != 0 {
		t.Errorf("CreationFlags %#x include DETACHED_PROCESS", flags)
	}
}
