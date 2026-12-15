package spi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestProxyURLFormattingAndRedaction(t *testing.T) {
	if got := FormatHostForURL("2001:db8::1"); got != "[2001:db8::1]" {
		t.Fatalf("expected bracketed IPv6, got %q", got)
	}
	if got := FormatHostForURL("[::1]"); got != "[::1]" {
		t.Fatalf("should not double-bracket IPv6, got %q", got)
	}
	if got := FormatHostForURL("proxy.local"); got != "proxy.local" {
		t.Fatalf("unexpected hostname: %q", got)
	}

	if got := FormatRedactedProxyEndpoint("socks5h", "10.0.0.2", 1080, "alice", true); got != "socks5h://alice:***@10.0.0.2:1080" {
		t.Fatalf("unexpected redacted endpoint: %q", got)
	}
	if got := FormatRedactedProxyEndpoint("", "10.0.0.2", 8080, "", true); got != "http://***@10.0.0.2:8080" {
		t.Fatalf("unexpected password-only redacted endpoint: %q", got)
	}
	if got := RedactRawProxyURL("http://bob:topsecret@proxy.example:3128"); got != "http://bob:***@proxy.example:3128" {
		t.Fatalf("unexpected RedactRawProxyURL: %q", got)
	}
	if got := RedactRawProxyURL("http://proxy.example:3128"); got != "http://proxy.example:3128" {
		t.Fatalf("no-auth URL should remain unchanged, got %q", got)
	}

	if p := ParsePortInt("9090", "http"); p != 9090 {
		t.Fatalf("expected 9090, got %d", p)
	}
	if p := ParsePortInt("bad", "https"); p != 443 {
		t.Fatalf("expected https default 443, got %d", p)
	}
	if p := ParsePortInt("", "socks5h"); p != 1080 {
		t.Fatalf("expected socks5h default 1080, got %d", p)
	}
	if p := ParsePortInt("99999", "http"); p != 8080 {
		t.Fatalf("out-of-range port should fallback to 8080, got %d", p)
	}

	// ProxyBindingConfig.PublicCopy strips sealed auth and redacts CustomURL
	cfg := ProxyBindingConfig{
		Mode:             ProxyModeCustom,
		CustomURL:        "http://u:pass123@1.2.3.4:8888",
		CustomAuthSealed: "vault:sealed-blob",
	}
	pub := cfg.PublicCopy()
	if pub.CustomAuthSealed != "" {
		t.Fatalf("PublicCopy must strip CustomAuthSealed")
	}
	if strings.Contains(pub.CustomURL, "pass123") || pub.CustomURL != "http://u:***@1.2.3.4:8888" {
		t.Fatalf("PublicCopy leaked secret or failed redaction: %q", pub.CustomURL)
	}
	if !cfg.WebRTCGuardEnabled() {
		t.Fatalf("nil WebRTCLeakGuard should default to true")
	}
	off := false
	cfg.WebRTCLeakGuard = &off
	if cfg.WebRTCGuardEnabled() {
		t.Fatalf("explicit false WebRTCLeakGuard should return false")
	}

	// ResolvedProxySpec methods
	spec := ResolvedProxySpec{
		Mode:     ProxyModeCustom,
		Scheme:   "socks5h",
		Host:     "127.0.0.1",
		Port:     1080,
		Username: "u",
		Password: "p",
	}
	if !spec.HasAuth() || !spec.NeedsLocalBridge() {
		t.Fatalf("expected socks5h with auth to report HasAuth & NeedsLocalBridge")
	}
	if got := spec.RawURL(); got != "socks5h://u:p@127.0.0.1:1080" {
		t.Fatalf("unexpected RawURL: %q", got)
	}
	if got := spec.RedactedEndpoint(); got != "socks5h://u:***@127.0.0.1:1080" {
		t.Fatalf("unexpected RedactedEndpoint: %q", got)
	}

	plainHTTP := ResolvedProxySpec{Mode: ProxyModeCustom, Scheme: "http", Host: "10.0.0.1", Port: 8080}
	if plainHTTP.HasAuth() || plainHTTP.NeedsLocalBridge() {
		t.Fatalf("plain no-auth HTTP proxy should not need local bridge")
	}
	if got := (ResolvedProxySpec{Mode: ProxyModeDirect}).RedactedEndpoint(); got != "direct" {
		t.Fatalf("expected direct, got %q", got)
	}
	if got := (ResolvedProxySpec{Mode: ProxyModeInherit}).RedactedEndpoint(); got != "inherit" {
		t.Fatalf("expected inherit, got %q", got)
	}

	// StoredProxyProfile.ToView hides PasswordSealed
	view := (StoredProxyProfile{
		ID:              "px_1",
		Name:            "SG",
		Scheme:          "http",
		Host:            "1.2.3.4",
		Port:            8080,
		Username:        "usr",
		PasswordSealed:  "sealed-secret",
		ExpectedCountry: " sg ",
		LastProbe:       &ProxyProbeResult{Reachable: true, ExitIP: "1.2.3.4"},
	}).ToView()
	if !view.HasPassword || view.ExpectedCountry != "SG" || view.DisplayEndpoint != "http://usr:***@1.2.3.4:8080" {
		t.Fatalf("unexpected ToView: %+v", view)
	}
}

