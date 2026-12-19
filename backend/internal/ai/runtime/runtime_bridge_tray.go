package runtime

import (
	"context"
	"strings"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/tray"
	"motehalo/backend/internal/core/contract"
)

// --- 托盘与任务栏桥接 ---

func (r *Runtime) TrayContribution() contract.TrayContribution { return r.Tray.TrayContribution() }
func (r *Runtime) HandleTrayAction(ctx context.Context, actionID string) (bool, error) {
	return r.Tray.HandleTrayAction(ctx, actionID)
}
func (r *Runtime) TrayRefreshTracePrefixes() []string { return r.Tray.TrayRefreshTracePrefixes() }

func (r *Runtime) SwitchAccountFromTray(ctx context.Context, platformID, accountID string) error {
	_, err := r.SwitchAccount(ctx, platformID, accountID, spi.SwitchOptions{
		Platform: platformID, AccountID: accountID, Trigger: "tray",
	})
	return err
}

func (r *Runtime) RefreshFromTray(ctx context.Context, scope string) error {
	r.TriggerRefreshAll(ctx, scope)
	return nil
}

func (r *Runtime) SetTaskbarQuotaObserver(fn func(contract.TaskbarAIQuotaSnapshot)) {
	r.taskbarMu.Lock()
	r.taskbarObserver = fn
	r.taskbarMu.Unlock()
}

func (r *Runtime) buildTaskbarQuotaForOverview(ctx context.Context, ov spi.OverviewSnapshot) contract.TaskbarAIQuotaSnapshot {
	return tray.BuildTaskbarQuotaSnapshotWith(ov, func(platformID, accountID string) (spi.PlatformPlugin, spi.StoredAccount, bool) {
		plug, ok := r.Plugin(platformID)
		if !ok || r.Repo == nil || accountID == "" {
			return nil, spi.StoredAccount{}, false
		}
		acc, found, err := r.Repo.GetAccount(ctx, platformID, accountID)
		if err != nil || !found {
			return nil, spi.StoredAccount{}, false
		}
		return plug, acc, true
	})
}

func (r *Runtime) BuildTaskbarQuotaSnapshot() contract.TaskbarAIQuotaSnapshot {
	ctx := context.Background()
	return r.buildTaskbarQuotaForOverview(ctx, r.BuildOverviewFast(ctx))
}

func (r *Runtime) NotifyPopoverPlatform(platformID string) {
	if r.Env != nil {
		r.Env.Broadcast("ai.popoverPlatform", map[string]any{
			"platform": strings.ToLower(strings.TrimSpace(platformID)),
		})
	}
}

func (r *Runtime) NotifyUsageWindowTarget(target contract.PlatformUsageWindowTarget) {
	if r.Env != nil {
		r.Env.Broadcast("ai.usageWindowTarget", target)
	}
}
