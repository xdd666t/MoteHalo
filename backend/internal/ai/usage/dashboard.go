package usage

import (
	"context"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/spi"
)

// GetSummaries 返回指定平台所有账号的紧凑用量摘要（按每个账号独立配置的时间范围实时聚合，并附带周额校准与断层估算）。
func (e *Engine) GetSummaries(ctx context.Context, platformID string, forceScan bool) (spi.UsageSummariesResponse, error) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	plug, uc, err := e.resolvePlugin(plat)
	if err != nil {
		return spi.UsageSummariesResponse{}, err
	}
	gs := e.repo.GetGlobalSettings(ctx)
	pricingMode := spi.ResolvePlatformPricingMode(gs, plat)
	currency := spi.ResolvePlatformDisplayCurrency(gs, plug.Descriptor())
	rates := e.effectiveRates(uc)
	scan, err := e.scanEvents(ctx, plat, uc, forceScan, false, pricingMode)
	if err != nil {
		return spi.UsageSummariesResponse{}, err
	}
	accs, _ := e.repo.ListAccounts(ctx, plat)
	prefs := e.repo.ListAccountUsagePrefs(ctx, plat)
	keyResolver := resolvePricingKeyFn(plug)
	nowMs := time.Now().UnixMilli()

	buildOne := func(a spi.StoredAccount) spi.AccountUsageSummary {
		return buildAccountUsageSummary(ctx, uc, a, scan, rates, pricingMode, prefs, keyResolver, nowMs)
	}
	summaries := collectAccountSummaries(accs, buildOne)
	repropagateSeededCreditSummaries(accs, summaries, buildOne)
	return spi.UsageSummariesResponse{
		Platform:     plat,
		UpdatedAtMs:  nowMs,
		Currency:     currency,
		FxRate:       e.FX.RateFor(currency),
		PricingMode:  pricingMode,
		Capabilities: uc.UsageCapabilities(),
		Summaries:    summaries,
		SmartRefresh: uc.SmartRefreshTelemetry(),
	}, nil
}

func resolvePricingKeyFn(plug spi.PlatformPlugin) func(spi.UsageEvent) string {
	if mr := spi.ResolveCapabilities(plug).Usage.PricingResolver; mr != nil {
		return mr.ResolvePricingModelKey
	}
	return nil
}

func buildAccountUsageSummary(
	ctx context.Context,
	uc spi.UsageCapable,
	a spi.StoredAccount,
	scan *platformScanCache,
	rates []spi.PricingRate,
	pricingMode string,
	prefs map[string]spi.AccountUsagePref,
	keyResolver func(spi.UsageEvent) string,
	nowMs int64,
) spi.AccountUsageSummary {
	s := uc.BuildAccountUsageSummary(ctx, a, scan.events, rates, pricingMode, nowMs)
	if s.AccountID == "" {
		s.AccountID = a.ID
	}
	if s.AccountKey == "" {
		s.AccountKey = uc.UsageAccountKey(a)
	}
	if s.SyncStatus == "" {
		s.SyncStatus = scan.syncStatus
		s.SyncHint = scan.syncHint
	}
	s.UnattributedCount = scan.unattributedCount
	if s.ObservedCostUsd == 0 && s.CostUsd > 0 && s.EstimatedGapCostUsd == 0 && s.SyncedOtherCostUsd == 0 {
		s.ObservedCostUsd = s.CostUsd
	}
	if s.EstimatedTotalCostUsd == 0 {
		s.EstimatedTotalCostUsd = round2(s.ObservedCostUsd + s.SyncedOtherCostUsd + s.EstimatedGapCostUsd)
	}

	normKey := strings.ToLower(strings.TrimSpace(s.AccountKey))
	preset := "weeklyQuota"
	if pref, ok := prefs[normKey]; ok && strings.TrimSpace(pref.Preset) != "" {
		preset = strings.TrimSpace(pref.Preset)
	}
	s.ActivePreset = preset
	s.ActiveRangeLabel = PresetShortLabel(preset)
	if preset != "weeklyQuota" {
		applyCustomRangeSummary(&s, normKey, preset, scan, rates, pricingMode, keyResolver, nowMs)
	}
	return s
}

