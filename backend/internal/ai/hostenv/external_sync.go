package hostenv

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

const (
	openCodeAuthFileName     = "auth.json"
	openClawAuthProfilesFile = "auth-profiles.json"
	openClawDefaultAgentID   = "main"
	hermesAuthFileName       = "auth.json"
)

var externalAuthSyncMu sync.Mutex

func expandUserPath(homeDir, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "~" && homeDir != "" {
		return homeDir
	}
	if strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		if homeDir != "" {
			return filepath.Join(homeDir, trimmed[2:])
		}
	}
	return trimmed
}

// ResolveOpenCodeAuthPath 解析 OpenCode CLI 的 auth.json 目标路径。
// 隔离测试模式下严格收敛在 homeDir 下，严禁读取宿主机真实环境变量或目录。
func ResolveOpenCodeAuthPath(homeDir, appDataDir string, isolated bool) string {
	if !isolated {
		if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
			return filepath.Join(expandUserPath(homeDir, xdg), "opencode", openCodeAuthFileName)
		}
	}
	if strings.TrimSpace(homeDir) != "" {
		primary := filepath.Join(homeDir, ".local", "share", "opencode", openCodeAuthFileName)
		if FileExistsRegular(primary) || isolated {
			return primary
		}
		if strings.TrimSpace(appDataDir) != "" {
			legacy := filepath.Join(appDataDir, "opencode", openCodeAuthFileName)
			if FileExistsRegular(legacy) {
				return legacy
			}
		}
		return primary
	}
	if strings.TrimSpace(appDataDir) != "" {
		return filepath.Join(appDataDir, "opencode", openCodeAuthFileName)
	}
	return ""
}

// UpsertOpenCodeAuthEntry 以 merge 语义原子更新 OpenCode auth.json 中单个 providerKey 条目，
// 完整保留其他提供方配置，既有文件格式损坏时 fail-closed 拒绝覆写。
func UpsertOpenCodeAuthEntry(homeDir, appDataDir string, isolated bool, providerKey string, entry map[string]any) (string, error) {
	key := strings.TrimSpace(providerKey)
	if key == "" {
		return "", errors.New(i18n.T("ai.hostenv.openCodeProviderEmpty"))
	}
	if len(entry) == 0 {
		return "", errors.New(i18n.T("ai.hostenv.openCodeCredEmpty"))
	}
	targetPath := ResolveOpenCodeAuthPath(homeDir, appDataDir, isolated)
	if targetPath == "" {
		return "", errors.New(i18n.T("ai.hostenv.openCodePathErr"))
	}

	externalAuthSyncMu.Lock()
	defer externalAuthSyncMu.Unlock()

	root := map[string]any{}
	if raw, err := os.ReadFile(targetPath); err == nil {
		if len(bytes.TrimSpace(raw)) > 0 {
			var parsed any
			if jErr := json.Unmarshal(raw, &parsed); jErr != nil {
				return "", fmt.Errorf("%s", i18n.T("ai.hostenv.openCodeInvalidJSON", i18n.Vars{"err": jErr}))
			}
			obj, ok := parsed.(map[string]any)
			if !ok || obj == nil {
				return "", errors.New(i18n.T("ai.hostenv.openCodeNotObject"))
			}
			root = obj
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%s", i18n.T("ai.hostenv.openCodeReadErr", i18n.Vars{"err": err}))
	}

	root[key] = entry
	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return "", err
	}
	if err := persistence.AtomicWriteFile(targetPath, append(encoded, '\n'), 0o600); err != nil {
		return "", fmt.Errorf("%s", i18n.T("ai.hostenv.openCodeWriteErr", i18n.Vars{"err": err}))
	}
	return targetPath, nil
}

