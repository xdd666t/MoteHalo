package freebies

import (
	"context"
	"fmt"
	"math"
	"time"

	"motehalo/backend/internal/core/contract"
)

const (
	TrayActionOpenRadar      = "freebies:open"
	TrayActionCheckinAllDue  = "freebies:checkin_all"
	TrayActionRefreshFeedNow = "freebies:refresh_feeds"
)

var _ contract.TrayContributor = (*Runtime)(nil)

func (rt *Runtime) buildOverview(ctx context.Context, offers []OfferItem, keys []VaultKeyRecord) OverviewStats {
	now := time.Now()
	nowMs := now.UnixMilli()
	todayStr := now.In(beijingLocation()).Format("2006-01-02")

	ov := OverviewStats{
		Date:        todayStr,
		AIPlatforms: []contract.AICheckinPlatformSummary{},
	}

	if rt.aiCheckins != nil {
		if aiList := rt.aiCheckins.SummarizeCheckins(ctx); aiList != nil {
			ov.AIPlatforms = aiList
		}
	}

	for _, p := range ov.AIPlatforms {
		ov.TotalAllAccounts += p.TotalAccounts
		ov.DoneAllToday += p.CheckedInTodayCount
		ov.PendingAllToday += p.PendingCount
	}

	for _, o := range offers {
		if o.RemovedAt > 0 {
			continue
		}
		ov.ActiveOffersCount++
		ov.TotalCNYValue += o.CNYValue
		if o.DiffStatus == "new" {
			ov.NewOffersCount++
		}
		if o.ExpiringSoon {
			ov.ExpiringOffersCount++
		}
	}
	ov.TotalCNYValue = math.Round(ov.TotalCNYValue*10) / 10

	soonCutoff := nowMs + int64(7*24*time.Hour/time.Millisecond)
	ov.VaultKeysCount = len(keys)
	for _, k := range keys {
		if k.Status == "healthy" || k.Status == "expiring" {
			ov.VaultHealthyCount++
		}
		if k.ExpiresAt > nowMs && k.ExpiresAt <= soonCutoff {
			ov.VaultExpiringCount++
		}
	}
	return ov
}

// TrayContribution 向系统托盘贡献「羊毛雷达」AI 平台实时签到进度与一键补签入口。
func (rt *Runtime) TrayContribution() contract.TrayContribution {
	if rt == nil || rt.repo == nil {
		return contract.TrayContribution{}
	}
	ctx := context.Background()
	ov := rt.buildOverview(ctx, nil, nil)

	label := "羊毛雷达"
	var tips []string
	if ov.TotalAllAccounts > 0 {
		label = fmt.Sprintf("羊毛雷达 (%d/%d 已签)", ov.DoneAllToday, ov.TotalAllAccounts)
		tips = append(tips, fmt.Sprintf("AI 平台今日签到 %d/%d", ov.DoneAllToday, ov.TotalAllAccounts))
	}

	sub := []contract.TrayMenuItemSpec{
		{ID: "freebies-open", Label: "打开羊毛雷达工作台", ActionID: TrayActionOpenRadar},
		{ID: "freebies-checkin-all", Label: fmt.Sprintf("一键补签 AI 平台待签 (%d)", ov.PendingAllToday), ActionID: TrayActionCheckinAllDue},
		{ID: "freebies-refresh-feeds", Label: "立即同步全网羊毛情报", ActionID: TrayActionRefreshFeedNow},
	}

	return contract.TrayContribution{
		TooltipFragments: tips,
		Items: []contract.TrayMenuItemSpec{
			{ID: "freebies-sep", Separator: true},
			{ID: "freebies-root", Label: label, Submenu: sub},
		},
	}
}

func (rt *Runtime) HandleTrayAction(ctx context.Context, actionID string) (bool, error) {
	switch actionID {
	case TrayActionOpenRadar:
		if rt.navigateMain != nil {
			return true, rt.navigateMain("freebies", "overview")
		}
		return true, nil
	case TrayActionCheckinAllDue:
		go func() {
			runCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			_, _ = rt.RunAllDueCheckins(runCtx, "tray")
		}()
		return true, nil
	case TrayActionRefreshFeedNow:
		go func() {
			runCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			_, _ = rt.RefreshFeeds(runCtx, "", true)
		}()
		return true, nil
	default:
		return false, nil
	}
}