func TestGlobalSettingsNormalizationQuietHoursAndTiers(t *testing.T) {
	gs := GlobalAISettings{
		DisplayCurrency: "invalid",
		PricingMode:     "bogus",
		RefreshStrategy: QuotaRefreshStrategySettings{
			Mode:                 "unknown",
			ActiveRefreshMinutes: 5,   // clamps up to 15
			AutoRefreshMinutes:   200, // clamps down to 120
			QuietHoursStart:      "99:99",
			QuietHoursEnd:        "bad",
			LocalPollSeconds:     3,   // clamps up to 10
			BudgetSourceMode:     "?",
			FloorClampPct:        99,  // clamps down to 10
		},
		AutoBackup: AutoBackupSettings{Format: "weird"},
	}
	NormalizeGlobalAISettings(&gs)
	if gs.DisplayCurrency != "USD" || gs.PricingMode != "standard" {
		t.Fatalf("unexpected currency/pricing normalization: %+v", gs)
	}
	if gs.RefreshStrategy.Mode != "hybrid" || gs.RefreshStrategy.ActiveRefreshMinutes != 15 || gs.RefreshStrategy.AutoRefreshMinutes != 120 {
		t.Fatalf("unexpected refresh strategy clamp: %+v", gs.RefreshStrategy)
	}
	if gs.RefreshStrategy.QuietHoursStart != "00:00" || gs.RefreshStrategy.QuietHoursEnd != "07:00" || gs.RefreshStrategy.LocalPollSeconds != 10 || gs.RefreshStrategy.FloorClampPct != 10 {
		t.Fatalf("unexpected quiet/poll/floor normalization: %+v", gs.RefreshStrategy)
	}
	if gs.AutoBackup.IntervalHours != 24 || gs.AutoBackup.Format != "vault" {
		t.Fatalf("unexpected autobackup defaults: %+v", gs.AutoBackup)
	}

	// Quiet hours across midnight (23:00 - 07:00) and daytime (09:00 - 17:00)
	overnight := QuotaRefreshStrategySettings{QuietHoursEnabled: true, QuietHoursStart: "23:00", QuietHoursEnd: "07:00"}
	if !IsTimeInQuietHours(overnight, time.Date(2026, 1, 1, 23, 30, 0, 0, time.UTC)) {
		t.Fatalf("23:30 should be inside overnight quiet hours")
	}
	if !IsTimeInQuietHours(overnight, time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)) {
		t.Fatalf("03:00 should be inside overnight quiet hours")
	}
	if IsTimeInQuietHours(overnight, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("12:00 should be outside overnight quiet hours")
	}
	daytime := QuotaRefreshStrategySettings{QuietHoursEnabled: true, QuietHoursStart: "09:00", QuietHoursEnd: "17:00"}
	if !IsTimeInQuietHours(daytime, time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)) || IsTimeInQuietHours(daytime, time.Date(2026, 1, 1, 17, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected daytime quiet hours boundary")
	}

	// Platform auto-refresh toggle
	rs := QuotaRefreshStrategySettings{PlatformAutoRefresh: map[string]bool{"alpha": false}}
	if IsPlatformAutoRefreshEnabled(rs, "ALPHA") {
		t.Fatalf("disabled platform should return false")
	}
	if !IsPlatformAutoRefreshEnabled(rs, "beta") {
		t.Fatalf("unlisted platform should default true")
	}

	// NormalizeTierKey
	cases := map[string]string{
		"":            "FREE",
		"Ultra Lite":  "ULTRA_LITE",
		"Max 5x":      "ULTRA_LITE",
		"Flagship":    "ULTRA",
		"Team Plan":   "ENTERPRISE",
		"Pro Plus":    "PRO",
		"Trial 14d":   "TRIAL",
		"API Key":     "API_KEY",
		"免费版":        "FREE",
	}
	for in, want := range cases {
		if got := NormalizeTierKey(in); got != want {
			t.Fatalf("NormalizeTierKey(%q) = %q, want %q", in, got, want)
		}
	}

	// StableID determinism, MaskSecret, PortableBundleV2.PlatformAccountCounts
	if StableID("acc", " Alice@Example.COM ") != StableID("acc", "alice@example.com") {
		t.Fatalf("StableID should normalize case and whitespace")
	}
	if got := MaskSecret("short"); got != "****" {
		t.Fatalf("short secret mask = %q", got)
	}
	if got := MaskSecret("sk-1234567890abcdef"); !strings.HasPrefix(got, "sk-123") || !strings.HasSuffix(got, "cdef") {
		t.Fatalf("unexpected MaskSecret: %q", got)
	}
	bundle := PortableBundleV2{Accounts: []PortableAccount{
		{Platform: "alpha"}, {Platform: "ALPHA"}, {Platform: "beta"}, {Platform: "  "},
	}}
	counts := bundle.PlatformAccountCounts()
	if counts["alpha"] != 2 || counts["beta"] != 1 || len(counts) != 2 {
		t.Fatalf("unexpected PlatformAccountCounts: %+v", counts)
	}
}

