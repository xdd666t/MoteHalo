//go:build !windows

package unlocker

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/core/foundation"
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
		Notice:     "非 Windows 平台暂未启用 NT 句柄扫描",
	}
	if err == nil {
		res.IsDir = info.IsDir()
		res.SizeBytes = info.Size()
	}
	return res, nil
}

func ExecuteUnlockerAction(_ context.Context, _ UnlockerActionRequest) (UnlockerActionResult, error) {
	return UnlockerActionResult{}, fmt.Errorf("仅 Windows 支持句柄解除占用与强制删除")
}

func RunElevatedUnlockerAction(_ context.Context, _ string, _ UnlockerActionRequest) (UnlockerActionResult, error) {
	return UnlockerActionResult{}, fmt.Errorf("仅 Windows 支持按需 UAC 提权执行")
}

func ExecuteElevatedUnlockerJobFile(_ string) error {
	return fmt.Errorf("仅 Windows 支持提权任务文件执行")
}

func RevealPathInExplorer(_ context.Context, rawTarget string) error {
	clean := strings.TrimSpace(rawTarget)
	if clean == "" {
		return fmt.Errorf("目标路径不能为空")
	}
	return foundation.ShowItemInFolder(filepath.Clean(clean))
}
