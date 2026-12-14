package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mote/backend/internal/ai/fingerprint"
	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
	"mote/backend/internal/core/persistence"
)

// --- spi.InstanceCapable 实现 ---

func (p *Plugin) HostDataRoots() []string {
	roots := []string{p.codexHomeDir()}
	if p.svc.Host != nil && p.svc.Host.AppDataDir() != "" {
		roots = append(roots, filepath.Join(p.svc.Host.AppDataDir(), "Codex"))
	}
	return roots
}

func (p *Plugin) HostExtensionsDirs() []string { return nil }

func (p *Plugin) IsInstanceLocalStateReady(profileDir string) bool {
	return hostenv.FileExistsRegular(filepath.Join(profileDir, "auth.json"))
}

func (p *Plugin) PreflightInstance(_ context.Context, inst spi.ManagedInstance, acc *spi.StoredAccount) []spi.InstancePreflightCheck {
	var checks []spi.InstancePreflightCheck
	if acc != nil {
		pl := decodePayload(*acc)
		if err := validateSwitchPreconditions(*acc, pl); err != nil {
			checks = append(checks, spi.InstancePreflightCheck{Key: "codex_auth", Label: "Codex 账号状态", Status: "block", Message: err.Error()})
		}
	}
	return checks
}

func (p *Plugin) PrepareInstanceLaunch(_ context.Context, req spi.InstanceLaunchPrepReq) (spi.InstanceLaunchSpec, error) {
	p.syncSharedAssets(req.Instance.ProfileDir)
	if req.BoundAccount != nil && !req.UnboundBootstrap {
		pl := decodePayload(*req.BoundAccount)
		creds := p.openCredentials(*req.BoundAccount)
		payload, err := buildAuthPayload(pl, creds)
		if err != nil {
			return spi.InstanceLaunchSpec{}, err
		}
		authPath := filepath.Join(req.Instance.ProfileDir, "auth.json")
		merged := mergeAuthJSON(authPath, payload)
		enc, _ := json.MarshalIndent(merged, "", "  ")
		if err = persistence.AtomicWriteFile(authPath, append(enc, '\n'), 0o600); err != nil {
			return spi.InstanceLaunchSpec{}, err
		}
		instLabel := spi.NonEmptyOr(req.BoundAccount.DisplayName, req.BoundAccount.Identity)
		if _, cfgErr := syncConfigTOMLForSwitch(filepath.Join(req.Instance.ProfileDir, "config.toml"), pl, instLabel); cfgErr != nil {
			return spi.InstanceLaunchSpec{}, fmt.Errorf("同步实例 config.toml 失败: %w", cfgErr)
		}
	}

	env := append([]string{"CODEX_HOME=" + req.Instance.ProfileDir}, req.ProxyEnv...)
	if req.Instance.LaunchMode == "cli" {
		return spi.InstanceLaunchSpec{
			UseTerminal: true,
			ExePath:     "codex", Args: req.ExtraArgs,
			WorkDir:            req.Instance.WorkDir,
			ExtraEnv:           env,
			RemoveEnv:          req.ProxyRemoveEnv,
			SkipEditorPrefSync: true,
		}, nil
	}

	target := p.ResolveExecutable(req.CustomPaths)
	if target.ExePath == "" {
		return spi.InstanceLaunchSpec{}, errors.New("未找到 Codex Desktop 可执行文件，请在设置中配置路径或改用 CLI 启动模式")
	}
	appDataDir := filepath.Join(req.Instance.ProfileDir, "codex-app-data")
	if err := os.MkdirAll(appDataDir, 0o700); err != nil {
		return spi.InstanceLaunchSpec{}, fmt.Errorf("创建 Codex Desktop 实例数据目录失败: %w", err)
	}
	// 桌面端用环境变量选择独立数据目录，命令行标记同时供 Mote 定位实例进程。
	env = append(env, "CODEX_ELECTRON_USER_DATA_PATH="+appDataDir)
	args := []string{"--user-data-dir=" + appDataDir}
	args = append(args, req.ProxyFlags...)
	args = append(args, req.ExtraArgs...)
	_ = fingerprint.ApplyInstanceEnvProxyFile(req.Instance.ProfileDir, req.EffectiveProxyURL, req.EffectiveProxy.BypassList, req.EffectiveProxy.Mode)
	return spi.InstanceLaunchSpec{
		ExePath:              target.ExePath,
		Args:                 args,
		WorkDir:              req.Instance.WorkDir,
		ExtraEnv:             env,
		RemoveEnv:            req.ProxyRemoveEnv,
		FingerprintTargetDir: appDataDir,
		SkipEditorPrefSync:   true,
	}, nil
}

