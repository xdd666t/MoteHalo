package revproxy

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/feature/codex/proto"
)

// EstimateCostWithRates 使用 Codex 价目表估算单次反代请求等价美元费用。
func EstimateCostWithRates(rates []spi.PricingRate, model string, inTok, cachedTok, outTok int64) float64 {
	matcher := usage.NewRateMatcher(usage.MergePricingRates(rates, usage.DefaultStandardLLMRates()))
	rate, ok := matcher.Resolve(spi.UsageEvent{Model: model, TimestampMs: time.Now().UnixMilli()}, "", "standard")
	if !ok {
		return 0
	}
	nonCached := inTok - cachedTok
	if nonCached < 0 {
		nonCached = 0
	}
	return (float64(nonCached)*rate.Input + float64(cachedTok)*rate.Cache + float64(outTok)*rate.Output) / 1_000_000.0
}

// WriteCodexProxyFiles 将本地反代端点与密钥原子写入 Codex auth.json、config.toml 及可选 WSL 目录。
func WriteCodexProxyFiles(
	host spi.HostServices,
	codexHome, wslDir, baseURL, apiKey string,
	syncWSL bool,
) error {
	authPath := filepath.Join(codexHome, "auth.json")
	cfgPath := filepath.Join(codexHome, "config.toml")
	agePath := filepath.Join(codexHome, "secrets", "codex_auth.age")
	pl := proto.Payload{AuthMode: "apikey", PlanType: "PROXY", APIBaseURL: strings.TrimSpace(baseURL)}
	nextPayload, err := proto.BuildAuthPayload(pl, proto.Credentials{APIKey: apiKey})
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
	if _, err := proto.SyncConfigTOMLForSwitch(cfgPath, pl, ProviderName); err != nil {
		return fmt.Errorf("写入 Codex config.toml 失败: %w", err)
	}
	if syncWSL && strings.TrimSpace(wslDir) != "" {
		wslAuth := filepath.Join(wslDir, "auth.json")
		wslCfg := filepath.Join(wslDir, "config.toml")
		if enc, mErr := json.MarshalIndent(proto.MergeAuthJSON(wslAuth, nextPayload), "", "  "); mErr == nil {
			_ = persistence.AtomicWriteFile(wslAuth, append(enc, '\n'), 0o600)
		}
		_, _ = proto.SyncConfigTOMLForSwitch(wslCfg, pl, ProviderName)
	}
	return nil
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
	codexHome, wslDir, baseURL, apiKey string,
	autoRestart, syncWSL bool,
	captureSnap func(syncWSL bool),
	stopClient func(context.Context) error,
	restartClient func(context.Context),
) error {
	if captureSnap != nil {
		captureSnap(syncWSL)
	}
	if autoRestart && stopClient != nil {
		if err := stopClient(ctx); err != nil {
			return fmt.Errorf("关闭 Codex 客户端失败: %w", err)
		}
	}
	if err := WriteCodexProxyFiles(host, codexHome, wslDir, baseURL, apiKey, syncWSL); err != nil {
		return err
	}
	if autoRestart && restartClient != nil {
		restartClient(ctx)
	}
	return nil
}

// RestoreOfficialOrchestration 优先切回上次正常单号，否则清理反代配置恢复官方直连。
func RestoreOfficialOrchestration(
	ctx context.Context,
	store spi.PlatformStore,
	codexHome, wslDir, lastNormalAccountID string,
	autoRestart, syncWSL bool,
	switchNormal func(context.Context, spi.StoredAccount, bool) error,
) error {
	if store != nil && strings.TrimSpace(lastNormalAccountID) != "" && switchNormal != nil {
		if acc, found, err := store.GetAccount(ctx, lastNormalAccountID); err == nil && found {
			return switchNormal(ctx, acc, autoRestart)
		}
	}
	return ClearCodexProxyConfig(ctx, codexHome, wslDir, syncWSL)
}
