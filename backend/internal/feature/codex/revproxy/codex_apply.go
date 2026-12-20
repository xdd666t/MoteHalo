package revproxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/codex/proto"
	"motehalo/backend/internal/feature/codex/sessionfix"
)

// WriteCodexProxyFiles 将本地反代端点与密钥原子写入 Codex auth.json、config.toml 及可选 WSL 目录。
// 当提供 boundPL 与 boundCreds 时采用双轨模式：auth.json 保留官方 OAuth 登录态，config.toml 内联本地反代 Bearer Token。
func WriteCodexProxyFiles(
	host spi.HostServices,
	codexHome, wslDir string,
	req ApplyProxyRequest,
) error {
	authPath := filepath.Join(codexHome, "auth.json")
	cfgPath := filepath.Join(codexHome, "config.toml")
	agePath := filepath.Join(codexHome, "secrets", "codex_auth.age")
	proxyPL := proto.Payload{AuthMode: "apikey", PlanType: "PROXY", APIBaseURL: strings.TrimSpace(req.BaseURL)}
	var (
		nextPayload map[string]any
		bearerToken string
		err         error
	)
	providerName := ProviderName
	if req.BoundOAuthPayload != nil && req.BoundOAuthCreds != nil {
		providerName = spi.NonEmptyOr(req.BoundOAuthLabel, ProviderName)
		nextPayload, err = proto.BuildAuthPayload(*req.BoundOAuthPayload, *req.BoundOAuthCreds)
		bearerToken = strings.TrimSpace(req.APIKey)
	} else {
		nextPayload, err = proto.BuildAuthPayload(proxyPL, proto.Credentials{APIKey: req.APIKey})
	}
	if err != nil {
		return err
	}
	var merged map[string]any
	if raw, rErr := proto.ReadPrimaryAuth(host, codexHome); rErr == nil && len(raw) > 0 {
		merged = proto.MergeAuthJSONFromRaw(raw, nextPayload)
	} else {
		merged = proto.MergeAuthJSON(authPath, nextPayload)
	}
	if _, err := proto.WriteCredStoreForSwitch(host, codexHome, authPath, agePath, merged); err != nil {
		return err
	}
	if _, err := proto.SyncConfigTOMLForSwitchWithBearer(cfgPath, proxyPL, providerName, bearerToken); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("codex.writeConfigTomlFailed"), err)
	}
	if req.SyncWSL && strings.TrimSpace(wslDir) != "" {
		wslAuth := filepath.Join(wslDir, "auth.json")
		wslCfg := filepath.Join(wslDir, "config.toml")
		if enc, mErr := json.MarshalIndent(proto.MergeAuthJSON(wslAuth, nextPayload), "", "  "); mErr == nil {
			if err := persistence.AtomicWriteFile(wslAuth, append(enc, '\n'), 0o600); err != nil {
				return err
			}
		}
		if _, err = proto.SyncConfigTOMLForSwitchWithBearer(wslCfg, proxyPL, providerName, bearerToken); err != nil {
			return err
		}
	}
	return nil
}

// SanitizeProxyAPIKeyFromAuth 清理 auth.json 中可能残留的本地反代 sk-motehalo-codex- 密钥，防止请求直连官方时报 401。
func SanitizeProxyAPIKeyFromAuth(host spi.HostServices, codexHome, wslDir string, syncWSL bool) {
	sanitizeOne := func(authPath string, writeCredStore bool) {
		var raw []byte
		var err error
		if writeCredStore {
			raw, err = proto.ReadPrimaryAuth(host, codexHome)
		} else {
			raw, err = os.ReadFile(authPath)
		}
		if err != nil || len(raw) == 0 {
			return
		}
		var doc map[string]any
		if json.Unmarshal(raw, &doc) != nil {
			return
		}
		key, _ := doc["OPENAI_API_KEY"].(string)
		if !strings.HasPrefix(strings.TrimSpace(key), "sk-motehalo-codex-") {
			return
		}
		delete(doc, "OPENAI_API_KEY")
		if mode, _ := doc["auth_mode"].(string); strings.EqualFold(strings.TrimSpace(mode), "apikey") {
			delete(doc, "auth_mode")
		}
		if writeCredStore {
			agePath := filepath.Join(codexHome, "secrets", "codex_auth.age")
			_, _ = proto.WriteCredStoreForSwitch(host, codexHome, authPath, agePath, doc)
		} else if enc, mErr := json.MarshalIndent(doc, "", "  "); mErr == nil {
			_ = persistence.AtomicWriteFile(authPath, append(enc, '\n'), 0o600)
		}
	}
	sanitizeOne(filepath.Join(codexHome, "auth.json"), true)
	if syncWSL && strings.TrimSpace(wslDir) != "" {
		sanitizeOne(filepath.Join(wslDir, "auth.json"), false)
	}
}

// IsLocalConfigPointingToProxy 检查本机 Codex config.toml 是否当前指向本反代端点。
func IsLocalConfigPointingToProxy(mgr *Manager, codexHome string) bool {
	if mgr == nil || !mgr.IsActiveMode() {
		return false
	}
	baseURL, _ := proto.ParseConfigTOML(filepath.Join(codexHome, "config.toml"))
	target := strings.TrimRight(strings.ToLower(strings.TrimSpace(mgr.BaseURL())), "/")
	actual := strings.TrimRight(strings.ToLower(strings.TrimSpace(baseURL)), "/")
	return actual != "" && actual == target
}

