//go:build windows

package process

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process/wininspect"
)

func isMoteHaloManagedIsolatedInstanceCmdline(cmdline string) bool {
	if cmdline == "" {
		return false
	}
	norm := strings.ToLower(strings.ReplaceAll(cmdline, "/", `\`))
	return strings.Contains(norm, `\ai_instances\`)
}

func isAnyMatchingRunningPlatform(imageNames []string, pathSubstrings []string) bool {
	if len(imageNames) > 0 && isAnyImageRunningPlatform(imageNames) {
		return true
	}
	pathFilters := make([]string, 0, len(pathSubstrings))
	for _, s := range pathSubstrings {
		if trimmed := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), "/", `\`)); trimmed != "" {
			pathFilters = append(pathFilters, trimmed)
		}
	}
	if len(pathFilters) == 0 {
		return false
	}
	for _, e := range snapshotWindowsProcesses() {
		if exe := queryWindowsProcessPath(e.PID); exe != "" {
			lowExe := strings.ToLower(strings.ReplaceAll(exe, "/", `\`))
			for _, sub := range pathFilters {
				if strings.Contains(lowExe, sub) {
					return true
				}
			}
		}
	}
	return false
}

func matchesWindowsPathFilters(pid uint32, pathFilters []string) bool {
	if len(pathFilters) == 0 {
		return false
	}
	exe := queryWindowsProcessPath(pid)
	if exe == "" {
		return false
	}
	lowExe := strings.ToLower(strings.ReplaceAll(exe, "/", `\`))
	for _, sub := range pathFilters {
		if strings.Contains(lowExe, sub) {
			return true
		}
	}
	return false
}

// collectStopTreeTargetsWindows 精准收集待停启的主实例进程树：
// 1. 自动排除所有由 MoteHalo 多开托管的 `\ai_instances\` 隔离实例及其完整后代子树，绝不误杀多开窗口；
// 2. 对匹配的非隔离主进程执行完整 PPID BFS 递归展开，将 `language_server.exe`、`codex-computer-use-swift.exe` 等伴生子进程全部纳入清零集。
func collectStopTreeTargetsWindows(entries []winProcEntry, want map[string]struct{}, pathFilters []string) (roots []uint32, all []uint32) {
	if len(entries) == 0 {
		return nil, nil
	}
	childrenByPPID := make(map[uint32][]uint32, len(entries))
	rawMatched := make(map[uint32]winProcEntry)
	for _, e := range entries {
		childrenByPPID[e.PPID] = append(childrenByPPID[e.PPID], e.PID)
		if _, ok := want[e.Name]; ok || matchesWindowsPathFilters(e.PID, pathFilters) {
			rawMatched[e.PID] = e
		}
	}
	if len(rawMatched) == 0 {
		return nil, nil
	}

	var exclSeeds, matchSeeds []uint32
	for pid := range rawMatched {
		matchSeeds = append(matchSeeds, pid)
		if isMoteHaloManagedIsolatedInstanceCmdline(queryWindowsProcessCmdline(pid)) {
			exclSeeds = append(exclSeeds, pid)
		}
	}
	excluded := wininspect.ExpandPIDSubtree(childrenByPPID, exclSeeds, nil)
	treeSet := wininspect.ExpandPIDSubtree(childrenByPPID, matchSeeds, excluded)
	if len(treeSet) == 0 {
		return nil, nil
	}

	all = make([]uint32, 0, len(treeSet))
	for pid := range treeSet {
		all = append(all, pid)
	}
	for pid, e := range rawMatched {
		if _, inTree := treeSet[pid]; !inTree {
			continue
		}
		if _, parentInTree := treeSet[e.PPID]; !parentInTree {
			roots = append(roots, pid)
		}
	}
	if len(roots) == 0 {
		roots = all
	}
	return roots, all
}

func stopProcessTreePlatform(ctx context.Context, imageNames []string, pathSubstrings []string, timeout time.Duration) error {
	want := make(map[string]struct{}, len(imageNames))
	for _, n := range imageNames {
		if trimmed := strings.ToLower(strings.TrimSpace(n)); trimmed != "" {
			want[trimmed] = struct{}{}
		}
	}
	pathFilters := make([]string, 0, len(pathSubstrings))
	for _, s := range pathSubstrings {
		if trimmed := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), "/", `\`)); trimmed != "" {
			pathFilters = append(pathFilters, trimmed)
		}
	}

	tracked := make(map[uint32]int64)
	collect := func() (entries []winProcEntry, roots []uint32, all []uint32) {
		entries = snapshotWindowsProcessesFresh()
		liveRoots, liveAll := collectStopTreeTargetsWindows(entries, want, pathFilters)
		roots, all = wininspect.MergeTrackedTargets(entries, liveRoots, liveAll, tracked)
		return entries, roots, all
	}

	startedAt := time.Now()
	_, roots, all := collect()
	if len(all) == 0 {
		return nil
	}
	defer InvalidateProcessSnapshotCache()

	// 1. 优雅退出阶段：先向整棵进程树全部可见顶层主窗投递 WM_CLOSE；若客户端已最小化至托盘，温和尝试隐藏主窗。
	sentClose := postCloseToPIDsWindows(all, false)
	if sentClose == 0 {
		sentClose = postCloseToPIDsWindows(roots, true)
	}
	graceWindow := computeGracefulStopWindow(timeout)
	if sentClose > 0 {
		if err := waitGracefulDrainWindows(ctx, startedAt, graceWindow, collect); err != nil {
			return err
		}
	}

	entries, remRoots, remAll := collect()
	if len(remAll) == 0 {
		reportStopProgress(ctx, StopProgress{Phase: "done", Elapsed: time.Since(startedAt)})
		return nil
	}

	// 2. 宽限期满仍有残留：按严格自底向上拓扑深度顺序（最深叶子 MCP -> language_server -> 根进程）温和兜底清零。
	reportStopProgress(ctx, StopProgress{
		Phase: "force_fallback", RemainingTotal: len(remAll), RemainingRoots: len(remRoots),
		RemainingChildren: max(0, len(remAll)-len(remRoots)), Elapsed: time.Since(startedAt), UsedForceFallback: true,
	})
	forceDeadline := time.Now().Add(max(timeout/3, 3*time.Second))
	for time.Now().Before(forceDeadline) {
		if len(remAll) == 0 {
			time.Sleep(30 * time.Millisecond)
			reportStopProgress(ctx, StopProgress{Phase: "done", Elapsed: time.Since(startedAt), UsedForceFallback: true})
			return nil
		}
		if err := terminateLayersBottomUpWindows(ctx, entries, remAll, remRoots, forceDeadline); err != nil {
			return err
		}
		entries, remRoots, remAll = collect()
	}
	if _, _, rem := collect(); len(rem) > 0 {
		return fmt.Errorf("%s", i18n.T("core.process.someProcessesDidNotExit", rem))
	}
	reportStopProgress(ctx, StopProgress{Phase: "done", Elapsed: time.Since(startedAt), UsedForceFallback: true})
	return nil
}

func waitGracefulDrainWindows(
	ctx context.Context,
	startedAt time.Time,
	graceWindow time.Duration,
	collect func() ([]winProcEntry, []uint32, []uint32),
) error {
	graceDeadline := time.Now().Add(graceWindow)
	for time.Now().Before(graceDeadline) {
		_, roots, all := collect()
		if len(all) == 0 {
			return nil
		}
		reportStopProgress(ctx, StopProgress{
			Phase: "graceful_wait", RemainingTotal: len(all), RemainingRoots: len(roots),
			RemainingChildren: max(0, len(all)-len(roots)), Elapsed: time.Since(startedAt),
		})
		stepDeadline := time.Now().Add(400 * time.Millisecond)
		if stepDeadline.After(graceDeadline) {
			stepDeadline = graceDeadline
		}
		if err := waitPIDsExitWindows(ctx, all, stepDeadline); err != nil {
			return err
		}
	}
	return nil
}

func terminateLayersBottomUpWindows(
	ctx context.Context,
	entries []winProcEntry,
	remAll, remRoots []uint32,
	deadline time.Time,
) error {
	layers := wininspect.OrderTreeLayersBottomUp(entries, remAll, remRoots)
	for _, layer := range layers {
		for _, pid := range layer {
			if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid); err == nil {
				_ = windows.TerminateProcess(h, 1)
				_ = windows.CloseHandle(h)
			}
		}
		layerWait := time.Now().Add(150 * time.Millisecond)
		if layerWait.After(deadline) {
			layerWait = deadline
		}
		if err := waitPIDsExitWindows(ctx, layer, layerWait); err != nil {
			return err
		}
	}
	return nil
}

func snapshotWindowsProcessesDetailed() []ProcessSnapshotEntry {
	entries := snapshotWindowsProcessesFresh()
	out := make([]ProcessSnapshotEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, ProcessSnapshotEntry{
			PID:     e.PID,
			PPID:    e.PPID,
			Name:    e.Name,
			Exe:     queryWindowsProcessPath(e.PID),
			Cmdline: queryWindowsProcessCmdline(e.PID),
		})
	}
	return out
}

func findRunningExecutablePathsPlatform(imageNames []string) []string {
	want := make(map[string]struct{}, len(imageNames))
	for _, n := range imageNames {
		if trimmed := strings.ToLower(strings.TrimSpace(n)); trimmed != "" {
			want[trimmed] = struct{}{}
		}
	}
	if len(want) == 0 {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	for _, e := range snapshotWindowsProcesses() {
		if _, ok := want[e.Name]; !ok {
			continue
		}
		exe := strings.TrimSpace(queryWindowsProcessPath(e.PID))
		if exe == "" {
			continue
		}
		key := strings.ToLower(filepath.Clean(exe))
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, exe)
	}
	return out
}

func captureForegroundWindowPlatform() (uintptr, uint32) {
	return wininspect.CaptureForegroundWindow()
}

func restoreForegroundWindowPlatform(hwnd uintptr) bool {
	return wininspect.RestoreForegroundWindow(hwnd)
}

func launchDetachedPlatform(opts LaunchDetachedOptions, exe string, args []string) (int, bool, error) {
	var customEnv []string
	if len(opts.ExtraEnv) > 0 || len(opts.RemoveEnvKeys) > 0 {
		customEnv = filterAndAppendEnv(os.Environ(), opts.RemoveEnvKeys, opts.ExtraEnv)
	}
	return wininspect.LaunchDetached(exe, args, opts.WorkDir, customEnv)
}

func detectStoreAppPlatform(packageNames []string, appIDPrefixes []string, subExeNames []string) (StoreAppInfo, bool) {
	info, ok := wininspect.DetectStoreApp(packageNames, appIDPrefixes, subExeNames)
	if !ok {
		return StoreAppInfo{}, false
	}
	return StoreAppInfo{
		AppUserModelID:  info.AppUserModelID,
		PackageName:     info.PackageName,
		PackageFamily:   info.PackageFamily,
		Version:         info.Version,
		InstallLocation: info.InstallLocation,
		MainExePath:     info.MainExePath,
	}, true
}

func launchStoreAppPlatform(ctx context.Context, aumid string) error {
	clean := strings.TrimSpace(aumid)
	if clean == "" || strings.ContainsAny(clean, "\r\n\"'") {
		return errors.New(i18n.T("core.process.invalidWinStoreAppID"))
	}
	script := fmt.Sprintf(
		"try { $target='shell:AppsFolder\\' + %s; Start-Process -FilePath $target -ErrorAction Stop | Out-Null } catch { Write-Output $_.Exception.Message; exit 1 }",
		wininspect.PSSingleQuote(clean),
	)
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, code, err := RunCaptureWithEnv(
		runCtx, wininspect.ResolveWindowsPowerShell(),
		[]string{"-WindowStyle", "Hidden", "-NonInteractive", "-NoProfile", "-Command", script},
		nil, nil, 8*1024,
	)
	if err != nil || code != 0 {
		msg := strings.TrimSpace(string(out))
		if msg == "" && err != nil {
			msg = err.Error()
		}
		return fmt.Errorf("%s", i18n.T("core.process.winStoreLaunchFailed", clean, msg))
	}
	return nil
}

func launchCommandInTerminalPlatform(workDir string, command string, extraEnv []string, removeEnv []string) error {
	psExe := wininspect.ResolveWindowsPowerShell()
	if strings.HasPrefix(command, "$env:MOTEHALO_INSTANCE=") {
		cmd := exec.Command(psExe, "-NoProfile", "-Command", command)
		cmd.Dir = workDir
		cmd.Env = filterAndAppendEnv(os.Environ(), removeEnv, extraEnv)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE}
		if err := cmd.Start(); err != nil {
			return err
		}
		defer cmd.Process.Release()
		return waitTerminalChild(uint32(cmd.Process.Pid))
	}
	psPayload := strings.Join(wininspect.BuildPowerShellTerminalEnvLines(workDir, command, extraEnv, removeEnv), "; ")
	if wtPath, err := exec.LookPath("wt.exe"); err == nil {
		args := []string{}
		if workDir != "" {
			args = append(args, "-d", workDir)
		}
		args = append(args, psExe, "-NoExit", "-Command", psPayload)
		_, lErr := LaunchDetached(wtPath, args)
		return lErr
	}
	_, err := LaunchDetached(psExe, []string{"-NoExit", "-Command", psPayload})
	return err
}

func waitTerminalChild(shell uint32) error {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !isPIDRunningPlatform(shell) {
			return errors.New(i18n.T("core.process.terminalExitedCheckCLI"))
		}
		for _, entry := range snapshotWindowsProcessesFresh() {
			if entry.PPID == shell && entry.Name != "conhost.exe" && entry.Name != "openconsole.exe" && isPIDRunningPlatform(entry.PID) {
				return nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New(i18n.T("core.process.waitCLIStartTimeout"))
}
