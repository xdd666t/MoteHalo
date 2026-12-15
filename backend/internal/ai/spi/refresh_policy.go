package spi

import (
	"context"
	"encoding/json"
	"strings"
)

const (
	RefreshSourceBackground  = "background"
	RefreshSourceActiveOnly  = "active_only"
	RefreshSourceForeground  = "foreground"
	RefreshSourceSmart       = "smart"
	RefreshSourceManualAll   = "manual_all"
	RefreshSourceManualBatch = "manual_batch"
)

type quotaOnlyRefreshCtxKey struct{}

// WithQuotaOnlyRefresh 标记当前刷新仅用于同步权威配额桶（后台巡检、前台切回、消费驱动、批量/全部刷新等），
// 禁止附带耗时或高风险的附加会话查询（如 ACP session/new 模型探测或额外提示词查询）。
func WithQuotaOnlyRefresh(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, quotaOnlyRefreshCtxKey{}, true)
}

// IsQuotaOnlyRefresh 判断当前刷新是否限定仅拉取基础配额，不执行附加元数据/模型列表探测。
func IsQuotaOnlyRefresh(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(quotaOnlyRefreshCtxKey{}).(bool)
	return v
}

type autoRefreshSourceCtxKey struct{}

// WithAutoRefreshSource 在刷新上下文中标注触发来源（background/active_only/foreground/manual_all 等），
// 供平台 RefreshFilterCapable 实现差异化防风控放行策略（零微内核平台硬编码）。
func WithAutoRefreshSource(ctx context.Context, source string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, autoRefreshSourceCtxKey{}, strings.ToLower(strings.TrimSpace(source)))
}

// AutoRefreshSource 提取当前上下文中的刷新来源标识。
func AutoRefreshSource(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(autoRefreshSourceCtxKey{}).(string)
	return v
}

// IsPlatformAutoRefreshEnabledForDescriptor respects the platform override and preset default.
func IsPlatformAutoRefreshEnabledForDescriptor(cfg QuotaRefreshStrategySettings, desc PlatformDescriptor) bool {
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode == "manual_only" {
		return false
	}
	plat := strings.ToLower(strings.TrimSpace(desc.ID))
	if len(cfg.PlatformAutoRefresh) > 0 {
		if v, ok := cfg.PlatformAutoRefresh[plat]; ok {
			return v
		}
	}
	return mode == "remote_first" || !desc.DefaultAutoRefreshDisabled
}

// ResolvePlatformQuotaStrategy returns one platform's effective strategy and pricing.
func ResolvePlatformQuotaStrategy(gs GlobalAISettings, desc PlatformDescriptor) (QuotaRefreshStrategySettings, string) {
	entry, ok := gs.PlatformStrategies[strings.ToLower(strings.TrimSpace(desc.ID))]
	if !ok {
		entry = legacyPlatformQuotaStrategy(gs, desc)
		if desc.DefaultPollingOffInHybrid && (entry.Strategy.Mode == "hybrid" || entry.Strategy.Mode == "local_first") {
			entry.Strategy = withoutScheduledPolling(entry.Strategy)
		}
	}
	entry = NormalizePlatformQuotaStrategyEntry(desc.ID, entry)
	return entry.Strategy, entry.PricingMode
}

func ResolvePlatformPricingMode(gs GlobalAISettings, platform string) string {
	if entry, ok := gs.PlatformStrategies[strings.ToLower(strings.TrimSpace(platform))]; ok {
		return normalizeStrategyPricing(entry.PricingMode)
	}
	if gs.PlatformStrategiesMigratedV1 {
		return "standard"
	}
	return normalizeStrategyPricing(gs.PricingMode)
}

// NormalizeDefaultCurrency 校验平台默认币种，非法或为空时回退 USD。
func NormalizeDefaultCurrency(raw string) string {
	cur := strings.ToUpper(strings.TrimSpace(raw))
	if _, ok := CurrencyCatalog[cur]; ok {
		return cur
	}
	return "USD"
}

