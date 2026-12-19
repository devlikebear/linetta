package llm

import "os/exec"

// processStarted tells OnProcessStart about a CLI process that just started.
func (opts ChatOptions) processStarted(cmd *exec.Cmd) {
	if opts.OnProcessStart != nil && cmd != nil && cmd.Process != nil {
		opts.OnProcessStart(cmd.Process.Pid)
	}
}
