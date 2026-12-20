package foundation

import (
	"errors"
	"sync"

	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/core/locales"
)

// FileFilter 定义原生文件选择/保存对话框扩展名过滤条件。
type FileFilter struct {
	Name       string   `json:"name"`
	Extensions []string `json:"extensions"`
}

const (
	StartupStateEnabled         = "enabled"
	StartupStateDisabled        = "disabled"
	StartupStateBlockedBySystem = "blocked_by_system"
	StartupStateStalePath       = "stale_path"
	StartupStateUnsupported     = "unsupported"
)

// StartupStatus 描述本机操作系统开机自启项的实时诊断状态。
type StartupStatus struct {
	State          string `json:"state"`
	Enabled        bool   `json:"enabled"`
	RegisteredPath string `json:"registeredPath,omitempty"`
	CurrentExePath string `json:"currentExePath,omitempty"`
	Detail         string `json:"detail,omitempty"`
}

// NativeDesktopBridge 抽象桌面宿主（如 egoist/mygo）的系统对话框、外壳与开机自启能力。
// core 与 feature 层只依赖该接口，严禁直接导入 GUI 宿主包。
type NativeDesktopBridge interface {
	IsReady() bool
	PickDirectories(title string, defaultDir string, multiple bool) ([]string, error)
	PickFiles(title string, defaultDir string, multiple bool, filters []FileFilter) ([]string, error)
	PickFileOrDirectory(title string, defaultDir string) (string, error)
	SaveFileDialog(title string, defaultPath string, filters []FileFilter) (string, error)
	OpenPath(path string) error
	ShowItemInFolder(path string)
	OpenExternal(rawURL string) error
	WriteClipboardText(text string)
	ReadClipboardText() string
	OpenAtLogin() bool
	SetOpenAtLogin(enabled bool) error
	InspectOpenAtLogin() StartupStatus
}

var (
	bridgeMu     sync.RWMutex
	nativeBridge NativeDesktopBridge
	errNoBridge  = errors.New("core.foundation.bridgeNotReady")
)

func RegisterNativeDesktopBridge(b NativeDesktopBridge) {
	bridgeMu.Lock()
	nativeBridge = b
	bridgeMu.Unlock()
}

func currentBridge() NativeDesktopBridge {
	bridgeMu.RLock()
	b := nativeBridge
	bridgeMu.RUnlock()
	return b
}

func IsDesktopNativeReady() bool {
	b := currentBridge()
	return b != nil && b.IsReady()
}

func PickDirectories(title, defaultDir string, multiple bool) ([]string, error) {
	b := currentBridge()
	if b == nil || !b.IsReady() {
		return nil, errors.New(i18n.T(errNoBridge.Error()))
	}
	return b.PickDirectories(title, defaultDir, multiple)
}

func PickFiles(title, defaultDir string, multiple bool, filters []FileFilter) ([]string, error) {
	b := currentBridge()
	if b == nil || !b.IsReady() {
		return nil, errors.New(i18n.T(errNoBridge.Error()))
	}
	return b.PickFiles(title, defaultDir, multiple, filters)
}

func PickFileOrDirectory(title, defaultDir string) (string, error) {
	b := currentBridge()
	if b == nil || !b.IsReady() {
		return "", errors.New(i18n.T(errNoBridge.Error()))
	}
	return b.PickFileOrDirectory(title, defaultDir)
}

func SaveFileDialog(title, defaultPath string, filters []FileFilter) (string, error) {
	b := currentBridge()
	if b == nil || !b.IsReady() {
		return "", errors.New(i18n.T(errNoBridge.Error()))
	}
	return b.SaveFileDialog(title, defaultPath, filters)
}

func OpenPath(path string) error {
	b := currentBridge()
	if b == nil || !b.IsReady() {
		return errors.New(i18n.T(errNoBridge.Error()))
	}
	return b.OpenPath(path)
}

func ShowItemInFolder(path string) error {
	b := currentBridge()
	if b == nil || !b.IsReady() {
		return errors.New(i18n.T(errNoBridge.Error()))
	}
	b.ShowItemInFolder(path)
	return nil
}

func OpenExternalURL(rawURL string) error {
	b := currentBridge()
	if b == nil || !b.IsReady() {
		return errors.New(i18n.T(errNoBridge.Error()))
	}
	return b.OpenExternal(rawURL)
}

func WriteClipboardText(text string) error {
	b := currentBridge()
	if b == nil || !b.IsReady() {
		return errors.New(i18n.T(errNoBridge.Error()))
	}
	b.WriteClipboardText(text)
	return nil
}

func ReadClipboardText() string {
	b := currentBridge()
	if b == nil || !b.IsReady() {
		return ""
	}
	return b.ReadClipboardText()
}

func OpenAtLogin() bool {
	b := currentBridge()
	if b == nil || !b.IsReady() {
		return false
	}
	return b.OpenAtLogin()
}

func InspectOpenAtLogin() StartupStatus {
	b := currentBridge()
	if b == nil || !b.IsReady() {
		return StartupStatus{
			State:   StartupStateUnsupported,
			Enabled: false,
			Detail:  i18n.T("core.foundation.startupUnsupportedDetail"),
		}
	}
	return b.InspectOpenAtLogin()
}

func SetOpenAtLogin(enabled bool) error {
	b := currentBridge()
	if b == nil || !b.IsReady() {
		return errors.New(i18n.T(errNoBridge.Error()))
	}
	return b.SetOpenAtLogin(enabled)
}