func TestDefaultGlobalAISettingsAndScheduledPollingResetV1(t *testing.T) {
	def := DefaultGlobalAISettings()
	if def.RefreshStrategy.ActiveRefreshMinutes != 0 || def.RefreshStrategy.AutoRefreshMinutes != 0 {
		t.Fatalf("default scheduled polling intervals must both be 0, got active=%d auto=%d",
			def.RefreshStrategy.ActiveRefreshMinutes, def.RefreshStrategy.AutoRefreshMinutes)
	}
	if !def.ScheduledPollingResetV1 {
		t.Fatalf("DefaultGlobalAISettings must set ScheduledPollingResetV1=true")
	}

	// 旧配置首次迁移：清空 ActiveRefreshMinutes / AutoRefreshMinutes（含 QuotaRefreshCustomProfile）并将 remote_first 降回 hybrid
	legacy := GlobalAISettings{
		RefreshStrategy: QuotaRefreshStrategySettings{
			Mode:                 "remote_first",
			ActiveRefreshMinutes: 15,
			AutoRefreshMinutes:   30,
		},
		QuotaRefreshCustomProfile: &QuotaRefreshStrategySettings{
			Mode:                 "custom",
			ActiveRefreshMinutes: 30,
			AutoRefreshMinutes:   60,
		},
	}
	if !EnforceScheduledPollingResetV1(&legacy) {
		t.Fatalf("expected EnforceScheduledPollingResetV1 to return true for unmigrated settings")
	}
	if !legacy.ScheduledPollingResetV1 || legacy.RefreshStrategy.Mode != "hybrid" ||
		legacy.RefreshStrategy.ActiveRefreshMinutes != 0 || legacy.RefreshStrategy.AutoRefreshMinutes != 0 {
		t.Fatalf("unexpected migrated RefreshStrategy: %+v (flag=%v)", legacy.RefreshStrategy, legacy.ScheduledPollingResetV1)
	}
	if legacy.QuotaRefreshCustomProfile.ActiveRefreshMinutes != 0 || legacy.QuotaRefreshCustomProfile.AutoRefreshMinutes != 0 {
		t.Fatalf("expected QuotaRefreshCustomProfile intervals reset to 0, got %+v", legacy.QuotaRefreshCustomProfile)
	}

	// 已迁移后若用户主动再次开启定时轮询，不得被重复清零
	legacy.RefreshStrategy.Mode = "custom"
	legacy.RefreshStrategy.ActiveRefreshMinutes = 15
	legacy.RefreshStrategy.AutoRefreshMinutes = 60
	if EnforceScheduledPollingResetV1(&legacy) {
		t.Fatalf("expected EnforceScheduledPollingResetV1 to be no-op once ScheduledPollingResetV1=true")
	}
	if legacy.RefreshStrategy.ActiveRefreshMinutes != 15 || legacy.RefreshStrategy.AutoRefreshMinutes != 60 {
		t.Fatalf("expected opt-in intervals preserved after migration, got %+v", legacy.RefreshStrategy)
	}
}