// NormalizeOptionalCurrency 校验可选的按平台自定义币种；空或非法返回空字符串（回落平台默认）。
func NormalizeOptionalCurrency(raw string) string {
	cur := strings.ToUpper(strings.TrimSpace(raw))
	if _, ok := CurrencyCatalog[cur]; ok {
		return cur
	}
	return ""
}

// ResolvePlatformDisplayCurrency 返回单个平台生效的费用显示币种：
// 优先采用该平台显式保存的币种覆写，未配置时按平台描述符自声明的 DefaultCurrency 回落（海外默认 USD / 国产默认 CNY）。
func ResolvePlatformDisplayCurrency(gs GlobalAISettings, desc PlatformDescriptor) string {
	id := strings.ToLower(strings.TrimSpace(desc.ID))
	if entry, ok := gs.PlatformStrategies[id]; ok {
		if cur := NormalizeOptionalCurrency(entry.DisplayCurrency); cur != "" {
			return cur
		}
	}
	return NormalizeDefaultCurrency(desc.DefaultCurrency)
}

func normalizeStrategyPricing(mode string) string {
	if mode == "promo" {
		return mode
	}
	return "standard"
}

func normalizeDefaultStrategyMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "local_first", "hybrid", "remote_first", "manual_only":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return ""
	}
}

func presetQuotaStrategy(mode string, desc PlatformDescriptor) QuotaRefreshStrategySettings {
	strat := DefaultGlobalAISettings().RefreshStrategy
	id := strings.ToLower(strings.TrimSpace(desc.ID))
	switch mode {
	case "local_first":
		strat.Mode = "local_first"
		strat.ForegroundRefreshEnabled = false
		strat.ActiveRefreshMinutes = 0
		strat.AutoRefreshMinutes = 0
		strat.ResetDueAutoVerify = false
		strat.LocalPollSeconds = 10
		if id != "" {
			strat.PlatformLiveProjection = map[string]bool{id: true}
		}
	case "remote_first":
		strat.Mode = "remote_first"
		strat.ActiveRefreshMinutes = 15
		strat.AutoRefreshMinutes = 30
		strat.ForegroundRefreshEnabled = true
	case "manual_only":
		strat.Mode = "manual_only"
		strat.ForegroundRefreshEnabled = false
		strat.ResetDueAutoVerify = false
		strat.LowQuotaPreGuardVerify = false
		if id != "" {
			strat.PlatformLiveProjection = map[string]bool{id: false}
		}
	default:
		strat.Mode = "hybrid"
	}
	if desc.DefaultPollingOffInHybrid && (strat.Mode == "hybrid" || strat.Mode == "local_first") {
		strat = withoutScheduledPolling(strat)
	}
	if id != "" {
		autoOn := strat.Mode != "local_first" && IsPlatformAutoRefreshEnabledForDescriptor(strat, desc)
		strat.PlatformAutoRefresh = map[string]bool{id: autoOn}
	}
	return strat
}

func legacyPlatformQuotaStrategy(gs GlobalAISettings, desc PlatformDescriptor) PlatformQuotaStrategyEntry {
	strat := gs.RefreshStrategy
	profile := gs.QuotaRefreshCustomProfile
	pricing := gs.PricingMode
	defaultMode := normalizeDefaultStrategyMode(desc.DefaultStrategyMode)
	if gs.PlatformStrategiesMigratedV1 || strat.Mode == "" {
		targetMode := defaultMode
		if targetMode == "" {
			targetMode = "hybrid"
		}
		strat = presetQuotaStrategy(targetMode, desc)
		profile = nil
		pricing = "standard"
	} else {
		if strat.Mode == "hybrid" && defaultMode != "" {
			strat = presetQuotaStrategy(defaultMode, desc)
		}
		if desc.DefaultAutoRefreshDisabled && (strat.Mode == "hybrid" || strat.Mode == "local_first") {
			strat.PlatformAutoRefresh = map[string]bool{strings.ToLower(strings.TrimSpace(desc.ID)): false}
		}
	}
	return PlatformQuotaStrategyEntry{Strategy: strat, CustomProfile: profile, PricingMode: pricing}
}

