package proto

import (
	"context"
	"errors"
	"path"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/process"
)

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
			return nil, errors.New("无法识别客户端实例，请先手动退出客户端")
		}
		out = append(out, e.PID)
	}
	if len(out) > 1 {
		return nil, errors.New("存在多个主客户端，无法安全选择重启目标")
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
		return errors.New("无法确认桌面应用启动路径，" + hostenv.ClientPathSettingsHint)
	}
	pids, err := desktopRoots(process.SnapshotProcesses(), target.ExePath)
	if err != nil {
		return err
	}
	if len(pids) == 0 {
		if automatic {
			return errors.New("主客户端已退出，已取消自动重启")
		}
		return nil
	}
	if err = host.Launcher().StopPIDs(ctx, pids, false, 6*time.Second); err != nil {
		return err
	}
	if running, err := DesktopRunning(host, target); err != nil || running {
		return errors.New("原客户端仍在运行，已取消写入")
	}
	return ctx.Err()
}
