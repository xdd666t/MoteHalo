//go:build !windows

package platform

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
)

// EngineInstallHints 返回 macOS / Linux 下常见本机已装开源工具的标准安装路径提示。
func EngineInstallHints(engineID string) []string {
	home := UserHomeDir()
	switch engineID {
	case "ffmpeg":
		return []string{"/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg", "/usr/bin/ffmpeg"}
	case "7zz":
		return []string{"/opt/homebrew/bin/7zz", "/usr/local/bin/7zz", "/usr/bin/7z"}
	case "libreoffice":
		return []string{
			"/Applications/LibreOffice.app/Contents/MacOS/soffice",
			"/usr/bin/soffice",
			"/usr/bin/libreoffice",
		}
	case "pandoc":
		return []string{"/opt/homebrew/bin/pandoc", "/usr/local/bin/pandoc", "/usr/bin/pandoc"}
	case "ghostscript":
		return []string{"/opt/homebrew/bin/gs", "/usr/local/bin/gs", "/usr/bin/gs"}
	case "exiftool":
		return []string{"/opt/homebrew/bin/exiftool", "/usr/local/bin/exiftool", "/usr/bin/exiftool"}
	case "ripgrep":
		return []string{"/opt/homebrew/bin/rg", filepath.Join(home, ".cargo", "bin", "rg"), "/usr/bin/rg"}
	default:
		return nil
	}
}

// MoveToTrash 在 macOS 使用 ~/.Trash，在 Linux 按 FreeDesktop Trash 规范移至 $XDG_DATA_HOME/Trash（含 .trashinfo 元数据）。
func MoveToTrash(paths []string) error {
	home := UserHomeDir()
	if home == "" {
		return fmt.Errorf("%s", i18n.T("core.platform.homeDirNotFoundForTrash"))
	}

	var filesDir, infoDir string
	if runtime.GOOS == "darwin" {
		filesDir = filepath.Join(home, ".Trash")
	} else {
		xdgData := strings.TrimSpace(os.Getenv("XDG_DATA_HOME"))
		if xdgData == "" {
			xdgData = filepath.Join(home, ".local", "share")
		}
		filesDir = filepath.Join(xdgData, "Trash", "files")
		infoDir = filepath.Join(xdgData, "Trash", "info")
	}
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		return err
	}
	if infoDir != "" {
		if err := os.MkdirAll(infoDir, 0o755); err != nil {
			return err
		}
	}

	for _, raw := range paths {
		clean := filepath.Clean(strings.TrimSpace(raw))
		if clean == "" || clean == "." {
			continue
		}
		if absPath, err := filepath.Abs(clean); err == nil {
			clean = absPath
		}
		if _, err := os.Stat(clean); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		baseName := filepath.Base(clean)
		destName := baseName
		dest := filepath.Join(filesDir, destName)
		if _, existsErr := os.Stat(dest); existsErr == nil {
			destName = fmt.Sprintf("%d_%s", time.Now().UnixNano(), baseName)
			dest = filepath.Join(filesDir, destName)
		}
		if err := os.Rename(clean, dest); err != nil {
			return fmt.Errorf("%s: %w", i18n.T("core.platform.moveToTrashFailed", baseName), err)
		}
		if infoDir != "" {
			escapedPath := strings.ReplaceAll(url.PathEscape(clean), "%2F", "/")
			infoBody := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n", escapedPath, time.Now().Format("2006-01-02T15:04:05"))
			_ = os.WriteFile(filepath.Join(infoDir, destName+".trashinfo"), []byte(infoBody), 0o600)
		}
	}
	return nil
}

// BroadcastEnvironmentChange 在非 Windows 平台为空操作。
func BroadcastEnvironmentChange() {}
