package persistence

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/core/locales"
)

// AtomicWriteFile 执行跨平台原子落盘：
// 同目录创建唯一临时文件 -> 写入 -> Sync -> 显式 Close（Windows 必先关句柄）-> Rename 替换（含 Windows 短暂占用退避重试）。
func AtomicWriteFile(targetPath string, data []byte, perm os.FileMode) error {
	cleanPath := filepath.Clean(targetPath)
	dir := filepath.Dir(cleanPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("core.persistence.createTargetDirFailed", dir), err)
	}

	tmp, err := os.CreateTemp(dir, ".motehalo-atomic-*.tmp")
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("core.persistence.createTempFileFailed", dir), err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if perm != 0 && runtime.GOOS != "windows" {
		if chmodErr := tmp.Chmod(perm); chmodErr != nil {
			_ = tmp.Close()
			return fmt.Errorf("%s: %w", i18n.T("core.persistence.chmodTempFileFailed"), chmodErr)
		}
	}

	if _, writeErr := tmp.Write(data); writeErr != nil {
		_ = tmp.Close()
		return fmt.Errorf("%s: %w", i18n.T("core.persistence.writeTempFileFailed"), writeErr)
	}
	if syncErr := tmp.Sync(); syncErr != nil {
		_ = tmp.Close()
		return fmt.Errorf("%s: %w", i18n.T("core.persistence.syncTempFileFailed"), syncErr)
	}
	if closeErr := tmp.Close(); closeErr != nil {
		return fmt.Errorf("%s: %w", i18n.T("core.persistence.closeTempFileFailed"), closeErr)
	}

	var renameErr error
	attempts := 1
	if runtime.GOOS == "windows" {
		attempts = 5
	}
	for i := 0; i < attempts; i++ {
		renameErr = os.Rename(tmpPath, cleanPath)
		if renameErr == nil {
			cleanup = false
			break
		}
		if i+1 < attempts {
			time.Sleep(time.Duration(15*(i+1)) * time.Millisecond)
		}
	}
	if renameErr != nil {
		return fmt.Errorf("%s: %w", i18n.T("core.persistence.atomicReplaceFailed", cleanPath), renameErr)
	}

	if runtime.GOOS != "windows" {
		if dirFile, openErr := os.Open(dir); openErr == nil {
			_ = dirFile.Sync()
			_ = dirFile.Close()
		}
	}
	return nil
}
