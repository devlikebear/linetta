//go:build windows

package llm

import (
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
)

// agy and codex share this configuration.
func TestConfigureAntigravityCLIProcess_opensNoConsoleWindow(t *testing.T) {
	cmd := exec.Command("agy")
	configureAntigravityCLIProcess(cmd)

	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW == 0 {
		t.Fatalf("CREATE_NO_WINDOW not set: %+v", cmd.SysProcAttr)
	}
	if cmd.WaitDelay != antigravityCLIWaitDelay {
		t.Errorf("WaitDelay = %s, want %s", cmd.WaitDelay, antigravityCLIWaitDelay)
	}
}