// MigratePlatformQuotaStrategies freezes legacy values for known platforms and applies
// per-platform default modes (e.g., local_first when declared by descriptor) once.
func MigratePlatformQuotaStrategies(gs *GlobalAISettings, catalog []PlatformDescriptor, legacyPolling func(PlatformDescriptor) bool) bool {
	if len(catalog) == 0 {
		return false
	}
	changed := false
	if !gs.PlatformStrategiesMigratedV1 {
		gs.PlatformStrategies = cloneStrategyEntries(gs.PlatformStrategies)
		for _, desc := range catalog {
			id := strings.ToLower(strings.TrimSpace(desc.ID))
			if _, exists := gs.PlatformStrategies[id]; exists || id == "" {
				continue
			}
			entry := legacyPlatformQuotaStrategy(*gs, desc)
			entry.Strategy.PlatformAutoRefresh = map[string]bool{id: IsPlatformAutoRefreshEnabledForDescriptor(entry.Strategy, desc)}
			if desc.LegacyPollingOptInKey != "" && (legacyPolling == nil || !legacyPolling(desc)) {
				entry.Strategy = withoutScheduledPolling(entry.Strategy)
				if entry.CustomProfile != nil {
					custom := withoutScheduledPolling(*entry.CustomProfile)
					entry.CustomProfile = &custom
				}
			}
			gs.PlatformStrategies[id] = NormalizePlatformQuotaStrategyEntry(id, entry)
		}
		gs.PlatformStrategiesMigratedV1 = true
		gs.PlatformDefaultModeMigratedV1 = true
		gs.LocalFirstZeroAutoMigratedV1 = true
		return true
	}
	if !gs.PlatformDefaultModeMigratedV1 {
		gs.PlatformStrategies = cloneStrategyEntries(gs.PlatformStrategies)
		for _, desc := range catalog {
			id := strings.ToLower(strings.TrimSpace(desc.ID))
			defaultMode := normalizeDefaultStrategyMode(desc.DefaultStrategyMode)
			if id == "" || defaultMode == "" {
				continue
			}
			entry, exists := gs.PlatformStrategies[id]
			if !exists {
				gs.PlatformStrategies[id] = NormalizePlatformQuotaStrategyEntry(id, PlatformQuotaStrategyEntry{
					Strategy:    presetQuotaStrategy(defaultMode, desc),
					PricingMode: "standard",
				})
				continue
			}
			if entry.Strategy.Mode == "hybrid" && defaultMode != "hybrid" {
				entry.Strategy = presetQuotaStrategy(defaultMode, desc)
				gs.PlatformStrategies[id] = NormalizePlatformQuotaStrategyEntry(id, entry)
			}
		}
		gs.PlatformDefaultModeMigratedV1 = true
		changed = true
	}
	if !gs.LocalFirstZeroAutoMigratedV1 {
		migrateLocalFirstEntriesZeroAuto(gs, catalog)
		gs.LocalFirstZeroAutoMigratedV1 = true
		changed = true
	}
	return changed
}

func migrateLocalFirstEntriesZeroAuto(gs *GlobalAISettings, catalog []PlatformDescriptor) {
	gs.PlatformStrategies = cloneStrategyEntries(gs.PlatformStrategies)
	for _, desc := range catalog {
		id := strings.ToLower(strings.TrimSpace(desc.ID))
		entry, exists := gs.PlatformStrategies[id]
		if !exists || entry.Strategy.Mode != "local_first" {
			continue
		}
		keepalive := entry.Strategy.TokenKeepaliveEnabled
		debugLog := entry.Strategy.LocalCalcDebugLog
		targetMode := "local_first"
		if !desc.SupportsLive {
			targetMode = "manual_only"
		}
		next := presetQuotaStrategy(targetMode, desc)
		next.TokenKeepaliveEnabled = keepalive
		next.LocalCalcDebugLog = debugLog
		entry.Strategy = next
		entry.PluginSettings = nil
		gs.PlatformStrategies[id] = NormalizePlatformQuotaStrategyEntry(id, entry)
	}
}

