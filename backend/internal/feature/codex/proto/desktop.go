package proto

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process"
)

// ResolveExecutable 按自定义路径、MSIX Store 应用与常规安装路径解析 Codex 桌面客户端目标。
func ResolveExecutable(host spi.HostServices, customPaths map[string]string) spi.ExecutableTarget {
	custom := ""
	if customPaths != nil {
		custom = strings.TrimSpace(customPaths[PlatformID])
	}
	launcher := host.Launcher()
	storeInfo, hasStore := launcher.DetectStoreApp(
		[]string{"OpenAI.Codex", "OpenAI.ChatGPT"},
		[]string{"Codex"},
		[]string{"ChatGPT.exe", "Codex.exe"},
	)
	if custom != "" && hostenv.AppTargetExists(custom) {
		if process.IsWindowsAppsPath(custom) && hasStore && storeInfo.AppUserModelID != "" {
			if strings.EqualFold(filepath.Base(custom), "Codex.exe") &&
				strings.EqualFold(filepath.Dir(custom), filepath.Dir(storeInfo.MainExePath)) {
				custom = storeInfo.MainExePath
			}
			return spi.ExecutableTarget{InstallKind: "msix", StoreAppID: storeInfo.AppUserModelID, ExePath: custom, Version: storeInfo.Version}
		}
		return spi.ExecutableTarget{InstallKind: "exe", ExePath: custom}
	}
	if hasStore && storeInfo.AppUserModelID != "" {
		return spi.ExecutableTarget{InstallKind: "msix", StoreAppID: storeInfo.AppUserModelID, ExePath: storeInfo.MainExePath, Version: storeInfo.Version}
	}
	if host != nil {
		if found := hostenv.DiscoverDesktopApp(host, hostenv.DesktopAppSpec{
			WindowsExes:     []string{"Codex.exe", "ChatGPT.exe"},
			WindowsFolders:  []string{"Codex", "OpenAI Codex"},
			URLSchemes:      []string{"codex"},
			CLIBinNames:     []string{"codex.cmd", "codex.exe"},
			DisplayNames:    []string{"Codex"},
			MacAppNames:     []string{"Codex.app", "ChatGPT.app"},
			LinuxBins:       []string{"codex"},
			LinuxExtraPaths: []string{"/opt/homebrew/bin/codex", "/usr/local/bin/codex", "/usr/bin/codex"},
		}); found != "" {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
		}
	}
	for _, cand := range candidateExePaths(host) {
		if hostenv.AppTargetExists(cand) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: cand}
		}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

func candidateExePaths(host spi.HostServices) []string {
	if runtime.GOOS != "windows" || host == nil {
		return nil
	}
	local, appData := host.LocalAppDir(), host.AppDataDir()
	return []string{
		filepath.Join(local, "Programs", "Codex", "Codex.exe"),
		filepath.Join(local, "Codex", "Codex.exe"),
		filepath.Join(appData, "npm", "codex.cmd"),
	}
}

func DesktopTarget(exe spi.ExecutableTarget, spec string) spi.ExecutableTarget {
	if spec = strings.TrimSpace(spec); spec != "" && !process.IsWindowsAppsPath(spec) {
		return spi.ExecutableTarget{InstallKind: "exe", ExePath: spec}
	}
	return exe
}

