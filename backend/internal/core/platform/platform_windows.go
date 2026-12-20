//go:build windows

package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"motehalo/backend/internal/core/i18n"
)

func joinHint(base string, elems ...string) string {
	if base == "" {
		return ""
	}
	parts := append([]string{base}, elems...)
	return filepath.Join(parts...)
}

// EngineInstallHints 返回 Windows 下常见本机已装开源工具的标准安装路径提示，便于零下载自动复用。
func EngineInstallHints(engineID string) []string {
	programFiles := os.Getenv("ProgramFiles")
	programFilesX86 := os.Getenv("ProgramFiles(x86)")
	localAppData := os.Getenv("LOCALAPPDATA")
	home := UserHomeDir()

	switch engineID {
	case "ffmpeg":
		return []string{
			joinHint(home, "scoop", "shims", "ffmpeg.exe"),
			joinHint(programFiles, "ffmpeg", "bin", "ffmpeg.exe"),
			`C:\ffmpeg\bin\ffmpeg.exe`,
		}
	case "yt-dlp":
		return []string{
			joinHint(home, "scoop", "shims", "yt-dlp.exe"),
			joinHint(localAppData, "Microsoft", "WinGet", "Links", "yt-dlp.exe"),
		}
	case "typst":
		return []string{
			joinHint(home, "scoop", "shims", "typst.exe"),
			joinHint(home, ".cargo", "bin", "typst.exe"),
			joinHint(localAppData, "Microsoft", "WinGet", "Links", "typst.exe"),
		}
	case "7zz":
		return []string{
			joinHint(programFiles, "7-Zip", "7z.exe"),
			joinHint(programFilesX86, "7-Zip", "7z.exe"),
			joinHint(home, "scoop", "shims", "7z.exe"),
		}
	case "libreoffice":
		return []string{
			joinHint(programFiles, "LibreOffice", "program", "soffice.exe"),
			joinHint(programFilesX86, "LibreOffice", "program", "soffice.exe"),
		}
	case "pandoc":
		return []string{
			joinHint(localAppData, "Pandoc", "pandoc.exe"),
			joinHint(programFiles, "Pandoc", "pandoc.exe"),
			joinHint(home, "scoop", "shims", "pandoc.exe"),
		}
	case "exiftool":
		return []string{
			joinHint(home, "scoop", "shims", "exiftool.exe"),
			`C:\Tools\exiftool.exe`,
		}
	case "czkawka-cli":
		return []string{
			joinHint(home, "scoop", "shims", "czkawka_cli.exe"),
		}
	case "ripgrep":
		return []string{
			joinHint(home, "scoop", "shims", "rg.exe"),
			joinHint(home, ".cargo", "bin", "rg.exe"),
			joinHint(localAppData, "Microsoft", "WinGet", "Links", "rg.exe"),
		}
	default:
		return nil
	}
}

var (
	shell32DLL              = syscall.NewLazyDLL("shell32.dll")
	procSHFileOperationW    = shell32DLL.NewProc("SHFileOperationW")
	user32DLL               = syscall.NewLazyDLL("user32.dll")
	procSendMessageTimeoutW = user32DLL.NewProc("SendMessageTimeoutW")
)

const (
	foDelete          = 0x0003
	fofSilent         = 0x0004
	fofNoConfirmation = 0x0010
	fofAllowUndo      = 0x0040
	fofNoErrorUI      = 0x0400

	hwndBroadcast = 0xFFFF
	wmSettingChg  = 0x001A
	smtoAbortHung = 0x0002
)

type shFileOpStructW struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

// MoveToTrash 使用 Windows 原生 SHFileOperationW (FOF_ALLOWUNDO) 将文件安全移入系统回收站，绝不永久销毁。
func MoveToTrash(paths []string) error {
	cleaned := make([]string, 0, len(paths))
	for _, raw := range paths {
		p := filepath.Clean(strings.TrimSpace(raw))
		if p == "" || p == "." {
			continue
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return fmt.Errorf("%s: %w", i18n.T("core.platform.resolvePathFailed", p), err)
		}
		if _, statErr := os.Stat(abs); statErr != nil {
			if os.IsNotExist(statErr) {
				continue
			}
			return statErr
		}
		cleaned = append(cleaned, abs)
	}
	if len(cleaned) == 0 {
		return nil
	}

	utf16Buf := make([]uint16, 0, len(cleaned)*64)
	for _, p := range cleaned {
		encoded, err := syscall.UTF16FromString(p)
		if err != nil {
			return fmt.Errorf("%s: %w", i18n.T("core.platform.invalidPathChars", p), err)
		}
		utf16Buf = append(utf16Buf, encoded...)
	}
	utf16Buf = append(utf16Buf, 0)

	op := shFileOpStructW{
		wFunc:  foDelete,
		pFrom:  &utf16Buf[0],
		fFlags: fofAllowUndo | fofNoConfirmation | fofNoErrorUI | fofSilent,
	}
	ret, _, _ := procSHFileOperationW.Call(uintptr(unsafe.Pointer(&op)))
	if ret != 0 {
		return fmt.Errorf("%s", i18n.T("core.platform.winMoveToTrashFailed", ret))
	}
	if op.fAnyOperationsAborted != 0 {
		return fmt.Errorf("%s", i18n.T("core.platform.moveToTrashAborted"))
	}
	return nil
}

// BroadcastEnvironmentChange 通知 Windows 桌面外壳与新终端进程环境变量已更新。
func BroadcastEnvironmentChange() {
	envWord, err := syscall.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	var result uintptr
	_, _, _ = procSendMessageTimeoutW.Call(
		hwndBroadcast,
		wmSettingChg,
		0,
		uintptr(unsafe.Pointer(envWord)),
		smtoAbortHung,
		1500,
		uintptr(unsafe.Pointer(&result)),
	)
}
