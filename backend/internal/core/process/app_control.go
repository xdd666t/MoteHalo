package process

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
)

// RunCaptureWithEnv 在隐藏无窗子进程中执行命令并有界采集 stdout，不将敏感输出写入共享日志环。
func RunCaptureWithEnv(
	ctx context.Context,
	executable string,
	args []string,
	extraEnv []string,
	removeEnv []string,
	maxStdout int,
) ([]byte, int, error) {
	if strings.TrimSpace(executable) == "" {
		return nil, -1, errors.New(i18n.T("core.process.emptyExePath"))
	}
	if maxStdout <= 0 {
		maxStdout = 64 * 1024
	}
	cmd := exec.Command(executable, args...)
	configurePlatformCommand(cmd)
	cmd.Env = filterAndAppendEnv(os.Environ(), removeEnv, extraEnv)
	cmd.Stdin = nil
	cmd.Stderr = io.Discard

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, -1, err
	}
	if err = cmd.Start(); err != nil {
		return nil, -1, err
	}
	job := attachProcessTreeGuard(cmd.Process)
	defer releaseProcessTreeGuard(job)

	type readResult struct {
		data []byte
		err  error
	}
	readCh := make(chan readResult, 1)
	go func() {
		var buf bytes.Buffer
		_, copyErr := io.Copy(&buf, io.LimitReader(stdoutPipe, int64(maxStdout)))
		readCh <- readResult{data: buf.Bytes(), err: copyErr}
	}()

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	var waitErr error
	select {
	case waitErr = <-waitCh:
	case <-ctx.Done():
		_ = terminateProcessTree(cmd.Process, job)
		<-waitCh //nolint:errcheck // process already terminated; drain exit waiter
		<-readCh
		return nil, -1, ctx.Err()
	}

	rr := <-readCh
	exitCode := 0
	if waitErr != nil {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
		}
	}
	if rr.err != nil && waitErr == nil {
		return rr.data, exitCode, rr.err
	}
	return rr.data, exitCode, waitErr
}

// StoreAppInfo 描述 Windows Store / MSIX 封装应用的激活与安装信息。
type StoreAppInfo struct {
	AppUserModelID  string
	PackageName     string
	PackageFamily   string
	Version         string
	InstallLocation string
	MainExePath     string
}

// LaunchDetachedOptions 描述独立 GUI 进程启动选项，支持显式剥离宿主冲突环境变量。
type LaunchDetachedOptions struct {
	Executable    string
	Args          []string
	ExtraEnv      []string
	RemoveEnvKeys []string
	WorkDir       string
}

// LaunchDetached 启动独立桌面 GUI 应用，不纳入宿主 JobObject 强杀范围。
func LaunchDetached(executable string, args []string) (int, error) {
	return LaunchDetachedWithOptions(LaunchDetachedOptions{
		Executable: executable,
		Args:       args,
	})
}

// LaunchDetachedWithEnv 以自定义环境变量与工作目录启动独立 GUI 应用（严禁附加 CREATE_NO_WINDOW）。
func LaunchDetachedWithEnv(executable string, args []string, extraEnv []string, workDir string) (int, error) {
	return LaunchDetachedWithOptions(LaunchDetachedOptions{
		Executable: executable,
		Args:       args,
		ExtraEnv:   extraEnv,
		WorkDir:    workDir,
	})
}

// LaunchDetachedWithOptions 以可剥离宿主环境变量的选项启动独立 GUI 应用（严禁附加 CREATE_NO_WINDOW）。
func LaunchDetachedWithOptions(opts LaunchDetachedOptions) (int, error) {
	if strings.TrimSpace(opts.Executable) == "" {
		return 0, errors.New(i18n.T("core.process.emptyTargetExePath"))
	}
	exe, args := resolveLaunchCommandPlatform(opts)
	beforePIDs := prepareLaunchPIDTrackPlatform(opts, exe)
	if pid, handled, err := launchDetachedPlatform(opts, exe, args); handled {
		if err != nil {
			return 0, err
		}
		InvalidateProcessSnapshotCache()
		return resolveLaunchedPIDPlatform(opts, exe, pid, beforePIDs), nil
	}
	cmd := exec.Command(exe, args...)
	configureDetachedCommand(cmd)
	if len(opts.ExtraEnv) > 0 || len(opts.RemoveEnvKeys) > 0 {
		cmd.Env = filterAndAppendEnv(os.Environ(), opts.RemoveEnvKeys, opts.ExtraEnv)
	}
	if strings.TrimSpace(opts.WorkDir) != "" {
		cmd.Dir = strings.TrimSpace(opts.WorkDir)
	}
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("%s: %w", i18n.T("core.process.launchAppFailed"), err)
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	InvalidateProcessSnapshotCache()
	return resolveLaunchedPIDPlatform(opts, exe, pid, beforePIDs), nil
}

