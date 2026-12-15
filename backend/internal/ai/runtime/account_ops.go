package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/automation"
	"mote/backend/internal/ai/spi"
)

// --- 核心业务编排：刷新、切号、本地导入 ---

func (r *Runtime) RefreshAccount(ctx context.Context, platformID, accountID string, force bool) error {
	_, err := r.refreshAccountInternal(ctx, platformID, accountID, force, false)
	return err
}

// RefreshAccountImmediate 立即刷新单个指定账号并单次构建返回最新平台快照，
// 跳过非强制飞行合并，并将次级用量同步与全平台总览广播异步化以消除手动刷新延迟。
func (r *Runtime) RefreshAccountImmediate(ctx context.Context, platformID, accountID string, force bool) (spi.PlatformSnapshot, error) {
	return r.refreshAccountInternal(ctx, platformID, accountID, force, true)
}

func (r *Runtime) refreshAccountInternal(ctx context.Context, platformID, accountID string, force, returnSnap bool) (spi.PlatformSnapshot, error) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	plug, ok := r.Plugin(plat)
	if !ok {
		return spi.PlatformSnapshot{}, fmt.Errorf("未注册的 AI 平台: %s", plat)
	}
	key := plat + ":" + accountID
	if force {
		key += ":force"
	}
	var builtSnap spi.PlatformSnapshot
	var hasSnap bool
	err := r.Env.DoSingleFlight(ctx, key, func() error {
		mu := r.Env.LockForAccount(plat, accountID)
		mu.Lock()

		acc, found, err := r.Repo.GetAccount(ctx, plat, accountID)
		if err != nil {
			mu.Unlock()
			return err
		}
		if !found {
			mu.Unlock()
			return errors.New("账号不存在")
		}
		prevQuota := append(json.RawMessage(nil), acc.Quota...)
		prevAnchor := acc.LastRefreshedAt

		proxyCtx := r.Proxy.WithAccountProxy(ctx, plat, acc.ID)
		mut, refErr := plug.RefreshAccount(proxyCtx, acc, force)
		if refErr != nil {
			msg := refErr.Error()
			errMut := mut
			// 错误分支绝不覆写既有历史配额快照，但必须保留插件已轮转的新凭据密文、Payload 与重登/状态标记。
			errMut.Quota = nil
			if errMut.QuotaError == nil {
				errMut.QuotaError = &msg
			}
			_, _ = r.Repo.ApplyAccountMutation(ctx, plat, acc.ID, errMut)
			mu.Unlock()
			if force || returnSnap {
				r.BroadcastPlatform(plat)
				r.spawnBg(func(_ context.Context) { r.BroadcastOverview() })
			} else {
				r.NotifyPlatformChanged(plat)
			}
			return refErr
		}
		updated, saveErr := r.Repo.ApplyAccountMutation(ctx, plat, acc.ID, mut)
		mu.Unlock()
		if saveErr != nil {
			return saveErr
		}
		if force || returnSnap {
			if snap, sErr := r.BuildPlatformSnapshot(ctx, plat); sErr == nil {
				builtSnap = snap
				hasSnap = true
				if r.Env != nil {
					r.Env.Broadcast("ai.platform.updated", snap)
				}
			}
			r.spawnBg(func(bgCtx context.Context) {
				if bgCtx.Err() != nil {
					return
				}
				if r.Usage != nil {
					r.Usage.OnQuotaUpdated(bgCtx, plat, updated, prevQuota, prevAnchor)
					r.Usage.InvalidateScanCache(plat)
				}
				r.BroadcastUsageUpdated(plat)
				if bgCtx.Err() != nil {
					return
				}
				r.BroadcastOverview()
			})
			return nil
		}
		if r.Usage != nil {
			r.Usage.OnQuotaUpdated(ctx, plat, updated, prevQuota, prevAnchor)
			r.Usage.InvalidateScanCache(plat)
		}
		r.BroadcastUsageUpdated(plat)
		r.NotifyPlatformChanged(plat)
		return nil
	})
	if err != nil {
		return spi.PlatformSnapshot{}, err
	}
	if !returnSnap {
		return spi.PlatformSnapshot{}, nil
	}
	if hasSnap {
		return builtSnap, nil
	}
	return r.BuildPlatformSnapshot(ctx, plat)
}

