package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/automation"
	"motehalo/backend/internal/ai/automation/tasks"
	"motehalo/backend/internal/ai/runtime/accountdetail"
	"motehalo/backend/internal/ai/runtime/climanage"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
)

// RPCDeps 聚合 AI 微内核注册 RPC 时可选的桌面窗口宿主端口。
type RPCDeps struct {
	UsageWindowHost        contract.PlatformUsageWindowHost
	TaskbarHost            contract.TaskbarMonitorHost
	PersistTaskbarPlatform func(ctx context.Context, platform string)
	FocusMainWindow        func(platform string) error
	HidePopover            func()
	BaseURL                func() string
}

type platformParam struct{ Platform string `json:"platform"` }
type platformTargetParam struct {
	Platform string `json:"platform"`
	Target   string `json:"target"`
}
type platformIDParam struct {
	Platform string `json:"platform"`
	ID       string `json:"id"`
}
type idParam struct{ ID string `json:"id"` }

// RegisterRPC 向统一 JSON-RPC 服务器注册全部平台无关的 ai.* 路由，并挂载所有自定义平台专属路由。
func (r *Runtime) RegisterRPC(reg contract.RPCRegistrar, deps RPCDeps) {
	if r == nil || reg == nil {
		return
	}
	reg.AllowCORSHeaders(CoreContract().CORSHeaders...)

	var checkSnapshots func([]spi.SwitchHistoryEntry)
	if r.Automation != nil && r.Automation.Safety != nil {
		checkSnapshots = r.Automation.Safety.ApplySnapshotAvailability
	}
	r.registerSnapshotAndAccountRPC(reg)
	accountdetail.RegisterRPC(reg, r.Repo, r.Usage, r.Plugin, checkSnapshots)
	r.registerRefreshAndBatchRPC(reg)
	r.registerClientAndOAuthRPC(reg)
	r.registerCheckinAndTaxonomyRPC(reg)
	r.registerInfraRPC(reg)
	climanage.RegisterRPC(reg, r.Repo, r.AllPlugins)
	r.registerOpsRPC(reg, deps)

	for _, plug := range r.AllPlugins() {
		if cp := spi.ResolveCapabilities(plug).Meta.CustomRPC; cp != nil {
			if c := cp.Contract(); len(c.CORSHeaders) > 0 {
				reg.AllowCORSHeaders(c.CORSHeaders...)
			}
			cp.RegisterRPC(reg)
		}
	}
}

