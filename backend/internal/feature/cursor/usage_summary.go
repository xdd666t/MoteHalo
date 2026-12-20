package cursor

import (
	"context"
	"encoding/json"
	"math"
	"strings"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/i18n"
)

func (p *Plugin) BuildAccountUsageSummary(_ context.Context, acc spi.StoredAccount, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) spi.AccountUsageSummary {
	key := p.UsageAccountKey(acc)
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	tier := spi.NonEmptyOr(pl.MembershipType, "FREE")
	spanMs := usage.DefaultMonthSpanMs
	periodLabel := i18n.T("cursor.usageMonthlyLabel")
	var resetAt int64
	if q != nil {
		tier = spi.NonEmptyOr(q.PlanLabel, tier)
		resetAt = q.AllowanceResetAt
		if strings.EqualFold(q.AllowancePeriod, "weekly") {
			spanMs = cursorSevenDaysMs
			periodLabel = i18n.T("cursor.usageWeeklyLabel")
		}
	}
	win := usage.ResolveResetWindow(resetAt, spanMs, nowMs, q != nil && q.RemainingPercent >= 100, acc.LastRefreshedAt)
	st := usage.AggregateEventsForAccount(events, key, win.StartMs, nowMs, rates, pricingMode, nil)
	status, hint := "cloud_unfetched", ""
	if p.fetcher != nil {
		status, hint = p.fetcher.accountStatus(acc.ID)
	}
	var officialSpent, officialLimit *float64
	predBudget := 20.0
	predSource, predConf := "prior", "prior"
	remFrac := 1.0
	if q != nil {
		if q.HasUsage {
			remFrac = math.Max(0, math.Min(1, float64(q.RemainingPercent)/100.0))
		}
		if q.PlanLimitCents != nil && *q.PlanLimitCents > 0 {
			lim := float64(*q.PlanLimitCents) / 100.0
			officialLimit = &lim
			predBudget = lim
			predSource, predConf = "official", "official"
		}
		if q.PlanUsedCents != nil {
			sp := float64(*q.PlanUsedCents) / 100.0
			officialSpent = &sp
		}
	}
	costDisplay := st.CostUsd
	if officialSpent != nil && (costDisplay == 0 || *officialSpent > 0) {
		costDisplay = *officialSpent
	}
	remUsd := math.Max(0, predBudget-costDisplay)
	if officialSpent == nil {
		remUsd = math.Round(predBudget*remFrac*100) / 100
	}
	bucketPeriod := "monthly"
	if q != nil && q.AllowancePeriod != "" {
		bucketPeriod = q.AllowancePeriod
	}
	bucket := spi.BucketEstimate{
		BucketKey: "cursor:allowance", PoolKey: "cursor", Period: bucketPeriod, Label: "Cursor · " + periodLabel + i18n.T("cursor.usageQuotaLabel"),
		RemainingFraction: remFrac, CycleStartMs: win.StartMs, ResetTimeMs: win.ResetMs,
		PredictedTotalUsd: predBudget, RemainingUsd: remUsd,
		ObservedCostUsd: costDisplay, ObservedTokens: st.TotalTokens, ObservedRequests: st.RequestCount,
		Confidence: predConf, Source: predSource,
	}
	return spi.AccountUsageSummary{
		AccountID: acc.ID, AccountKey: key, Email: spi.NonEmptyOr(acc.Identity, pl.Name),
		Tier: strings.ToUpper(tier), WindowStatus: win.Status, WindowStartMs: win.StartMs, WindowResetMs: win.ResetMs,
		RequestCount: st.RequestCount, SuccessCount: st.SuccessCount, ErrorCount: st.ErrorCount,
		TotalTokens: st.TotalTokens, InputTokens: st.InputTokens, CacheReadTokens: st.CacheReadTokens, OutputTokens: st.OutputTokens,
		CacheHitPercent: st.CacheHitPercent, CostUsd: costDisplay, CacheSavingsUsd: st.CacheSavingsUsd,
		PredictedWeeklyUsd: predBudget, RemainingWeeklyUsd: remUsd,
		PredictionSource: predSource, PredictionConfidence: predConf,
		Buckets: []spi.BucketEstimate{bucket}, MetricMode: "usd_budget", PeriodLabel: periodLabel,
		OfficialCostUsd: officialSpent, OfficialLimitUsd: officialLimit,
		SyncStatus: status, SyncHint: hint,
	}
}

func (p *Plugin) OnQuotaUpdated(ctx context.Context, acc spi.StoredAccount, _ json.RawMessage, _ int64) {
	if p.fetcher != nil && !p.svc.Host.IsolatedHost() {
		_ = p.syncAccountUsage(ctx, acc, false)
	}
}

func (p *Plugin) CreditsLedger(_ context.Context, _ string) []spi.CreditsDeltaEntry { return nil }
func (p *Plugin) SmartRefreshTelemetry() *spi.SmartRefreshStatus                    { return nil }
