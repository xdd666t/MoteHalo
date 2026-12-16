//go:build !windows && !darwin && !linux

package process

import (
	"context"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

func configureDetachedCommand(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}
}

func resolveLaunchCommandPlatform(opts LaunchDetachedOptions) (string, []string) {
	return strings.TrimSpace(opts.Executable), opts.Args
}

func launchDetachedPlatform(_ LaunchDetachedOptions, _ string, _ []string) (int, bool, error) {
	return 0, false, nil
}

func prepareLaunchPIDTrackPlatform(_ LaunchDetachedOptions, _ string) map[uint32]struct{} {
	return nil
}

func resolveLaunchedPIDPlatform(_ LaunchDetachedOptions, _ string, rawPID int, _ map[uint32]struct{}) int {
	return rawPID
}

func stopProcessTreePlatform(_ context.Context, _ []string, _ []string, _ time.Duration) error {
	return nil
}

func stopProcessTreeByPIDsPlatform(_ context.Context, _ []uint32, _ bool, _ time.Duration) error {
	return nil
}

func isAnyImageRunningPlatform(_ []string) bool {
	return false
}

func isAnyMatchingRunningPlatform(_ []string, _ []string) bool {
	return false
}

func isPIDRunningPlatform(_ uint32) bool {
	return false
}

func findPIDsByImageNamesPlatform(_ []string) []uint32 {
	return nil
}

func findRunningExecutablePathsPlatform(_ []string) []string {
	return nil
}

func findPIDsByImageAndCmdlinePlatform(_ []string, _ string) []uint32 {
	return nil
}

func focusWindowByPIDPlatform(_ uint32) bool {
	return false
}

func snapshotProcessesPlatform() []ProcessSnapshotEntry {
	return nil
}

func detectStoreAppPlatform(_ []string, _ []string, _ []string) (StoreAppInfo, bool) {
	return StoreAppInfo{}, false
}

func launchStoreAppPlatform(_ context.Context, _ string) error {
	return nil
}

func launchCommandInTerminalPlatform(_ string, _ string, _ []string, _ []string) error {
	return nil
}