// ResolveOpenClawAuthProfilesPath 解析 OpenClaw（兼容 ClawdBot / MoltBot）auth-profiles.json 目标路径。
func ResolveOpenClawAuthProfilesPath(homeDir string, isolated bool) string {
	if !isolated {
		for _, envKey := range []string{"OPENCLAW_AGENT_DIR", "PI_CODING_AGENT_DIR"} {
			if val := strings.TrimSpace(os.Getenv(envKey)); val != "" {
				return filepath.Join(expandUserPath(homeDir, val), openClawAuthProfilesFile)
			}
		}
		for _, envKey := range []string{"OPENCLAW_STATE_DIR", "CLAWDBOT_STATE_DIR"} {
			if val := strings.TrimSpace(os.Getenv(envKey)); val != "" {
				return filepath.Join(expandUserPath(homeDir, val), "agents", openClawDefaultAgentID, "agent", openClawAuthProfilesFile)
			}
		}
	}
	if strings.TrimSpace(homeDir) == "" {
		return ""
	}
	stateDirs := []string{
		filepath.Join(homeDir, ".openclaw"),
		filepath.Join(homeDir, ".clawdbot"),
		filepath.Join(homeDir, ".moldbot"),
		filepath.Join(homeDir, ".moltbot"),
	}
	if !isolated {
		for _, d := range stateDirs {
			if st, err := os.Stat(d); err == nil && st.IsDir() {
				return filepath.Join(d, "agents", openClawDefaultAgentID, "agent", openClawAuthProfilesFile)
			}
		}
	}
	return filepath.Join(stateDirs[0], "agents", openClawDefaultAgentID, "agent", openClawAuthProfilesFile)
}

// UpsertOpenClawAuthProfile 以 merge 语义原子更新 OpenClaw auth-profiles.json 中单个 profile 条目。
func UpsertOpenClawAuthProfile(homeDir string, isolated bool, profileID string, entry map[string]any) (string, error) {
	pid := strings.TrimSpace(profileID)
	if pid == "" {
		return "", errors.New(i18n.T("ai.hostenv.openClawProfileEmpty"))
	}
	if len(entry) == 0 {
		return "", errors.New(i18n.T("ai.hostenv.openClawCredEmpty"))
	}
	targetPath := ResolveOpenClawAuthProfilesPath(homeDir, isolated)
	if targetPath == "" {
		return "", errors.New(i18n.T("ai.hostenv.openClawPathErr"))
	}

	externalAuthSyncMu.Lock()
	defer externalAuthSyncMu.Unlock()

	root := map[string]any{
		"version":  1,
		"profiles": map[string]any{},
	}
	if raw, err := os.ReadFile(targetPath); err == nil {
		if len(bytes.TrimSpace(raw)) > 0 {
			var parsed any
			if jErr := json.Unmarshal(raw, &parsed); jErr != nil {
				return "", fmt.Errorf("%s", i18n.T("ai.hostenv.openClawInvalidJSON", i18n.Vars{"err": jErr}))
			}
			obj, ok := parsed.(map[string]any)
			if !ok || obj == nil {
				return "", errors.New(i18n.T("ai.hostenv.openClawNotObject"))
			}
			root = obj
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%s", i18n.T("ai.hostenv.openClawReadErr", i18n.Vars{"err": err}))
	}

	if _, ok := root["version"]; !ok {
		root["version"] = 1
	}
	profiles, ok := root["profiles"].(map[string]any)
	if !ok || profiles == nil {
		profiles = map[string]any{}
		root["profiles"] = profiles
	}
	if provider, _, hasColon := strings.Cut(pid, ":"); hasColon && strings.TrimSpace(provider) != "" {
		prefix := provider + ":"
		for k := range profiles {
			if strings.HasPrefix(k, prefix) && k != pid {
				delete(profiles, k)
			}
		}
		orderMap, _ := root["order"].(map[string]any)
		if orderMap == nil {
			orderMap = map[string]any{}
			root["order"] = orderMap
		}
		orderMap[provider] = []string{pid}

		lastGoodMap, _ := root["lastGood"].(map[string]any)
		if lastGoodMap == nil {
			lastGoodMap = map[string]any{}
			root["lastGood"] = lastGoodMap
		}
		lastGoodMap[provider] = pid

		if usageStats, ok := root["usageStats"].(map[string]any); ok && usageStats != nil {
			for k := range usageStats {
				if strings.HasPrefix(k, prefix) {
					delete(usageStats, k)
				}
			}
		}
	}
	profiles[pid] = entry

	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return "", err
	}
	if err := persistence.AtomicWriteFile(targetPath, append(encoded, '\n'), 0o600); err != nil {
		return "", fmt.Errorf("%s", i18n.T("ai.hostenv.openClawWriteErr", i18n.Vars{"err": err}))
	}
	return targetPath, nil
}

