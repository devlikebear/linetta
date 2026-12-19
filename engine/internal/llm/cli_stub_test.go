package llm

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The CLI tests stand a POSIX shell script in for claude. Windows runs no
// script as a program: exec.LookPath wants a PATHEXT extension and
// CreateProcess ignores a shebang. So on Windows useCLIStub puts this test
// binary beside the script as <script>.exe, and TestMain, finding itself run
// under a name that is not the test binary's, runs the script with sh (Git for
// Windows ships one) and passes stdio and the exit code through.

func TestMain(m *testing.M) {
	if script, ok := cliStubShimScript(); ok {
		os.Exit(runCLIStubShim(script))
	}
	os.Exit(m.Run())
}

// cliStubShimScript reports whether this process is a shim useCLIStub made,
// and the script it stands for: the executable's own path without ".exe".
func cliStubShimScript() (string, bool) {
	if runtime.GOOS != "windows" {
		return "", false
	}
	exe, err := os.Executable()
	if err != nil {
		return "", false
	}
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(exe)), ".exe")
	if strings.HasSuffix(base, ".test") {
		return "", false
	}
	script := strings.TrimSuffix(exe, filepath.Ext(exe))
	if _, err := os.Stat(script); err != nil {
		return "", false
	}
	return script, true
}

func runCLIStubShim(script string) int {
	sh, err := exec.LookPath("sh")
	if err != nil {
		_, _ = io.WriteString(os.Stderr, "cli stub shim: no sh on PATH\n")
		return 127
	}
	cmd := exec.Command(sh, append([]string{script}, os.Args[1:]...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		_, _ = io.WriteString(os.Stderr, "cli stub shim: "+err.Error()+"\n")
		return 126
	}
	return 0
}

// useCLIStub points envName (CLAUDE_CODE_CLI_PATH and the like) at the stub
// script. On Windows it points at a shim that runs the script with sh, and
// skips the test where there is no sh to run it.
func useCLIStub(t *testing.T, envName, script string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Setenv(envName, script)
		return
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("the CLI stub is a POSIX shell script and there is no sh on PATH")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatalf("locate test binary: %v", err)
	}
	shim := script + ".exe"
	if err := os.Link(self, shim); err != nil {
		if err := copyFile(self, shim); err != nil {
			t.Fatalf("make cli stub shim: %v", err)
		}
	}
	t.Setenv(envName, shim)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
