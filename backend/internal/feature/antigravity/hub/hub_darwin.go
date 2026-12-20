//go:build darwin

package hub

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process"
)

func SnapshotMacSharedHubs(homeDir, target string, restartIDE bool) []Snapshot {
	if strings.TrimSpace(homeDir) == "" {
		return nil
	}
	rawBin := filepath.Join(homeDir, ".gemini", "bin", "agy")
	canonBin, err := filepath.EvalSymlinks(rawBin)
	if err != nil || strings.TrimSpace(canonBin) == "" {
		canonBin = rawBin
	}
	entries := process.SnapshotProcesses()
	if len(entries) == 0 {
		return nil
	}
	byPID := make(map[uint32]process.ProcessSnapshotEntry, len(entries))
	for _, e := range entries {
		byPID[e.PID] = e
	}

	var out []Snapshot
	for _, e := range entries {
		if snap, ok := matchMacHubEntry(e, byPID, rawBin, canonBin, target, restartIDE); ok {
			out = append(out, snap)
		}
	}
	return out
}

func matchMacHubEntry(e process.ProcessSnapshotEntry, byPID map[uint32]process.ProcessSnapshotEntry, rawBin, canonBin, target string, restartIDE bool) (Snapshot, bool) {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(e.Name)))
	if base != "agy" && strings.ToLower(filepath.Base(strings.TrimSpace(e.Exe))) != "agy" {
		return Snapshot{}, false
	}
	exeCanon := strings.TrimSpace(e.Exe)
	if resolved, rErr := filepath.EvalSymlinks(exeCanon); rErr == nil && resolved != "" {
		exeCanon = resolved
	}
	if exeCanon != "" && exeCanon != canonBin && exeCanon != rawBin {
		return Snapshot{}, false
	}
	args := SplitHubCmdlineArgs(e.Cmdline)
	if !IsAppDataHubArgs(args) {
		return Snapshot{}, false
	}
	owner := resolveMacHubOwner(e.PPID, byPID)
	if owner != "" && owner != target && !(restartIDE && owner == "ide") {
		return Snapshot{}, false
	}
	return Snapshot{PID: e.PID, Executable: canonBin, Args: args, IDEOwned: owner == "ide"}, true
}

func resolveMacHubOwner(parent uint32, byPID map[uint32]process.ProcessSnapshotEntry) string {
	for hop := 0; hop < 16 && parent > 1; hop++ {
		anc, ok := byPID[parent]
		if !ok {
			return ""
		}
		owner := AppBundleOwnerFromPath(anc.Exe)
		if owner == "" {
			owner = AppBundleOwnerFromPath(anc.Cmdline)
		}
		if owner == "" && strings.Contains(strings.ToLower(anc.Name), "antigravity ide") {
			owner = "ide"
		}
		if owner != "" {
			return owner
		}
		parent = anc.PPID
	}
	return ""
}

func StopMacSharedHubs(ctx context.Context, hubs []Snapshot) ([]Snapshot, []string) {
	var toRestart []Snapshot
	var warns []string
	for _, h := range hubs {
		if err := process.StopProcessTreeByPIDs(ctx, []uint32{h.PID}, false, 5*time.Second); err != nil {
			warns = append(warns, i18n.T("antigravity.stopHubFailed", h.PID, err))
			continue
		}
		if !h.IDEOwned {
			toRestart = append(toRestart, h)
		}
	}
	return toRestart, warns
}

func RestartMacSharedHubs(ctx context.Context, hubs []Snapshot) []string {
	var warns []string
	for _, h := range hubs {
		pid, err := process.LaunchDetachedWithOptions(process.LaunchDetachedOptions{
			Executable: h.Executable,
			Args:       h.Args,
		})
		if err != nil {
			warns = append(warns, i18n.T("antigravity.restartHubFailed", err))
			continue
		}
		if pid <= 0 {
			continue
		}
		if !waitForMacHubListener(ctx, uint32(pid), 5*time.Second) {
			warns = append(warns, i18n.T("antigravity.hubRestartTimeout", pid))
		}
	}
	return warns
}

func waitForMacHubListener(ctx context.Context, pid uint32, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	pidStr := strconv.FormatUint(uint64(pid), 10)
	for time.Now().Before(deadline) {
		if !process.IsPIDRunning(pid) {
			return false
		}
		if probeMacHubListenSocket(ctx, pidStr) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(120 * time.Millisecond):
		}
	}
	return false
}

func probeMacHubListenSocket(ctx context.Context, pidStr string) bool {
	probeCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	res, err := process.RunCaptured(probeCtx, process.CaptureOptions{
		Name: "lsof-hub-probe", Executable: "/usr/sbin/lsof",
		Args: []string{"-nP", "-a", "-p", pidStr, "-iTCP", "-sTCP:LISTEN", "-Fn"}, MaxOutputBytes: 16 * 1024,
	})
	if err != nil || res.ExitCode != 0 {
		return false
	}
	for _, line := range strings.Split(string(res.Stdout), "\n") {
		if strings.HasPrefix(line, "n") {
			return true
		}
	}
	return false
}