// IsWindowsAppsPath 判断路径是否位于受保护的 Windows Store MSIX WindowsApps 目录内。
func IsWindowsAppsPath(p string) bool {
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(p), "/", `\`))
	return strings.Contains(norm, `\windowsapps\`)
}

// DetectStoreApp 探测已安装的 Windows Store / MSIX 应用及其 AppUserModelId 与主可执行路径。
func DetectStoreApp(packageNames []string, appIDPrefixes []string, subExeNames []string) (StoreAppInfo, bool) {
	return detectStoreAppPlatform(packageNames, appIDPrefixes, subExeNames)
}

// LaunchStoreApp 通过 Windows 系统入口 shell:AppsFolder\<AUMID> 激活 MSIX 应用，避免裸启 WindowsApps 崩溃。
func LaunchStoreApp(ctx context.Context, aumid string) error {
	if strings.TrimSpace(aumid) == "" {
		return errors.New(i18n.T("core.process.emptyStoreAppID"))
	}
	return launchStoreAppPlatform(ctx, strings.TrimSpace(aumid))
}

// LaunchCommandInTerminal 在交互式终端中以指定工作目录与环境变量启动 CLI 命令。
func LaunchCommandInTerminal(workDir string, command string, extraEnv []string) error {
	return LaunchCommandInTerminalWithRemoveEnv(workDir, command, extraEnv, nil)
}

// LaunchCommandInTerminalWithRemoveEnv 在交互式终端中启动 CLI 命令，并可显式清除宿主继承的环境变量（如代理变量）。
func LaunchCommandInTerminalWithRemoveEnv(workDir string, command string, extraEnv []string, removeEnv []string) error {
	if strings.TrimSpace(command) == "" {
		return errors.New(i18n.T("core.process.emptyTerminalCommand"))
	}
	return launchCommandInTerminalPlatform(strings.TrimSpace(workDir), strings.TrimSpace(command), extraEnv, removeEnv)
}

// DefaultGracefulStopTimeout 为桌面客户端优雅退启的默认总预算（优雅宽限最长 11s + 自底向上兜底 3s）。
const DefaultGracefulStopTimeout = 14 * time.Second

// StopProgress 描述优雅停机过程中的实时状态，供上层进度弹窗与异常标记修复消费。
type StopProgress struct {
	Phase             string // graceful_wait | force_fallback | done
	RemainingTotal    int
	RemainingRoots    int
	RemainingChildren int
	Elapsed           time.Duration
	UsedForceFallback bool
}

// StopProgressFunc 是停机阶段实时回调签名。
type StopProgressFunc func(StopProgress)

type stopProgressCtxKey struct{}

// WithStopProgressCallback 向 ctx 附加停机过程进度回调。
func WithStopProgressCallback(ctx context.Context, fn StopProgressFunc) context.Context {
	if ctx == nil || fn == nil {
		return ctx
	}
	return context.WithValue(ctx, stopProgressCtxKey{}, fn)
}

func reportStopProgress(ctx context.Context, ev StopProgress) {
	if ctx == nil {
		return
	}
	if fn, ok := ctx.Value(stopProgressCtxKey{}).(StopProgressFunc); ok && fn != nil {
		fn(ev)
	}
}

func computeGracefulStopWindow(timeout time.Duration) time.Duration {
	if timeout <= 0 {
		return 11 * time.Second
	}
	grace := (timeout * 3) / 4
	if grace > 11*time.Second {
		grace = 11 * time.Second
	}
	if grace < 400*time.Millisecond {
		grace = min(timeout, 400*time.Millisecond)
	}
	return grace
}

// GracefulStopByImageNames 按进程映像名优雅整树关闭桌面客户端并确认 0 残留。
func GracefulStopByImageNames(ctx context.Context, imageNames []string, timeout time.Duration) error {
	return StopProcessTreeByImageNames(ctx, imageNames, nil, timeout)
}

// StopProcessTreeByImageNames 按主进程映像名整树关停应用，并额外清理位于指定路径关键字下的关联子进程（如 WindowsApps 内嵌 app-server）。
func StopProcessTreeByImageNames(ctx context.Context, imageNames []string, pathSubstrings []string, timeout time.Duration) error {
	if len(imageNames) == 0 && len(pathSubstrings) == 0 {
		return nil
	}
	if timeout <= 0 {
		timeout = DefaultGracefulStopTimeout
	}
	return stopProcessTreePlatform(ctx, imageNames, pathSubstrings, timeout)
}

// StopProcessTreeByPIDs 按指定 PID 列表整树关停受管实例进程。
func StopProcessTreeByPIDs(ctx context.Context, pids []uint32, force bool, timeout time.Duration) error {
	if len(pids) == 0 {
		return nil
	}
	if timeout <= 0 {
		timeout = 6 * time.Second
	}
	return stopProcessTreeByPIDsPlatform(ctx, pids, force, timeout)
}

// IsAnyImageRunning 检测给定进程映像名中是否至少有一个当前正在运行。
func IsAnyImageRunning(imageNames []string) bool {
	if len(imageNames) == 0 {
		return false
	}
	return isAnyImageRunningPlatform(imageNames)
}

// IsAnyMatchingRunning 检测给定进程映像名或路径关键字（如 macOS `.app/` 包路径）是否至少有一个正在运行。
func IsAnyMatchingRunning(imageNames []string, pathSubstrings []string) bool {
	if len(imageNames) == 0 && len(pathSubstrings) == 0 {
		return false
	}
	return isAnyMatchingRunningPlatform(imageNames, pathSubstrings)
}

// IsPIDRunning 检测单个 PID 当前是否存活。
func IsPIDRunning(pid uint32) bool {
	if pid == 0 {
		return false
	}
	return isPIDRunningPlatform(pid)
}

// FindPIDsByImageNames 返回当前匹配给定映像名的全部 PID。
func FindPIDsByImageNames(imageNames []string) []uint32 {
	if len(imageNames) == 0 {
		return nil
	}
	return findPIDsByImageNamesPlatform(imageNames)
}

// FindRunningExecutablePaths 返回当前正在运行且匹配给定映像名的去重完整可执行文件路径。
func FindRunningExecutablePaths(imageNames []string) []string {
	if len(imageNames) == 0 {
		return nil
	}
	return findRunningExecutablePathsPlatform(imageNames)
}

// ProcessSnapshotEntry 描述跨平台进程快照条目（主要供 Unix 宿主做父子进程树与命令行审计）。
type ProcessSnapshotEntry struct {
	PID     uint32
	PPID    uint32
	Name    string
	Exe     string
	Cmdline string
}

// SnapshotProcesses 返回当前系统活跃进程的只读快照。
func SnapshotProcesses() []ProcessSnapshotEntry {
	return snapshotProcessesPlatform()
}

// CaptureForegroundWindow 捕获当前前台焦点窗口句柄与所属 PID（供后台自动切号重启后恢复原应用焦点，零抢焦打扰）。
func CaptureForegroundWindow() (hwnd uintptr, pid uint32) {
	return captureForegroundWindowPlatform()
}

// RestoreForegroundWindowIfAlive 若目标句柄仍为有效可见窗口，则将焦点温和归还给用户切号前正在使用的应用。
func RestoreForegroundWindowIfAlive(hwnd uintptr) bool {
	return restoreForegroundWindowPlatform(hwnd)
}

// FindPIDsByImageAndCmdline 按映像名（可选）与命令行子串精准定位活跃进程 PID（根进程优先，用于识别 --user-data-dir 隔离实例）。
func FindPIDsByImageAndCmdline(imageNames []string, cmdlineSubstr string) []uint32 {
	if strings.TrimSpace(cmdlineSubstr) == "" {
		return nil
	}
	return findPIDsByImageAndCmdlinePlatform(imageNames, strings.TrimSpace(cmdlineSubstr))
}

// FocusWindowByPID 将指定 PID（或其子进程树）的可见顶层桌面窗口置前聚焦。
func FocusWindowByPID(pid uint32) bool {
	if pid == 0 {
		return false
	}
	return focusWindowByPIDPlatform(pid)
}

// WaitForNewProcessByImageNames 轮询等待目标应用的新进程 PID 上线。
func WaitForNewProcessByImageNames(ctx context.Context, imageNames []string, excludePIDs map[uint32]struct{}, timeout time.Duration) (uint32, bool) {
	if len(imageNames) == 0 {
		return 0, false
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		InvalidateProcessSnapshotCache()
		pids := FindPIDsByImageNames(imageNames)
		for _, pid := range pids {
			if _, old := excludePIDs[pid]; !old {
				return pid, true
			}
		}
		if len(excludePIDs) == 0 && len(pids) > 0 {
			return pids[0], true
		}
		select {
		case <-ctx.Done():
			return 0, false
		case <-time.After(250 * time.Millisecond):
		}
	}
	return 0, false
}

// GracefulStopByExecutablePath 按指定可执行文件的映像名优雅关闭进程。
func GracefulStopByExecutablePath(ctx context.Context, exePath string, timeout time.Duration) error {
	trimmed := strings.TrimSpace(exePath)
	if trimmed == "" {
		return nil
	}
	base := trimmed
	if idx := strings.LastIndexAny(base, `/\`); idx >= 0 {
		base = base[idx+1:]
	}
	if strings.TrimSpace(base) == "" {
		return nil
	}
	return GracefulStopByImageNames(ctx, []string{base}, timeout)
}

func filterAndAppendEnv(base, removeKeys, extra []string) []string {
	normalizeKey := func(k string) string {
		return strings.ToUpper(strings.TrimSpace(k))
	}
	removeSet := make(map[string]struct{}, len(removeKeys)+len(extra))
	for _, k := range removeKeys {
		if nk := normalizeKey(k); nk != "" {
			removeSet[nk] = struct{}{}
		}
	}
	// extra 中显式指定的键同步从 base 去重，避免同名变量重复残留
	for _, kv := range extra {
		if k, _, ok := strings.Cut(kv, "="); ok {
			if nk := normalizeKey(k); nk != "" {
				removeSet[nk] = struct{}{}
			}
		}
	}
	out := make([]string, 0, len(base)+len(extra))
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if _, drop := removeSet[normalizeKey(k)]; drop {
			continue
		}
		out = append(out, kv)
	}
	return append(out, extra...)
}