func (r *Runtime) TriggerRefreshAll(ctx context.Context, scope string) {
	sc := strings.ToLower(strings.TrimSpace(scope))
	nowMs := time.Now().UnixMilli()
	var targets []automation.RefreshTarget
	manualAllCtx := spi.WithAutoRefreshSource(ctx, spi.RefreshSourceManualAll)
	for _, plug := range r.AllPlugins() {
		plat := plug.Descriptor().ID
		if sc != "" && sc != "all" && sc != plat {
			continue
		}
		accs, _ := r.Repo.ListAccounts(ctx, plat)
		rf := spi.ResolveCapabilities(plug).Meta.RefreshFilter
		hasFilter := rf != nil
		for _, a := range accs {
			proj := plug.ProjectAccount(a, nowMs)
			if !proj.CanRefresh {
				continue
			}
			if hasFilter && !rf.ShouldAutoRefreshAccount(manualAllCtx, a, true) {
				continue
			}
			targets = append(targets, automation.RefreshTarget{
				Platform:  plat,
				AccountID: a.ID,
				Label:     spi.NonEmptyOr(proj.Title, spi.NonEmptyOr(a.DisplayName, a.Identity)),
			})
		}
	}
	r.Automation.LaunchAsyncRefreshTargets("refresh_all", targets, true)
}

// TriggerRefreshAccounts 仅定向刷新指定平台下给定的账号 ID 列表（如导入入库后仅刷新刚导入的账号，不触发全量刷新）。
func (r *Runtime) TriggerRefreshAccounts(ctx context.Context, accountsByPlatform map[string][]string) {
	if len(accountsByPlatform) == 0 {
		return
	}
	nowMs := time.Now().UnixMilli()
	var targets []automation.RefreshTarget
	for _, plug := range r.AllPlugins() {
		plat := plug.Descriptor().ID
		rawIDs := accountsByPlatform[plat]
		if len(rawIDs) == 0 {
			continue
		}
		seen := make(map[string]bool, len(rawIDs))
		for _, rawID := range rawIDs {
			cleanID := strings.TrimSpace(rawID)
			if cleanID == "" || seen[cleanID] {
				continue
			}
			seen[cleanID] = true
			acc, found, err := r.Repo.GetAccount(ctx, plat, cleanID)
			if err != nil || !found {
				continue
			}
			proj := plug.ProjectAccount(acc, nowMs)
			if !proj.CanRefresh {
				continue
			}
			targets = append(targets, automation.RefreshTarget{
				Platform:  plat,
				AccountID: acc.ID,
				Label:     spi.NonEmptyOr(proj.Title, spi.NonEmptyOr(acc.DisplayName, acc.Identity)),
			})
		}
	}
	if len(targets) == 0 {
		return
	}
	r.Automation.LaunchAsyncRefreshTargets("batch_refresh", targets, true)
}

