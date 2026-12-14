package usage

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/store"
)

const (
	scanCacheTTL   = 15 * time.Second
	scanCacheStale = 5 * time.Minute
)

// HostPort 隔离用量引擎与外层微内核运行时（完全零平台硬编码）。
type HostPort interface {
	Plugin(platformID string) (spi.PlatformPlugin, bool)
	AllPlugins() []spi.PlatformPlugin
	BroadcastUsageUpdated(platformID string)
	BroadcastUsagePrefsUpdated(pref spi.AccountUsagePref)
	BroadcastProgress(ev spi.ProgressEvent)
}

type platformScanCache struct {
	updatedAt         time.Time
	events            []spi.UsageEvent
	syncStatus        string
	syncHint          string
	byAccount         map[string][]spi.UsageEvent
	unattributed      []spi.UsageEvent
	oldestByAcc       map[string]int64
	oldestMs          int64
	unattributedCount int
	availAccounts     []string
	availModels       []string

	anomalyOnce sync.Once
	anomalies   map[string]spi.CacheAnomaly
}

func buildPlatformScanCache(events []spi.UsageEvent, syncStatus, syncHint string) *platformScanCache {
	desc := EnsureSortedDESC(events)
	c := &platformScanCache{
		updatedAt:   time.Now(),
		events:      desc,
		syncStatus:  syncStatus,
		syncHint:    syncHint,
		byAccount:   make(map[string][]spi.UsageEvent, 8),
		oldestByAcc: make(map[string]int64, 8),
	}
	accSet := make(map[string]struct{}, 8)
	modelSet := make(map[string]struct{}, 16)
	for _, ev := range desc {
		if ev.TimestampMs > 0 && (c.oldestMs == 0 || ev.TimestampMs < c.oldestMs) {
			c.oldestMs = ev.TimestampMs
		}
		ek := strings.ToLower(strings.TrimSpace(ev.AccountEmail))
		if ek == "" {
			c.unattributedCount++
			c.unattributed = append(c.unattributed, ev)
		} else {
			accSet[ek] = struct{}{}
			c.byAccount[ek] = append(c.byAccount[ek], ev)
			if ev.TimestampMs > 0 {
				if prev := c.oldestByAcc[ek]; prev == 0 || ev.TimestampMs < prev {
					c.oldestByAcc[ek] = ev.TimestampMs
				}
			}
		}
		if m := NormalizeModelID(ev.Model); m != "" {
			modelSet[m] = struct{}{}
		}
	}
	c.availAccounts = mapKeysSorted(accSet)
	c.availModels = mapKeysSorted(modelSet)
	return c
}

func (c *platformScanCache) getAnomalies() map[string]spi.CacheAnomaly {
	c.anomalyOnce.Do(func() {
		c.anomalies = AnnotateCacheAnomalies(c.events)
	})
	return c.anomalies
}

type usageScanFlight struct {
	done  chan struct{}
	entry *platformScanCache
	err   error
}

// Engine 是全平台统一的用量统计分析引擎：汇总、仪表盘、明细下钻、定价、汇率与时间线归因全部委托给 spi.UsageCapable。
type Engine struct {
	tasks      hostenv.TaskRegistry
	repo       *store.Repository
	env        *hostenv.Env
	host       HostPort
	FX         *FXStore
	Timeline   *TimelineStore
	Calibrator *QuotaCalibrator

	cacheMu     sync.Mutex
	caches      map[string]*platformScanCache
	flights     map[string]*usageScanFlight
	bgRefreshIn map[string]bool

	recoveryMu            sync.Mutex
	silentRecoveryRunning bool
	bootstrappedPlatforms map[string]bool
}

func NewEngine(repo *store.Repository, env *hostenv.Env, host HostPort) *Engine {
	cacheDir := ""
	if env != nil && env.AppPaths.DataDir != "" {
		cacheDir = filepath.Join(env.AppPaths.DataDir, "ai_usage")
	}
	return &Engine{
		repo:                  repo,
		env:                   env,
		host:                  host,
		FX:                    NewFXStore(cacheDir),
		Timeline:              NewTimelineStore(cacheDir),
		Calibrator:            NewQuotaCalibrator(cacheDir),
		caches:                make(map[string]*platformScanCache),
		flights:               make(map[string]*usageScanFlight),
		bgRefreshIn:           make(map[string]bool),
		bootstrappedPlatforms: make(map[string]bool),
	}
}

// Close 优雅刷盘待合并的校准记忆，避免进程退出丢写。
func (e *Engine) Close() {
	if e != nil && e.Calibrator != nil {
		e.Calibrator.Flush()
	}
}