func (p *Plugin) ReconcileInstanceWriteback(ctx context.Context, profileDir string, acc spi.StoredAccount) bool {
	pl := decodePayload(acc)
	if pl.AuthMode == "apikey" {
		return false
	}
	raw, err := os.ReadFile(filepath.Join(profileDir, "auth.json"))
	if err != nil || len(raw) == 0 {
		return false
	}
	var af authFile
	if json.Unmarshal(raw, &af) != nil || af.Tokens == nil || strings.TrimSpace(af.Tokens.AccessToken) == "" {
		return false
	}
	creds := p.openCredentials(acc)
	if !rawMatchesAccount(raw, acc, pl, creds) {
		return false
	}
	localAcc := strings.TrimSpace(af.Tokens.AccessToken)
	localRef := strings.TrimSpace(af.Tokens.RefreshToken)
	localID := strings.TrimSpace(af.Tokens.IDToken)
	if !shouldAdoptLocalSnapshot(localAcc, localRef, hostenv.ParseTimestampMs(af.LastRefresh)/1000, creds.AccessToken, creds.RefreshToken, pl.TokenUpdatedAt) {
		return false
	}
	creds.AccessToken = localAcc
	if localRef != "" {
		creds.RefreshToken = localRef
	}
	if localID != "" {
		creds.IDToken = localID
	}
	pl.TokenGeneration++
	pl.TokenUpdatedAt = time.Now().Unix()
	sealed := p.sealCredentials(creds)
	_, err = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
		CredentialsSealed: &sealed, Payload: hostenv.MustMarshalJSON(pl),
	})
	return err == nil
}

func (p *Plugin) syncSharedAssets(profileDir string) {
	defHome := p.codexHomeDir()
	if strings.EqualFold(filepath.Clean(defHome), filepath.Clean(profileDir)) {
		return
	}
	for _, sub := range []string{"skills", "rules"} {
		src := filepath.Join(defHome, sub)
		if st, err := os.Stat(src); err == nil && st.IsDir() {
			_ = hostenv.CopyDirIfMissing(src, filepath.Join(profileDir, sub))
		}
	}
	agentsSrc := filepath.Join(defHome, "AGENTS.md")
	agentsDst := filepath.Join(profileDir, "AGENTS.md")
	if hostenv.FileExistsRegular(agentsSrc) && !hostenv.FileExistsRegular(agentsDst) {
		_ = hostenv.CopyFileSimple(agentsSrc, agentsDst)
	}
}

// --- spi.UsageCapable 实现（增量 rollout JSONL 扫描器 + 5h/7d EWMA 校准）---

func (p *Plugin) UsageCapabilities() spi.UsageCapabilities {
	return spi.UsageCapabilities{
		Platform:            PlatformID,
		Mode:                "token_full",
		SourceKind:          "local",
		SourceLabel:         "本机 ~/.codex/sessions & WSL JSONL",
		HasCacheMetrics:     true,
		HasLatencyMetrics:   false,
		HasErrorEvents:      true,
		HasBucketPrediction: true,
		HasPricingTable:     true,
		HasSmartRefresh:     true,
		CanManualSync:       true,
		DataSourceHint:      "自动解析本机及 WSL 的 Codex rollout-*.jsonl，并按切号时间线精确归因多账号。",
	}
}

