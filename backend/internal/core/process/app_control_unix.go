//go:build darwin || linux

package process

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process/unixparse"
)

func configureDetachedCommand(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}
}

func isPIDRunningPlatform(pid uint32) bool {
	if pid == 0 {
		return false
	}
	err := syscall.Kill(int(pid), 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func isAnyImageRunningPlatform(imageNames []string) bool {
	return len(findPIDsByImageNamesPlatform(imageNames)) > 0
}

func isAnyMatchingRunningPlatform(imageNames []string, pathSubstrings []string) bool {
	want := unixparse.NormalizeImageWantSet(imageNames)
	filters := unixparse.NormalizePathFilters(pathSubstrings)
	if len(want) == 0 && len(filters) == 0 {
		return false
	}
	for _, e := range snapshotUnixProcesses() {
		if unixparse.MatchEntry(e, want, filters) {
			return true
		}
	}
	return false
}

func captureForegroundWindowPlatform() (uintptr, uint32) { return 0, 0 }
func restoreForegroundWindowPlatform(uintptr) bool       { return false }

func snapshotProcessesPlatform() []ProcessSnapshotEntry {
	entries := snapshotUnixProcesses()
	out := make([]ProcessSnapshotEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, ProcessSnapshotEntry{
			PID:     e.PID,
			PPID:    e.PPID,
			Name:    e.Comm,
			Exe:     e.Exe,
			Cmdline: e.Cmdline,
		})
	}
	return out
}

func findPIDsByImageNamesPlatform(imageNames []string) []uint32 {
	want := unixparse.NormalizeImageWantSet(imageNames)
	if len(want) == 0 {
		return nil
	}
	entries := snapshotUnixProcesses()
	var out []uint32
	for _, e := range entries {
		if unixparse.MatchEntry(e, want, nil) {
			out = append(out, e.PID)
		}
	}
	return out
}

func findRunningExecutablePathsPlatform(imageNames []string) []string {
	want := unixparse.NormalizeImageWantSet(imageNames)
	if len(want) == 0 {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	for _, e := range snapshotUnixProcesses() {
		if !unixparse.MatchEntry(e, want, nil) {
			continue
		}
		exe := strings.TrimSpace(e.Exe)
		if exe == "" {
			continue
		}
		if _, dup := seen[exe]; dup {
			continue
		}
		seen[exe] = struct{}{}
		out = append(out, exe)
	}
	return out
}

func findPIDsByImageAndCmdlinePlatform(imageNames []string, cmdlineSubstr string) []uint32 {
	want := unixparse.NormalizeImageWantSet(imageNames)
	sub := strings.ToLower(strings.TrimSpace(cmdlineSubstr))
	if sub == "" {
		return nil
	}
	entries := snapshotUnixProcesses()
	return unixparse.MatchPIDsByImageAndCmdline(entries, want, sub)
}

func stopProcessTreePlatform(ctx context.Context, imageNames []string, pathSubstrings []string, timeout time.Duration) error {
	want := unixparse.NormalizeImageWantSet(imageNames)
	filters := unixparse.NormalizePathFilters(pathSubstrings)

	tracked := make(map[uint32]string)
	collectTargets := func() ([]uint32, []uint32) {
		entries := snapshotUnixProcesses()
		liveRoots, liveAll := unixparse.CollectStopTreeRootsAndAll(entries, want, filters)
		return mergeUnixTrackedTargets(entries, liveRoots, liveAll, tracked)
	}

	startedAt := time.Now()
	_, all := collectTargets()
	if len(all) == 0 {
		return nil
	}

	graceWindow := computeGracefulStopWindow(timeout)
	if gracefulQuitUnixPlatform(ctx, want, filters, graceWindow, startedAt, collectTargets) {
		reportStopProgress(ctx, StopProgress{Phase: "done", Elapsed: time.Since(startedAt)})
		return nil
	}

	roots, all := collectTargets()
	if len(all) == 0 {
		reportStopProgress(ctx, StopProgress{Phase: "done", Elapsed: time.Since(startedAt)})
		return nil
	}

	// 仅先向根进程发送 SIGTERM，允许主应用执行正常退出流程并自行关闭 language_server 与 MCP 子进程。
	termTargets := roots
	if len(termTargets) == 0 {
		termTargets = all
	}
	for _, pid := range termTargets {
		_ = syscall.Kill(int(pid), syscall.SIGTERM)
	}
	remGrace := graceWindow - time.Since(startedAt)
	if remGrace < 800*time.Millisecond {
		remGrace = min(timeout/2, 2500*time.Millisecond)
	}
	if err := waitUnixDrain(ctx, startedAt, remGrace, collectTargets); err != nil {
		return err
	}

	remRoots, remAll := collectTargets()
	if len(remAll) == 0 {
		reportStopProgress(ctx, StopProgress{Phase: "done", Elapsed: time.Since(startedAt)})
		return nil
	}

	// 优雅宽限耗尽后，按反 BFS 顺序（最深叶子 -> 中间伴生 -> 根进程）兜底清理，防止孤儿残留。
	reportStopProgress(ctx, StopProgress{
		Phase: "force_fallback", RemainingTotal: len(remAll), RemainingRoots: len(remRoots),
		RemainingChildren: max(0, len(remAll)-len(remRoots)), Elapsed: time.Since(startedAt), UsedForceFallback: true,
	})
	for i := len(remAll) - 1; i >= 0; i-- {
		_ = syscall.Kill(int(remAll[i]), syscall.SIGKILL)
	}
	forceEnd := time.Now().Add(max(timeout/3, 3*time.Second))
	for time.Now().Before(forceEnd) {
		if _, left := collectTargets(); len(left) == 0 {
			time.Sleep(100 * time.Millisecond)
			reportStopProgress(ctx, StopProgress{Phase: "done", Elapsed: time.Since(startedAt), UsedForceFallback: true})
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(160 * time.Millisecond):
		}
	}
	if _, left := collectTargets(); len(left) > 0 {
		return fmt.Errorf("%s", i18n.T("core.process.someProcessesDidNotExit", left))
	}
	reportStopProgress(ctx, StopProgress{Phase: "done", Elapsed: time.Since(startedAt), UsedForceFallback: true})
	return nil
}

func mergeUnixTrackedTargets(entries []unixparse.Entry, liveRoots, liveAll []uint32, tracked map[uint32]string) ([]uint32, []uint32) {
	byPID := make(map[uint32]unixparse.Entry, len(entries))
	for _, e := range entries {
		byPID[e.PID] = e
	}
	seen := make(map[uint32]struct{}, len(liveAll)+len(tracked))
	out := make([]uint32, 0, len(liveAll)+len(tracked))
	for _, pid := range liveAll {
		seen[pid] = struct{}{}
		out = append(out, pid)
		if e, ok := byPID[pid]; ok {
			if _, existed := tracked[pid]; !existed {
				tracked[pid] = e.Comm
			}
		}
	}
	for pid, comm := range tracked {
		e, alive := byPID[pid]
		if !alive || (comm != "" && e.Comm != "" && e.Comm != comm) {
			delete(tracked, pid)
			continue
		}
		if _, dup := seen[pid]; !dup {
			seen[pid] = struct{}{}
			out = append(out, pid)
		}
	}
	return liveRoots, out
}

func waitUnixDrain(ctx context.Context, startedAt time.Time, waitDur time.Duration, collect func() ([]uint32, []uint32)) error {
	deadline := time.Now().Add(waitDur)
	for time.Now().Before(deadline) {
		roots, all := collect()
		if len(all) == 0 {
			return nil
		}
		reportStopProgress(ctx, StopProgress{
			Phase: "graceful_wait", RemainingTotal: len(all), RemainingRoots: len(roots),
			RemainingChildren: max(0, len(all)-len(roots)), Elapsed: time.Since(startedAt),
		})
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	return nil
}

func stopProcessTreeByPIDsPlatform(ctx context.Context, pids []uint32, force bool, timeout time.Duration) error {
	entries := snapshotUnixProcesses()
	tree := unixparse.CollectProcessTreePIDs(entries, pids)

	alive := func() []uint32 {
		var out []uint32
		for _, pid := range tree {
			if pid != 0 && isPIDRunningPlatform(pid) {
				out = append(out, pid)
			}
		}
		return out
	}

	cur := alive()
	if len(cur) == 0 {
		return nil
	}

	if !force {
		for _, pid := range cur {
			_ = syscall.Kill(int(pid), syscall.SIGTERM)
		}
		graceWindow := timeout / 2
		if graceWindow > 2500*time.Millisecond {
			graceWindow = 2500 * time.Millisecond
		}
		graceEnd := time.Now().Add(graceWindow)
		for time.Now().Before(graceEnd) {
			if len(alive()) == 0 {
				return nil
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(180 * time.Millisecond):
			}
		}
	}

	for _, pid := range alive() {
		_ = syscall.Kill(int(pid), syscall.SIGKILL)
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if len(alive()) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(180 * time.Millisecond):
		}
	}
	if left := alive(); len(left) > 0 {
		return fmt.Errorf("%s", i18n.T("core.process.processDidNotExit", left))
	}
	return nil
}

func detectStoreAppPlatform(_ []string, _ []string, _ []string) (StoreAppInfo, bool) {
	return StoreAppInfo{}, false
}

func launchStoreAppPlatform(_ context.Context, _ string) error {
	return nil
}