func TestPerPlatformStrategyResolutionMigrationAndResetV1(t *testing.T) {
	alpha := PlatformDescriptor{ID: "alpha", DisplayName: "Alpha"}
	beta := PlatformDescriptor{ID: "beta", DisplayName: "Beta", DefaultAutoRefreshDisabled: true}
	gamma := PlatformDescriptor{
		ID:                        "gamma",
		DisplayName:               "Gamma",
		SupportsLive:              true,
		DefaultPollingOffInHybrid: true,
		DefaultStrategyMode:       "local_first",
		LegacyPollingOptInKey:     "legacyOptIn",
		QuotaStrategySettingKeys:  []string{"smartRefresh"},
	}

	// 1. Default isolation: gamma defaults to local_first (10s poll, auto-refresh & polling/resetDue off) while alpha & beta default to hybrid
	fresh := DefaultGlobalAISettings()
	alphaStrat, alphaPricing := ResolvePlatformQuotaStrategy(fresh, alpha)
	betaStrat, _ := ResolvePlatformQuotaStrategy(fresh, beta)
	gammaStrat, _ := ResolvePlatformQuotaStrategy(fresh, gamma)
	if alphaStrat.Mode != "hybrid" || !alphaStrat.ForegroundRefreshEnabled || !IsPlatformAutoRefreshEnabledForDescriptor(alphaStrat, alpha) || alphaPricing != "standard" {
		t.Fatalf("unexpected alpha defaults: %+v pricing=%s", alphaStrat, alphaPricing)
	}
	if betaStrat.Mode != "hybrid" || IsPlatformAutoRefreshEnabledForDescriptor(betaStrat, beta) {
		t.Fatalf("beta DefaultAutoRefreshDisabled should start disabled in hybrid: %+v", betaStrat)
	}
	if gammaStrat.Mode != "local_first" || gammaStrat.LocalPollSeconds != 10 || IsPlatformAutoRefreshEnabledForDescriptor(gammaStrat, gamma) || gammaStrat.ForegroundRefreshEnabled || gammaStrat.ActiveRefreshMinutes != 0 || gammaStrat.AutoRefreshMinutes != 0 || gammaStrat.ResetDueAutoVerify {
		t.Fatalf("gamma DefaultStrategyMode=local_first should start in local_first with zero auto-refresh and polling/resetDue off: %+v", gammaStrat)
	}

	// 2. Modifying alpha entry must never affect beta or gamma
	fresh.PlatformStrategies = map[string]PlatformQuotaStrategyEntry{
		"alpha": {
			Strategy: QuotaRefreshStrategySettings{
				Mode:                     "custom",
				ActiveRefreshMinutes:     15,
				ForegroundRefreshEnabled: false,
				LocalCalcDebugLog:        true,
			},
			PricingMode: "promo",
		},
	}
	fresh.PlatformStrategiesMigratedV1 = true
	aStrat, aPrice := ResolvePlatformQuotaStrategy(fresh, alpha)
	bStrat, bPrice := ResolvePlatformQuotaStrategy(fresh, beta)
	if aStrat.Mode != "custom" || aStrat.ActiveRefreshMinutes != 15 || !aStrat.LocalCalcDebugLog || aPrice != "promo" {
		t.Fatalf("alpha override failed: %+v price=%s", aStrat, aPrice)
	}
	if bStrat.Mode != "hybrid" || bStrat.ActiveRefreshMinutes != 0 || bStrat.LocalCalcDebugLog || bPrice != "standard" {
		t.Fatalf("beta leaked from alpha: %+v price=%s", bStrat, bPrice)
	}

	// 2b. Already-v1-migrated settings with unmodified hybrid on gamma upgrade once to local_first,
	//     and preserve manual hybrid choice afterward
	alreadyV1 := GlobalAISettings{
		PlatformStrategiesMigratedV1: true,
		PlatformStrategies: map[string]PlatformQuotaStrategyEntry{
			"alpha": {Strategy: QuotaRefreshStrategySettings{Mode: "hybrid"}, PricingMode: "standard"},
			"gamma": {Strategy: QuotaRefreshStrategySettings{Mode: "hybrid"}, PricingMode: "standard"},
		},
	}
	if !MigratePlatformQuotaStrategies(&alreadyV1, []PlatformDescriptor{alpha, gamma}, nil) {
		t.Fatalf("expected one-time default mode migration on already-v1 settings")
	}
	if !alreadyV1.PlatformDefaultModeMigratedV1 || alreadyV1.PlatformStrategies["gamma"].Strategy.Mode != "local_first" || alreadyV1.PlatformStrategies["alpha"].Strategy.Mode != "hybrid" {
		t.Fatalf("expected gamma->local_first and alpha->hybrid, got %+v", alreadyV1.PlatformStrategies)
	}
	alreadyV1.PlatformStrategies["gamma"] = PlatformQuotaStrategyEntry{
		Strategy:    QuotaRefreshStrategySettings{Mode: "hybrid"},
		PricingMode: "standard",
	}
	if MigratePlatformQuotaStrategies(&alreadyV1, []PlatformDescriptor{alpha, gamma}, nil) {
		t.Fatalf("did not expect default mode migration to re-run after PlatformDefaultModeMigratedV1")
	}
	if alreadyV1.PlatformStrategies["gamma"].Strategy.Mode != "hybrid" {
		t.Fatalf("expected user-chosen hybrid to stay hybrid after migration flag set")
	}

	// 2c. One-time LocalFirstZeroAutoMigratedV1 zeroes auto-refresh & stale pluginSettings on live local_first
	//     and converts non-live local_first entries to manual_only while preserving keepalive/debugLog.
	localMig := GlobalAISettings{
		PlatformStrategiesMigratedV1:  true,
		PlatformDefaultModeMigratedV1: true,
		PlatformStrategies: map[string]PlatformQuotaStrategyEntry{
			"alpha": {
				Strategy: QuotaRefreshStrategySettings{
					Mode:                "local_first",
					PlatformAutoRefresh: map[string]bool{"alpha": true},
					LocalCalcDebugLog:   true,
				},
				PricingMode: "standard",
			},
			"gamma": {
				Strategy: QuotaRefreshStrategySettings{
					Mode:                "local_first",
					PlatformAutoRefresh: map[string]bool{"gamma": true},
					ResetDueAutoVerify:  true,
					LocalCalcDebugLog:   true,
				},
				PricingMode:    "standard",
				PluginSettings: json.RawMessage(`{"smartRefresh":{"enabled":true}}`),
			},
		},
	}
	if !MigratePlatformQuotaStrategies(&localMig, []PlatformDescriptor{alpha, gamma}, nil) {
		t.Fatalf("expected LocalFirstZeroAutoMigratedV1 migration to report changed")
	}
	if !localMig.LocalFirstZeroAutoMigratedV1 {
		t.Fatalf("expected LocalFirstZeroAutoMigratedV1 flag set")
	}
	if got := localMig.PlatformStrategies["alpha"].Strategy; got.Mode != "manual_only" || IsPlatformAutoRefreshEnabledForDescriptor(got, alpha) || !got.LocalCalcDebugLog {
		t.Fatalf("expected non-live alpha local_first migrated to manual_only keeping debugLog, got %+v", got)
	}
	if got := localMig.PlatformStrategies["gamma"]; got.Strategy.Mode != "local_first" || IsPlatformAutoRefreshEnabledForDescriptor(got.Strategy, gamma) || got.Strategy.ResetDueAutoVerify || !got.Strategy.LocalCalcDebugLog || len(got.PluginSettings) != 0 {
		t.Fatalf("expected live gamma local_first zero-auto with stale pluginSettings cleared, got %+v", got)
	}
	if MigratePlatformQuotaStrategies(&localMig, []PlatformDescriptor{alpha, gamma}, nil) {
		t.Fatalf("expected LocalFirstZeroAutoMigratedV1 to be idempotent")
	}

	// 3. One-time migration preserves customized legacy global values & respects LegacyPollingOptInKey
	legacy := GlobalAISettings{
		PricingMode:             "promo",
		ScheduledPollingResetV1: true,
		RefreshStrategy: QuotaRefreshStrategySettings{
			Mode:                     "custom",
			ForegroundRefreshEnabled: true,
			QuietHoursEnabled:        true,
			QuietHoursStart:          "01:00",
			QuietHoursEnd:            "06:00",
			ResetDueAutoVerify:       true,
			LocalPollSeconds:         30,
		},
	}
	if !MigratePlatformQuotaStrategies(&legacy, []PlatformDescriptor{alpha, gamma}, func(d PlatformDescriptor) bool {
		return d.ID == "gamma" // opt-in enabled for gamma
	}) {
		t.Fatalf("expected MigratePlatformQuotaStrategies to report changed")
	}
	if !legacy.PlatformStrategiesMigratedV1 || legacy.PlatformStrategies["alpha"].PricingMode != "promo" || !legacy.PlatformStrategies["gamma"].Strategy.ForegroundRefreshEnabled {
		t.Fatalf("unexpected migrated entries: %+v", legacy.PlatformStrategies)
	}
	if sanitized := gamma.SanitizeQuotaStrategySettings(json.RawMessage(`{"smartRefresh":{"enabled":true},"other":1}`)); string(sanitized) != `{"smartRefresh":{"enabled":true}}` {
		t.Fatalf("unexpected sanitized plugin settings: %s", string(sanitized))
	}

	// 4. EnforceScheduledPollingResetV1 also clears PlatformStrategies when ScheduledPollingResetV1=false
	unmigrated := GlobalAISettings{
		PlatformStrategies: map[string]PlatformQuotaStrategyEntry{
			"alpha": {
				Strategy: QuotaRefreshStrategySettings{Mode: "remote_first", ActiveRefreshMinutes: 15, AutoRefreshMinutes: 30},
			},
		},
	}
	if !EnforceScheduledPollingResetV1(&unmigrated) {
		t.Fatalf("expected EnforceScheduledPollingResetV1 true")
	}
	if got := unmigrated.PlatformStrategies["alpha"].Strategy; got.Mode != "hybrid" || got.ActiveRefreshMinutes != 0 || got.AutoRefreshMinutes != 0 {
		t.Fatalf("expected PlatformStrategies polling reset in V1 migration, got %+v", got)
	}
}

