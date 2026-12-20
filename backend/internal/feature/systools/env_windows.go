//go:build windows

package systools

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"golang.org/x/sys/windows/registry"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/platform"
)

const (
	winUserEnvKeyPath   = `Environment`
	winSystemEnvKeyPath = `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`
)

func readPlatformDualEnv() (userPathRaw, sysPathRaw string, userVars, sysVars []EnvVarItem, supported bool) {
	uPath, uVars, uOK := readWindowsRegistryEnv(registry.CURRENT_USER, winUserEnvKeyPath)
	sPath, sVars, sOK := readWindowsRegistryEnv(registry.LOCAL_MACHINE, winSystemEnvKeyPath)
	return uPath, sPath, uVars, sVars, uOK || sOK
}

func readWindowsRegistryEnv(root registry.Key, subPath string) (pathRaw string, vars []EnvVarItem, ok bool) {
	key, err := registry.OpenKey(root, subPath, registry.QUERY_VALUE)
	if err != nil {
		return "", []EnvVarItem{}, false
	}
	defer key.Close()

	names, err := key.ReadValueNames(0)
	if err != nil {
		return "", []EnvVarItem{}, true
	}

	vars = make([]EnvVarItem, 0, len(names))
	for _, name := range names {
		val, _, valErr := key.GetStringValue(name)
		if valErr != nil {
			continue
		}
		if strings.EqualFold(name, "Path") {
			pathRaw = val
			continue
		}
		vars = append(vars, EnvVarItem{Key: name, Value: val})
	}
	sort.Slice(vars, func(i, j int) bool {
		return strings.ToLower(vars[i].Key) < strings.ToLower(vars[j].Key)
	})
	return pathRaw, vars, true
}

func writePlatformUserPath(entries []string) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, winUserEnvKeyPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("systools.openEnvRegFailed"), err)
	}
	defer key.Close()

	joined := strings.Join(entries, string(os.PathListSeparator))
	if err = key.SetExpandStringValue("Path", joined); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("systools.writeUserPathFailed"), err)
	}
	platform.BroadcastEnvironmentChange()
	return nil
}

func writePlatformUserEnvVar(name, value string) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, winUserEnvKeyPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("systools.openEnvRegFailed"), err)
	}
	defer key.Close()

	if strings.Contains(value, "%") {
		err = key.SetExpandStringValue(name, value)
	} else {
		err = key.SetStringValue(name, value)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("systools.writeUserEnvFailed", name), err)
	}
	platform.BroadcastEnvironmentChange()
	return nil
}

func deletePlatformUserEnvVar(name string) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, winUserEnvKeyPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("systools.openEnvRegFailed"), err)
	}
	defer key.Close()

	if err = key.DeleteValue(name); err != nil && err != registry.ErrNotExist {
		return fmt.Errorf("%s: %w", i18n.T("systools.deleteUserEnvFailed", name), err)
	}
	platform.BroadcastEnvironmentChange()
	return nil
}
