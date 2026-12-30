//go:build !windows && !linux && !darwin

package core

import "os/exec"

func (e *Engine) startPlatformKernel(*Profile, []string, bool) (bool, error) {
	return false, nil
}

func prepareCommand(cmd *exec.Cmd) {}

func attachKillOnClose(cmd *exec.Cmd) any { return nil }

func killProcessTree(cmd *exec.Cmd, job any) error {
	if cmd.Process != nil {
		return cmd.Process.Kill()
	}
	return nil
}

func closeKillOnClose(job any) {}

func CleanupStaleKernels() {}

func cleanupStaleKernels() {}
