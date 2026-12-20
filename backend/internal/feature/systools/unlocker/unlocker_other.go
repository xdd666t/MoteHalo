//go:build !windows

package unlocker

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
)

func IsCurrentProcessElevated() bool {
	return os.Geteuid() == 0
}

func ScanFileLocks(_ context.Context, rawTarget string) (UnlockerScanResult, error) {
	clean := filepath.Clean(strings.TrimSpace(rawTarget))
	info, err := os.Stat(clean)
	res := UnlockerScanResult{
		TargetPath: clean,
		Exists:     err == nil,
		IsElevated: IsCurrentProcessElevated(),
		Processes:  []LockingProcessInfo{},
		Notice:     i18n.T("systools.unlocker.nonWinScan"),
	}
	if err == nil {
		res.IsDir = info.IsDir()
		res.SizeBytes = info.Size()
	}
	return res, nil
}

func ExecuteUnlockerAction(_ context.Context, _ UnlockerActionRequest) (UnlockerActionResult, error) {
	return UnlockerActionResult{}, fmt.Errorf("%s", i18n.T("systools.unlocker.winOnlyUnlock"))
}

func RunElevatedUnlockerAction(_ context.Context, _ string, _ UnlockerActionRequest) (UnlockerActionResult, error) {
	return UnlockerActionResult{}, fmt.Errorf("%s", i18n.T("systools.unlocker.winOnlyElevate"))
}

func ExecuteElevatedUnlockerJobFile(_ string) error {
	return fmt.Errorf("%s", i18n.T("systools.unlocker.winOnlyTask"))
}

func RevealPathInExplorer(_ context.Context, rawTarget string) error {
	clean := strings.TrimSpace(rawTarget)
	if clean == "" {
		return fmt.Errorf("%s", i18n.T("systools.unlocker.emptyTarget"))
	}
	return foundation.ShowItemInFolder(filepath.Clean(clean))
}