func applyCustomRangeSummary(
	s *spi.AccountUsageSummary,
	normKey, preset string,
	scan *platformScanCache,
	rates []spi.PricingRate,
	pricingMode string,
	keyResolver func(spi.UsageEvent) string,
	nowMs int64,
) {
	win := ResolveDateRange(preset, nowMs, scan.oldestByAcc[normKey])
	st := AggregateEventsForAccount(scan.byAccount[normKey], normKey, win.StartMs, win.EndMs, rates, pricingMode, keyResolver)
	s.WindowStatus = "custom_range"
	s.WindowStartMs = win.StartMs
	s.WindowEndMs = win.EndMs
	s.RequestCount = st.RequestCount
	s.SuccessCount = st.SuccessCount
	s.ErrorCount = st.ErrorCount
	s.TotalTokens = st.TotalTokens
	s.InputTokens = st.InputTokens
	s.CacheReadTokens = st.CacheReadTokens
	s.OutputTokens = st.OutputTokens
	s.CacheHitPercent = st.CacheHitPercent
	s.CostUsd = st.CostUsd
	s.ObservedCostUsd = st.CostUsd
	s.SyncedOtherCostUsd = 0
	s.SyncedDeviceCount = 0
	s.EstimatedGapCostUsd = 0
	s.EstimatedTotalCostUsd = st.CostUsd
	s.HasRemoteGap = false
	s.GapRatioPct = 0
	s.CacheSavingsUsd = st.CacheSavingsUsd
}

func collectAccountSummaries(accs []spi.StoredAccount, buildOne func(spi.StoredAccount) spi.AccountUsageSummary) map[string]spi.AccountUsageSummary {
	summaries := make(map[string]spi.AccountUsageSummary, len(accs))
	if len(accs) < 4 {
		for _, a := range accs {
			summaries[a.ID] = buildOne(a)
		}
		return summaries
	}
	outSlice := make([]spi.AccountUsageSummary, len(accs))
	var wg sync.WaitGroup
	wg.Add(len(accs))
	for i, acc := range accs {
		idx, a := i, acc
		go func() {
			defer wg.Done()
			outSlice[idx] = buildOne(a)
		}()
	}
	wg.Wait()
	for i, a := range accs {
		summaries[a.ID] = outSlice[i]
	}
	return summaries
}

func repropagateSeededCreditSummaries(accs []spi.StoredAccount, summaries map[string]spi.AccountUsageSummary, buildOne func(spi.StoredAccount) spi.AccountUsageSummary) {
	hasRate := false
	for _, s := range summaries {
		if s.UsdPer100Credits != nil && *s.UsdPer100Credits > 0 {
			hasRate = true
			break
		}
	}
	if !hasRate {
		return
	}
	for _, a := range accs {
		s := summaries[a.ID]
		if s.CreditsTotal != nil && *s.CreditsTotal > 0 && s.PredictionSource == "prior" {
			summaries[a.ID] = buildOne(a)
		}
	}
}

