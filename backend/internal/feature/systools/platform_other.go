//go:build !windows

package systools

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

type ContextMenuStatus struct {
	Supported         bool   `json:"supported"`
	Registered        bool   `json:"registered"`
	PathMatches       bool   `json:"pathMatches"`
	CurrentExePath    string `json:"currentExePath"`
	RegisteredExePath string `json:"registeredExePath"`
	Scope             string `json:"scope"`
	Win11Hint         string `json:"win11Hint"`
}

func GetContextMenuStatus() ContextMenuStatus {
	return ContextMenuStatus{
		Supported: false,
		Scope:     "UNSUPPORTED",
		Win11Hint: "仅 Windows 支持资源管理器右键菜单注册",
	}
}

func SetContextMenuEnabled(_ bool) (ContextMenuStatus, error) {
	return GetContextMenuStatus(), fmt.Errorf("仅 Windows 支持资源管理器右键菜单注册")
}

func readPlatformDualEnv() (userPathRaw, sysPathRaw string, userVars, sysVars []EnvVarItem, supported bool) {
	rawEnv := os.Environ()
	vars := make([]EnvVarItem, 0, len(rawEnv))
	for _, entry := range rawEnv {
		eq := strings.IndexByte(entry, '=')
		if eq <= 0 {
			continue
		}
		k := strings.TrimSpace(entry[:eq])
		v := entry[eq+1:]
		if k == "" || k == "PATH" {
			continue
		}
		vars = append(vars, EnvVarItem{Key: k, Value: v, Scope: "user"})
	}
	sort.Slice(vars, func(i, j int) bool {
		return strings.ToLower(vars[i].Key) < strings.ToLower(vars[j].Key)
	})
	return os.Getenv("PATH"), "", vars, []EnvVarItem{}, false
}

func writePlatformUserPath(_ []string) error {
	return fmt.Errorf("macOS / Linux 请在 ~/.zshrc、~/.bashrc 或 ~/.profile 中更新用户 PATH")
}

func writePlatformUserEnvVar(_, _ string) error {
	return fmt.Errorf("macOS / Linux 请在 Shell 配置文件（~/.zshrc / ~/.bashrc）中编辑环境变量")
}

func deletePlatformUserEnvVar(_ string) error {
	return fmt.Errorf("macOS / Linux 请在 Shell 配置文件（~/.zshrc / ~/.bashrc）中移除环境变量")
}

func listWindowsPortsNative() ([]PortEntry, bool) {
	return nil, false
}
