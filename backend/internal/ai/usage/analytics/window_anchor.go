package analytics

import (
	"sort"
	"strings"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

// PresetShortLabel 返回账号卡片底部用量条的前置时段短标签。
func PresetShortLabel(preset string) string {
	switch strings.TrimSpace(preset) {
	case "today":
		return i18n.T("ai.usage.presetToday")
	case "24h":
		return "24h"
	case "yesterday":
		return i18n.T("ai.usage.presetYesterday")
	case "week":
		return i18n.T("ai.usage.presetWeek")
	case "30d":
		return i18n.T("ai.usage.preset30d")
	case "all":
		return i18n.T("ai.usage.presetAll")
	default:
		return i18n.T("ai.usage.presetCurrent")
	}
}

// WindowAnchorCandidate 描述单个账号已激活配额窗口的起点指纹（用于重装后历史归属恢复）。
type WindowAnchorCandidate struct {
	AccountKey    string
	PoolKey       string
	WindowStartMs int64
}

// MatchWindowStartAnchors 通过 5h/7d 官方配额窗口精确起点与本机未归属事件时间戳匹配，
// 跳过窗口起点间距 < 120s 的模糊候选以避免多号误归属，仅产出高置信度历史时间线锚点。
func MatchWindowStartAnchors(
	candidates []WindowAnchorCandidate,
	events []spi.UsageEvent,
	poolOfModel func(string) string,
) []spi.UsageTimelineHint {
	if len(candidates) == 0 || len(events) == 0 {
		return nil
	}
	const (
		ambiguityGapMs = 120_000
		matchWindowMs  = 90_000
		leadBufferMs   = 5_000
	)
	valid := make([]WindowAnchorCandidate, 0, len(candidates))
	for _, c := range candidates {
		k := strings.ToLower(strings.TrimSpace(c.AccountKey))
		if k == "" || c.WindowStartMs <= 0 {
			continue
		}
		valid = append(valid, WindowAnchorCandidate{
			AccountKey:    k,
			PoolKey:       strings.ToLower(strings.TrimSpace(c.PoolKey)),
			WindowStartMs: c.WindowStartMs,
		})
	}
	if len(valid) == 0 {
		return nil
	}

	unambiguous := filterUnambiguousAnchors(valid, ambiguityGapMs)
	var hints []spi.UsageTimelineHint
	for _, c := range unambiguous {
		bestDiff := int64(matchWindowMs + 1)
		bestTs := int64(0)
		for _, ev := range events {
			if ev.TimestampMs <= 0 || strings.TrimSpace(ev.AccountEmail) != "" {
				continue
			}
			if c.PoolKey != "" && poolOfModel != nil {
				if ep := strings.ToLower(strings.TrimSpace(poolOfModel(ev.Model))); ep != "" && ep != c.PoolKey {
					continue
				}
			}
			diff := absInt64(ev.TimestampMs - c.WindowStartMs)
			if diff <= matchWindowMs && diff < bestDiff {
				bestDiff = diff
				bestTs = ev.TimestampMs
			}
		}
		if bestTs > 0 {
			since := max(int64(1), bestTs-leadBufferMs)
			hints = append(hints, spi.UsageTimelineHint{
				AccountKey: c.AccountKey,
				SinceMs:    since,
				Source:     "window_fingerprint",
			})
		}
	}
	sort.Slice(hints, func(i, j int) bool { return hints[i].SinceMs < hints[j].SinceMs })
	return hints
}

func filterUnambiguousAnchors(valid []WindowAnchorCandidate, ambiguityGapMs int64) []WindowAnchorCandidate {
	unambiguous := make([]WindowAnchorCandidate, 0, len(valid))
	for i, c := range valid {
		ambiguous := false
		for j, other := range valid {
			if i == j || other.AccountKey == c.AccountKey {
				continue
			}
			if c.PoolKey != "" && other.PoolKey != "" && c.PoolKey != other.PoolKey {
				continue
			}
			if absInt64(c.WindowStartMs-other.WindowStartMs) < ambiguityGapMs {
				ambiguous = true
				break
			}
		}
		if !ambiguous {
			unambiguous = append(unambiguous, c)
		}
	}
	return unambiguous
}

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
