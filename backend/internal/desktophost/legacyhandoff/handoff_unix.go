//go:build !windows

package legacyhandoff

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func prepareLegacyMoteExit(_ string, legacyDataDir string, fromForwarder bool) {
	if !fromForwarder {
		return
	}
	pid := readLegacyEndpointPID(legacyDataDir)
	if pid <= 0 || pid == os.Getpid() {
		return
	}
	deadline := time.Now().Add(2500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); err != nil {
			time.Sleep(100 * time.Millisecond)
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func finalizeLegacyMoteCleanup(exeDir, _ string) {
	for _, legacyName := range []string{"mote-cli", "mote.png", "mote.desktop"} {
		_ = os.Remove(filepath.Join(exeDir, legacyName))
	}
	legacyBin := filepath.Join(exeDir, "mote")
	raw, err := os.ReadFile(legacyBin)
	if err != nil || !strings.Contains(string(raw), ForwarderMarker) {
		return
	}
	if isLinuxDesktopReferencingPath(legacyBin) {
		return
	}
	_ = os.Remove(legacyBin)
}

func isLinuxDesktopReferencingPath(targetPath string) bool {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return false
	}
	appsDir := filepath.Join(home, ".local", "share", "applications")
	entries, err := os.ReadDir(appsDir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".desktop") {
			continue
		}
		content, rErr := os.ReadFile(filepath.Join(appsDir, e.Name()))
		if rErr == nil && strings.Contains(string(content), targetPath) {
			return true
		}
	}
	return false
}