func withoutScheduledPolling(strategy QuotaRefreshStrategySettings) QuotaRefreshStrategySettings {
	strategy.ForegroundRefreshEnabled = false
	strategy.ActiveRefreshMinutes = 0
	strategy.AutoRefreshMinutes = 0
	strategy.ResetDueAutoVerify = false
	return strategy
}

func NormalizePlatformQuotaStrategyEntry(platform string, entry PlatformQuotaStrategyEntry) PlatformQuotaStrategyEntry {
	id := strings.ToLower(strings.TrimSpace(platform))
	entry.Strategy = normalizePlatformStrategy(id, entry.Strategy)
	if entry.CustomProfile != nil {
		custom := normalizePlatformStrategy(id, *entry.CustomProfile)
		custom.Mode = "custom"
		entry.CustomProfile = &custom
	}
	entry.PricingMode = normalizeStrategyPricing(entry.PricingMode)
	entry.DisplayCurrency = NormalizeOptionalCurrency(entry.DisplayCurrency)
	entry.PluginSettings = append(json.RawMessage(nil), entry.PluginSettings...)
	entry.CustomPluginSettings = append(json.RawMessage(nil), entry.CustomPluginSettings...)
	return entry
}

func normalizePlatformStrategy(id string, strat QuotaRefreshStrategySettings) QuotaRefreshStrategySettings {
	normalizeRefreshStrategy(&strat)
	for _, target := range []*map[string]bool{&strat.PlatformAutoRefresh, &strat.PlatformLiveProjection} {
		if value, exists := (*target)[id]; exists {
			*target = map[string]bool{id: value}
		} else {
			*target = nil
		}
	}
	return strat
}

func cloneStrategyEntries(entries map[string]PlatformQuotaStrategyEntry) map[string]PlatformQuotaStrategyEntry {
	out := make(map[string]PlatformQuotaStrategyEntry, len(entries))
	for id, entry := range entries {
		id = strings.ToLower(strings.TrimSpace(id))
		if id != "" {
			out[id] = NormalizePlatformQuotaStrategyEntry(id, entry)
		}
	}
	return out
}

func (desc PlatformDescriptor) SanitizeQuotaStrategySettings(raw json.RawMessage) json.RawMessage {
	var values map[string]json.RawMessage
	if len(desc.QuotaStrategySettingKeys) == 0 || json.Unmarshal(raw, &values) != nil {
		return nil
	}
	allowed := make(map[string]json.RawMessage, len(desc.QuotaStrategySettingKeys))
	for _, key := range desc.QuotaStrategySettingKeys {
		if value, exists := values[key]; exists {
			allowed[key] = value
		}
	}
	if len(allowed) == 0 {
		return nil
	}
	clean, _ := json.Marshal(allowed)
	return clean
}

func LegacyQuotaPollingOptedIn(desc PlatformDescriptor, raw json.RawMessage) bool {
	var values map[string]json.RawMessage
	return desc.LegacyPollingOptInKey != "" && json.Unmarshal(raw, &values) == nil &&
		string(values[desc.LegacyPollingOptInKey]) == "true"
}

func boolPtr(v bool) *bool { return &v }

// IsTokenKeepaliveEnabled 判断该平台策略是否启用后台 OAuth 令牌自动保活（默认开启，不受纯手动模式或静默时段约束）。
func IsTokenKeepaliveEnabled(cfg QuotaRefreshStrategySettings) bool {
	if cfg.TokenKeepaliveEnabled == nil {
		return true
	}
	return *cfg.TokenKeepaliveEnabled
}

func IsPlatformAutoRefreshEnabled(cfg QuotaRefreshStrategySettings, platformID string) bool {
	if len(cfg.PlatformAutoRefresh) == 0 {
		return true
	}
	v, ok := cfg.PlatformAutoRefresh[strings.ToLower(strings.TrimSpace(platformID))]
	if !ok {
		return true
	}
	return v
}

func IsPlatformLiveProjectionEnabled(cfg QuotaRefreshStrategySettings, platformID string) bool {
	if len(cfg.PlatformLiveProjection) == 0 {
		return true
	}
	v, ok := cfg.PlatformLiveProjection[strings.ToLower(strings.TrimSpace(platformID))]
	if !ok {
		return true
	}
	return v
}