func (p *Plugin) PricingRates() []spi.PricingRate {
	return []spi.PricingRate{
		{Model: "gpt-6.3-astra", Input: 8, Cache: 0.40, Output: 40, CacheWrite: 10, CacheWriteTTL: "30m", Source: "openai", VerifiedAt: "2026-12-12"},
		{Model: "gpt-6.2-astra", Input: 8, Cache: 0.40, Output: 40, CacheWrite: 10, CacheWriteTTL: "30m", Source: "openai", VerifiedAt: "2026-12-12"},
		{Model: "gpt-6.2-sol", Input: 2, Cache: 0.10, Output: 10, CacheWrite: 2.50, CacheWriteTTL: "30m", Source: "openai", VerifiedAt: "2026-12-12"},
		{Model: "gpt-6.1-terra", Input: 1, Cache: 0.05, Output: 5, CacheWrite: 1.25, CacheWriteTTL: "30m", Source: "openai", VerifiedAt: "2026-12-12"},
		{Model: "gpt-6-luna", Input: 0.10, Cache: 0.01, Output: 0.50, CacheWrite: 0.125, CacheWriteTTL: "30m", Source: "openai", VerifiedAt: "2026-12-12"},
		{Model: "gpt-6-astra", Input: 10, Cache: 1, Output: 50, CacheWrite: 12.50, CacheWriteTTL: "30m", Source: "openai", VerifiedAt: "2026-12-12"},
		{Model: "gpt-5.3-codex", Input: 2.00, Cache: 0.20, Output: 12.00, Source: "openai", VerifiedAt: "2026-12-01"},
		{Model: "gpt-5.2-codex", Input: 1.75, Cache: 0.175, Output: 14.00, Source: "openai", VerifiedAt: "2026-12-01"},
		{Model: "gpt-5.1-codex", Input: 1.50, Cache: 0.15, Output: 10.00, Source: "openai", VerifiedAt: "2026-12-01"},
		{Model: "gpt-5-codex", Input: 1.25, Cache: 0.125, Output: 10.00, Source: "openai", VerifiedAt: "2026-12-01"},
		{Model: "codex-mini-latest", Input: 1.50, Cache: 0.375, Output: 6.00, Source: "openai", VerifiedAt: "2026-12-01"},
	}
}

func (p *Plugin) UsageAccountKey(acc spi.StoredAccount) string {
	pl := decodePayload(acc)
	return strings.ToLower(strings.TrimSpace(spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(pl.AccountID, acc.ID))))
}

func (p *Plugin) ScanOrFetchEvents(ctx context.Context, req spi.UsageScanReq) (spi.UsageScanResult, error) {
	roots := []string{p.codexHomeDir()}
	if cfg := p.loadSettings(ctx); cfg.SyncWSL && cfg.WSLConfigDir != "" {
		roots = append(roots, cfg.WSLConfigDir)
	}
	if p.scanner == nil {
		p.scanner = newRolloutScanner("")
	}
	events := p.scanner.ScanWithBoundRoots(ctx, roots, p.boundInstanceRoots(ctx), req.ForceReparseAll)
	singleFallback := ""
	if p.svc.Store != nil {
		if accs, err := p.svc.Store.ListAccounts(ctx); err == nil && len(accs) == 1 {
			singleFallback = p.UsageAccountKey(accs[0])
		}
	}
	var manualMap map[string]string
	var lookupTimeline func(int64) string
	if p.svc.Events != nil {
		manualMap = p.svc.Events.ListManualAttributions(PlatformID)
		lookupTimeline = p.svc.Events.LookupUsageTimelineBatch(PlatformID)
	}
	// 在读取扫描缓存后按整次请求计长上下文费，明细、周额校准与本地外推共用同一费用。
	var matcher *usage.RateMatcher
	for i := range events {
		ev := &events[i]
		if ev.CostUsd == nil && ev.InputTokens+ev.CacheReadTokens > 272_000 && strings.HasPrefix(usage.NormalizeModelID(ev.Model), "gpt-6") {
			if matcher == nil {
				matcher = usage.NewRateMatcher(p.PricingRates())
			}
			if rate, ok := matcher.Resolve(*ev, "", req.PricingMode); ok {
				cost := (2*(float64(ev.InputTokens)*rate.Input+float64(ev.CacheReadTokens)*rate.Cache) + 1.5*float64(ev.OutputTokens)*rate.Output) / 1e6
				ev.CostUsd = &cost
			}
		}
		if events[i].AccountEmail == "" {
			if len(manualMap) > 0 {
				if manual := manualMap[events[i].ConversationID]; manual != "" {
					events[i].AccountEmail = manual
				}
			}
			if events[i].AccountEmail == "" && lookupTimeline != nil {
				events[i].AccountEmail = lookupTimeline(events[i].TimestampMs)
			}
			if events[i].AccountEmail == "" && singleFallback != "" {
				events[i].AccountEmail = singleFallback
			}
		}
	}
	return spi.UsageScanResult{Events: events, FoundLocal: len(events) > 0, SyncStatus: "ok"}, nil
}

