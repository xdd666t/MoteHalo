package trae

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/trae/codec"
)

const (
	traeUsageSessionPath    = "/trae/api/v1/pay/query_user_usage_group_by_session"
	traeUsageSyncCooldownMs = 120 * 1000
	traeUsageMaxPages       = 5
	traeUsagePageSize       = 50
	traeArchiveRetMs        = 90 * 24 * 60 * 60 * 1000
)

type cloudAccountCache struct {
	AccountID  string           `json:"accountId"`
	AccountKey string           `json:"accountKey"`
	LastSyncAt int64            `json:"lastSyncAt"`
	SyncStatus string           `json:"syncStatus"`
	SyncHint   string           `json:"syncHint,omitempty"`
	Events     []spi.UsageEvent `json:"events"`
}

type traeUsageFetcher struct {
	mu       sync.RWMutex
	path     string
	accounts map[string]cloudAccountCache
}

func newTraeUsageFetcher(cacheDir string) *traeUsageFetcher {
	p := ""
	if cacheDir != "" {
		p = filepath.Join(cacheDir, "trae_usage_archive_v2.json")
	}
	f := &traeUsageFetcher{path: p, accounts: map[string]cloudAccountCache{}}
	if p != "" {
		if raw, err := os.ReadFile(p); err == nil {
			var disk struct {
				Version  int                          `json:"version"`
				Accounts map[string]cloudAccountCache `json:"accounts"`
			}
			if json.Unmarshal(raw, &disk) == nil && disk.Version == 2 && disk.Accounts != nil {
				f.accounts = disk.Accounts
			}
		}
	}
	return f
}

func (f *traeUsageFetcher) saveLocked() {
	if f.path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(f.path), 0o700)
	if b, err := json.Marshal(struct {
		Version  int                          `json:"version"`
		Accounts map[string]cloudAccountCache `json:"accounts"`
	}{Version: 2, Accounts: f.accounts}); err == nil {
		_ = persistence.AtomicWriteFile(f.path, b, 0o600)
	}
}

func (p *Plugin) UsageCapabilities() spi.UsageCapabilities {
	return spi.UsageCapabilities{
		Platform: PlatformID, Mode: "token_session", SourceKind: "cloud", SourceLabel: "Trae 云端会话账单",
		HasCacheMetrics: true, HasBucketPrediction: true, HasPricingTable: true, CanManualSync: true,
		DataSourceHint: "按需分页同步 Trae 官方 query_user_usage_group_by_session 并本地归档 90 天",
	}
}

func (p *Plugin) PricingRates() []spi.PricingRate { return usage.DefaultStandardLLMRates() }

func validTraeAccountKeyPart(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.EqualFold(s, "unknown") {
		return ""
	}
	return s
}

func (p *Plugin) UsageAccountKey(acc spi.StoredAccount) string {
	pl := decodePayload(acc)
	cand := spi.NonEmptyOr(
		validTraeAccountKeyPart(acc.Identity),
		spi.NonEmptyOr(
			validTraeAccountKeyPart(pl.Nickname),
			spi.NonEmptyOr(validTraeAccountKeyPart(pl.UserID), validTraeAccountKeyPart(acc.ID)),
		),
	)
	return strings.ToLower(cand)
}

func (p *Plugin) ScanOrFetchEvents(ctx context.Context, req spi.UsageScanReq) (spi.UsageScanResult, error) {
	if p.fetcher == nil {
		return spi.UsageScanResult{SyncStatus: "ok"}, nil
	}
	if req.ForceReparseAll || req.BypassThrottle {
		p.syncRequestedUsageAccounts(ctx, req)
	}
	p.fetcher.mu.RLock()
	var all []spi.UsageEvent
	for _, c := range p.fetcher.accounts {
		all = append(all, c.Events...)
	}
	p.fetcher.mu.RUnlock()
	sort.Slice(all, func(i, j int) bool { return all[i].TimestampMs > all[j].TimestampMs })
	return spi.UsageScanResult{Events: all, FoundLocal: len(all) > 0, SyncStatus: "ok"}, nil
}

