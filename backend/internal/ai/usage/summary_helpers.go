package usage

import (
	"fmt"
	"hash/fnv"
	"math"
	"strings"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage/analytics"
)

const DefaultMonthSpanMs int64 = 30 * 24 * 60 * 60 * 1000

// WindowAggregateStats 汇总单个账号在指定计费窗口内的请求、Token、费用与缓存节约指标。
type WindowAggregateStats struct {
	RequestCount    int
	SuccessCount    int
	ErrorCount      int
	TotalTokens     int64
	InputTokens     int64
	CacheReadTokens int64
	OutputTokens    int64
	CostUsd         float64
	UnpricedCount   int
	FirstEventMs    int64
	CacheHitPercent *float64
	CacheSavingsUsd float64
}

// ResolveResetWindow 按官方重置时间戳与周期跨度解析 active / expired / unstarted / fallback 计费窗口。
func ResolveResetWindow(resetAt, spanMs, nowMs int64, isFull bool, updatedAt int64) DateWindow {
	if spanMs <= 0 {
		spanMs = DefaultMonthSpanMs
	}
	res := DateWindow{
		StartMs: nowMs - spanMs,
		EndMs:   nowMs,
		Status:  "fallback",
	}
	if resetAt > nowMs {
		res.Status = "active"
		res.StartMs = resetAt - spanMs
		res.ResetMs = resetAt
		return res
	}
	if resetAt > 0 && resetAt <= nowMs {
		res.Status = "expired"
		res.StartMs = max(resetAt, nowMs-spanMs)
		return res
	}
	if isFull && updatedAt > 0 && updatedAt <= nowMs {
		res.Status = "unstarted"
		res.StartMs = updatedAt
	}
	return res
}

// AggregateEventsForAccount 按账号键与起止时间窗聚合请求数、Token、费用与缓存节约。
func AggregateEventsForAccount(
	events []spi.UsageEvent,
	acctKey string,
	startMs, endMs int64,
	rates []spi.PricingRate,
	pricingMode string,
	keyResolver func(spi.UsageEvent) string,
) WindowAggregateStats {
	var st WindowAggregateStats
	normKey := strings.ToLower(strings.TrimSpace(acctKey))
	if normKey == "" {
		return st
	}
	matcher := NewRateMatcher(rates)
	var savings float64
	for _, ev := range events {
		if strings.ToLower(strings.TrimSpace(ev.AccountEmail)) != normKey {
			continue
		}
		if ev.TimestampMs <= 0 || ev.TimestampMs < startMs || ev.TimestampMs > endMs {
			continue
		}
		if st.FirstEventMs == 0 || ev.TimestampMs < st.FirstEventMs {
			st.FirstEventMs = ev.TimestampMs
		}
		st.RequestCount++
		switch ev.Status {
		case "success":
			st.SuccessCount++
		case "error":
			st.ErrorCount++
		}
		st.InputTokens += ev.InputTokens
		st.CacheReadTokens += ev.CacheReadTokens
		st.OutputTokens += ev.OutputTokens
		st.TotalTokens += ev.InputTokens + ev.CacheReadTokens + ev.OutputTokens
		override := ""
		if keyResolver != nil {
			override = keyResolver(ev)
		}
		rate, hasRate := matcher.Resolve(ev, override, pricingMode)
		if ev.CostUsd != nil && !math.IsNaN(*ev.CostUsd) && !math.IsInf(*ev.CostUsd, 0) && *ev.CostUsd > 0 {
			st.CostUsd += *ev.CostUsd
		} else if hasRate {
			c := (float64(ev.InputTokens)*rate.Input + float64(ev.CacheReadTokens)*rate.Cache + float64(ev.OutputTokens)*rate.Output) / 1e6
			if !math.IsNaN(c) && !math.IsInf(c, 0) && c >= 0 {
				st.CostUsd += c
			} else if ev.Status != "error" {
				st.UnpricedCount++
			}
		} else if ev.Status != "error" {
			st.UnpricedCount++
		}
		if hasRate && ev.CacheReadTokens > 0 {
			if delta := rate.Input - rate.Cache; delta > 0 {
				savings += float64(ev.CacheReadTokens) * delta / 1e6
			}
		}
	}
	if totalIn := st.InputTokens + st.CacheReadTokens; totalIn > 0 {
		v := math.Round((float64(st.CacheReadTokens)/float64(totalIn)*100.0)*10) / 10
		st.CacheHitPercent = &v
	}
	st.CacheSavingsUsd = math.Round(savings*10000) / 10000
	st.CostUsd = math.Round(st.CostUsd*10000) / 10000
	return st
}

// ExpandRetryErrorEvents 将单条事件中附带的重试失败信息展开为独立错误明细行（去重于主错误）。
func ExpandRetryErrorEvents(ev spi.UsageEvent) []spi.UsageEvent {
	errs := analytics.RetryErrorList(ev)
	if len(errs) == 0 {
		return nil
	}
	out := make([]spi.UsageEvent, 0, len(errs))
	for i, msg := range errs {
		cp := ev
		cp.ID = fmt.Sprintf("%s#retry:%d", ev.ID, i+1)
		cp.Status = "error"
		cp.Error = msg
		cp.RetryErrors = nil
		cp.CacheAnomaly = nil
		out = append(out, cp)
	}
	return out
}

type scanEventsFP struct {
	sig  EventSignature
	head uint64
}

func scanEventsFingerprint(events []spi.UsageEvent) scanEventsFP {
	h := fnv.New64a()
	limit := min(len(events), 16)
	var buf [8]byte
	writeInt64 := func(v int64) {
		u := uint64(v)
		for i := range 8 {
			buf[i] = byte(u >> (i * 8))
		}
		_, _ = h.Write(buf[:])
	}
	for i := range limit {
		ev := events[i]
		_, _ = h.Write([]byte(ev.ID))
		_, _ = h.Write([]byte(ev.Status))
		writeInt64(ev.TimestampMs)
		writeInt64(ev.InputTokens)
		writeInt64(ev.CacheReadTokens)
		writeInt64(ev.OutputTokens)
	}
	return scanEventsFP{
		sig:  ComputeEventsSignature(events),
		head: h.Sum64(),
	}
}