func (p *Plugin) BuildAccountUsageSummary(_ context.Context, acc spi.StoredAccount, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) spi.AccountUsageSummary {
	key := p.UsageAccountKey(acc)
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	tier := strings.ToUpper(strings.TrimSpace(spi.NonEmptyOr(pl.PlanType, "FREE")))
	if pl.AuthMode == "apikey" {
		winStart := nowMs - 7*24*3600*1000
		st := usage.AggregateEventsForAccount(events, key, winStart, nowMs, rates, pricingMode, nil)
		return spi.AccountUsageSummary{
			AccountID: acc.ID, AccountKey: key, Email: acc.Identity, Tier: "API_KEY",
			WindowStatus: "fallback", WindowStartMs: winStart,
			RequestCount: st.RequestCount, SuccessCount: st.SuccessCount, ErrorCount: st.ErrorCount,
			TotalTokens: st.TotalTokens, InputTokens: st.InputTokens, CacheReadTokens: st.CacheReadTokens, OutputTokens: st.OutputTokens,
			CacheHitPercent: st.CacheHitPercent, CostUsd: st.CostUsd, CacheSavingsUsd: st.CacheSavingsUsd,
			MetricMode: "usd_spent_only", PeriodLabel: "近7天", PredictionSource: "prior", PredictionConfidence: "prior", SyncStatus: "ready",
		}
	}
	winSpan := int64(7 * 24 * 3600 * 1000)
	var resetAt int64
	isFull := false
	if q != nil {
		if q.WeeklyWindowMinutes > 0 {
			winSpan = q.WeeklyWindowMinutes * 60 * 1000
		}
		if q.WeeklyPresent {
			resetAt = q.WeeklyResetAt
			isFull = q.weeklyUsed() == 0 && q.WeeklyPercentage >= 100
		}
	}
	win := usage.ResolveResetWindow(resetAt, winSpan, nowMs, isFull, acc.LastRefreshedAt)
	st := usage.AggregateEventsForAccount(events, key, win.StartMs, nowMs, rates, pricingMode, nil)
	sum := spi.AccountUsageSummary{
		AccountID: acc.ID, AccountKey: key, Email: acc.Identity, Tier: tier,
		WindowStatus: win.Status, WindowStartMs: win.StartMs, WindowResetMs: win.ResetMs,
		RequestCount: st.RequestCount, SuccessCount: st.SuccessCount, ErrorCount: st.ErrorCount,
		TotalTokens: st.TotalTokens, InputTokens: st.InputTokens, CacheReadTokens: st.CacheReadTokens, OutputTokens: st.OutputTokens,
		CacheHitPercent: st.CacheHitPercent, CostUsd: st.CostUsd, ObservedCostUsd: st.CostUsd, EstimatedTotalCostUsd: st.CostUsd,
		CacheSavingsUsd: st.CacheSavingsUsd,
		MetricMode:      "usd_budget", PeriodLabel: "周额", SyncStatus: "ready",
	}

	if q != nil && p.calibrator != nil {
		anchorAt := q.UpdatedAt
		if anchorAt <= 0 || anchorAt > nowMs {
			anchorAt = acc.LastRefreshedAt
		}
		if anchorAt <= 0 || anchorAt > nowMs {
			anchorAt = nowMs
		}
		matchAcc := func(ev spi.UsageEvent) bool { return strings.EqualFold(ev.AccountEmail, key) }
		if q.HourlyPresent {
			winMs := int64(5 * 3600 * 1000)
			if q.HourlyWindowMinutes > 0 {
				winMs = q.HourlyWindowMinutes * 60 * 1000
			}
			cycStart := anchorAt - winMs
			if q.HourlyResetAt > anchorAt {
				cycStart = q.HourlyResetAt - winMs
			}
			cCost, cTok, cReqs, cUnp := usage.SumEventsWindow(events, matchAcc, nil, cycStart, anchorAt, rates, pricingMode)
			histTrunc := usage.HasUnattributedEventsWindow(events, nil, cycStart, anchorAt)
			rPct := codexRemoteAnchorPct(q.HourlyPercentage, q.HourlyRemotePercentage, q.HourlyLive)
			first5h := codexFirstEventInWindow(events, key, cycStart, anchorAt)
			b := p.calibrator.EstimateOnly(p.buildCodexBucketInput(
				q, key, pl.PlanType, pricingMode, "5h", "5h", "5 小时窗口",
				float64(rPct)/100.0, q.HourlyResetAt, winMs, histTrunc, first5h, nil,
			), cCost, cTok, cReqs, cUnp, anchorAt)
			if anchorAt < nowMs {
				nowStart := nowMs - winMs
				if q.HourlyResetAt > nowMs {
					nowStart = q.HourlyResetAt - winMs
				}
				nCost, nTok, nReqs, _ := usage.SumEventsWindow(events, matchAcc, nil, nowStart, nowMs, rates, pricingMode)
				usage.ApplyPostAnchorSpend(&b, nCost, nTok, nReqs, cCost)
			}
			b.Live = q.HourlyLive
			if q.HourlyLive != nil && q.HourlyLive.Projected {
				b.RemainingFraction = float64(hostenv.ClampQuotaInt(q.HourlyPercentage)) / 100.0
				b.RemainingUsd = math.Round(b.PredictedTotalUsd*b.RemainingFraction*100) / 100
			}
			sum.Buckets = append(sum.Buckets, b)
			sum.Predicted5hUsd = b.PredictedTotalUsd
		}
		if q.WeeklyPresent && win.Status != "expired" {
			at, used := p.weeklyReading(q, key, events, anchorAt, nowMs)
			cycStart := at - winSpan
			if q.WeeklyResetAt > at {
				cycStart = q.WeeklyResetAt - winSpan
			}
			cCost, cTok, cReqs, cUnp := usage.SumEventsWindow(events, matchAcc, nil, cycStart, at, rates, pricingMode)
			histTrunc := usage.HasUnattributedEventsWindow(events, nil, cycStart, at)
			extraCPs, firstWk := p.codexWeeklyStreamCheckpoints(q, key, events, cycStart, at, rates, pricingMode)
			b := p.calibrator.EstimateOnly(p.buildCodexBucketInput(
				q, key, pl.PlanType, pricingMode, "7d", "weekly", "7 天窗口",
				1-used/100, q.WeeklyResetAt, winSpan, histTrunc, firstWk, extraCPs,
			), cCost, cTok, cReqs, cUnp, at)
			if q.WeeklyResetAt > nowMs && (st.CostUsd > 0 || st.RequestCount > 0) {
				p.calibrator.RecordLocalCycleSummary(PlatformID, key, "7d", pricingMode, q.WeeklyResetAt, st.CostUsd, st.TotalTokens, st.RequestCount, firstWk, nowMs, nowMs)
			}
			usage.ApplyPostAnchorSpend(&b, st.CostUsd, st.TotalTokens, st.RequestCount, cCost)
			b.Live = q.WeeklyLive
			sum.Buckets = append(sum.Buckets, b)
			sum.PredictedWeeklyUsd = b.PredictedTotalUsd
			sum.RemainingWeeklyUsd = b.RemainingUsd
			sum.PredictionSource = b.Source
			sum.PredictionConfidence = b.Confidence
			sum.TotalCleanDeltaFrac = b.TotalCleanDeltaFrac
			sum.CalibratedCycleCount = b.CalibratedCycleCount
			sum.BudgetScopeLabel = "7 天周额"
			sum.CalibrationNote = usage.FormatBucketCalibrationNote(b)
			if b.Source == "calibrated" && (histTrunc || cUnp > 0) {
				sum.SyncHint = "有未归属或未计价的请求，周额估算可能偏低"
			}
			sum.SyncedOtherCostUsd = b.SyncedOtherCostUsd
			sum.SyncedDeviceCount = b.SyncedDeviceCount
			sum.EstimatedGapCostUsd = b.EstimatedGapCostUsd
			sum.EstimatedTotalCostUsd = b.EstimatedTotalCostUsd
			if sum.EstimatedTotalCostUsd > 0 && b.EstimatedGapCostUsd > 0 {
				sum.GapRatioPct = math.Round((b.EstimatedGapCostUsd/sum.EstimatedTotalCostUsd*100)*10) / 10
			}
			sum.HasRemoteGap = b.HasRemoteGap || b.EstimatedGapCostUsd > 0
		}
	}
	if sum.PredictionSource == "prior" || sum.PredictedWeeklyUsd <= 0 {
		sum.MetricMode, sum.PeriodLabel = "usd_spent_only", "本周消费"
	}
	return sum
}

func (p *Plugin) CreditsLedger(_ context.Context, _ string) []spi.CreditsDeltaEntry { return nil }