// GetDashboard 构建单平台用量总览仪表盘（趋势、热力图、模型性能、缓存异常、配额桶与积分流水）。
func (e *Engine) GetDashboard(ctx context.Context, q spi.UsageDashboardQuery) (spi.UsageDashboardResult, error) {
	plat := strings.ToLower(strings.TrimSpace(q.Platform))
	plug, uc, err := e.resolvePlugin(plat)
	if err != nil {
		return spi.UsageDashboardResult{}, err
	}
	gs := e.repo.GetGlobalSettings(ctx)
	pricingMode := spi.ResolvePlatformPricingMode(gs, plat)
	rates := e.effectiveRates(uc)
	prevFP, hadPrev := e.currentScanCacheFP(plat)
	scan, err := e.scanEvents(ctx, plat, uc, q.ForceScan, false, pricingMode)
	if err != nil {
		return spi.UsageDashboardResult{}, err
	}
	if hadPrev && scanEventsFingerprint(scan.events) != prevFP && e.host != nil {
		e.host.BroadcastUsageUpdated(plat)
	}
	accs, _ := e.repo.ListAccounts(ctx, plat)
	activeID := e.repo.GetActiveAccountID(ctx, plat)
	nowMs := time.Now().UnixMilli()

	activeKey, availAccounts, accByKey := indexDashboardAccounts(uc, accs, activeID, scan.availAccounts)
	selectedAcc := spi.NonEmptyOr(strings.ToLower(strings.TrimSpace(q.AccountKey)), "all")
	presetNorm := strings.TrimSpace(q.Preset)
	win := resolveDashboardWindow(ctx, plug, presetNorm, selectedAcc, activeKey, accByKey, nowMs, scan.oldestMs)
	selected := filterDashboardEvents(scan, selectedAcc, win, strings.ToLower(strings.TrimSpace(q.ModelFilter)))

	metrics := ComputeDashboardMetricsWith(selected, win, rates, pricingMode, resolvePricingKeyFn(plug))
	currency := spi.ResolvePlatformDisplayCurrency(gs, plug.Descriptor())
	res := assembleDashboardResult(ctx, e.FX, uc, plat, currency, pricingMode, q, scan, win, activeKey, selectedAcc, availAccounts, len(selected), metrics, nowMs)
	attachDashboardAccountContext(ctx, plug, uc, &res, selectedAcc, activeKey, presetNorm, accByKey, scan.events, selected, rates, pricingMode, nowMs)
	return res, nil
}

func indexDashboardAccounts(
	uc spi.UsageCapable,
	accs []spi.StoredAccount,
	activeID string,
	scanAvail []string,
) (string, []string, map[string]spi.StoredAccount) {
	activeKey := ""
	availSet := make(map[string]struct{})
	accByKey := make(map[string]spi.StoredAccount)
	for _, a := range accs {
		k := strings.ToLower(strings.TrimSpace(uc.UsageAccountKey(a)))
		if k != "" {
			availSet[k] = struct{}{}
			accByKey[k] = a
		}
		if a.ID == activeID {
			activeKey = k
		}
	}
	for _, k := range scanAvail {
		availSet[k] = struct{}{}
	}
	availAccounts := make([]string, 0, len(availSet))
	for k := range availSet {
		availAccounts = append(availAccounts, k)
	}
	sort.Strings(availAccounts)
	return activeKey, availAccounts, accByKey
}

func resolveDashboardWindow(
	ctx context.Context,
	plug spi.PlatformPlugin,
	presetNorm, selectedAcc, activeKey string,
	accByKey map[string]spi.StoredAccount,
	nowMs, oldestMs int64,
) DateWindow {
	win := ResolveDateRange(presetNorm, nowMs, oldestMs)
	if presetNorm != "" && presetNorm != "weeklyQuota" {
		return win
	}
	cycleKey := selectedAcc
	if cycleKey == "all" {
		cycleKey = activeKey
	}
	resolved := false
	if cc := spi.ResolveCapabilities(plug).Usage.Cycle; cc != nil {
		if targetAcc, exists := accByKey[cycleKey]; exists {
			if sMs, eMs, rMs, okCycle := cc.ResolveActiveQuotaCycle(ctx, targetAcc, nowMs); okCycle && sMs > 0 && eMs > sMs {
				win.StartMs, win.EndMs, win.ResetMs, win.Status = sMs, eMs, rMs, "active"
				resolved = true
			}
		}
	}
	if !resolved && win.ResetMs == 0 {
		win.Status = "fallback"
	}
	return win
}

