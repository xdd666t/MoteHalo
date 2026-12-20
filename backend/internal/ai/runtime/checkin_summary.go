package runtime

import (
	"context"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
)

// SummarizeCheckins 动态汇总所有支持每日签到的 AI 平台当日进度（严格零平台硬编码）。
func (r *Runtime) SummarizeCheckins(ctx context.Context) []contract.AICheckinPlatformSummary {
	if r == nil {
		return nil
	}
	nowMs := time.Now().UnixMilli()
	plugins := r.AllPlugins()
	out := make([]contract.AICheckinPlatformSummary, 0, len(plugins))

	for _, plug := range plugins {
		if spi.ResolveCapabilities(plug).Checkin.Checkin == nil {
			continue
		}
		desc := plug.Descriptor()
		accs, err := r.Repo.ListAccounts(ctx, desc.ID)
		if err != nil {
			continue
		}
		activeID := r.Repo.GetActiveAccountID(ctx, desc.ID)
		sum := plug.ProjectSummary(accs, activeID, nowMs)
		total := sum.CheckinCapable
		if total == 0 {
			for _, a := range accs {
				proj := plug.ProjectAccount(a, nowMs)
				if proj.CanCheckin {
					total++
				}
			}
		}
		checked := sum.CheckedIn
		if checked > total && total > 0 {
			checked = total
		}
		pending := total - checked
		if pending < 0 {
			pending = 0
		}

		var lastAt int64
		var lastMsg string
		if logs, lErr := r.Repo.ListCheckinLogs(ctx, desc.ID); lErr == nil && len(logs) > 0 {
			lastAt = logs[0].CreatedAt
			lastMsg = i18n.T("ai.runtime.checkinSummary", i18n.Vars{"ok": logs[0].SuccessCount, "already": logs[0].AlreadyCheckedCount, "fail": logs[0].FailedCount})
		}

		out = append(out, contract.AICheckinPlatformSummary{
			PlatformID:          desc.ID,
			DisplayName:         desc.DisplayName,
			ShortName:           spi.NonEmptyOr(desc.ShortName, desc.DisplayName),
			TotalAccounts:       total,
			CheckedInTodayCount: checked,
			PendingCount:        pending,
			LastCheckinAt:       lastAt,
			LastMessage:         lastMsg,
		})
	}
	return out
}

// TriggerPlatformCheckinAll 触发单个支持签到的 AI 平台全量账号签到，并返回最新摘要。
func (r *Runtime) TriggerPlatformCheckinAll(ctx context.Context, platformID string, trigger string) (contract.AICheckinPlatformSummary, error) {
	if r == nil {
		return contract.AICheckinPlatformSummary{}, fmt.Errorf("%s", i18n.T("ai.runtime.runtimeNotInit"))
	}
	pid := strings.ToLower(strings.TrimSpace(platformID))
	plug, ok := r.Plugin(pid)
	if !ok {
		return contract.AICheckinPlatformSummary{}, fmt.Errorf("%s", i18n.T("ai.runtime.platformNotFound", i18n.Vars{"platform": platformID}))
	}
	cc := spi.ResolveCapabilities(plug).Checkin.Checkin
	if cc == nil {
		return contract.AICheckinPlatformSummary{}, fmt.Errorf("%s", i18n.T("ai.runtime.platformCheckinDisabled", i18n.Vars{"name": plug.Descriptor().DisplayName}))
	}
	rec, err := cc.PerformCheckinAll(ctx, spi.NonEmptyOr(strings.TrimSpace(trigger), "freebies_overview"))
	if err != nil {
		return contract.AICheckinPlatformSummary{}, err
	}
	r.BroadcastPlatform(pid)
	r.BroadcastOverview()

	for _, item := range r.SummarizeCheckins(ctx) {
		if item.PlatformID == pid {
			if rec.CreatedAt > 0 {
				item.LastCheckinAt = rec.CreatedAt
			}
			item.LastMessage = i18n.T("ai.runtime.checkinSummary", i18n.Vars{"ok": rec.SuccessCount, "already": rec.AlreadyCheckedCount, "fail": rec.FailedCount})
			return item, nil
		}
	}
	desc := plug.Descriptor()
	return contract.AICheckinPlatformSummary{
		PlatformID:    desc.ID,
		DisplayName:   desc.DisplayName,
		ShortName:     spi.NonEmptyOr(desc.ShortName, desc.DisplayName),
		LastCheckinAt: rec.CreatedAt,
		LastMessage:   i18n.T("ai.runtime.checkinSummary", i18n.Vars{"ok": rec.SuccessCount, "already": rec.AlreadyCheckedCount, "fail": rec.FailedCount}),
	}, nil
}
