package risk

import (
	"strings"

	"motehalo/backend/internal/ai/spi"
)

// IsEpisodeKind 判断事件类型是否代表一次风控/受限/失效状态进入。
func IsEpisodeKind(kind string) bool {
	switch strings.TrimSpace(kind) {
	case spi.RiskKindTriggered, spi.RiskKindBanned, spi.RiskKindReauthRequired:
		return true
	default:
		return false
	}
}

// TruncateRunes 按 Unicode 字符数截断文本并清理多余换行，供同步摘要克制裁剪使用。
func TruncateRunes(raw string, maxRunes int) string {
	clean := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", " "), "\n", " "))
	if maxRunes <= 0 || clean == "" {
		return clean
	}
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	return strings.TrimSpace(string(runes[:maxRunes])) + "…"
}

// ToPortableEvent 将完整本机风控事件裁剪为克制的跨机同步载荷（剥离原始堆栈）。
func ToPortableEvent(ev spi.AccountRiskEvent, stripNote bool) spi.PortableRiskEvent {
	out := spi.PortableRiskEvent{
		ID:             strings.TrimSpace(ev.ID),
		Kind:           strings.TrimSpace(ev.Kind),
		ReasonCode:     strings.TrimSpace(ev.ReasonCode),
		Summary:        TruncateRunes(ev.Summary, spi.MaxSyncRiskSummaryRunes),
		Source:         spi.NonEmptyOr(ev.Source, spi.RiskSourceAuto),
		OccurredAt:     ev.OccurredAt,
		LastObservedAt: ev.LastObservedAt,
		ResolvedAt:     ev.ResolvedAt,
		UpdatedAt:      ev.UpdatedAt,
	}
	if !stripNote {
		out.Note = TruncateRunes(ev.Note, 240)
	}
	return out
}

// ComputeSummary 基于按时间倒序排列的风控时间线计算账号风控统计摘要。
func ComputeSummary(events []spi.AccountRiskEvent, nowMs int64) spi.AccountRiskSummary {
	var sum spi.AccountRiskSummary
	var latestAuto *spi.AccountRiskEvent
	for i := range events {
		ev := events[i]
		if IsEpisodeKind(ev.Kind) {
			sum.TotalRiskCount++
			if ev.OccurredAt > sum.LastRiskAt {
				sum.LastRiskAt = ev.OccurredAt
			}
		} else if ev.Kind == spi.RiskKindRecovered {
			sum.RecoveredCount++
			if ev.OccurredAt > sum.LastRecoveredAt {
				sum.LastRecoveredAt = ev.OccurredAt
			}
		}
		if latestAuto == nil && ev.Source != spi.RiskSourceManual && ev.Kind != spi.RiskKindManualNote {
			evCopy := ev
			latestAuto = &evCopy
		}
	}
	if latestAuto != nil && IsEpisodeKind(latestAuto.Kind) && latestAuto.ResolvedAt == 0 {
		sum.CurrentlyAtRisk = true
		sum.CurrentKind = latestAuto.Kind
		sum.CurrentReasonCode = latestAuto.ReasonCode
		sum.CurrentSummary = latestAuto.Summary
		sum.CurrentSinceAt = latestAuto.OccurredAt
		if nowMs > latestAuto.OccurredAt && latestAuto.OccurredAt > 0 {
			sum.CurrentDurationMs = nowMs - latestAuto.OccurredAt
		}
	}
	return sum
}
