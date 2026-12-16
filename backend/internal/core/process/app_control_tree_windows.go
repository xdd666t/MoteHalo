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
	"unsafe"

	"golang.org/x/sys/windows"
	"mote/backend/internal/core/process/wininspect"
)

func isMoteManagedIsolatedInstanceCmdline(cmdline string) bool {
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
		if exe := queryWindowsProcessPath(e.pid); exe != "" {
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

func expandWindowsPIDSubtree(childrenByPPID map[uint32][]uint32, seeds []uint32, excluded map[uint32]struct{}) map[uint32]struct{} {
	visited := make(map[uint32]struct{}, len(seeds)*2)
	queue := make([]uint32, 0, len(seeds))
	for _, pid := range seeds {
		if _, isExcl := excluded[pid]; isExcl {
			continue
		}
		if _, seen := visited[pid]; seen {
			continue
		}
		visited[pid] = struct{}{}
		queue = append(queue, pid)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, ch := range childrenByPPID[cur] {
			if _, isExcl := excluded[ch]; isExcl {
				continue
			}
			if _, seen := visited[ch]; seen {
				continue
			}
			visited[ch] = struct{}{}
			queue = append(queue, ch)
		}
	}
	return visited
}

// collectStopTreeTargetsWindows 精准收集待停启的主实例进程树：
// 1. 自动排除所有由 Mote 多开托管的 `\ai_instances\` 隔离实例及其完整后代子树，绝不误杀多开窗口；
// 2. 对匹配的非隔离主进程执行完整 PPID BFS 递归展开，将 `language_server.exe`、`codex-computer-use-swift.exe` 等伴生子进程全部纳入清零集。
func collectStopTreeTargetsWindows(entries []winProcEntry, want map[string]struct{}, pathFilters []string) (roots []uint32, all []uint32) {
	if len(entries) == 0 {
		return nil, nil
	}
	childrenByPPID := make(map[uint32][]uint32, len(entries))
	rawMatched := make(map[uint32]winProcEntry)
	for _, e := range entries {
		childrenByPPID[e.ppid] = append(childrenByPPID[e.ppid], e.pid)
		if _, ok := want[e.name]; ok || matchesWindowsPathFilters(e.pid, pathFilters) {
			rawMatched[e.pid] = e
		}
	}
	if len(rawMatched) == 0 {
		return nil, nil
	}

	var exclSeeds, matchSeeds []uint32
	for pid := range rawMatched {
		matchSeeds = append(matchSeeds, pid)
		if isMoteManagedIsolatedInstanceCmdline(queryWindowsProcessCmdline(pid)) {
			exclSeeds = append(exclSeeds, pid)
		}
	}
	excluded := expandWindowsPIDSubtree(childrenByPPID, exclSeeds, nil)
	treeSet := expandWindowsPIDSubtree(childrenByPPID, matchSeeds, excluded)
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
		if _, parentInTree := treeSet[e.ppid]; !parentInTree {
			roots = append(roots, pid)
		}
	}
	if len(roots) == 0 {
		roots = all
	}
	return roots, all
}

func orderChildrenBeforeRoots(all, roots []uint32) []uint32 {
	if len(all) <= 1 || len(roots) == 0 {
		return all
	}
	rootSet := make(map[uint32]struct{}, len(roots))
	for _, r := range roots {
		rootSet[r] = struct{}{}
	}
	children := make([]uint32, 0, len(all))
	orderedRoots := make([]uint32, 0, len(roots))
	for _, pid := range all {
		if _, isRoot := rootSet[pid]; isRoot {
			orderedRoots = append(orderedRoots, pid)
		} else {
			children = append(children, pid)
		}
	}
	return append(children, orderedRoots...)
}

func snapshotWindowsProcessesDetailed() []ProcessSnapshotEntry {
	entries := snapshotWindowsProcessesFresh()
	out := make([]ProcessSnapshotEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, ProcessSnapshotEntry{
			PID:     e.pid,
			PPID:    e.ppid,
			Name:    e.name,
			Exe:     queryWindowsProcessPath(e.pid),
			Cmdline: queryWindowsProcessCmdline(e.pid),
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
		if _, ok := want[e.name]; !ok {
			continue
		}
		exe := strings.TrimSpace(queryWindowsProcessPath(e.pid))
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
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return 0, 0
	}
	var pid uint32
	_, _, _ = procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return hwnd, pid
}

func restoreForegroundWindowPlatform(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	valid, _, _ := procIsWindow.Call(hwnd)
	if valid == 0 {
		return false
	}
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	if vis == 0 {
		return false
	}
	r1, _, _ := procSetForegroundWindow.Call(hwnd)
	return r1 != 0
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

func resolveWindowsPowerShell() string {
	sysRoot := strings.TrimSpace(os.Getenv("SystemRoot"))
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	cand := filepath.Join(sysRoot, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if st, err := os.Stat(cand); err == nil && !st.IsDir() {
		return cand
	}
	return "powershell.exe"
}

func psSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func launchStoreAppPlatform(ctx context.Context, aumid string) error {
	clean := strings.TrimSpace(aumid)
	if clean == "" || strings.ContainsAny(clean, "\r\n\"'") {
		return errors.New("无效的 Windows Store AppUserModelId")
	}
	script := fmt.Sprintf(
		"try { $target='shell:AppsFolder\\' + %s; Start-Process -FilePath $target -ErrorAction Stop | Out-Null } catch { Write-Output $_.Exception.Message; exit 1 }",
		psSingleQuote(clean),
	)
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, code, err := RunCaptureWithEnv(
		runCtx, resolveWindowsPowerShell(),
		[]string{"-WindowStyle", "Hidden", "-NonInteractive", "-NoProfile", "-Command", script},
		nil, nil, 8*1024,
	)
	if err != nil || code != 0 {
		msg := strings.TrimSpace(string(out))
		if msg == "" && err != nil {
			msg = err.Error()
		}
		return fmt.Errorf("通过系统 Store 入口启动失败 (%s): %s", clean, msg)
	}
	return nil
}

func launchCommandInTerminalPlatform(workDir string, command string, extraEnv []string, removeEnv []string) error {
	if strings.HasPrefix(command, "$env:MOTE_INSTANCE=") {
		cmd := exec.Command(resolveWindowsPowerShell(), "-NoProfile", "-Command", command)
		cmd.Dir = workDir
		cmd.Env = filterAndAppendEnv(os.Environ(), removeEnv, extraEnv)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE}
		if err := cmd.Start(); err != nil {
			return err
		}
		defer cmd.Process.Release()
		return waitTerminalChild(uint32(cmd.Process.Pid))
	}
	envLines := buildPowerShellTerminalEnvLines(workDir, command, extraEnv, removeEnv)
	psPayload := strings.Join(envLines, "; ")
	if wtPath, err := exec.LookPath("wt.exe"); err == nil {
		args := []string{}
		if workDir != "" {
			args = append(args, "-d", workDir)
		}
		args = append(args, resolveWindowsPowerShell(), "-NoExit", "-Command", psPayload)
		_, lErr := LaunchDetached(wtPath, args)
		return lErr
	}
	_, err := LaunchDetached(resolveWindowsPowerShell(), []string{"-NoExit", "-Command", psPayload})
	return err
}

func buildPowerShellTerminalEnvLines(workDir, command string, extraEnv, removeEnv []string) []string {
	envLines := make([]string, 0, len(removeEnv)+len(extraEnv)+2)
	for _, rk := range removeEnv {
		cleanKey := strings.TrimSpace(rk)
		if cleanKey == "" || strings.ContainsAny(cleanKey, " ;'\"`$\r\n") {
			continue
		}
		envLines = append(envLines, fmt.Sprintf("Remove-Item Env:%s -ErrorAction SilentlyContinue", cleanKey))
	}
	for _, kv := range extraEnv {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || strings.TrimSpace(k) == "" {
			continue
		}
		envLines = append(envLines, fmt.Sprintf("$env:%s=%s", strings.TrimSpace(k), psSingleQuote(v)))
	}
	if workDir != "" {
		envLines = append(envLines, fmt.Sprintf("Set-Location -LiteralPath %s", psSingleQuote(workDir)))
	}
	return append(envLines, command)
}

func waitTerminalChild(shell uint32) error {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !isPIDRunningPlatform(shell) {
			return errors.New("终端已退出，请检查 CLI 是否安装及启动参数")
		}
		for _, entry := range snapshotWindowsProcessesFresh() {
			if entry.ppid == shell && entry.name != "conhost.exe" && entry.name != "openconsole.exe" && isPIDRunningPlatform(entry.pid) {
				return nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("等待 CLI 进程启动超时")
}