func (p *Plugin) syncRequestedUsageAccounts(ctx context.Context, req spi.UsageScanReq) {
	accs, err := p.svc.Store.ListAccounts(ctx)
	if err != nil {
		return
	}
	var targets []spi.StoredAccount
	for _, a := range accs {
		if req.AccountID == "" || req.AccountID == a.ID {
			targets = append(targets, a)
		}
	}
	if len(targets) == 1 {
		_ = p.syncAccountUsage(ctx, targets[0], req.ForceReparseAll)
		return
	}
	if len(targets) <= 1 {
		return
	}
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for _, acc := range targets {
		a := acc
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			_ = p.syncAccountUsage(ctx, a, req.ForceReparseAll)
		}()
	}
	wg.Wait()
}

func (p *Plugin) syncAccountUsage(ctx context.Context, acc spi.StoredAccount, force bool) error {
	nowMs := time.Now().UnixMilli()
	p.fetcher.mu.RLock()
	prev := p.fetcher.accounts[acc.ID]
	p.fetcher.mu.RUnlock()
	if !force && prev.LastSyncAt > 0 && nowMs-prev.LastSyncAt < traeUsageSyncCooldownMs {
		return nil
	}
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	creds := p.openCredentials(acc)
	accessTok := strings.TrimSpace(creds.AccessToken)
	if accessTok == "" {
		return nil
	}
	pl := decodePayload(acc)
	spec := specForVariant(pl.Variant)
	origin := p.apiOrigin(spec, hostenv.FirstString(parseJSONStr(creds.AuthRaw), "host", "loginHost"), pl.Region)
	endpoint := strings.TrimRight(origin, "/") + traeUsageSessionPath
	acctKey := p.UsageAccountKey(acc)
	endSec, startSec := nowMs/1000, (nowMs-30*24*3600*1000)/1000

	var fetched []spi.UsageEvent
	var lastErr error
	gotValid := false
	builders := []func(page int) map[string]any{
		func(page int) map[string]any {
			return map[string]any{"start_time": startSec, "end_time": endSec, "page_size": traeUsagePageSize, "page_num": page}
		},
		func(page int) map[string]any {
			return map[string]any{"usage_type": []int{7}, "page": page, "page_size": traeUsagePageSize}
		},
	}
	for _, buildBody := range builders {
		fetched = fetched[:0]
		for page := 1; page <= traeUsageMaxPages; page++ {
			resp, err := p.postJSON(ctx, endpoint, accessTok, "Cloud-IDE-JWT", buildBody(page))
			if err != nil {
				lastErr = err
				break
			}
			gotValid = true
			items, total := extractUsageSessionItems(resp)
			if len(items) == 0 {
				break
			}
			for idx, item := range items {
				if ev, ok := parseSessionUsageItem(item, acc, pl, acctKey, page, idx, nowMs); ok {
					fetched = append(fetched, ev)
				}
			}
			if len(items) < traeUsagePageSize || (total > 0 && len(fetched) >= total) {
				break
			}
		}
		if len(fetched) > 0 {
			break
		}
	}

	p.fetcher.mu.Lock()
	defer p.fetcher.mu.Unlock()
	cutoff := nowMs - traeArchiveRetMs
	uniq := map[string]spi.UsageEvent{}
	for _, ev := range p.fetcher.accounts[acc.ID].Events {
		if ev.TimestampMs >= cutoff {
			uniq[ev.ID] = ev
		}
	}
	for _, ev := range fetched {
		uniq[ev.ID] = ev
	}
	merged := make([]spi.UsageEvent, 0, len(uniq))
	for _, ev := range uniq {
		merged = append(merged, ev)
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].TimestampMs > merged[j].TimestampMs })
	status, hint := "ready", ""
	if !gotValid && lastErr != nil {
		if len(merged) == 0 {
			status = "cloud_unavailable"
		}
		hint = "Trae 云端会话账单同步失败：" + lastErr.Error()
	}
	p.fetcher.accounts[acc.ID] = cloudAccountCache{AccountID: acc.ID, AccountKey: acctKey, LastSyncAt: nowMs, SyncStatus: status, SyncHint: hint, Events: merged}
	p.fetcher.saveLocked()
	if !gotValid {
		return lastErr
	}
	return nil
}