func (r *Runtime) SwitchAccount(ctx context.Context, platformID, accountID string, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	plug, ok := r.Plugin(plat)
	if !ok {
		return spi.SwitchResult{}, fmt.Errorf("未注册的 AI 平台: %s", plat)
	}
	swMu := r.Env.LockForPlatformSwitch(plat)
	swMu.Lock()
	defer swMu.Unlock()

	acc, found, err := r.Repo.GetAccount(ctx, plat, accountID)
	if err != nil {
		return spi.SwitchResult{}, err
	}
	if !found {
		return spi.SwitchResult{}, errors.New("目标账号不存在")
	}
	opts.Platform = plat
	opts.AccountID = acc.ID
	if opts.Trigger == "" {
		opts.Trigger = "manual"
	}

	swCtx := ctx
	if r.Proxy != nil {
		swCtx = r.Proxy.WithAccountProxy(ctx, plat, acc.ID)
	}
	res, err := plug.SwitchAccount(swCtx, acc, opts)
	if err != nil {
		return spi.SwitchResult{}, err
	}
	// The client has already switched. Finish local bookkeeping even if the caller has left.
	commitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	defer func() {
		r.InvalidateReconcileCache()
		r.NotifyPlatformChanged(plat)
	}()
	if err := r.Repo.RecordAccountSwitch(commitCtx, plat, acc.ID); err != nil {
		return spi.SwitchResult{}, fmt.Errorf("%w: %w", spi.ErrSwitchStateNotSaved, err)
	}
	if r.Automation != nil && !strings.EqualFold(strings.TrimSpace(opts.Trigger), "auto") {
		r.Automation.OnManualSwitch(plat, acc.ID)
	}
	if r.Automation != nil && r.Automation.Safety != nil {
		label := spi.NonEmptyOr(res.AccountLabel, spi.NonEmptyOr(acc.DisplayName, acc.Identity))
		r.Automation.Safety.RecordHistory(commitCtx, spi.SwitchHistoryEntry{
			Platform:      plat,
			AccountID:     acc.ID,
			AccountLabel:  label,
			Trigger:       spi.NonEmptyOr(opts.Trigger, "manual"),
			Reason:        strings.TrimSpace(opts.AutoReason),
			WrittenTarget: res.WrittenTarget,
			SnapshotID:    res.SnapshotID,
			CreatedAt:     time.Now().UnixMilli(),
		})
	}
	if uc := spi.ResolveCapabilities(plug).Usage.Core; uc != nil {
		accs, _ := r.Repo.ListAccounts(commitCtx, plat)
		scope := plat
		if acc.PartitionKey != "" {
			scope = acc.PartitionKey
		}
		r.RecordUsageTimeline(scope, uc.UsageAccountKey(acc), time.Now().UnixMilli(), len(accs))
	}
	return res, nil
}

func (r *Runtime) ImportLocal(ctx context.Context, platformID, target string) ([]spi.StoredAccount, error) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	plug, ok := r.Plugin(plat)
	if !ok {
		return nil, fmt.Errorf("未注册的 AI 平台: %s", plat)
	}
	cmds, err := plug.ImportLocal(ctx, target)
	if err != nil {
		return nil, err
	}
	out := make([]spi.StoredAccount, 0, len(cmds))
	for _, cmd := range cmds {
		cmd.Platform = plat
		acc, _, uErr := r.Repo.UpsertAccount(ctx, cmd)
		if uErr == nil {
			out = append(out, acc)
		}
	}
	r.InvalidateReconcileCache()
	r.NotifyPlatformChanged(plat)
	return out, nil
}

func (r *Runtime) ImportAllLocal(ctx context.Context) (spi.OverviewSnapshot, int) {
	plugins := r.AllPlugins()
	type importRes struct {
		plat string
		cmds []spi.UpsertAccountCmd
	}
	results := make([]importRes, len(plugins))
	if len(plugins) > 0 {
		var wg sync.WaitGroup
		wg.Add(len(plugins))
		for i, plug := range plugins {
			go func(idx int, p spi.PlatformPlugin) {
				defer wg.Done()
				cmds, err := p.ImportLocal(ctx, "")
				if err == nil && len(cmds) > 0 {
					results[idx] = importRes{plat: p.Descriptor().ID, cmds: cmds}
				}
			}(i, plug)
		}
		wg.Wait()
	}

	imported := 0
	for _, res := range results {
		for _, cmd := range res.cmds {
			cmd.Platform = res.plat
			if _, _, uErr := r.Repo.UpsertAccount(ctx, cmd); uErr == nil {
				imported++
			}
		}
	}
	r.InvalidateReconcileCache()
	ov := r.BuildOverview(ctx)
	r.BroadcastOverviewWith(ov)
	if len(plugins) > 0 {
		var bwg sync.WaitGroup
		bwg.Add(len(plugins))
		for _, plug := range plugins {
			go func(id string) {
				defer bwg.Done()
				r.BroadcastPlatform(id)
			}(plug.Descriptor().ID)
		}
		bwg.Wait()
	}
	return ov, imported
}
