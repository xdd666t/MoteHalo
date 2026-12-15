//go:build !windows

package filedialog

import "errors"

// PickFileOrDirectory 在非 Windows 平台由上层桥接回退至 mygo 原生对话框。
func PickFileOrDirectory(_ uintptr, _, _ string) (string, error) {
	return "", errors.New("native unified file-or-folder picker is windows-only")
}