func extractUsageSessionItems(resp map[string]any) ([]map[string]any, int) {
	return codec.ExtractUsageSessionItems(resp)
}

func parseSessionUsageItem(item map[string]any, acc spi.StoredAccount, pl Payload, acctKey string, page, idx int, nowMs int64) (spi.UsageEvent, bool) {
	return codec.ParseSessionUsageItem(item, acc.ID, pl.Variant, IsCNVariant(pl.Variant), acctKey, page, idx, nowMs)
}

func (f *traeUsageFetcher) accountStatus(accID string) (string, string) {
	if f == nil {
		return "cloud_unfetched", ""
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	if c, ok := f.accounts[accID]; ok && c.SyncStatus != "" {
		return c.SyncStatus, c.SyncHint
	}
	return "cloud_unfetched", ""
}

func traePriorBudgetUsd(planLabel string) float64 {
	p := strings.ToUpper(strings.TrimSpace(planLabel))
	switch {
	case strings.Contains(p, "ULTRA"):
		return 120.0
	case strings.Contains(p, "PRO") || strings.Contains(p, "SOLO"):
		return 40.0
	case strings.Contains(p, "LITE"):
		return 20.0
	default:
		return 10.0
	}
}

func traeTierPoolKey(planLabel string) string {
	t := strings.ToUpper(strings.TrimSpace(planLabel))
	if t == "" {
		t = "FREE"
	}
	return PlatformID + "::" + t + "::monthly"
}

func traeResolveCycleCredits(q *Quota, resetAt int64, ledger *usage.CreditsLedger, key string, win usage.DateWindow, st usage.WindowAggregateStats, nowMs int64) (usedCr, totCr, remFrac, rawUsed, rawTot float64, hasLedger bool) {
	remFrac = 1.0
	if q == nil || !q.HasUsage || q.CreditsUnlimited {
		return
	}
	if q.CreditsLimit > 0 {
		rawUsed = math.Max(0, q.CreditsUsed)
		leftCr := q.CreditsRemaining
		if leftCr <= 0 && q.CreditsLimit > rawUsed {
			leftCr = math.Max(0, q.CreditsLimit-rawUsed)
		}
		rawTot = leftCr + rawUsed
		var ledgerDelta float64
		var ledgerFirstTs int64
		if ledger != nil {
			ledgerDelta, ledgerFirstTs, hasLedger = ledger.WindowStats(key, win.StartMs, nowMs)
		}
		hasLocal := st.RequestCount > 0 || st.CostUsd > 0
		if resetAt > nowMs {
			usedCr = math.Max(rawUsed, ledgerDelta)
		} else if !hasLocal {
			usedCr = ledgerDelta
		} else if hasLedger && (st.FirstEventMs == 0 || ledgerFirstTs <= st.FirstEventMs) {
			usedCr = ledgerDelta
		} else {
			usedCr = math.Max(rawUsed, ledgerDelta)
		}
		totCr = math.Max(0, leftCr+usedCr)
		if totCr > 0 {
			remFrac = math.Max(0, math.Min(1, leftCr/totCr))
		}
		return usedCr, totCr, remFrac, rawUsed, rawTot, hasLedger
	}
	if q.UsageModel == "fast_request" && q.FastRequestLimit > 0 {
		remFrac = math.Max(0, math.Min(1, math.Max(0, q.FastRequestLimit-q.FastRequestUsed)/q.FastRequestLimit))
		return
	}
	remFrac = math.Max(0, math.Min(1, float64(q.RemainingPercent)/100.0))
	return
}

func (p *Plugin) BuildAccountUsageSummary(_ context.Context, acc spi.StoredAccount, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) spi.AccountUsageSummary {
	key := p.UsageAccountKey(acc)
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	tier := spi.NonEmptyOr(pl.PlanType, "FREE")
	var resetAt int64
	if q != nil {
		tier = spi.NonEmptyOr(q.PlanLabel, tier)
		resetAt = q.ResetAt
		if resetAt == 0 {
			resetAt = q.NextBillingAt
		}
	}
	if resetAt == 0 {
		resetAt = pl.PlanResetAt
	}
	win := usage.ResolveResetWindow(resetAt, usage.DefaultMonthSpanMs, nowMs, q != nil && q.RemainingPercent >= 100, acc.LastRefreshedAt)
	st := usage.AggregateEventsForAccount(events, key, win.StartMs, nowMs, rates, pricingMode, nil)
	syncStatus, syncHint := p.fetcher.accountStatus(acc.ID)
	sum := spi.AccountUsageSummary{
		AccountID: acc.ID, AccountKey: key, Email: spi.NonEmptyOr(acc.Identity, pl.Nickname),
		Tier: strings.ToUpper(tier), WindowStatus: win.Status, WindowStartMs: win.StartMs, WindowResetMs: win.ResetMs,
		RequestCount: st.RequestCount, SuccessCount: st.SuccessCount, ErrorCount: st.ErrorCount,
		TotalTokens: st.TotalTokens, InputTokens: st.InputTokens, CacheReadTokens: st.CacheReadTokens, OutputTokens: st.OutputTokens,
		CacheHitPercent: st.CacheHitPercent, CostUsd: st.CostUsd, ObservedCostUsd: st.CostUsd, EstimatedTotalCostUsd: st.CostUsd,
		CacheSavingsUsd: st.CacheSavingsUsd,
		MetricMode: "usd_budget", PeriodLabel: "周期", SyncStatus: syncStatus, SyncHint: syncHint,
		PredictionSource: "prior", PredictionConfidence: "prior",
	}
	if q != nil && q.UsageModel == "usd" && q.TotalUSD > 0 {
		spent, limit := q.SpentUSD, q.TotalUSD
		sum.OfficialCostUsd, sum.OfficialLimitUsd = &spent, &limit
		if sum.CostUsd == 0 && spent > 0 {
			sum.CostUsd = spent
			sum.ObservedCostUsd = spent
			sum.EstimatedTotalCostUsd = spent
		}
		rem := math.Max(0, limit-spent)
		sum.PredictedWeeklyUsd, sum.RemainingWeeklyUsd = limit, rem
		sum.PredictionSource, sum.PredictionConfidence = "official", "official"
		sum.PeriodLabel = "月额"
		remFrac := math.Max(0, math.Min(1, float64(q.RemainingPercent)/100.0))
		sum.Buckets = []spi.BucketEstimate{{
			BucketKey: "trae:usd", PoolKey: "trae", Period: "monthly", Label: "Trae · 月度 USD 配额",
			RemainingFraction: remFrac, CycleStartMs: win.StartMs, ResetTimeMs: win.ResetMs,
			PredictedTotalUsd: limit, RemainingUsd: rem,
			ObservedCostUsd: sum.CostUsd, EstimatedTotalCostUsd: sum.CostUsd, ObservedTokens: st.TotalTokens, ObservedRequests: st.RequestCount,
			Confidence: "official", Source: "official",
		}}
		return sum
	}
	usedCr, totCr, remFrac, rawUsed, rawTot, hasLedger := traeResolveCycleCredits(q, resetAt, p.ledger, key, win, st, nowMs)
	if p.ledger != nil && !hasLedger && rawTot > 0 {
		p.ledger.EnsureBaseline(usage.CreditSnapshotInput{
			Platform: PlatformID, AccountID: acc.ID, AccountKey: key, AccountLabel: spi.NonEmptyOr(acc.Identity, pl.Nickname),
			CreditsUsed: rawUsed, CreditsTotal: rawTot, RemainingPercent: int(math.Round(remFrac * 100)), ResetAtMs: resetAt,
		}, nowMs)
	}
	if totCr > 0 {
		p.attachTraeCreditStats(&sum, key, usedCr, totCr, resetAt, nowMs)
	}
	if p.calibrator != nil {
		in := usage.QuotaBucketInput{
			HistoryID: "trae::" + key + "::cycle", Platform: PlatformID, AccountKey: key, Tier: tier, PricingMode: pricingMode,
			TierPoolKey: traeTierPoolKey(tier),
			BucketKey: "trae:cycle", PoolKey: "trae", Period: "monthly",
			Label: "Trae · 周期配额折算", RemainingFraction: remFrac,
			CreditsUsed: usedCr, CreditsTotal: totCr, ResetTimeMs: resetAt,
			WindowMs: usage.DefaultMonthSpanMs, PriorBudgetUsd: traePriorBudgetUsd(tier),
		}
		if totCr > 0 && usedCr > 0 && st.CostUsd > 0 && st.RequestCount >= 6 && st.UnpricedCount == 0 {
			p.calibrator.EnsureCreditRateSeeded(in, st.CostUsd, st.TotalTokens, st.RequestCount, st.UnpricedCount, nowMs)
		}
		est := p.calibrator.EstimateOnly(in, st.CostUsd, st.TotalTokens, st.RequestCount, st.UnpricedCount, nowMs)
		sum.PredictedWeeklyUsd, sum.RemainingWeeklyUsd = est.PredictedTotalUsd, est.RemainingUsd
		sum.PredictionSource, sum.PredictionConfidence = est.Source, est.Confidence
		sum.UsdPer100Credits, sum.CreditRateSource = est.UsdPer100Credits, est.CreditRateSource
		sum.CalibrationNote = usage.FormatBucketCalibrationNote(est)
		sum.Buckets = []spi.BucketEstimate{est}
		if est.EstimatedGapCostUsd > 0 {
			sum.EstimatedGapCostUsd = est.EstimatedGapCostUsd
			sum.EstimatedTotalCostUsd = math.Round((st.CostUsd+est.EstimatedGapCostUsd)*100) / 100
			if sum.EstimatedTotalCostUsd > 0 {
				sum.GapRatioPct = math.Round((est.EstimatedGapCostUsd/sum.EstimatedTotalCostUsd*100)*10) / 10
			}
		}
		sum.HasRemoteGap = est.HasRemoteGap || est.EstimatedGapCostUsd > 0
	}
	return sum
}

func (p *Plugin) OnQuotaUpdated(ctx context.Context, acc spi.StoredAccount, _ json.RawMessage, _ int64) {
	if p.fetcher != nil && !p.svc.Host.IsolatedHost() {
		_ = p.syncAccountUsage(ctx, acc, false)
	}
	q := decodeQuota(acc)
	if q == nil || !q.HasUsage || (q.UsageModel == "usd" && q.TotalUSD > 0) {
		return
	}
	nowMs := time.Now().UnixMilli()
	pl := decodePayload(acc)
	resetAt := q.ResetAt
	if resetAt == 0 {
		resetAt = q.NextBillingAt
	}
	if resetAt == 0 {
		resetAt = pl.PlanResetAt
	}
	key := p.UsageAccountKey(acc)
	win := usage.ResolveResetWindow(resetAt, usage.DefaultMonthSpanMs, nowMs, q.RemainingPercent >= 100, acc.LastRefreshedAt)
	_, _, initRemFrac, rawUsed, rawTot, _ := traeResolveCycleCredits(q, resetAt, nil, key, win, usage.WindowAggregateStats{}, nowMs)
	if p.ledger != nil && rawTot > 0 {
		p.ledger.Observe(usage.CreditSnapshotInput{
			Platform: PlatformID, AccountID: acc.ID, AccountKey: key,
			AccountLabel: spi.NonEmptyOr(acc.Identity, pl.Nickname),
			CreditsUsed: rawUsed, CreditsTotal: rawTot, RemainingPercent: int(math.Round(initRemFrac * 100)),
			ResetAtMs: resetAt,
		}, nowMs)
	}
	if p.calibrator == nil {
		return
	}
	res, _ := p.ScanOrFetchEvents(ctx, spi.UsageScanReq{})
	pricingMode := "standard"
	if p.svc.Store != nil {
		pricingMode = spi.ResolvePlatformPricingMode(p.svc.Store.GetGlobalSettings(ctx), PlatformID)
	}
	st := usage.AggregateEventsForAccount(res.Events, key, win.StartMs, nowMs, p.PricingRates(), pricingMode, nil)
	tier := spi.NonEmptyOr(q.PlanLabel, spi.NonEmptyOr(pl.PlanType, "FREE"))
	usedCr, totCr, remFrac, _, _, _ := traeResolveCycleCredits(q, resetAt, p.ledger, key, win, st, nowMs)
	p.calibrator.ObserveAndEstimate(usage.QuotaBucketInput{
		HistoryID: "trae::" + key + "::cycle", Platform: PlatformID, AccountKey: key, Tier: tier, PricingMode: pricingMode,
		TierPoolKey: traeTierPoolKey(tier),
		BucketKey: "trae:cycle", PoolKey: "trae", Period: "monthly",
		Label: "Trae · 周期配额折算", RemainingFraction: remFrac,
		CreditsUsed: usedCr, CreditsTotal: totCr,
		ResetTimeMs: resetAt, WindowMs: usage.DefaultMonthSpanMs, PriorBudgetUsd: traePriorBudgetUsd(tier),
	}, st.CostUsd, st.TotalTokens, st.RequestCount, st.UnpricedCount, nowMs)
}

func (p *Plugin) ExportUsageCalibrationBundle() spi.PortableCalibrationBundle {
	if p.calibrator == nil {
		return spi.PortableCalibrationBundle{}
	}
	return p.calibrator.ExportPortableBundle(PlatformID)
}

func (p *Plugin) ImportUsageCalibrationBundle(bundle spi.PortableCalibrationBundle, mode string) int {
	if p.calibrator == nil {
		return 0
	}
	return p.calibrator.ImportPortableBundle(bundle, mode)
}

func (p *Plugin) GetWeeklyBudgetHistory(accountKey string) spi.WeeklyBudgetHistoryResult {
	if p.calibrator == nil {
		return spi.WeeklyBudgetHistoryResult{Platform: PlatformID, AccountKey: spi.NonEmptyOr(accountKey, "all")}
	}
	return p.calibrator.GetWeeklyBudgetHistory(PlatformID, accountKey)
}

func (p *Plugin) ResetAccountCalibration(accountKey string) int {
	if p.calibrator == nil {
		return 0
	}
	return p.calibrator.ResetAccountCalibration(PlatformID, accountKey)
}

func (p *Plugin) attachTraeCreditStats(sum *spi.AccountUsageSummary, key string, usedCr, totCr float64, resetAt, nowMs int64) {
	u, t := math.Round(usedCr*100)/100, math.Round(totCr*100)/100
	sum.CreditsUsed, sum.CreditsTotal = &u, &t
	if p.ledger == nil {
		return
	}
	if burn, days, ok := p.ledger.BurnStats(key, u, math.Max(0, t-u), resetAt, nowMs); ok {
		sum.DailyBurnCredits = &burn
		if days > 0 {
			sum.EstDaysLeft = &days
		}
	}
}

func (p *Plugin) CreditsLedger(_ context.Context, accountKey string) []spi.CreditsDeltaEntry {
	if p.ledger == nil {
		return nil
	}
	return p.ledger.Query(accountKey, 0, 0)
}
func (p *Plugin) SmartRefreshTelemetry() *spi.SmartRefreshStatus                   { return nil }