func normalizeSlashPath(p string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(p), `\`, "/"))
}

func desktopPath(p string) bool {
	p = normalizeSlashPath(p)
	return p != "" && !strings.HasSuffix(p, ".cmd") && !strings.HasSuffix(p, ".bat") &&
		!strings.HasSuffix(p, "/resources/codex.exe") && !strings.HasSuffix(p, "/bin/codex")
}

func sameDesktopPath(actual, want string) bool {
	actual = normalizeSlashPath(actual)
	want = normalizeSlashPath(want)
	if !desktopPath(want) || !desktopPath(actual) {
		return false
	}
	if strings.HasSuffix(want, ".app") {
		return strings.HasPrefix(actual, want+"/contents/macos/")
	}
	if actual == want {
		return true
	}
	if isCodexDesktopExeName(path.Base(actual)) && isCodexDesktopExeName(path.Base(want)) {
		if path.Dir(actual) == path.Dir(want) {
			return true
		}
		if pkgA, okA := windowsAppsPackagePrefix(actual); okA {
			if pkgW, okW := windowsAppsPackagePrefix(want); okW && pkgA == pkgW {
				return true
			}
		}
	}
	return false
}

func isCodexDesktopExeName(base string) bool {
	return base == "chatgpt.exe" || base == "codex.exe"
}

func windowsAppsPackagePrefix(slashLower string) (string, bool) {
	const marker = "/windowsapps/"
	idx := strings.Index(slashLower, marker)
	if idx < 0 {
		return "", false
	}
	rest := slashLower[idx+len(marker):]
	if sep := strings.IndexByte(rest, '/'); sep > 0 {
		rest = rest[:sep]
	}
	if under := strings.IndexByte(rest, '_'); under > 0 {
		return rest[:under], true
	}
	return "", false
}

func desktopRoots(entries []process.ProcessSnapshotEntry, path string) ([]uint32, error) {
	var out []uint32
	related := make(map[uint32]bool)
	for _, e := range entries {
		if sameDesktopPath(e.Exe, path) {
			related[e.PID] = true
		}
	}
	for _, e := range entries {
		if !related[e.PID] || related[e.PPID] {
			continue
		}
		args := normalizeSlashPath(e.Cmdline)
		if strings.Contains(args, "--type=") || strings.Contains(args, "--user-data-dir") || strings.Contains(args, "/ai_instances/") {
			continue
		}
		if args == "" {
			return nil, errors.New(i18n.T("codex.desktopUnidentifiable"))
		}
		out = append(out, e.PID)
	}
	if len(out) > 1 {
		return nil, errors.New(i18n.T("codex.desktopMultipleRoots"))
	}
	return out, nil
}

func DesktopRunning(host spi.HostServices, target spi.ExecutableTarget) (bool, error) {
	if host.IsolatedHost() {
		return host.Launcher().IsAnyMatchingRunning(ProcessNames(), MacAppPathFilters()), nil
	}
	pids, err := desktopRoots(process.SnapshotProcesses(), target.ExePath)
	return len(pids) > 0, err
}

func StopDesktop(ctx context.Context, host spi.HostServices, target spi.ExecutableTarget, automatic bool) error {
	if host.IsolatedHost() {
		return host.Launcher().StopProcessTree(ctx, ProcessNames(), MacAppPathFilters(), 14*time.Second)
	}
	if !desktopPath(target.ExePath) || !hostenv.AppTargetExists(target.ExePath) {
		return errors.New(i18n.T("codex.desktopLaunchPathUnknown", hostenv.ClientPathSettingsHint()))
	}
	pids, err := desktopRoots(process.SnapshotProcesses(), target.ExePath)
	if err != nil {
		return err
	}
	if len(pids) == 0 {
		if automatic {
			return errors.New(i18n.T("codex.desktopExitedCancelRestart"))
		}
		return nil
	}
	if err = host.Launcher().StopPIDs(ctx, pids, false, 6*time.Second); err != nil {
		return err
	}
	return waitDesktopExit(ctx, target.ExePath, pids[0], process.SnapshotProcesses)
}

// 主进程退出时，子进程可能短暂失去父进程或读不到命令行。连续两次确认退出后再写入。
func waitDesktopExit(ctx context.Context, exe string, original uint32, snapshot func() []process.ProcessSnapshotEntry) error {
	deadline := time.Now().Add(3 * time.Second)
	quiet := false
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		roots, err := desktopRoots(snapshot(), exe)
		clearNow := err == nil && len(roots) == 0
		if quiet && clearNow {
			return ctx.Err()
		}
		quiet = clearNow
		if time.Now().After(deadline) {
			switch {
			case err != nil:
				return fmt.Errorf("%s: %w", i18n.T("codex.desktopConfirmExitFailed"), err)
			case len(roots) == 0:
				return errors.New(i18n.T("codex.desktopExitUnstable"))
			case roots[0] != original:
				return errors.New(i18n.T("codex.desktopRelaunchedPID", roots[0]))
			default:
				return errors.New(i18n.T("codex.desktopStillRunningPID", original))
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}
