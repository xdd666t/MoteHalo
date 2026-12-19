package hostenv

import (
	"context"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/process"
)

type OSClientLauncher struct{}

var _ spi.ClientLauncher = OSClientLauncher{}

func (OSClientLauncher) DetectStoreApp(packageFamilies, displayNames, exeNames []string) (process.StoreAppInfo, bool) {
	return process.DetectStoreApp(packageFamilies, displayNames, exeNames)
}

func (OSClientLauncher) IsAnyImageRunning(imageNames []string) bool {
	return process.IsAnyImageRunning(imageNames)
}

func (OSClientLauncher) IsAnyMatchingRunning(imageNames []string, pathSubstrings []string) bool {
	return process.IsAnyMatchingRunning(imageNames, pathSubstrings)
}

func (OSClientLauncher) IsPIDRunning(pid uint32) bool {
	return process.IsPIDRunning(pid)
}

func (OSClientLauncher) FindPIDsByImageNames(imageNames []string) []uint32 {
	return process.FindPIDsByImageNames(imageNames)
}

func (OSClientLauncher) FindPIDsByImageAndCmdline(imageNames []string, cmdlineSubstr string) []uint32 {
	return process.FindPIDsByImageAndCmdline(imageNames, cmdlineSubstr)
}

func (OSClientLauncher) FocusWindowByPID(pid uint32) bool {
	return process.FocusWindowByPID(pid)
}

func (OSClientLauncher) StopProcessTree(ctx context.Context, imageNames []string, pathSubstrings []string, timeout time.Duration) error {
	return process.StopProcessTreeByImageNames(ctx, imageNames, pathSubstrings, timeout)
}

func (OSClientLauncher) StopPIDs(ctx context.Context, pids []uint32, force bool, timeout time.Duration) error {
	return process.StopProcessTreeByPIDs(ctx, pids, force, timeout)
}

func (OSClientLauncher) LaunchStoreApp(ctx context.Context, aumid string) error {
	return process.LaunchStoreApp(ctx, aumid)
}

func (OSClientLauncher) LaunchDetachedWithEnv(exe string, args []string, extraEnv []string, workDir string) (int, error) {
	return process.LaunchDetachedWithEnv(exe, args, extraEnv, workDir)
}

func (OSClientLauncher) LaunchDetachedWithOptions(opts process.LaunchDetachedOptions) (int, error) {
	return process.LaunchDetachedWithOptions(opts)
}

func (OSClientLauncher) WaitForNewProcess(ctx context.Context, imageNames []string, excludePIDs map[uint32]struct{}, timeout time.Duration) (uint32, bool) {
	return process.WaitForNewProcessByImageNames(ctx, imageNames, excludePIDs, timeout)
}

func (OSClientLauncher) LaunchInTerminal(workDir string, command string, extraEnv []string) error {
	return process.LaunchCommandInTerminal(workDir, command, extraEnv)
}

func (OSClientLauncher) LaunchInTerminalWithRemoveEnv(workDir string, command string, extraEnv []string, removeEnv []string) error {
	return process.LaunchCommandInTerminalWithRemoveEnv(workDir, command, extraEnv, removeEnv)
}

type NoopClientLauncher struct{}

var _ spi.ClientLauncher = NoopClientLauncher{}

func (NoopClientLauncher) DetectStoreApp([]string, []string, []string) (process.StoreAppInfo, bool) {
	return process.StoreAppInfo{}, false
}
func (NoopClientLauncher) IsAnyImageRunning([]string) bool                     { return false }
func (NoopClientLauncher) IsAnyMatchingRunning([]string, []string) bool        { return false }
func (NoopClientLauncher) IsPIDRunning(uint32) bool                            { return false }
func (NoopClientLauncher) FindPIDsByImageNames([]string) []uint32              { return nil }
func (NoopClientLauncher) FindPIDsByImageAndCmdline([]string, string) []uint32 { return nil }
func (NoopClientLauncher) FocusWindowByPID(uint32) bool                        { return false }
func (NoopClientLauncher) StopProcessTree(context.Context, []string, []string, time.Duration) error {
	return nil
}
func (NoopClientLauncher) StopPIDs(context.Context, []uint32, bool, time.Duration) error { return nil }
func (NoopClientLauncher) LaunchStoreApp(context.Context, string) error                  { return nil }
func (NoopClientLauncher) LaunchDetachedWithEnv(string, []string, []string, string) (int, error) {
	return 0, nil
}
func (NoopClientLauncher) LaunchDetachedWithOptions(process.LaunchDetachedOptions) (int, error) {
	return 0, nil
}
func (NoopClientLauncher) WaitForNewProcess(context.Context, []string, map[uint32]struct{}, time.Duration) (uint32, bool) {
	return 0, false
}
func (NoopClientLauncher) LaunchInTerminal(string, string, []string) error { return nil }
func (NoopClientLauncher) LaunchInTerminalWithRemoveEnv(string, string, []string, []string) error {
	return nil
}
