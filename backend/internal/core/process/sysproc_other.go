//go:build !windows

package process

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"motehalo/backend/internal/core/process/wininspect"
)

// ProcessMetricsEntry 为 wininspect.ProcessMetricsEntry 的类型别名。
type ProcessMetricsEntry = wininspect.ProcessMetricsEntry

// InvalidateProcessSnapshotCache 非 Windows 平台空实现。
func InvalidateProcessSnapshotCache() { wininspect.InvalidateProcessSnapshotCache() }

// SnapshotProcessMetrics 非 Windows 平台空实现。
func SnapshotProcessMetrics(maxAge time.Duration) []ProcessMetricsEntry {
	return wininspect.SnapshotProcessMetrics(maxAge)
}

// LaunchIdentity 返回 Unix 进程的 (PID + 启动时间/命令名) 标识。
func LaunchIdentity(pid uint32) string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-p", strconv.Itoa(int(pid)), "-o", "lstart=,comm=")
	cmd.Env = append(cmd.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return ""
	}
	return strconv.Itoa(int(pid)) + ":" + strings.TrimSpace(string(out))
}

type platformJobHandle struct{}

func zeroJobHandle() platformJobHandle { return platformJobHandle{} }

func configurePlatformCommand(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
}

func attachProcessTreeGuard(_ *os.Process) platformJobHandle { return platformJobHandle{} }
func releaseProcessTreeGuard(_ platformJobHandle)            {}

func sendGracefulStopSignal(proc *os.Process) bool {
	if proc == nil || proc.Pid <= 0 {
		return false
	}
	return syscall.Kill(-proc.Pid, syscall.SIGTERM) == nil
}

func terminateProcessTree(proc *os.Process, _ platformJobHandle) error {
	if proc == nil || proc.Pid <= 0 {
		return nil
	}
	if err := syscall.Kill(-proc.Pid, syscall.SIGKILL); err == nil {
		return nil
	}
	return proc.Kill()
}
