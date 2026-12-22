package telemetry

import (
	"sort"
	"strings"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/feature/codex/proto"
)

func CodexNormTier(planType string) string {
	u := strings.ToUpper(strings.TrimSpace(planType))
	switch {
	case strings.Contains(u, "PRO"):
		return "PRO"
	case strings.Contains(u, "TEAM") || strings.Contains(u, "ENTERPRISE") || strings.Contains(u, "BUSINESS"):
		return "TEAM"
	case strings.Contains(u, "PLUS"):
		return "PLUS"
	default:
		return "FREE"
	}
}

func CodexTierPoolKey(planType, period string) string {
	return proto.PlatformID + "::" + CodexNormTier(planType) + "::codex::" + strings.ToLower(strings.TrimSpace(period))
}

// CodexPriorBudgetUsd 仅在缺少可用实测或内部实时推算/防爆护栏兜底时使用套餐基准。
func CodexPriorBudgetUsd(planType, period string) float64 {
	isWeekly := strings.EqualFold(period, "weekly") || strings.EqualFold(period, "7d")
	switch CodexNormTier(planType) {
	case "PRO":
		if isWeekly {
			return 1200
		}
		return 240
	case "TEAM":
		if isWeekly {
			return 240
		}
		return 48
	case "PLUS":
		if isWeekly {
			return 120
		}
		return 24
	default:
		if isWeekly {
			return 25
		}
		return 6
	}
}

func (e *Engine) WeeklyReading(q *proto.Quota, key string, events []spi.UsageEvent, at, now int64) (int64, float64) {
	return e.weeklyReading(q, key, events, at, now)
}

func (e *Engine) weeklyReading(q *proto.Quota, key string, events []spi.UsageEvent, at, now int64) (int64, float64) {
	used := q.WeeklyUsed()
	if e.Scanner == nil || q.WeeklyResetAt <= now || at >= now || key == "" {
		return at, used
	}
	samples := e.Scanner.WeeklySamplesSnapshot()
	if len(samples) == 0 {
		return at, used
	}
	for i := range events {
		ev := &events[i]
		if ev.TimestampMs <= at || ev.TimestampMs > now || !strings.EqualFold(ev.AccountEmail, key) {
			continue
		}
		s, ok := samples[ev.ID]
		if !ok || s.ResetMs/1000 != q.WeeklyResetAt/1000 || s.Used < used {
			continue
		}
		at, used = ev.TimestampMs, s.Used
	}
	return at, used
}

func (e *Engine) codexWeeklyStreamCheckpoints(
	q *proto.Quota,
	key string,
	events []spi.UsageEvent,
	cycStart, endAt int64,
	rates []spi.PricingRate,
	pricingMode string,
) (extra []usage.QuotaCheckpointInput, firstEventMs int64) {
	if key == "" || len(events) == 0 {
		return nil, 0
	}
	var samples map[string]proto.WeeklySample
	if e.Scanner != nil && q != nil && q.WeeklyResetAt > 0 {
		samples = e.Scanner.WeeklySamplesSnapshot()
	}

	var mine []spi.UsageEvent
	for _, ev := range events {
		if !strings.EqualFold(ev.AccountEmail, key) || ev.TimestampMs <= cycStart || (endAt > 0 && ev.TimestampMs > endAt) {
			continue
		}
		if ev.InputTokens+ev.CacheReadTokens+ev.OutputTokens <= 0 {
			continue
		}
		mine = append(mine, ev)
		if firstEventMs == 0 || ev.TimestampMs < firstEventMs {
			firstEventMs = ev.TimestampMs
		}
	}
	if len(mine) == 0 || len(samples) == 0 || q == nil || q.WeeklyResetAt <= 0 {
		return nil, firstEventMs
	}
	sort.Slice(mine, func(i, j int) bool {
		if mine[i].TimestampMs != mine[j].TimestampMs {
			return mine[i].TimestampMs < mine[j].TimestampMs
		}
		return mine[i].ID < mine[j].ID
	})

	matcher := usage.NewRateMatcher(rates)
	var cumCost float64
	var cumTokens int64
	var cumReqs, cumUnp int
	targetResetSec := q.WeeklyResetAt / 1000
	for _, ev := range mine {
		tok := ev.InputTokens + ev.CacheReadTokens + ev.OutputTokens
		if ev.CostUsd != nil && *ev.CostUsd > 0 {
			cumCost += *ev.CostUsd
		} else if c, ok := usage.EstimateEventCostWithMatcher(ev, "", matcher, pricingMode); ok && c > 0 {
			cumCost += c
		} else if ev.Status != "error" {
			cumUnp++
		}
		cumTokens += tok
		cumReqs++

		if s, ok := samples[ev.ID]; ok && s.ResetMs/1000 == targetResetSec {
			extra = append(extra, usage.QuotaCheckpointInput{
				AtMs:             ev.TimestampMs,
				Fraction:         1 - s.Used/100,
				ObservedCost:     cumCost,
				ObservedTokens:   cumTokens,
				ObservedRequests: cumReqs,
				UnpricedRequests: cumUnp,
			})
		}
	}
	return extra, firstEventMs
}

func codexFirstEventInWindow(events []spi.UsageEvent, key string, startMs, endMs int64) int64 {
	var first int64
	for _, ev := range events {
		if !strings.EqualFold(ev.AccountEmail, key) || ev.TimestampMs <= startMs || (endMs > 0 && ev.TimestampMs > endMs) {
			continue
		}
		if ev.InputTokens+ev.CacheReadTokens+ev.OutputTokens <= 0 {
			continue
		}
		if first == 0 || ev.TimestampMs < first {
			first = ev.TimestampMs
		}
	}
	return first
}

func (e *Engine) buildCodexBucketInput(
	_ *proto.Quota,
	key, planType, pricingMode, bucketKey, period, label string,
	remainingFrac float64,
	resetAt, winMs int64,
	histTrunc bool,
	firstEventMs int64,
	extra []usage.QuotaCheckpointInput,
) usage.QuotaBucketInput {
	tier := CodexNormTier(planType)
	legacyKey := e.legacyCalibrationAccountKey(key, tier)
	legacyHistoryID := ""
	if legacyKey != "" {
		legacyHistoryID = "codex:" + bucketKey + ":" + legacyKey
	}
	cross := resolveCodexCrossWindow(e.Calibrator, key, legacyKey, tier, pricingMode, period)
	return usage.QuotaBucketInput{
		HistoryID:              "codex:" + bucketKey + ":" + key,
		LegacyHistoryID:        legacyHistoryID,
		Platform:               proto.PlatformID,
		AccountKey:             key,
		Tier:                   tier,
		PricingMode:            pricingMode,
		TierPoolKey:            CodexTierPoolKey(planType, period),
		BucketKey:              bucketKey,
		PoolKey:                "codex",
		Period:                 period,
		Label:                  label,
		RemainingFraction:      remainingFrac,
		ResetTimeMs:            resetAt,
		WindowMs:               winMs,
		PriorBudgetUsd:         CodexPriorBudgetUsd(planType, period),
		HistoryTruncated:       histTrunc,
		FirstLocalEventMs:      firstEventMs,
		CrossCheckBudgetUsd:    cross.BudgetUsd,
		CrossCheckSource:       cross.Source,
		CrossCheckWeight:       cross.Weight,
		CrossCheckAccountOwned: cross.AccountOwned,
		ExtraCheckpoints:       extra,
	}
}
