//go:build windows

package pkgbuild

import (
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func normalizeWindowsDirPrefix(root string) string {
	cleaned := strings.TrimSpace(root)
	if cleaned == "" {
		return ""
	}
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	cleaned = strings.ReplaceAll(cleaned, "/", `\`)
	cleaned = strings.TrimRight(cleaned, `\`)
	if cleaned == "" {
		return ""
	}
	return cleaned + `\`
}

func pathHasWindowsDirPrefix(exePath, rootPrefix string) bool {
	if rootPrefix == "" || exePath == "" {
		return false
	}
	normExe := strings.ReplaceAll(exePath, "/", `\`)
	if len(normExe) < len(rootPrefix) {
		return false
	}
	return strings.EqualFold(normExe[:len(rootPrefix)], rootPrefix)
}

func queryProcessImagePath(handle windows.Handle) (string, bool) {
	buf := make([]uint16, 512)
	for {
		size := uint32(len(buf))
		err := windows.QueryFullProcessImageName(handle, 0, &buf[0], &size)
		if err == nil {
			return windows.UTF16ToString(buf[:size]), true
		}
		if err == windows.ERROR_INSUFFICIENT_BUFFER && len(buf) < 32768 {
			buf = make([]uint16, len(buf)*2)
			continue
		}
		return "", false
	}
}

// stopMoteHaloProcessesNative 直接通过 Win32 Toolhelp32 API 精准定位并终止目标进程，避免拉起 PowerShell CIM。
func stopMoteHaloProcessesNative(targetRoot string) int {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return -1
	}
	defer windows.CloseHandle(snapshot)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snapshot, &entry); err != nil {
		return 0
	}

	rootPrefix := normalizeWindowsDirPrefix(targetRoot)
	selfPID := uint32(os.Getpid())
	killed := 0

	for {
		if tryTerminateMatchingProcess(&entry, selfPID, rootPrefix) {
			killed++
		}
		if err := windows.Process32Next(snapshot, &entry); err != nil {
			break
		}
	}
	return killed
}

func tryTerminateMatchingProcess(entry *windows.ProcessEntry32, selfPID uint32, rootPrefix string) bool {
	pid := entry.ProcessID
	if pid == 0 || pid == selfPID {
		return false
	}
	if rootPrefix == "" {
		exeName := windows.UTF16ToString(entry.ExeFile[:])
		if !strings.EqualFold(exeName, "MoteHalo.exe") {
			return false
		}
		h, openErr := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
		if openErr != nil {
			return false
		}
		defer windows.CloseHandle(h)
		return windows.TerminateProcess(h, 1) == nil
	}
	const access = windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.PROCESS_TERMINATE
	h, openErr := windows.OpenProcess(access, false, pid)
	if openErr != nil {
		return false
	}
	defer windows.CloseHandle(h)
	fullPath, ok := queryProcessImagePath(h)
	if !ok || !pathHasWindowsDirPrefix(fullPath, rootPrefix) {
		return false
	}
	return windows.TerminateProcess(h, 1) == nil
}
