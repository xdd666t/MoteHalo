package accountdetail

import (
	"context"
	"errors"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/spi/risk"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/i18n"
)

const (
	maxLocalSwitchRows  = 30
	maxLocalCheckinRows = 20
	maxLocalWakeupRows  = 20
)

// ObserveAccount 在刷新或导入写库后评估账号当前风控态并记录真实状态跃迁。
func ObserveAccount(ctx context.Context, repo *store.Repository, plug spi.PlatformPlugin, acc spi.StoredAccount, nowMs int64) {
	if repo == nil || plug == nil || strings.TrimSpace(acc.ID) == "" {
		return
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	proj := plug.ProjectAccount(acc, nowMs)
	sig := risk.ClassifyAccount(acc, proj)
	_, _ = repo.RecordAccountRiskTransition(ctx, plug.Descriptor().ID, acc.ID, sig, nowMs)
}

// SeedPlatformBaselines 为升级前已处于异常/风控态且尚无时间线的存量账号补录 1 条基线起始节点。
func SeedPlatformBaselines(ctx context.Context, repo *store.Repository, plug spi.PlatformPlugin) {
	if repo == nil || plug == nil {
		return
	}
	plat := strings.ToLower(strings.TrimSpace(plug.Descriptor().ID))
	accs, err := repo.ListAccounts(ctx, plat)
	if err != nil {
		return
	}
	nowMs := time.Now().UnixMilli()
	for _, acc := range accs {
		proj := plug.ProjectAccount(acc, nowMs)
		sig := risk.ClassifyAccount(acc, proj)
		if !sig.AtRisk {
			continue
		}
		observedAt := acc.LastRefreshedAt
		if observedAt <= 0 {
			observedAt = acc.CreatedAt
		}
		_, _ = repo.SeedAccountRiskBaseline(ctx, plat, acc.ID, sig, observedAt, nowMs)
	}
}

// GetDetail 聚合单个账号的风控统计摘要、完整风控时间线与纯本机活动记录。
func GetDetail(
	ctx context.Context,
	repo *store.Repository,
	usageEngine *usage.Engine,
	plug spi.PlatformPlugin,
	accountID string,
) (spi.AccountDetailView, error) {
	if repo == nil || plug == nil {
		return spi.AccountDetailView{}, errors.New(i18n.T("ai.runtime.detailNotReady"))
	}
	plat := strings.ToLower(strings.TrimSpace(plug.Descriptor().ID))
	aid := strings.TrimSpace(accountID)
	acc, found, err := repo.GetAccount(ctx, plat, aid)
	if err != nil {
		return spi.AccountDetailView{}, err
	}
	if !found {
		return spi.AccountDetailView{}, errors.New(i18n.T("ai.runtime.accountNotFound"))
	}

	nowMs := time.Now().UnixMilli()
	proj := plug.ProjectAccount(acc, nowMs)
	sig := risk.ClassifyAccount(acc, proj)
	if sig.AtRisk {
		observedAt := acc.LastRefreshedAt
		if observedAt <= 0 {
			observedAt = acc.CreatedAt
		}
		_, _ = repo.SeedAccountRiskBaseline(ctx, plat, aid, sig, observedAt, nowMs)
	}

	timeline, err := repo.ListAccountRiskEvents(ctx, plat, aid, spi.MaxLocalRiskEventsPerAccount)
	if err != nil {
		return spi.AccountDetailView{}, err
	}
	if timeline == nil {
		timeline = []spi.AccountRiskEvent{}
	}
	summary := risk.ComputeSummary(timeline, nowMs)
	if sig.AtRisk && !summary.CurrentlyAtRisk {
		summary.CurrentlyAtRisk = true
		summary.CurrentKind = sig.Kind
		summary.CurrentReasonCode = sig.ReasonCode
		summary.CurrentSummary = sig.Summary
	}

	localAct := collectLocalActivity(ctx, repo, usageEngine, plug, acc)
	return spi.AccountDetailView{
		Platform:      plat,
		AccountID:     aid,
		RiskSummary:   summary,
		RiskTimeline:  timeline,
		LocalActivity: localAct,
	}, nil
}

// AddManualEvent 补录手动时间线节点并返回最新账号详情视图。
func AddManualEvent(
	ctx context.Context,
	repo *store.Repository,
	usageEngine *usage.Engine,
	plug spi.PlatformPlugin,
	in spi.AddAccountRiskEventInput,
) (spi.AccountDetailView, error) {
	if _, err := repo.AddManualAccountRiskEvent(ctx, in, time.Now().UnixMilli()); err != nil {
		return spi.AccountDetailView{}, err
	}
	return GetDetail(ctx, repo, usageEngine, plug, in.AccountID)
}

// UpdateEventNote 更新单条风控事件备注并返回最新账号详情视图。
func UpdateEventNote(
	ctx context.Context,
	repo *store.Repository,
	usageEngine *usage.Engine,
	plug spi.PlatformPlugin,
	accountID, eventID, note string,
) (spi.AccountDetailView, error) {
	plat := strings.ToLower(strings.TrimSpace(plug.Descriptor().ID))
	if err := repo.UpdateAccountRiskEventNote(ctx, plat, accountID, eventID, note, time.Now().UnixMilli()); err != nil {
		return spi.AccountDetailView{}, err
	}
	return GetDetail(ctx, repo, usageEngine, plug, accountID)
}

// DeleteManualEvent 删除用户手动补录节点并返回最新账号详情视图。
func DeleteManualEvent(
	ctx context.Context,
	repo *store.Repository,
	usageEngine *usage.Engine,
	plug spi.PlatformPlugin,
	accountID, eventID string,
) (spi.AccountDetailView, error) {
	plat := strings.ToLower(strings.TrimSpace(plug.Descriptor().ID))
	if err := repo.DeleteManualAccountRiskEvent(ctx, plat, accountID, eventID); err != nil {
		return spi.AccountDetailView{}, err
	}
	return GetDetail(ctx, repo, usageEngine, plug, accountID)
}

func collectLocalActivity(
	ctx context.Context,
	repo *store.Repository,
	usageEngine *usage.Engine,
	plug spi.PlatformPlugin,
	acc spi.StoredAccount,
) spi.AccountLocalActivity {
	plat := strings.ToLower(strings.TrimSpace(plug.Descriptor().ID))
	act := spi.AccountLocalActivity{
		SwitchHistory: collectAccountSwitchHistory(ctx, repo, plat, acc.ID),
		CheckinLogs:   collectAccountCheckinLogs(ctx, repo, plat, acc.ID),
		WakeupHistory: collectAccountWakeupHistory(ctx, repo, plat, acc.ID),
	}
	if usageEngine != nil && plug.Descriptor().SupportsUsage {
		if resp, err := usageEngine.GetSummaries(ctx, plat, false); err == nil {
			act.UsageSummary = lookupAccountUsageSummary(resp.Summaries, acc)
		}
	}
	return act
}

func collectAccountSwitchHistory(ctx context.Context, repo *store.Repository, plat, accountID string) []spi.SwitchHistoryEntry {
	all, err := repo.ListSwitchHistory(ctx, plat)
	if err != nil {
		return []spi.SwitchHistoryEntry{}
	}
	out := make([]spi.SwitchHistoryEntry, 0, min(len(all), maxLocalSwitchRows))
	for _, h := range all {
		if h.AccountID != accountID {
			continue
		}
		out = append(out, h)
		if len(out) >= maxLocalSwitchRows {
			break
		}
	}
	return out
}

func collectAccountCheckinLogs(ctx context.Context, repo *store.Repository, plat, accountID string) []spi.AccountCheckinItem {
	logs, err := repo.ListCheckinLogs(ctx, plat)
	if err != nil {
		return []spi.AccountCheckinItem{}
	}
	out := make([]spi.AccountCheckinItem, 0, maxLocalCheckinRows)
	for _, rec := range logs {
		for _, entry := range rec.Entries {
			if entry.AccountID != accountID {
				continue
			}
			out = append(out, spi.AccountCheckinItem{
				ID:        rec.ID + "_" + entry.AccountID,
				Trigger:   rec.Trigger,
				Status:    entry.Status,
				Message:   entry.Message,
				CreatedAt: rec.CreatedAt,
			})
			if len(out) >= maxLocalCheckinRows {
				return out
			}
		}
	}
	return out
}

func collectAccountWakeupHistory(ctx context.Context, repo *store.Repository, plat, accountID string) []spi.WakeupHistoryEntry {
	tasks, _ := repo.ListWakeupTasks(ctx, plat)
	allowedTasks := make(map[string]bool, len(tasks))
	for _, t := range tasks {
		if len(t.AccountIDs) == 0 || containsString(t.AccountIDs, accountID) {
			allowedTasks[t.ID] = true
		}
	}
	history, err := repo.ListWakeupHistory(ctx, plat)
	if err != nil {
		return []spi.WakeupHistoryEntry{}
	}
	out := make([]spi.WakeupHistoryEntry, 0, maxLocalWakeupRows)
	for _, h := range history {
		if len(allowedTasks) > 0 && !allowedTasks[h.TaskID] {
			continue
		}
		out = append(out, h)
		if len(out) >= maxLocalWakeupRows {
			break
		}
	}
	return out
}

func lookupAccountUsageSummary(summaries map[string]spi.AccountUsageSummary, acc spi.StoredAccount) *spi.AccountUsageSummary {
	if len(summaries) == 0 {
		return nil
	}
	for _, key := range []string{acc.ID, acc.Identity, strings.ToLower(strings.TrimSpace(acc.Identity))} {
		if key == "" {
			continue
		}
		if s, ok := summaries[key]; ok {
			copyS := s
			return &copyS
		}
	}
	return nil
}

func containsString(items []string, target string) bool {
	for _, s := range items {
		if strings.TrimSpace(s) == target {
			return true
		}
	}
	return false
}