func TestResolvePlatformDisplayCurrencyIsolation(t *testing.T) {
	overseas := PlatformDescriptor{ID: "overseas", DisplayName: "Overseas"}
	domestic := PlatformDescriptor{ID: "domestic", DisplayName: "Domestic", DefaultCurrency: "CNY"}

	// 旧顶层全局 DisplayCurrency 不应污染新按平台默认规则：海外默认 USD，国内默认 CNY
	legacyGlobal := DefaultGlobalAISettings()
	legacyGlobal.DisplayCurrency = "CNY"
	if got := ResolvePlatformDisplayCurrency(legacyGlobal, overseas); got != "USD" {
		t.Fatalf("expected overseas default USD ignoring legacy global CNY, got %q", got)
	}
	if got := ResolvePlatformDisplayCurrency(legacyGlobal, domestic); got != "CNY" {
		t.Fatalf("expected domestic default CNY, got %q", got)
	}

	// 单平台切换币种互不串味
	legacyGlobal.PlatformStrategies = map[string]PlatformQuotaStrategyEntry{
		"overseas": {DisplayCurrency: "CNY", PricingMode: "standard"},
	}
	if got := ResolvePlatformDisplayCurrency(legacyGlobal, overseas); got != "CNY" {
		t.Fatalf("expected overseas override CNY, got %q", got)
	}
	if got := ResolvePlatformDisplayCurrency(legacyGlobal, domestic); got != "CNY" {
		t.Fatalf("expected domestic default CNY intact, got %q", got)
	}
	legacyGlobal.PlatformStrategies["domestic"] = PlatformQuotaStrategyEntry{DisplayCurrency: "USD", PricingMode: "standard"}
	if got := ResolvePlatformDisplayCurrency(legacyGlobal, domestic); got != "USD" {
		t.Fatalf("expected domestic override USD, got %q", got)
	}
	if got := ResolvePlatformDisplayCurrency(legacyGlobal, overseas); got != "CNY" {
		t.Fatalf("expected overseas override CNY intact, got %q", got)
	}
}
