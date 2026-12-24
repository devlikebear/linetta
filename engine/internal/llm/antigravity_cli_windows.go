//go:build windows

package llm

import (
	"os/exec"

	"github.com/devlikebear/linetta/engine/internal/hiddenconsole"
)

// configureAntigravityCLIProcess bounds the invocation on Windows via WaitDelay.
// Windows has no POSIX process groups, so we rely on exec.CommandContext's
// default cancel (which terminates agy) plus WaitDelay: if a descendant
// (e.g. an stdio MCP server) outlives agy and keeps the stdout pipe open,
// WaitDelay makes os/exec force-close the pipe so the stream read unblocks at
// the deadline instead of hanging. Orphaned descendants then exit on their own
// once their stdio breaks.
//
// All of agy's I/O goes through pipes, so its console is hidden.
func configureAntigravityCLIProcess(cmd *exec.Cmd) {
	cmd.WaitDelay = antigravityCLIWaitDelay
	hiddenconsole.Apply(cmd)
}