func (r *Runtime) registerSnapshotAndAccountRPC(reg contract.RPCRegistrar) {
	contract.HandleNoParams(reg, "ai.getOverview", func(ctx context.Context) (spi.OverviewSnapshot, error) {
		return r.BuildOverview(ctx), nil
	})
	contract.Handle(reg, "ai.getPlatformSnapshot", func(ctx context.Context, p platformParam) (spi.PlatformSnapshot, error) {
		return r.BuildPlatformSnapshot(ctx, p.Platform)
	})
	contract.HandleNoParams(reg, "ai.reconcileAll", func(ctx context.Context) (spi.OverviewSnapshot, error) {
		return r.ReconcileAll(ctx), nil
	})
	contract.Handle(reg, "ai.reconcilePlatform", func(ctx context.Context, p platformParam) (spi.PlatformSnapshot, error) {
		r.ReconcilePlatform(ctx, p.Platform)
		return r.BuildPlatformSnapshot(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.importLocal", func(ctx context.Context, p platformTargetParam) (spi.PlatformSnapshot, error) {
		if _, err := r.ImportLocal(ctx, p.Platform, p.Target); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		return r.BuildPlatformSnapshot(ctx, p.Platform)
	})
	contract.HandleNoParams(reg, "ai.importAllLocal", func(ctx context.Context) (map[string]any, error) {
		ov, count := r.ImportAllLocal(ctx)
		return map[string]any{"importedCount": count, "overview": ov}, nil
	})
	contract.Handle(reg, "ai.switchAccount", func(ctx context.Context, opts spi.SwitchOptions) (spi.SwitchResult, error) {
		return r.SwitchAccount(ctx, opts.Platform, opts.AccountID, opts)
	})
	contract.Handle(reg, "ai.refreshAccount", func(ctx context.Context, p struct {
		Platform string `json:"platform"`
		ID       string `json:"id"`
		Force    *bool  `json:"force"`
	}) (spi.PlatformSnapshot, error) {
		force := p.Force == nil || *p.Force
		return r.RefreshAccountImmediate(ctx, p.Platform, p.ID, force)
	})
}

func (r *Runtime) registerRefreshAndBatchRPC(reg contract.RPCRegistrar) {
	contract.Handle(reg, "ai.refreshAll", func(ctx context.Context, p struct {
		Scope        string    `json:"scope"`
		Force        *bool     `json:"force"`
		VisibleKeys  *[]string `json:"visibleKeys"`
		PriorityKeys *[]string `json:"priorityKeys"`
	}) (map[string]any, error) {
		force := p.Force == nil || *p.Force
		allTargets := r.collectRefreshAllTargets(ctx, p.Scope, force)
		visibleKeys := p.VisibleKeys
		if visibleKeys == nil {
			visibleKeys = p.PriorityKeys
		}
		if visibleKeys != nil {
			vis, hid := tasks.PartitionTargetsByVisibleOrder(allTargets, *visibleKeys)
			return map[string]any{"taskId": r.Automation.LaunchPhasedRefresh("refresh_all", vis, hid, force)}, nil
		}
		return map[string]any{"taskId": r.Automation.LaunchAsyncRefreshTargets("refresh_all", allTargets, force)}, nil
	})
	contract.Handle(reg, "ai.cancelTask", func(_ context.Context, p struct {
		TaskID string `json:"taskId"`
	}) (map[string]any, error) {
		return map[string]any{"ok": r.CancelTask(strings.TrimSpace(p.TaskID))}, nil
	})
	contract.Handle(reg, "ai.refreshActiveOnForeground", func(ctx context.Context, p struct {
		Scope string `json:"scope"`
	}) (map[string]any, error) {
		return map[string]any{"refreshed": r.Automation.RefreshActiveOnForeground(ctx, p.Scope)}, nil
	})
	contract.Handle(reg, "ai.recomputeLiveQuota", func(ctx context.Context, p platformParam) (map[string]any, error) {
		changed := r.Automation.RecomputeLiveQuota(ctx, p.Platform)
		if changed == nil {
			changed = []string{}
		}
		return map[string]any{"changedPlatforms": changed}, nil
	})
	contract.Handle(reg, "ai.batchRefresh", func(ctx context.Context, p struct {
		Platform string   `json:"platform"`
		IDs      []string `json:"ids"`
		Force    *bool    `json:"force"`
	}) (map[string]any, error) {
		force := p.Force == nil || *p.Force
		targets := r.collectBatchRefreshTargets(ctx, p.Platform, p.IDs)
		return map[string]any{"taskId": r.Automation.LaunchAsyncRefreshTargets("batch_refresh", targets, force)}, nil
	})
	r.registerAccountMutationRPC(reg)
}

func (r *Runtime) collectRefreshAllTargets(ctx context.Context, scope string, force bool) []automation.RefreshTarget {
	sc := strings.ToLower(strings.TrimSpace(scope))
	nowMs := time.Now().UnixMilli()
	var allTargets []automation.RefreshTarget
	manualAllCtx := spi.WithAutoRefreshSource(ctx, spi.RefreshSourceManualAll)
	for _, plug := range r.AllPlugins() {
		plat := plug.Descriptor().ID
		if sc != "" && sc != "all" && sc != plat {
			continue
		}
		accs, _ := r.Repo.ListAccounts(ctx, plat)
		rf := spi.ResolveCapabilities(plug).Meta.RefreshFilter
		for _, a := range accs {
			proj := plug.ProjectAccount(a, nowMs)
			if !proj.CanRefresh || (rf != nil && !rf.ShouldAutoRefreshAccount(manualAllCtx, a, force)) {
				continue
			}
			allTargets = append(allTargets, automation.RefreshTarget{
				Platform: plat, AccountID: a.ID,
				Label: spi.NonEmptyOr(proj.Title, spi.NonEmptyOr(a.DisplayName, a.Identity)),
			})
		}
	}
	return allTargets
}

func (r *Runtime) collectBatchRefreshTargets(ctx context.Context, platform string, ids []string) []automation.RefreshTarget {
	plat := strings.ToLower(strings.TrimSpace(platform))
	plug, hasPlug := r.Plugin(plat)
	nowMs := time.Now().UnixMilli()
	targets := make([]automation.RefreshTarget, 0, len(ids))
	for _, id := range ids {
		cleanID := strings.TrimSpace(id)
		if cleanID == "" {
			continue
		}
		label := cleanID
		if hasPlug {
			if acc, found, gErr := r.Repo.GetAccount(ctx, plat, cleanID); gErr == nil && found {
				proj := plug.ProjectAccount(acc, nowMs)
				if !proj.CanRefresh {
					continue
				}
				label = spi.NonEmptyOr(proj.Title, spi.NonEmptyOr(acc.DisplayName, acc.Identity))
			}
		}
		targets = append(targets, automation.RefreshTarget{Platform: plat, AccountID: cleanID, Label: label})
	}
	return targets
}

func (r *Runtime) registerAccountMutationRPC(reg contract.RPCRegistrar) {
	contract.Handle(reg, "ai.deleteAccounts", func(ctx context.Context, p struct {
		Platform string   `json:"platform"`
		IDs      []string `json:"ids"`
	}) (spi.PlatformSnapshot, error) {
		plug, ok := r.Plugin(p.Platform)
		if !ok {
			return spi.PlatformSnapshot{}, fmt.Errorf("%s", i18n.T("ai.runtime.unregisteredPlatform", i18n.Vars{"platform": p.Platform}))
		}
		if _, err := r.Repo.DeleteAccountsToRecycle(ctx, p.Platform, p.IDs, func(a spi.StoredAccount) (string, string) {
			proj := plug.ProjectAccount(a, 0)
			return spi.NonEmptyOr(proj.Title, a.Identity), proj.PlanLabel
		}); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		return r.NotifyAndReturnPlatformSnapshot(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.reorderAccounts", func(ctx context.Context, p struct {
		Platform   string   `json:"platform"`
		OrderedIDs []string `json:"orderedIds"`
	}) (spi.PlatformSnapshot, error) {
		if err := r.Repo.ReorderAccounts(ctx, p.Platform, p.OrderedIDs); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		return r.NotifyAndReturnPlatformSnapshot(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.updateAccountMeta", func(ctx context.Context, p struct {
		Platform string   `json:"platform"`
		ID       string   `json:"id"`
		GroupID  *string  `json:"groupId"`
		Tags     []string `json:"tags"`
		Notes    string   `json:"notes"`
	}) (spi.PlatformSnapshot, error) {
		if err := r.Repo.UpdateAccountMeta(ctx, p.Platform, p.ID, p.Notes, p.Tags, p.GroupID); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		return r.NotifyAndReturnPlatformSnapshot(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.batchUpdateTags", func(ctx context.Context, p struct {
		Platform string   `json:"platform"`
		IDs      []string `json:"ids"`
		Tags     []string `json:"tags"`
		Mode     string   `json:"mode"`
	}) (spi.PlatformSnapshot, error) {
		if err := r.Repo.BatchUpdateTags(ctx, p.Platform, p.IDs, p.Mode, p.Tags); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		return r.NotifyAndReturnPlatformSnapshot(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.batchAssignGroup", func(ctx context.Context, p struct {
		Platform string   `json:"platform"`
		IDs      []string `json:"ids"`
		GroupID  string   `json:"groupId"`
	}) (spi.PlatformSnapshot, error) {
		if err := r.Repo.BatchAssignGroup(ctx, p.Platform, p.IDs, p.GroupID); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		return r.NotifyAndReturnPlatformSnapshot(ctx, p.Platform)
	})
}

func (r *Runtime) registerClientAndOAuthRPC(reg contract.RPCRegistrar) {
	contract.Handle(reg, "ai.stopClient", func(ctx context.Context, p platformTargetParam) (spi.PlatformSnapshot, error) {
		plug, ok := r.Plugin(p.Platform)
		if !ok {
			return spi.PlatformSnapshot{}, fmt.Errorf("%s", i18n.T("ai.runtime.unregisteredPlatform", i18n.Vars{"platform": p.Platform}))
		}
		if err := plug.StopClient(ctx, p.Target); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		r.InvalidateReconcileCache()
		return r.BuildPlatformSnapshot(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.launchClient", func(ctx context.Context, p platformTargetParam) (spi.PlatformSnapshot, error) {
		plug, ok := r.Plugin(p.Platform)
		if !ok {
			return spi.PlatformSnapshot{}, fmt.Errorf("%s", i18n.T("ai.runtime.unregisteredPlatform", i18n.Vars{"platform": p.Platform}))
		}
		if err := plug.LaunchClient(ctx, p.Target); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		r.InvalidateReconcileCache()
		return r.BuildPlatformSnapshot(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.restartClient", func(ctx context.Context, p platformTargetParam) (spi.PlatformSnapshot, error) {
		plug, ok := r.Plugin(p.Platform)
		if !ok {
			return spi.PlatformSnapshot{}, fmt.Errorf("%s", i18n.T("ai.runtime.unregisteredPlatform", i18n.Vars{"platform": p.Platform}))
		}
		_ = plug.StopClient(ctx, p.Target)
		if err := plug.LaunchClient(ctx, p.Target); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		r.InvalidateReconcileCache()
		return r.BuildPlatformSnapshot(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.startOAuth", func(ctx context.Context, req spi.StartOAuthReq) (spi.OAuthSessionView, error) {
		plug, ok := r.Plugin(req.Platform)
		if !ok {
			return spi.OAuthSessionView{}, fmt.Errorf("%s", i18n.T("ai.runtime.unregisteredPlatform", i18n.Vars{"platform": req.Platform}))
		}
		oc := spi.ResolveCapabilities(plug).Auth.OAuth
		if oc == nil {
			return spi.OAuthSessionView{}, fmt.Errorf("%s", i18n.T("ai.runtime.platformNoOAuth", i18n.Vars{"platform": req.Platform}))
		}
		return oc.StartOAuth(ctx, req)
	})
	contract.Handle(reg, "ai.submitOAuthCallback", func(ctx context.Context, p struct {
		Platform    string `json:"platform"`
		LoginID     string `json:"loginId"`
		CallbackURL string `json:"callbackUrl"`
	}) (map[string]any, error) {
		plug, ok := r.Plugin(p.Platform)
		if !ok {
			return nil, fmt.Errorf("%s", i18n.T("ai.runtime.unregisteredPlatform", i18n.Vars{"platform": p.Platform}))
		}
		oc := spi.ResolveCapabilities(plug).Auth.OAuth
		if oc == nil {
			return nil, fmt.Errorf("%s", i18n.T("ai.runtime.platformNoOAuthCallback", i18n.Vars{"platform": p.Platform}))
		}
		if err := oc.SubmitOAuthCallback(ctx, p.LoginID, p.CallbackURL); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	contract.Handle(reg, "ai.cancelOAuth", func(_ context.Context, p struct {
		LoginID string `json:"loginId"`
	}) (map[string]any, error) {
		r.OAuth.Cancel(p.LoginID)
		for _, plug := range r.AllPlugins() {
			if oc := spi.ResolveCapabilities(plug).Auth.OAuth; oc != nil {
				oc.ClearPendingOAuth()
			}
		}
		return map[string]any{"ok": true}, nil
	})
}

func (r *Runtime) resolveCheckinAccount(ctx context.Context, platform, id string) (spi.CheckinCapable, spi.StoredAccount, context.Context, error) {
	plug, ok := r.Plugin(platform)
	if !ok {
		return nil, spi.StoredAccount{}, ctx, fmt.Errorf("%s", i18n.T("ai.runtime.unregisteredPlatform", i18n.Vars{"platform": platform}))
	}
	cc := spi.ResolveCapabilities(plug).Checkin.Checkin
	if cc == nil {
		return nil, spi.StoredAccount{}, ctx, fmt.Errorf("%s", i18n.T("ai.runtime.platformNoCheckin", i18n.Vars{"platform": platform}))
	}
	acc, found, err := r.Repo.GetAccount(ctx, platform, id)
	if err != nil || !found {
		return nil, spi.StoredAccount{}, ctx, errors.New(i18n.T("ai.runtime.accountNotFound"))
	}
	chkCtx := ctx
	if r.Proxy != nil {
		chkCtx = r.Proxy.WithAccountProxy(ctx, platform, acc.ID)
	}
	return cc, acc, chkCtx, nil
}

func (r *Runtime) registerCheckinAndTaxonomyRPC(reg contract.RPCRegistrar) {
	contract.Handle(reg, "ai.getCheckinStatus", func(ctx context.Context, p platformIDParam) (spi.CheckinState, error) {
		cc, acc, chkCtx, err := r.resolveCheckinAccount(ctx, p.Platform, p.ID)
		if err != nil {
			return spi.CheckinState{}, err
		}
		return cc.GetCheckinStatus(chkCtx, acc)
	})
	contract.Handle(reg, "ai.performCheckin", func(ctx context.Context, p platformIDParam) (map[string]any, error) {
		cc, acc, chkCtx, err := r.resolveCheckinAccount(ctx, p.Platform, p.ID)
		if err != nil {
			return nil, err
		}
		st, err := cc.PerformCheckin(chkCtx, acc)
		if err != nil {
			return nil, err
		}
		snap, _ := r.NotifyAndReturnPlatformSnapshot(ctx, p.Platform)
		return map[string]any{"state": st, "snapshot": snap}, nil
	})
	contract.Handle(reg, "ai.performCheckinAll", func(ctx context.Context, p struct {
		Platform string `json:"platform"`
		Trigger  string `json:"trigger"`
	}) (map[string]any, error) {
		plug, ok := r.Plugin(p.Platform)
		if !ok {
			return nil, fmt.Errorf("%s", i18n.T("ai.runtime.unregisteredPlatform", i18n.Vars{"platform": p.Platform}))
		}
		cc := spi.ResolveCapabilities(plug).Checkin.Checkin
		if cc == nil {
			return nil, fmt.Errorf("%s", i18n.T("ai.runtime.platformNoCheckin", i18n.Vars{"platform": p.Platform}))
		}
		logRec, err := cc.PerformCheckinAll(ctx, spi.NonEmptyOr(p.Trigger, "manual"))
		if err != nil {
			return nil, err
		}
		snap, _ := r.NotifyAndReturnPlatformSnapshot(ctx, p.Platform)
		return map[string]any{"log": logRec, "snapshot": snap}, nil
	})
	contract.Handle(reg, "ai.listCheckinLogs", func(ctx context.Context, p platformParam) ([]spi.CheckinLogRecord, error) {
		return r.Repo.ListCheckinLogs(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.clearCheckinLogs", func(ctx context.Context, p platformParam) (map[string]any, error) {
		if err := r.Repo.ClearCheckinLogs(ctx, p.Platform); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	contract.Handle(reg, "ai.upsertGroup", func(ctx context.Context, p struct {
		Platform string `json:"platform"`
		ID       string `json:"id"`
		Name     string `json:"name"`
	}) (spi.PlatformSnapshot, error) {
		if _, err := r.Repo.UpsertGroup(ctx, p.Platform, p.ID, p.Name); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		return r.NotifyAndReturnPlatformSnapshot(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.deleteGroup", func(ctx context.Context, p platformIDParam) (spi.PlatformSnapshot, error) {
		if err := r.Repo.DeleteGroup(ctx, p.ID); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		return r.NotifyAndReturnPlatformSnapshot(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.upsertTag", func(ctx context.Context, p struct {
		Platform string `json:"platform"`
		ID       string `json:"id"`
		Name     string `json:"name"`
	}) (spi.PlatformSnapshot, error) {
		if _, err := r.Repo.UpsertTag(ctx, p.Platform, p.ID, p.Name); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		return r.NotifyAndReturnPlatformSnapshot(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.deleteTag", func(ctx context.Context, p platformIDParam) (spi.PlatformSnapshot, error) {
		if err := r.Repo.DeleteTag(ctx, p.ID); err != nil {
			return spi.PlatformSnapshot{}, err
		}
		return r.NotifyAndReturnPlatformSnapshot(ctx, p.Platform)
	})
}
