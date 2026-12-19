//go:build linux

package process

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/core/process/unixparse"
)

func snapshotUnixProcesses() []unixparse.Entry {
	dirEntries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var out []unixparse.Entry
	for _, de := range dirEntries {
		if !de.IsDir() {
			continue
		}
		pidVal, err := strconv.ParseUint(de.Name(), 10, 32)
		if err != nil || pidVal == 0 {
			continue
		}
		procDir := filepath.Join("/proc", de.Name())
		statBytes, err := os.ReadFile(filepath.Join(procDir, "stat"))
		if err != nil {
			continue
		}
		comm, ppid, ok := unixparse.ParseLinuxProcStat(string(statBytes))
		if !ok {
			continue
		}
		exePath, _ := os.Readlink(filepath.Join(procDir, "exe"))
		exePath = strings.TrimSuffix(exePath, " (deleted)")
		var cmdline string
		if rawCmd, cErr := os.ReadFile(filepath.Join(procDir, "cmdline")); cErr == nil && len(rawCmd) > 0 {
			rawCmd = bytes.TrimRight(rawCmd, "\x00")
			cmdline = string(bytes.ReplaceAll(rawCmd, []byte{0}, []byte{' '}))
		}
		out = append(out, unixparse.Entry{
			PID:     uint32(pidVal),
			PPID:    ppid,
			Comm:    comm,
			Exe:     exePath,
			Cmdline: cmdline,
		})
	}
	return out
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

func gracefulQuitUnixPlatform(_ context.Context, _ map[string]struct{}, _ []string, _ time.Duration, _ time.Time, _ func() ([]uint32, []uint32)) bool {
	return false
}

func focusWindowByPIDPlatform(pid uint32) bool {
	if pid == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	pidStr := strconv.FormatUint(uint64(pid), 10)

	// Wayland 合成器优先（Hyprland / Sway / KDE Plasma Wayland）
	if strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != "" {
		if hypr, err := exec.LookPath("hyprctl"); err == nil {
			if exec.CommandContext(ctx, hypr, "dispatch", "focuswindow", "pid:"+pidStr).Run() == nil {
				return true
			}
		}
		if sway, err := exec.LookPath("swaymsg"); err == nil {
			if exec.CommandContext(ctx, sway, fmt.Sprintf("[pid=%s]", pidStr), "focus").Run() == nil {
				return true
			}
		}
		if kdo, err := exec.LookPath("kdotool"); err == nil {
			if out, rErr := exec.CommandContext(ctx, kdo, "search", "--pid", pidStr).Output(); rErr == nil {
				ids := strings.Fields(string(out))
				if len(ids) > 0 && exec.CommandContext(ctx, kdo, "windowactivate", ids[0]).Run() == nil {
					return true
				}
			}
		}
	}

	if xdo, err := exec.LookPath("xdotool"); err == nil {
		if out, rErr := exec.CommandContext(ctx, xdo, "search", "--pid", pidStr).Output(); rErr == nil {
			lines := strings.Fields(string(out))
			if len(lines) > 0 {
				return exec.CommandContext(ctx, xdo, "windowactivate", lines[0]).Run() == nil
			}
		}
	}
	if wmctrl, err := exec.LookPath("wmctrl"); err == nil {
		if out, rErr := exec.CommandContext(ctx, wmctrl, "-lp").Output(); rErr == nil {
			for _, line := range strings.Split(string(out), "\n") {
				fields := strings.Fields(line)
				if len(fields) >= 3 && fields[2] == pidStr {
					return exec.CommandContext(ctx, wmctrl, "-i", "-a", fields[0]).Run() == nil
				}
			}
		}
	}
	return false
}

func launchCommandInTerminalPlatform(workDir string, command string, extraEnv []string, removeEnv []string) error {
	shellScript := unixparse.BuildTerminalShellScript(workDir, command, extraEnv, removeEnv) + "; exec ${SHELL:-/bin/sh}"
	type termSpec struct {
		bin  string
		args []string
	}
	var candidates []termSpec
	if envTerm := strings.TrimSpace(os.Getenv("TERMINAL")); envTerm != "" {
		candidates = append(candidates, termSpec{bin: envTerm, args: []string{"-e", "sh", "-lc", shellScript}})
	}
	candidates = append(candidates,
		termSpec{bin: "x-terminal-emulator", args: []string{"-e", "sh", "-lc", shellScript}},
		termSpec{bin: "ptyxis", args: []string{"--", "sh", "-lc", shellScript}},
		termSpec{bin: "ghostty", args: []string{"-e", "sh", "-lc", shellScript}},
		termSpec{bin: "gnome-terminal", args: []string{"--", "sh", "-lc", shellScript}},
		termSpec{bin: "konsole", args: []string{"-e", "sh", "-lc", shellScript}},
		termSpec{bin: "xfce4-terminal", args: []string{"-e", fmt.Sprintf("sh -lc %s", unixparse.ShellSingleQuote(shellScript))}},
		termSpec{bin: "tilix", args: []string{"-e", fmt.Sprintf("sh -lc %s", unixparse.ShellSingleQuote(shellScript))}},
		termSpec{bin: "foot", args: []string{"sh", "-lc", shellScript}},
		termSpec{bin: "kitty", args: []string{"sh", "-lc", shellScript}},
		termSpec{bin: "alacritty", args: []string{"-e", "sh", "-lc", shellScript}},
		termSpec{bin: "wezterm", args: []string{"start", "--", "sh", "-lc", shellScript}},
		termSpec{bin: "xterm", args: []string{"-e", "sh", "-lc", shellScript}},
	)

	for _, c := range candidates {
		path, err := exec.LookPath(c.bin)
		if err != nil {
			continue
		}
		cmd := exec.Command(path, c.args...)
		configureDetachedCommand(cmd)
		if strings.TrimSpace(workDir) != "" {
			cmd.Dir = strings.TrimSpace(workDir)
		}
		if err := cmd.Start(); err == nil {
			_ = cmd.Process.Release()
			return nil
		}
	}
	return errors.New("未找到可用的 Linux 终端模拟器（已检查 $TERMINAL / gnome-terminal / konsole / kitty / alacritty / xterm）")
}
