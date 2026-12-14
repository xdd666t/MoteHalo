//go:build windows

package agcli

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

const (
	wmSettingChange = 0x001A
	smtoAbortIfHung = 0x0002
)

var (
	user32DLL           = syscall.NewLazyDLL("user32.dll")
	procSendMsgTimeoutW = user32DLL.NewProc("SendMessageTimeoutW")
)

func prepareExecutableBinaryFile(path string) error {
	if strings.TrimSpace(path) != "" {
		_ = os.Remove(path + ":Zone.Identifier")
	}
	return nil
}

func ensureUserPathContains(dir string) error {
	cleanDir := filepath.Clean(strings.TrimSpace(dir))
	if cleanDir == "" {
		return nil
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	curVal, valType, err := k.GetStringValue("Path")
	if err != nil && err != registry.ErrNotExist {
		return err
	}
	for _, seg := range strings.Split(curVal, ";") {
		if strings.EqualFold(filepath.Clean(strings.TrimSpace(seg)), cleanDir) {
			return nil
		}
	}
	trimmed := strings.TrimRight(curVal, "; \t")
	nextVal := cleanDir
	if trimmed != "" {
		nextVal = trimmed + ";" + cleanDir
	}
	if valType == registry.EXPAND_SZ || strings.Contains(nextVal, "%") {
		err = k.SetExpandStringValue("Path", nextVal)
	} else {
		err = k.SetStringValue("Path", nextVal)
	}
	if err != nil {
		return err
	}
	envPtr, _ := syscall.UTF16PtrFromString("Environment")
	var result uintptr
	_, _, _ = procSendMsgTimeoutW.Call(
		uintptr(0xFFFF), uintptr(wmSettingChange), 0, uintptr(unsafe.Pointer(envPtr)),
		uintptr(smtoAbortIfHung), uintptr(2000), uintptr(unsafe.Pointer(&result)),
	)
	return nil
}