func filterDashboardEvents(scan *platformScanCache, selectedAcc string, win DateWindow, modelFilter string) []spi.UsageEvent {
	sourceEvents := scan.events
	if selectedAcc != "all" {
		if isUnattributedSentinel(selectedAcc) {
			sourceEvents = scan.unattributed
		} else {
			sourceEvents = scan.byAccount[selectedAcc]
		}
	}
	selected := make([]spi.UsageEvent, 0, len(sourceEvents))
	for _, ev := range sourceEvents {
		if ev.TimestampMs < win.StartMs || ev.TimestampMs > win.EndMs {
			continue
		}
		if modelFilter != "" && NormalizeModelID(ev.Model) != modelFilter {
			continue
		}
		selected = append(selected, ev)
	}
	return selected
}

func assembleDashboardResult(
	ctx context.Context,
	fx *FXStore,
	uc spi.UsageCapable,
	plat string,
	currency string,
	pricingMode string,
	q spi.UsageDashboardQuery,
	scan *platformScanCache,
	win DateWindow,
	activeKey, selectedAcc string,
	availAccounts []string,
	totalReqs int,
	metrics DashboardMetrics,
	nowMs int64,
) spi.UsageDashboardResult {
	res := spi.UsageDashboardResult{
		Platform: plat, Capabilities: uc.UsageCapabilities(), UpdatedAtMs: nowMs,
		Preset: spi.NonEmptyOr(q.Preset, "weeklyQuota"), RangeStartMs: win.StartMs,
		RangeEndMs: win.EndMs, RangeResetMs: win.ResetMs, RangeStatus: win.Status,
		ActiveAccountKey: activeKey, SelectedAccount: selectedAcc, AvailableAccounts: availAccounts,
		HasUnattributed: scan.unattributedCount > 0, UnattributedCount: scan.unattributedCount,
		TotalRequests: totalReqs, SuccessCount: metrics.SuccessCount, ErrorCount: metrics.ErrorCount,
		RecordedCount: metrics.RecordedCount, RetryErrorCount: metrics.RetryErrorCount,
		TotalTokens: metrics.TotalTokens, InputTokens: metrics.InputTokens,
		CacheReadTokens: metrics.CacheReadTokens, OutputTokens: metrics.OutputTokens,
		ThinkingTokens: metrics.ThinkingTokens, PricedCount: metrics.PricedCount,
		CacheSavingsUsd: math.Round(metrics.CacheSavingsUsd*10000) / 10000,
		Currency: currency, FxRate: fx.RateFor(currency),
		PricingMode: pricingMode, Series: metrics.Series, Heatmap: metrics.Heatmap,
		Models: metrics.Models, SmartRefresh: uc.SmartRefreshTelemetry(),
		SyncStatus: scan.syncStatus, SyncHint: scan.syncHint, CreditsLedger: uc.CreditsLedger(ctx, selectedAcc),
	}
	if inTotal := metrics.InputTokens + metrics.CacheReadTokens; inTotal > 0 {
		v := math.Round((float64(metrics.CacheReadTokens)/float64(inTotal)*100.0)*10) / 10
		res.CacheHitPercent = &v
	}
	if metrics.PricedCount > 0 {
		c := math.Round(metrics.CostSum*10000) / 10000
		res.CostUsd = &c
		obsCopy := c
		res.ObservedCostUsd = &obsCopy
		avg := math.Round((metrics.CostSum/float64(metrics.PricedCount))*10000) / 10000
		res.AvgCostUsd = &avg
	}
	return res
}

