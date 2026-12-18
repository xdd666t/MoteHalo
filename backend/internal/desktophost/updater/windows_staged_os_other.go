//go:build !windows

package updater

import (
	"errors"
	"os/exec"
	"time"
)

func isWindowsLockOrPermErrno(error) bool {
	return false
}

func isCurrentProcessElevated() bool {
	return false
}

func waitForProcessExit(int, time.Duration) {}

func clearReadOnlyRecursive(string) error {
	return nil
}

func needsElevationForTarget(string, string) bool {
	return false
}

func launchStagedHelper(string, string, bool) error {
	return errors.New("staged windows helper is only supported on windows")
}

func launchRelaunchExe(exePath string, args []string, workDir string, _ bool) error {
	cmd := exec.Command(exePath, args...)
	cmd.Dir = workDir
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}