// ResolveHermesAuthPath 解析 Hermes auth.json 目标路径（优先 $HERMES_HOME，否则 ~/.hermes/auth.json）。
func ResolveHermesAuthPath(homeDir string, isolated bool) string {
	if !isolated {
		if custom := strings.TrimSpace(os.Getenv("HERMES_HOME")); custom != "" {
			return filepath.Join(expandUserPath(homeDir, custom), hermesAuthFileName)
		}
	}
	if strings.TrimSpace(homeDir) == "" {
		return ""
	}
	return filepath.Join(homeDir, ".hermes", hermesAuthFileName)
}

// UpsertHermesAuthEntry 以 merge 语义原子更新 Hermes auth.json 的 providers 与 credential_pool 条目。
func UpsertHermesAuthEntry(homeDir string, isolated bool, providerKey string, entry map[string]any) (string, error) {
	key := strings.TrimSpace(providerKey)
	if key == "" {
		return "", errors.New(i18n.T("ai.hostenv.hermesProviderEmpty"))
	}
	if len(entry) == 0 {
		return "", errors.New(i18n.T("ai.hostenv.hermesCredEmpty"))
	}
	targetPath := ResolveHermesAuthPath(homeDir, isolated)
	if targetPath == "" {
		return "", errors.New(i18n.T("ai.hostenv.hermesPathErr"))
	}

	externalAuthSyncMu.Lock()
	defer externalAuthSyncMu.Unlock()

	root := map[string]any{}
	if raw, err := os.ReadFile(targetPath); err == nil {
		if len(bytes.TrimSpace(raw)) > 0 {
			var parsed any
			if jErr := json.Unmarshal(raw, &parsed); jErr != nil {
				return "", fmt.Errorf("%s", i18n.T("ai.hostenv.hermesInvalidJSON", i18n.Vars{"err": jErr}))
			}
			obj, ok := parsed.(map[string]any)
			if !ok || obj == nil {
				return "", errors.New(i18n.T("ai.hostenv.hermesNotObject"))
			}
			root = obj
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%s", i18n.T("ai.hostenv.hermesReadErr", i18n.Vars{"err": err}))
	}

	providers, ok := root["providers"].(map[string]any)
	if !ok || providers == nil {
		providers = map[string]any{}
		root["providers"] = providers
	}
	providers[key] = entry

	pool, ok := root["credential_pool"].(map[string]any)
	if !ok || pool == nil {
		pool = map[string]any{}
		root["credential_pool"] = pool
	}
	email, _ := entry["email"].(string)
	nextItems := []any{entry}
	if existingItems, ok := pool[key].([]any); ok {
		for _, item := range existingItems {
			if m, ok := item.(map[string]any); ok {
				if existingEmail, _ := m["email"].(string); email != "" && strings.EqualFold(existingEmail, email) {
					continue
				}
			}
			nextItems = append(nextItems, item)
		}
	}
	pool[key] = nextItems

	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return "", err
	}
	if err := persistence.AtomicWriteFile(targetPath, append(encoded, '\n'), 0o600); err != nil {
		return "", fmt.Errorf("%s", i18n.T("ai.hostenv.hermesWriteErr", i18n.Vars{"err": err}))
	}
	return targetPath, nil
}