func attachDashboardAccountContext(
	ctx context.Context,
	plug spi.PlatformPlugin,
	uc spi.UsageCapable,
	res *spi.UsageDashboardResult,
	selectedAcc, activeKey, presetNorm string,
	accByKey map[string]spi.StoredAccount,
	events []spi.UsageEvent,
	selectedEvents []spi.UsageEvent,
	rates []spi.PricingRate,
	pricingMode string,
	nowMs int64,
) {
	targetAccKey := selectedAcc
	if targetAccKey == "all" {
		targetAccKey = activeKey
	}
	if targetAcc, ok := accByKey[targetAccKey]; ok {
		sum := uc.BuildAccountUsageSummary(ctx, targetAcc, events, rates, pricingMode, nowMs)
		res.BucketEstimates = sum.Buckets
		res.CreditsUsed = sum.CreditsUsed
		res.CreditsTotal = sum.CreditsTotal
		res.UsdPer100Credits = sum.UsdPer100Credits
		res.CreditRateSource = sum.CreditRateSource
		res.DailyBurnCredits = sum.DailyBurnCredits
		res.EstDaysLeft = sum.EstDaysLeft
		if selectedAcc != "all" && (presetNorm == "" || presetNorm == "weeklyQuota") && (sum.EstimatedGapCostUsd > 0 || sum.SyncedOtherCostUsd > 0) {
			res.SyncedOtherCostUsd = sum.SyncedOtherCostUsd
			res.SyncedDeviceCount = sum.SyncedDeviceCount
			res.EstimatedGapCostUsd = sum.EstimatedGapCostUsd
			res.HasRemoteGap = sum.HasRemoteGap
			obsVal := sum.ObservedCostUsd
			if res.ObservedCostUsd != nil {
				obsVal = *res.ObservedCostUsd
			}
			totVal := round2(obsVal + sum.SyncedOtherCostUsd + sum.EstimatedGapCostUsd)
			res.EstimatedTotalCostUsd = &totVal
		}
	}
	if selectedAcc == "all" && len(accByKey) > 1 {
		aggregateAllAccountCredits(ctx, uc, res, accByKey, events, rates, pricingMode, nowMs)
	}
	attachDashboardRangeCredits(res, presetNorm, selectedEvents)
	if cc := spi.ResolveCapabilities(plug).Usage.Calibration; cc != nil {
		hist := cc.GetWeeklyBudgetHistory(selectedAcc)
		res.WeeklyHistory = hist.Entries
		res.OfficialShifts = hist.OfficialShifts
	}
}

func aggregateAllAccountCredits(
	ctx context.Context,
	uc spi.UsageCapable,
	res *spi.UsageDashboardResult,
	accByKey map[string]spi.StoredAccount,
	events []spi.UsageEvent,
	rates []spi.PricingRate,
	pricingMode string,
	nowMs int64,
) {
	var usedSum, totSum float64
	hasCredits := false
	for _, acc := range accByKey {
		s := uc.BuildAccountUsageSummary(ctx, acc, events, rates, pricingMode, nowMs)
		if s.CreditsTotal != nil && *s.CreditsTotal > 0 {
			hasCredits = true
			totSum += *s.CreditsTotal
			if s.CreditsUsed != nil {
				usedSum += *s.CreditsUsed
			}
		}
		if res.UsdPer100Credits == nil && s.UsdPer100Credits != nil && *s.UsdPer100Credits > 0 {
			v := *s.UsdPer100Credits
			res.UsdPer100Credits = &v
			res.CreditRateSource = s.CreditRateSource
		}
	}
	if hasCredits {
		u, t := round2(usedSum), round2(totSum)
		res.CreditsUsed, res.CreditsTotal = &u, &t
	}
}

func attachDashboardRangeCredits(res *spi.UsageDashboardResult, presetNorm string, selectedEvents []spi.UsageEvent) {
	if presetNorm == "" || presetNorm == "weeklyQuota" {
		return
	}
	var evCr float64
	hasEvCr := false
	for _, ev := range selectedEvents {
		if ev.Credits != nil && *ev.Credits > 0 {
			evCr += *ev.Credits
			hasEvCr = true
		}
	}
	if hasEvCr {
		v := round2(evCr)
		res.RangeCreditsUsed = &v
		return
	}
	var ledgerCr float64
	inRange, hasDelta := 0, false
	for _, e := range res.CreditsLedger {
		if e.TimestampMs >= res.RangeStartMs && e.TimestampMs <= res.RangeEndMs {
			inRange++
			if e.DeltaCredits > 0 {
				ledgerCr += e.DeltaCredits
				hasDelta = true
			}
		}
	}
	if hasDelta || inRange >= 2 {
		v := round2(ledgerCr)
		res.RangeCreditsUsed = &v
	}
}
