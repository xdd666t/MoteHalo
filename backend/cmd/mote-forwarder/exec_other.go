//go:build !windows

package main

import (
	"os/exec"
)

func launchTarget(targetExe string, args []string, workDir string, env []string) error {
	cmd := exec.Command(targetExe, args...)
	cmd.Dir = workDir
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
