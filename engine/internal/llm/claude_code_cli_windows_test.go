//go:build windows

package llm

import (
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
)

func TestConfigureClaudeCodeCLIProcess_opensNoConsoleWindow(t *testing.T) {
	cmd := exec.Command("claude")
	configureClaudeCodeCLIProcess(cmd)

	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW == 0 {
		t.Fatalf("CREATE_NO_WINDOW not set: %+v", cmd.SysProcAttr)
	}
	if cmd.WaitDelay != claudeCodeCLIWaitDelay {
		t.Errorf("WaitDelay = %s, want %s", cmd.WaitDelay, claudeCodeCLIWaitDelay)
	}
}
