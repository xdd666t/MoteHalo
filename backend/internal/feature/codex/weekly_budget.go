package codex

import (
	"encoding/json"
	"math"
	"sort"
	"strings"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
)

func codexNormTier(planType string) string {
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

// 仅在缺少可用实测或内部实时推算/防爆护栏兜底时，使用套餐基准。
func codexPriorBudgetUsd(planType, period string) float64 {
	isWeekly := strings.EqualFold(period, "weekly") || strings.EqualFold(period, "7d")
	switch codexNormTier(planType) {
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

// 记录会话日志内带周窗读数的事件快照。按事件 ID 关联扫描后的账号归属，
// 不按当前登录账号猜测归属，也不把日志里的百分比写回远端配额快照。
type weeklySample struct {
	EventID string  `json:"eventId"`
	ResetMs int64   `json:"resetMs"`
	Used    float64 `json:"used"`
}

func parseWeeklySample(raw json.RawMessage, id string) *weeklySample {
	var limits struct {
		ID        string `json:"limit_id"`
		Secondary struct {
			Used    *float64 `json:"used_percent"`
			Minutes int64    `json:"window_minutes"`
			Reset   int64    `json:"resets_at"`
		} `json:"secondary"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &limits) != nil || limits.ID != PlatformID {
		return nil
	}
	w := limits.Secondary
	if w.Used == nil || *w.Used < 0 || *w.Used > 100 || w.Minutes != 7*24*60 || w.Reset <= 0 {
		return nil
	}
	return &weeklySample{EventID: id, ResetMs: w.Reset * 1000, Used: *w.Used}
}

// 旧快照只记录整数剩余比例。新快照保留服务端小数，避免不足 1% 时分母变成零。
func (q *Quota) weeklyUsed() float64 {
	if q.WeeklyUsedPercent > 0 {
		return math.Min(100, q.WeeklyUsedPercent)
	}
	return float64(100 - codexRemoteAnchorPct(q.WeeklyPercentage, q.WeeklyRemotePercentage, q.WeeklyLive))
}

func (p *Plugin) weeklyReading(q *Quota, key string, events []spi.UsageEvent, at, now int64) (int64, float64) {
	used := q.weeklyUsed()
	if p.scanner == nil || q.WeeklyResetAt <= now || at >= now || key == "" {
		return at, used
	}
	p.scanner.mu.Lock()
	samples := p.scanner.weeklyByEvent
	p.scanner.mu.Unlock()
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

// codexWeeklyStreamCheckpoints 从本地 rollout JSONL 事件流中按时间顺序提取本周期内全部内置周窗读数检查点，
// 同时返回本机该账号在当前周期内的首条事件时间戳（供校准器判定周期是否在他机启动）。
func (p *Plugin) codexWeeklyStreamCheckpoints(
	q *Quota,
	key string,
	events []spi.UsageEvent,
	cycStart, endAt int64,
	rates []spi.PricingRate,
	pricingMode string,
) (extra []usage.QuotaCheckpointInput, firstEventMs int64) {
	if key == "" || len(events) == 0 {
		return nil, 0
	}
	var samples map[string]weeklySample
	if p.scanner != nil && q != nil && q.WeeklyResetAt > 0 {
		p.scanner.mu.Lock()
		samples = p.scanner.weeklyByEvent
		p.scanner.mu.Unlock()
	}

	var mine []spi.UsageEvent
	for _, ev := range events {
		if !strings.EqualFold(ev.AccountEmail, key) {
			continue
		}
		if ev.TimestampMs <= cycStart || (endAt > 0 && ev.TimestampMs > endAt) {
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
		if !strings.EqualFold(ev.AccountEmail, key) {
			continue
		}
		if ev.TimestampMs <= startMs || (endMs > 0 && ev.TimestampMs > endMs) {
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

func (p *Plugin) buildCodexBucketInput(
	q *Quota,
	key, planType, pricingMode, bucketKey, period, label string,
	remainingFrac float64,
	resetAt, winMs int64,
	histTrunc bool,
	firstEventMs int64,
	extra []usage.QuotaCheckpointInput,
) usage.QuotaBucketInput {
	tier := codexNormTier(planType)
	crossBud, crossSrc := resolveCodexCrossWindow(p.calibrator, key, tier, pricingMode, period)
	return usage.QuotaBucketInput{
		HistoryID:           "codex:" + bucketKey + ":" + key,
		Platform:            PlatformID,
		AccountKey:          key,
		Tier:                tier,
		PricingMode:         pricingMode,
		TierPoolKey:         codexTierPoolKey(planType, period),
		BucketKey:           bucketKey,
		PoolKey:             "codex",
		Period:              period,
		Label:               label,
		RemainingFraction:   remainingFrac,
		ResetTimeMs:         resetAt,
		WindowMs:            winMs,
		PriorBudgetUsd:      codexPriorBudgetUsd(planType, period),
		HistoryTruncated:    histTrunc,
		FirstLocalEventMs:   firstEventMs,
		CrossCheckBudgetUsd: crossBud,
		CrossCheckSource:    crossSrc,
		ExtraCheckpoints:    extra,
	}
}
