package legacyhandoff

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	// FromLegacyMoteEnv is set by the tiny legacy Mote forwarder included in update bundles.
	FromLegacyMoteEnv = "MOTEHALO_FROM_LEGACY_MOTE"
	// ForwarderMarker identifies the POSIX shell forwarder script for Linux update bundles.
	ForwarderMarker = "MOTEHALO_LEGACY_FORWARDER_V1"
)

func resolveLegacyDataDir() string {
	cfgDir, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(cfgDir) == "" {
		home, homeErr := os.UserHomeDir()
		if homeErr != nil {
			return ""
		}
		cfgDir = filepath.Join(home, ".config")
	}
	if runtime.GOOS == "windows" {
		if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
			cfgDir = localAppData
		}
	}
	return filepath.Join(cfgDir, "Mote")
}

func resolveCurrentExe() (exePath string, exeDir string, ok bool) {
	raw, err := os.Executable()
	if err != nil || strings.TrimSpace(raw) == "" {
		return "", "", false
	}
	if realPath, evalErr := filepath.EvalSymlinks(raw); evalErr == nil && strings.TrimSpace(realPath) != "" {
		raw = realPath
	}
	clean := filepath.Clean(raw)
	return clean, filepath.Dir(clean), true
}

// PrepareBeforeDataInit waits for (or cleanly stops) a sibling legacy Mote process before
// foundation.ResolveAppPaths migrates %LOCALAPPDATA%\Mote to %LOCALAPPDATA%\MoteHalo.
func PrepareBeforeDataInit(customDataRoot string) {
	if strings.TrimSpace(customDataRoot) != "" {
		return
	}
	_, exeDir, ok := resolveCurrentExe()
	if !ok {
		return
	}
	legacyDataDir := resolveLegacyDataDir()
	fromForwarder := os.Getenv(FromLegacyMoteEnv) == "1"
	prepareLegacyMoteExit(exeDir, legacyDataDir, fromForwarder)
}

// FinalizeAfterLock migrates legacy autostart, context menu, and shortcuts pointing at the
// sibling legacy executable, then removes obsolete legacy files when unreferenced.
func FinalizeAfterLock() {
	exePath, exeDir, ok := resolveCurrentExe()
	if !ok {
		return
	}
	finalizeLegacyMoteCleanup(exeDir, exePath)
}

func readLegacyEndpointPID(legacyDataDir string) int {
	if strings.TrimSpace(legacyDataDir) == "" {
		return 0
	}
	raw, err := os.ReadFile(filepath.Join(legacyDataDir, "mote-ipc.endpoint.json"))
	if err != nil {
		return 0
	}
	var meta struct {
		PID int `json:"pid"`
	}
	if json.Unmarshal(raw, &meta) != nil || meta.PID <= 0 {
		return 0
	}
	return meta.PID
}

func pathExists(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

func matchesSiblingLegacyExeName(imagePath, exeDir, exactName, oldPrefix string) bool {
	if strings.TrimSpace(imagePath) == "" || strings.TrimSpace(exeDir) == "" {
		return false
	}
	imgDir := filepath.Clean(filepath.Dir(imagePath))
	if !strings.EqualFold(imgDir, filepath.Clean(exeDir)) {
		return false
	}
	base := strings.ToLower(filepath.Base(imagePath))
	return base == strings.ToLower(exactName) || strings.HasPrefix(base, strings.ToLower(oldPrefix))
}