// ClearCodexProxyConfig 清理本机 Codex config.toml 中的自定义反代段以恢复官方直连。
func ClearCodexProxyConfig(_ context.Context, codexHome, wslDir string, syncWSL bool) error {
	_, err := proto.SyncConfigTOMLForSwitch(filepath.Join(codexHome, "config.toml"), proto.Payload{AuthMode: "oauth"}, "")
	if syncWSL && strings.TrimSpace(wslDir) != "" {
		_, _ = proto.SyncConfigTOMLForSwitch(filepath.Join(wslDir, "config.toml"), proto.Payload{AuthMode: "oauth"}, "")
	}
	return err
}

// ApplyProxySwitchOrchestration 执行快照留存、客户端停启与反代文件写入闭环。
func ApplyProxySwitchOrchestration(
	ctx context.Context,
	host spi.HostServices,
	codexHome, wslDir string,
	req ApplyProxyRequest,
	captureSnap func(syncWSL bool) string,
	emitPhase func(phase, detail string),
	stopClient func(context.Context) error,
	restartClient func(context.Context) string,
) (ApplyProxyResult, error) {
	var res ApplyProxyResult
	if captureSnap != nil {
		res.SnapshotID = captureSnap(req.SyncWSL)
	}
	if req.AutoRestart && stopClient != nil {
		if emitPhase != nil {
			emitPhase("stop_client", i18n.T("codex.proxyStoppingClient"))
		}
		if err := stopClient(ctx); err != nil {
			return res, fmt.Errorf("%s: %w", i18n.T("codex.proxyStopClientFailed"), err)
		}
	}
	if emitPhase != nil {
		if req.BoundOAuthPayload != nil {
			emitPhase("write_creds", i18n.T("codex.proxyWritingRouteAndOAuth"))
		} else {
			emitPhase("write_creds", i18n.T("codex.proxyWritingConfig"))
		}
	}
	if err := WriteCodexProxyFiles(host, codexHome, wslDir, req); err != nil {
		return res, err
	}
	actual, _ := proto.ParseConfigTOML(filepath.Join(codexHome, "config.toml"))
	if strings.TrimRight(actual, "/") != strings.TrimRight(req.BaseURL, "/") {
		return res, errors.New(i18n.T("codex.proxyVerifyGatewayFailed"))
	}
	alignWarns := syncProxySessionProviders(ctx, host, codexHome, wslDir, req.SyncWSL, proto.MoteHaloCustomProviderID, req.AutoRestart && stopClient != nil, req.IsClientRunning)
	if req.AutoRestart && restartClient != nil {
		if rw := strings.TrimSpace(restartClient(ctx)); rw != "" {
			alignWarns = append(alignWarns, rw)
		}
	}
	res.RestartWarn = strings.Join(alignWarns, "；")
	return res, nil
}

func syncProxySessionProviders(ctx context.Context, host spi.HostServices, codexHome, wslDir string, syncWSL bool, targetProvider string, clientStopped bool, isClientRunning func() bool) []string {
	backupRoot, wsl := "", ""
	if host != nil {
		backupRoot = sessionfix.BackupDir(host.Paths().DataDir)
	}
	if syncWSL {
		wsl = wslDir
	}
	return sessionfix.SyncAfterSwitch(ctx, sessionfix.SyncAfterSwitchParams{
		CodexHome:       codexHome,
		WSLDir:          wsl,
		TargetProvider:  targetProvider,
		BackupRoot:      backupRoot,
		ClientStopped:   clientStopped,
		IsClientRunning: isClientRunning,
	})
}

// RestoreOfficialOrchestration 按「切前原普通号 → 绑定 OAuth 号 → 清理反代段并回滚快照/防残留」三级兜底恢复官方直连。
func RestoreOfficialOrchestration(
	ctx context.Context,
	host spi.HostServices,
	store spi.PlatformStore,
	codexHome, wslDir string,
	req RestoreOfficialRequest,
	switchNormal func(context.Context, spi.StoredAccount, bool) (string, error),
	rollbackSnapshot func(context.Context, string) error,
) (string, error) {
	if store != nil && switchNormal != nil {
		for _, candidateID := range []string{strings.TrimSpace(req.LastNormalAccountID), strings.TrimSpace(req.BoundOAuthAccountID)} {
			if candidateID == "" {
				continue
			}
			if acc, found, err := store.GetAccount(ctx, candidateID); err == nil && found {
				return switchNormal(ctx, acc, req.AutoRestart)
			}
		}
	}
	if strings.TrimSpace(req.PreSwitchSnapshotID) != "" && rollbackSnapshot != nil {
		_ = rollbackSnapshot(ctx, strings.TrimSpace(req.PreSwitchSnapshotID))
	}
	err := ClearCodexProxyConfig(ctx, codexHome, wslDir, req.SyncWSL)
	SanitizeProxyAPIKeyFromAuth(host, codexHome, wslDir, req.SyncWSL)
	alignWarns := syncProxySessionProviders(ctx, host, codexHome, wslDir, req.SyncWSL, proto.DefaultModelProviderID, false, req.IsClientRunning)
	return strings.Join(alignWarns, "；"), err
}
