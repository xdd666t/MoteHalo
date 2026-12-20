//go:build windows

package systools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"

	"motehalo/backend/internal/core/i18n"
)

const (
	contextMenuVerbName = "MoteHaloFileUnlocker"
	contextMenuFileKey  = `Software\Classes\*\shell\` + contextMenuVerbName
	contextMenuDirKey   = `Software\Classes\Directory\shell\` + contextMenuVerbName
)

// ContextMenuStatus 描述资源管理器右键「解除占用 / 强制删除」的零管理员 HKCU 注册状态。
type ContextMenuStatus struct {
	Supported         bool   `json:"supported"`
	Registered        bool   `json:"registered"`
	PathMatches       bool   `json:"pathMatches"`
	CurrentExePath    string `json:"currentExePath"`
	RegisteredExePath string `json:"registeredExePath"`
	Scope             string `json:"scope"` // "HKCU"（无需管理员权限）
	Win11Hint         string `json:"win11Hint"`
}

func resolveCurrentDesktopExePath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if abs, absErr := filepath.Abs(exe); absErr == nil {
		return abs
	}
	return exe
}

// GetContextMenuStatus 检测当前用户 HKCU 右键菜单注册状态与可执行文件路径一致性。
func GetContextMenuStatus() ContextMenuStatus {
	exe := resolveCurrentDesktopExePath()
	return inspectContextMenuAt(registry.CURRENT_USER, contextMenuFileKey, contextMenuDirKey, exe)
}

// SetContextMenuEnabled 一键开启或彻底清理 HKCU 文件/文件夹右键菜单（零管理员权限）。
func SetContextMenuEnabled(enabled bool) (ContextMenuStatus, error) {
	exe := resolveCurrentDesktopExePath()
	if enabled {
		if exe == "" {
			return GetContextMenuStatus(), fmt.Errorf("%s", i18n.T("systools.cannotLocateExe"))
		}
		if err := installContextMenuAt(registry.CURRENT_USER, contextMenuFileKey, contextMenuDirKey, exe); err != nil {
			return GetContextMenuStatus(), err
		}
	} else {
		if err := uninstallContextMenuAt(registry.CURRENT_USER, contextMenuFileKey, contextMenuDirKey); err != nil {
			return GetContextMenuStatus(), err
		}
	}
	return GetContextMenuStatus(), nil
}

func inspectContextMenuAt(root registry.Key, fileSubKey, dirSubKey, currentExe string) ContextMenuStatus {
	st := ContextMenuStatus{
		Supported:      true,
		CurrentExePath: currentExe,
		Scope:          "HKCU",
		Win11Hint:      i18n.T("systools.ctxMenuHint"),
	}
	fileCmd, fileOK := readVerbCommand(root, fileSubKey)
	dirCmd, dirOK := readVerbCommand(root, dirSubKey)
	if !fileOK && !dirOK {
		return st
	}
	st.Registered = fileOK && dirOK
	rawCmd := fileCmd
	if rawCmd == "" {
		rawCmd = dirCmd
	}
	regExe := extractExeFromShellCommand(rawCmd)
	st.RegisteredExePath = regExe
	if st.Registered && currentExe != "" && strings.EqualFold(filepath.Clean(regExe), filepath.Clean(currentExe)) {
		st.PathMatches = true
	}
	return st
}

func installContextMenuAt(root registry.Key, fileSubKey, dirSubKey, exePath string) error {
	cleanExe := filepath.Clean(strings.TrimSpace(exePath))
	if cleanExe == "" {
		return fmt.Errorf("%s", i18n.T("systools.emptyExePath"))
	}
	cmdValue := fmt.Sprintf(`"%s" --unlock "%%1"`, cleanExe)
	iconValue := fmt.Sprintf(`"%s",0`, cleanExe)

	for _, sub := range []string{fileSubKey, dirSubKey} {
		if err := writeShellVerb(root, sub, i18n.T("systools.ctxMenuLabel"), iconValue, cmdValue); err != nil {
			return err
		}
	}
	return nil
}

func uninstallContextMenuAt(root registry.Key, fileSubKey, dirSubKey string) error {
	for _, sub := range []string{fileSubKey, dirSubKey} {
		_ = registry.DeleteKey(root, sub+`\command`)
		if err := registry.DeleteKey(root, sub); err != nil && err != registry.ErrNotExist {
			return fmt.Errorf("%s: %w", i18n.T("systools.cleanRegFailed", sub), err)
		}
	}
	return nil
}

func writeShellVerb(root registry.Key, subKey, label, icon, command string) error {
	key, _, err := registry.CreateKey(root, subKey, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("systools.writeRegFailed", subKey), err)
	}
	defer key.Close()

	if err = key.SetStringValue("", label); err != nil {
		return err
	}
	if err = key.SetStringValue("Icon", icon); err != nil {
		return err
	}

	cmdKey, _, err := registry.CreateKey(root, subKey+`\command`, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("systools.writeRegCmdFailed", subKey), err)
	}
	defer cmdKey.Close()
	return cmdKey.SetStringValue("", command)
}

func readVerbCommand(root registry.Key, subKey string) (string, bool) {
	k, err := registry.OpenKey(root, subKey+`\command`, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer k.Close()
	val, _, err := k.GetStringValue("")
	if err != nil || strings.TrimSpace(val) == "" {
		return "", false
	}
	return val, true
}

func extractExeFromShellCommand(cmd string) string {
	trimmed := strings.TrimSpace(cmd)
	if strings.HasPrefix(trimmed, `"`) {
		if end := strings.Index(trimmed[1:], `"`); end >= 0 {
			return trimmed[1 : 1+end]
		}
	}
	fields := strings.Fields(trimmed)
	if len(fields) > 0 {
		return fields[0]
	}
	return ""
}
