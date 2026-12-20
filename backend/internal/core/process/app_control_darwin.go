//go:build darwin

package process

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process/unixparse"
)

var rePlistBundleID = regexp.MustCompile(`(?s)<key>\s*CFBundleIdentifier\s*</key>\s*<string>\s*([^<\s]+)\s*</string>`)

func resolveDarwinBundleID(appBundle string) string {
	raw, err := os.ReadFile(filepath.Join(appBundle, "Contents", "Info.plist"))
	if err == nil {
		if m := rePlistBundleID.FindSubmatch(raw); len(m) == 2 {
			if id := strings.TrimSpace(string(m[1])); id != "" {
				return id
			}
		}
	}
	if out, err := exec.Command("/usr/libexec/PlistBuddy", "-c", "Print :CFBundleIdentifier", filepath.Join(appBundle, "Contents", "Info.plist")).Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

func extractDarwinBundlePath(exePath string) string {
	norm := filepath.ToSlash(strings.TrimSpace(exePath))
	if idx := strings.Index(strings.ToLower(norm), ".app/"); idx > 0 {
		return filepath.FromSlash(norm[:idx+4])
	}
	if strings.HasSuffix(strings.ToLower(norm), ".app") {
		return filepath.FromSlash(norm)
	}
	return ""
}

func prepareLaunchPIDTrackPlatform(opts LaunchDetachedOptions, resolvedExe string) map[uint32]struct{} {
	if resolvedExe != "/usr/bin/open" || !strings.HasSuffix(strings.ToLower(strings.TrimSpace(opts.Executable)), ".app") {
		return nil
	}
	pids := findDarwinBundlePIDs(strings.TrimSpace(opts.Executable))
	set := make(map[uint32]struct{}, len(pids))
	for _, p := range pids {
		set[p] = struct{}{}
	}
	return set
}

func resolveLaunchedPIDPlatform(opts LaunchDetachedOptions, resolvedExe string, rawPID int, beforePIDs map[uint32]struct{}) int {
	if resolvedExe != "/usr/bin/open" || beforePIDs == nil {
		return rawPID
	}
	appPath := strings.TrimSpace(opts.Executable)
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		for _, pid := range findDarwinBundlePIDs(appPath) {
			if _, existed := beforePIDs[pid]; !existed && pid != 0 {
				return int(pid)
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return rawPID
}

func findDarwinBundlePIDs(appBundle string) []uint32 {
	bundlePrefix := strings.ToLower(filepath.ToSlash(strings.TrimRight(strings.TrimSpace(appBundle), "/"))) + "/contents/macos/"
	bin := resolveDarwinBundleBinary(appBundle)
	var want map[string]struct{}
	if bin != "" {
		base := strings.ToLower(filepath.Base(bin))
		// Electron 通用主二进制名需按 .app/Contents/MacOS/ 路径限定，避免误认其他 Electron 应用。
		if base != "electron" {
			want = unixparse.NormalizeImageWantSet([]string{base})
		}
	}
	filters := unixparse.NormalizePathFilters([]string{bundlePrefix})
	var out []uint32
	for _, e := range snapshotUnixProcesses() {
		if unixparse.MatchEntry(e, want, filters) {
			out = append(out, e.PID)
		}
	}
	return out
}

func gracefulQuitUnixPlatform(ctx context.Context, want map[string]struct{}, filters []string, graceWindow time.Duration, startedAt time.Time, collectTargets func() ([]uint32, []uint32)) bool {
	entries := snapshotUnixProcesses()
	seenBundles := make(map[string]struct{})
	for _, e := range entries {
		if !unixparse.MatchEntry(e, want, filters) {
			continue
		}
		bundle := extractDarwinBundlePath(e.Exe)
		if bundle == "" {
			bundle = extractDarwinBundlePath(e.Cmdline)
		}
		if bundle == "" {
			continue
		}
		bid := resolveDarwinBundleID(bundle)
		if bid == "" {
			continue
		}
		if _, dup := seenBundles[bid]; dup {
			continue
		}
		seenBundles[bid] = struct{}{}
		qCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_ = exec.CommandContext(qCtx, "/usr/bin/osascript", "-e", fmt.Sprintf(`tell application id "%s" to quit`, appleScriptEscape(bid))).Run()
		cancel()
	}
	if len(seenBundles) == 0 {
		return false
	}
	deadline := time.Now().Add(graceWindow)
	for time.Now().Before(deadline) {
		roots, all := collectTargets()
		if len(all) == 0 {
			return true
		}
		reportStopProgress(ctx, StopProgress{
			Phase: "graceful_wait", RemainingTotal: len(all), RemainingRoots: len(roots),
			RemainingChildren: max(0, len(all)-len(roots)), Elapsed: time.Since(startedAt),
		})
		select {
		case <-ctx.Done():
			return false
		case <-time.After(220 * time.Millisecond):
		}
	}
	_, rem := collectTargets()
	return len(rem) == 0
}

func snapshotUnixProcesses() []unixparse.Entry {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	outComm, err := exec.CommandContext(ctx, "/bin/ps", "-axo", "pid=,ppid=,comm=").Output()
	if err != nil {
		return nil
	}
	outArgs, _ := exec.CommandContext(ctx, "/bin/ps", "-axo", "pid=,args=").Output()
	return unixparse.ParseDarwinPSOutput(string(outComm), string(outArgs))
}

func resolveDarwinBundleBinary(appBundle string) string {
	macOSDir := filepath.Join(appBundle, "Contents", "MacOS")
	// 优先读取 Info.plist 的 CFBundleExecutable
	if out, err := exec.Command("/usr/libexec/PlistBuddy", "-c", "Print :CFBundleExecutable", filepath.Join(appBundle, "Contents", "Info.plist")).Output(); err == nil {
		if binName := strings.TrimSpace(string(out)); binName != "" {
			cand := filepath.Join(macOSDir, binName)
			if info, sErr := os.Stat(cand); sErr == nil && !info.IsDir() {
				return cand
			}
		}
	}
	entries, err := os.ReadDir(macOSDir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		cand := filepath.Join(macOSDir, e.Name())
		if info, sErr := os.Stat(cand); sErr == nil && info.Mode()&0o111 != 0 {
			return cand
		}
	}
	return ""
}

func hasIsolatedDataDirArg(args []string) bool {
	for _, a := range args {
		low := strings.ToLower(strings.TrimSpace(a))
		if low == "--user-data-dir" || strings.HasPrefix(low, "--user-data-dir=") || low == "--data-dir" || strings.HasPrefix(low, "--data-dir=") {
			return true
		}
	}
	return false
}

func resolveLaunchCommandPlatform(opts LaunchDetachedOptions) (string, []string) {
	exe := strings.TrimSpace(opts.Executable)
	if !strings.HasSuffix(strings.ToLower(exe), ".app") {
		return exe, opts.Args
	}
	// 无自定义环境变量与工作目录时优先使用 macOS 原生 `open`；常规单实例不带 `-n` 以完全模拟 Dock/Spotlight 启动。
	if len(opts.ExtraEnv) == 0 && len(opts.RemoveEnvKeys) == 0 && strings.TrimSpace(opts.WorkDir) == "" {
		openArgs := []string{"-a", exe}
		if hasIsolatedDataDirArg(opts.Args) {
			openArgs = []string{"-n", "-a", exe}
		}
		if len(opts.Args) > 0 {
			openArgs = append(openArgs, "--args")
			openArgs = append(openArgs, opts.Args...)
		}
		return "/usr/bin/open", openArgs
	}
	// 需要严格透传多开隔离环境变量时，直接拉起 .app/Contents/MacOS/<binary>
	if bin := resolveDarwinBundleBinary(exe); bin != "" {
		return bin, opts.Args
	}
	openArgs := []string{"-a", exe}
	if hasIsolatedDataDirArg(opts.Args) {
		openArgs = []string{"-n", "-a", exe}
	}
	if len(opts.Args) > 0 {
		openArgs = append(openArgs, "--args")
		openArgs = append(openArgs, opts.Args...)
	}
	return "/usr/bin/open", openArgs
}

func launchDetachedPlatform(_ LaunchDetachedOptions, _ string, _ []string) (int, bool, error) {
	return 0, false, nil
}

func focusWindowByPIDPlatform(pid uint32) bool {
	if pid == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	script := fmt.Sprintf(`tell application "System Events" to set frontmost of (first process whose unix id is %d) to true`, pid)
	return exec.CommandContext(ctx, "/usr/bin/osascript", "-e", script).Run() == nil
}

func appleScriptEscape(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}

func launchCommandInTerminalPlatform(workDir string, command string, extraEnv []string, removeEnv []string) error {
	script := unixparse.BuildTerminalShellScript(workDir, command, extraEnv, removeEnv)
	interactiveScript := script + "; exec ${SHELL:-/bin/zsh}"

	// 优先检测现代 macOS 终端（Ghostty / Warp / WezTerm / Kitty / Alacritty / iTerm2）
	type appTermSpec struct {
		appPath string
		binPath string
		args    []string
	}
	modernTerms := []appTermSpec{
		{
			appPath: "/Applications/Ghostty.app",
			binPath: "/Applications/Ghostty.app/Contents/MacOS/ghostty",
			args:    []string{"-e", "/bin/sh", "-lc", interactiveScript},
		},
		{
			appPath: "/Applications/WezTerm.app",
			binPath: "/Applications/WezTerm.app/Contents/MacOS/wezterm",
			args:    []string{"start", "--", "/bin/sh", "-lc", interactiveScript},
		},
		{
			appPath: "/Applications/kitty.app",
			binPath: "/Applications/kitty.app/Contents/MacOS/kitty",
			args:    []string{"/bin/sh", "-lc", interactiveScript},
		},
		{
			appPath: "/Applications/Alacritty.app",
			binPath: "/Applications/Alacritty.app/Contents/MacOS/alacritty",
			args:    []string{"-e", "/bin/sh", "-lc", interactiveScript},
		},
	}
	for _, spec := range modernTerms {
		if _, err := os.Stat(spec.binPath); err != nil {
			continue
		}
		cmd := exec.Command(spec.binPath, spec.args...)
		configureDetachedCommand(cmd)
		if strings.TrimSpace(workDir) != "" {
			cmd.Dir = strings.TrimSpace(workDir)
		}
		if err := cmd.Start(); err == nil {
			_ = cmd.Process.Release()
			return nil
		}
	}

	if _, err := os.Stat("/Applications/Warp.app"); err == nil {
		tmpFile, fErr := os.CreateTemp("", "motehalo-warp-*.command")
		if fErr == nil {
			_, _ = tmpFile.WriteString("#!/bin/sh\nrm -f \"$0\"\n" + interactiveScript + "\n")
			_ = tmpFile.Chmod(0o700)
			_ = tmpFile.Close()
			if exec.Command("/usr/bin/open", "-a", "/Applications/Warp.app", tmpFile.Name()).Run() == nil {
				return nil
			}
			_ = os.Remove(tmpFile.Name())
		}
	}

	if _, err := os.Stat("/Applications/iTerm.app"); err == nil {
		as := fmt.Sprintf(`tell application "iTerm"
	activate
	create window with default profile command "%s"
end tell`, appleScriptEscape(script))
		cmd := exec.Command("/usr/bin/osascript", "-e", as)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err == nil {
			return nil
		}
	}
	as := fmt.Sprintf(`tell application "Terminal"
	activate
	do script "%s"
end tell`, appleScriptEscape(script))
	cmd := exec.Command("/usr/bin/osascript", "-e", as)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("core.process.macTerminalLaunchFailed", strings.TrimSpace(stderr.String())), err)
	}
	return nil
}