func (e *Engine) resolvePlugin(platformID string) (spi.PlatformPlugin, spi.UsageCapable, error) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	if e == nil || e.host == nil {
		return nil, nil, errors.New("用量引擎尚未初始化")
	}
	plug, ok := e.host.Plugin(plat)
	if !ok {
		return nil, nil, errors.New("未知的 AI 平台: " + plat)
	}
	uc := spi.ResolveCapabilities(plug).Usage.Core
	if uc == nil {
		return nil, nil, errors.New("该平台未提供用量统计能力: " + plat)
	}
	return plug, uc, nil
}

// InvalidateScanCache 清除指定平台的内存扫描缓存，确保本地落盘或配额刷新后下一次摘要查询立即可见最新事件。
func (e *Engine) InvalidateScanCache(platformID string) {
	if e == nil {
		return
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	if plat == "" {
		return
	}
	e.cacheMu.Lock()
	delete(e.caches, plat)
	e.cacheMu.Unlock()
}

func (e *Engine) currentScanCacheFP(platformID string) (scanEventsFP, bool) {
	if e == nil {
		return scanEventsFP{}, false
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	e.cacheMu.Lock()
	cached := e.caches[plat]
	e.cacheMu.Unlock()
	if cached == nil {
		return scanEventsFP{}, false
	}
	return scanEventsFingerprint(cached.events), true
}

func (e *Engine) scanEvents(ctx context.Context, platformID string, uc spi.UsageCapable, forceScan, forceReparse bool, pricingMode string) (*platformScanCache, error) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	e.cacheMu.Lock()
	cached := e.caches[plat]
	if !forceScan && !forceReparse && cached != nil {
		age := time.Since(cached.updatedAt)
		if age < scanCacheTTL {
			e.cacheMu.Unlock()
			return cached, nil
		}
		// 生产宿主机模式下启用 Stale-While-Revalidate：热缓存过期但在 5 分钟窗口内先瞬间返回旧快照，
		// 后台单飞异步增量刷新并在有变化时推送 ai.usageUpdated，彻底杜绝弹窗白骨架屏等待。
		if age < scanCacheStale && len(cached.events) > 0 && e.env != nil && !e.env.Isolated && !e.bgRefreshIn[plat] {
			e.bgRefreshIn[plat] = true
			prevFP := scanEventsFingerprint(cached.events)
			e.cacheMu.Unlock()
			go func() {
				defer func() {
					e.cacheMu.Lock()
					delete(e.bgRefreshIn, plat)
					e.cacheMu.Unlock()
				}()
				bgCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				next, err := e.scanEventsSingleFlight(bgCtx, plat, uc, false, false, pricingMode)
				if err == nil && next != nil && e.host != nil {
					if scanEventsFingerprint(next.events) != prevFP {
						e.host.BroadcastUsageUpdated(plat)
					}
				}
			}()
			return cached, nil
		}
	}
	e.cacheMu.Unlock()

	return e.scanEventsSingleFlight(ctx, plat, uc, forceScan, forceReparse, pricingMode)
}

func (e *Engine) scanEventsSingleFlight(ctx context.Context, plat string, uc spi.UsageCapable, forceScan, forceReparse bool, pricingMode string) (*platformScanCache, error) {
	flightKey := plat
	if forceReparse {
		flightKey += ":reparse"
	} else if forceScan {
		flightKey += ":force"
	}

	e.cacheMu.Lock()
	if f, ok := e.flights[flightKey]; ok {
		e.cacheMu.Unlock()
		select {
		case <-f.done:
			return f.entry, f.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	f := &usageScanFlight{done: make(chan struct{})}
	e.flights[flightKey] = f
	e.cacheMu.Unlock()

	entry, err := e.executeScanEvents(ctx, plat, uc, forceScan, forceReparse, pricingMode)
	f.entry = entry
	f.err = err
	close(f.done)

	e.cacheMu.Lock()
	if e.flights[flightKey] == f {
		delete(e.flights, flightKey)
	}
	if err == nil && entry != nil {
		e.caches[plat] = entry
	}
	e.cacheMu.Unlock()
	return entry, err
}

func (e *Engine) executeScanEvents(ctx context.Context, plat string, uc spi.UsageCapable, forceScan, forceReparse bool, pricingMode string) (*platformScanCache, error) {
	res, err := uc.ScanOrFetchEvents(ctx, spi.UsageScanReq{
		BypassThrottle:  forceScan,
		ForceReparseAll: forceReparse,
		PricingMode:     pricingMode,
	})
	if err != nil {
		return nil, err
	}
	events := res.Events
	if e.repo != nil {
		if overrides := e.repo.ListManualAttributions(ctx, plat); len(overrides) > 0 {
			events = append([]spi.UsageEvent(nil), res.Events...)
			for i := range events {
				if strings.TrimSpace(events[i].AccountEmail) != "" {
					continue
				}
				cid := strings.TrimSpace(events[i].ConversationID)
				if cid == "" {
					cid = strings.TrimSpace(events[i].ID)
				}
				if accKey, matched := overrides[cid]; matched && accKey != "" {
					events[i].AccountEmail = accKey
				}
			}
		}
	}
	return buildPlatformScanCache(events, res.SyncStatus, res.SyncHint), nil
}

func (e *Engine) effectiveRates(uc spi.UsageCapable) []spi.PricingRate {
	return MergePricingRates(uc.PricingRates(), DefaultStandardLLMRates())
}

// GetSummaries 返回指定平台所有账号的紧凑用量摘要（按每个账号独立配置的时间范围实时聚合，并附带周额校准与断层估算）。
func (e *Engine) GetSummaries(ctx context.Context, platformID string, forceScan bool) (spi.UsageSummariesResponse, error) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	plug, uc, err := e.resolvePlugin(plat)
	if err != nil {
		return spi.UsageSummariesResponse{}, err
	}
	gs := e.repo.GetGlobalSettings(ctx)
	rates := e.effectiveRates(uc)
	scan, err := e.scanEvents(ctx, plat, uc, forceScan, false, spi.ResolvePlatformPricingMode(gs, plat))
	if err != nil {
		return spi.UsageSummariesResponse{}, err
	}
	accs, _ := e.repo.ListAccounts(ctx, plat)
	prefs := e.repo.ListAccountUsagePrefs(ctx, plat)
	var keyResolver func(spi.UsageEvent) string
	if mr := spi.ResolveCapabilities(plug).Usage.PricingResolver; mr != nil {
		keyResolver = mr.ResolvePricingModelKey
	}

	unattrCount := scan.unattributedCount
	nowMs := time.Now().UnixMilli()
	buildOne := func(a spi.StoredAccount) spi.AccountUsageSummary {
		s := uc.BuildAccountUsageSummary(ctx, a, scan.events, rates, spi.ResolvePlatformPricingMode(gs, plat), nowMs)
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
		s.UnattributedCount = unattrCount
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
			win := ResolveDateRange(preset, nowMs, scan.oldestByAcc[normKey])
			accEvents := scan.byAccount[normKey]
			st := AggregateEventsForAccount(accEvents, normKey, win.StartMs, win.EndMs, rates, spi.ResolvePlatformPricingMode(gs, plat), keyResolver)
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
		return s
	}

	summaries := make(map[string]spi.AccountUsageSummary, len(accs))
	if len(accs) < 4 {
		for _, a := range accs {
			summaries[a.ID] = buildOne(a)
		}
	} else {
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
	}
	return spi.UsageSummariesResponse{
		Platform:     plat,
		UpdatedAtMs:  nowMs,
		Currency:     gs.DisplayCurrency,
		FxRate:       e.FX.RateFor(gs.DisplayCurrency),
		PricingMode:  spi.ResolvePlatformPricingMode(gs, plat),
		Capabilities: uc.UsageCapabilities(),
		Summaries:    summaries,
		SmartRefresh: uc.SmartRefreshTelemetry(),
	}, nil
}

// GetDashboard 构建单平台用量总览仪表盘（趋势、热力图、模型性能、缓存异常、配额桶与积分流水）。
func (e *Engine) GetDashboard(ctx context.Context, q spi.UsageDashboardQuery) (spi.UsageDashboardResult, error) {
	plat := strings.ToLower(strings.TrimSpace(q.Platform))
	plug, uc, err := e.resolvePlugin(plat)
	if err != nil {
		return spi.UsageDashboardResult{}, err
	}
	gs := e.repo.GetGlobalSettings(ctx)
	rates := e.effectiveRates(uc)
	prevFP, hadPrev := e.currentScanCacheFP(plat)
	scan, err := e.scanEvents(ctx, plat, uc, q.ForceScan, false, spi.ResolvePlatformPricingMode(gs, plat))
	if err != nil {
		return spi.UsageDashboardResult{}, err
	}
	if hadPrev && scanEventsFingerprint(scan.events) != prevFP && e.host != nil {
		e.host.BroadcastUsageUpdated(plat)
	}
	accs, _ := e.repo.ListAccounts(ctx, plat)
	activeID := e.repo.GetActiveAccountID(ctx, plat)
	nowMs := time.Now().UnixMilli()

	activeKey := ""
	availSet := make(map[string]struct{})
	var accByKey = make(map[string]spi.StoredAccount)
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
	hasUnattributed := scan.unattributedCount > 0
	unattributedCount := scan.unattributedCount
	oldestMs := scan.oldestMs
	for _, k := range scan.availAccounts {
		availSet[k] = struct{}{}
	}
	availAccounts := make([]string, 0, len(availSet))
	for k := range availSet {
		availAccounts = append(availAccounts, k)
	}
	sort.Strings(availAccounts)

	selectedAcc := strings.ToLower(strings.TrimSpace(q.AccountKey))
	if selectedAcc == "" {
		selectedAcc = "all"
	}
	win := ResolveDateRange(q.Preset, nowMs, oldestMs)
	presetNorm := strings.TrimSpace(q.Preset)
	if presetNorm == "" || presetNorm == "weeklyQuota" {
		cycleKey := selectedAcc
		if cycleKey == "all" {
			cycleKey = activeKey
		}
		resolved := false
		if cc := spi.ResolveCapabilities(plug).Usage.Cycle; cc != nil {
			if targetAcc, exists := accByKey[cycleKey]; exists {
				if sMs, eMs, rMs, okCycle := cc.ResolveActiveQuotaCycle(ctx, targetAcc, nowMs); okCycle && sMs > 0 && eMs > sMs {
					win.StartMs = sMs
					win.EndMs = eMs
					win.ResetMs = rMs
					win.Status = "active"
					resolved = true
				}
			}
		}
		if !resolved && win.ResetMs == 0 {
			win.Status = "fallback"
		}
	}
	modelFilter := strings.ToLower(strings.TrimSpace(q.ModelFilter))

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

	var keyResolver func(spi.UsageEvent) string
	if mr := spi.ResolveCapabilities(plug).Usage.PricingResolver; mr != nil {
		keyResolver = mr.ResolvePricingModelKey
	}
	metrics := ComputeDashboardMetricsWith(selected, win, rates, spi.ResolvePlatformPricingMode(gs, plat), keyResolver)
	res := spi.UsageDashboardResult{
		Platform:          plat,
		Capabilities:      uc.UsageCapabilities(),
		UpdatedAtMs:       nowMs,
		Preset:            spi.NonEmptyOr(q.Preset, "weeklyQuota"),
		RangeStartMs:      win.StartMs,
		RangeEndMs:        win.EndMs,
		RangeResetMs:      win.ResetMs,
		RangeStatus:       win.Status,
		ActiveAccountKey:  activeKey,
		SelectedAccount:   selectedAcc,
		AvailableAccounts: availAccounts,
		HasUnattributed:   hasUnattributed,
		UnattributedCount: unattributedCount,
		TotalRequests:     len(selected),
		SuccessCount:      metrics.SuccessCount,
		ErrorCount:        metrics.ErrorCount,
		RecordedCount:     metrics.RecordedCount,
		RetryErrorCount:   metrics.RetryErrorCount,
		TotalTokens:       metrics.TotalTokens,
		InputTokens:       metrics.InputTokens,
		CacheReadTokens:   metrics.CacheReadTokens,
		OutputTokens:      metrics.OutputTokens,
		ThinkingTokens:    metrics.ThinkingTokens,
		PricedCount:       metrics.PricedCount,
		CacheSavingsUsd:   math.Round(metrics.CacheSavingsUsd*10000) / 10000,
		Currency:          gs.DisplayCurrency,
		FxRate:            e.FX.RateFor(gs.DisplayCurrency),
		PricingMode:       spi.ResolvePlatformPricingMode(gs, plat),
		Series:            metrics.Series,
		Heatmap:           metrics.Heatmap,
		Models:            metrics.Models,
		SmartRefresh:      uc.SmartRefreshTelemetry(),
		SyncStatus:        scan.syncStatus,
		SyncHint:          scan.syncHint,
		CreditsLedger:     uc.CreditsLedger(ctx, selectedAcc),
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
	// 附加目标账号的配额桶预算估算、断层估算与积分统计
	targetAccKey := selectedAcc
	if targetAccKey == "all" {
		targetAccKey = activeKey
	}
	if targetAcc, ok := accByKey[targetAccKey]; ok {
		sum := uc.BuildAccountUsageSummary(ctx, targetAcc, scan.events, rates, spi.ResolvePlatformPricingMode(gs, plat), nowMs)
		res.BucketEstimates = sum.Buckets
		res.CreditsUsed = sum.CreditsUsed
		res.CreditsTotal = sum.CreditsTotal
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
	if cc := spi.ResolveCapabilities(plug).Usage.Calibration; cc != nil {
		hist := cc.GetWeeklyBudgetHistory(selectedAcc)
		res.WeeklyHistory = hist.Entries
		res.OfficialShifts = hist.OfficialShifts
	}
	return res, nil
}
