package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"motehalo/backend/internal/ai/automation/safety"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process"
)

const (
	emptyUndetectedReconcileTTL = 60 * time.Second
	fastOverviewMemoTTL         = 2 * time.Second
)

type fastOverviewCache struct {
	mu           sync.Mutex
	reconcileVer atomic.Uint64
	overviewRev  int64
	recVer       uint64
	at           time.Time
	snap         spi.OverviewSnapshot
	valid        bool
}

func (c *fastOverviewCache) bumpReconcile() {
	c.reconcileVer.Add(1)
}

func (c *fastOverviewCache) get(overviewRev int64) (spi.OverviewSnapshot, bool) {
	recVer := c.reconcileVer.Load()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.valid && c.overviewRev == overviewRev && c.recVer == recVer && time.Since(c.at) < fastOverviewMemoTTL {
		return c.snap, true
	}
	return spi.OverviewSnapshot{}, false
}

func (c *fastOverviewCache) put(overviewRev int64, snap spi.OverviewSnapshot) {
	recVer := c.reconcileVer.Load()
	c.mu.Lock()
	c.overviewRev = overviewRev
	c.recVer = recVer
	c.at = time.Now()
	c.snap = snap
	c.valid = true
	c.mu.Unlock()
}

func (r *Runtime) resolveClientReconcile(ctx context.Context, plug spi.PlatformPlugin, accs []spi.StoredAccount, activeID string, force bool) (spi.ClientStatus, string) {
	plat := plug.Descriptor().ID
	if !force {
		r.mu.RLock()
		c, ok := r.reconcileCache[plat]
		r.mu.RUnlock()
		if ok {
			ttl := reconcileCacheTTL
			if len(accs) == 0 && !c.status.Detected {
				ttl = emptyUndetectedReconcileTTL
			}
			if time.Since(c.at) < ttl {
				return c.status, c.matchedID
			}
		}
	}

	r.reconcileFlightMu.Lock()
	if !force {
		if existing, ok := r.reconcileFlight[plat]; ok {
			r.reconcileFlightMu.Unlock()
			select {
			case <-existing.done:
				return existing.status, existing.matchedID
			case <-ctx.Done():
				return spi.ClientStatus{Platform: plat, DisplayName: plug.Descriptor().DisplayName}, activeID
			}
		}
	}
	call := &reconcileFlightCall{done: make(chan struct{})}
	if !force {
		r.reconcileFlight[plat] = call
	}
	r.reconcileFlightMu.Unlock()

	defer func() {
		close(call.done)
		if !force {
			r.reconcileFlightMu.Lock()
			if r.reconcileFlight[plat] == call {
				delete(r.reconcileFlight, plat)
			}
			r.reconcileFlightMu.Unlock()
		}
	}()

	mu := r.Env.LockForPlatformSwitch(plat)
	locked := mu.TryLock()
	if locked {
		defer mu.Unlock()
	}
	status, matchedID := plug.ReconcileClient(ctx, accs, activeID)
	if !locked || r.Automation.HoldReconcile(plat, matchedID, status) {
		matchedID = ""
		status.ActiveAccountID, status.ActiveLabel, status.DiskMatched = "", "", false
	}
	call.status = status
	call.matchedID = matchedID
	if !locked || ctx.Err() != nil || r.Repo.GetActiveAccountID(ctx, plat) != activeID {
		return status, matchedID
	}

	r.mu.Lock()
	r.reconcileCache[plat] = cachedClientState{status: status, matchedID: matchedID, at: time.Now()}
	r.mu.Unlock()
	r.fastOvCache.bumpReconcile()
	if status.DiskMatched && matchedID != "" && matchedID != activeID {
		_ = r.Repo.SetActiveAccountID(ctx, plat, matchedID)
		r.InvalidateUsageCache(plat)
		if activeID != "" {
			r.RecordUsageDrift(plat, time.Now().UnixMilli())
			if r.Automation != nil && r.Automation.Safety != nil {
				ev := r.Automation.Safety.RecordExternalDrift(ctx, plat, plug.Descriptor().DisplayName, activeID, matchedID, accs, status)
				if r.Env != nil {
					r.Env.Broadcast("ai.externalDrift", ev)
				}
			}
		}
	}
	r.recordReconcileUsageTimeline(plug, plat, accs, matchedID)
	return status, matchedID
}

func resolveAccountTimelinePartition(plug spi.PlatformPlugin, acc spi.StoredAccount) string {
	part := strings.TrimSpace(acc.PartitionKey)
	if part == "" && plug != nil && len(plug.Descriptor().Partitions) > 0 {
		part = strings.TrimSpace(plug.ProjectAccount(acc, 0).PartitionKey)
	}
	return part
}

func (r *Runtime) recordReconcileUsageTimeline(plug spi.PlatformPlugin, plat string, accs []spi.StoredAccount, matchedID string) {
	if matchedID == "" {
		return
	}
	uc := spi.ResolveCapabilities(plug).Usage.Core
	if uc == nil {
		return
	}
	for _, a := range accs {
		if a.ID != matchedID {
			continue
		}
		part := resolveAccountTimelinePartition(plug, a)
		scope := spi.UsageTimelineScope(plat, part)
		scopeCount := len(accs)
		if part != "" {
			scopeCount = 0
			for _, other := range accs {
				if strings.EqualFold(resolveAccountTimelinePartition(plug, other), part) {
					scopeCount++
				}
			}
		}
		accKey := strings.TrimSpace(uc.UsageAccountKey(a))
		if accKey == "" || strings.EqualFold(accKey, "unknown") {
			return
		}
		r.RecordUsageTimeline(scope, accKey, time.Now().UnixMilli(), scopeCount)
		return
	}
}

func (r *Runtime) ReconcilePlatform(ctx context.Context, platformID string) {
	plug, ok := r.Plugin(platformID)
	if !ok {
		return
	}
	accs, _ := r.Repo.ListAccounts(ctx, plug.Descriptor().ID)
	activeID := r.Repo.GetActiveAccountID(ctx, plug.Descriptor().ID)
	r.resolveClientReconcile(ctx, plug, accs, activeID, true)
}

// IsPlatformClientRunning 优先复用对账缓存检查指定平台客户端进程是否活跃（避免空闲平台触发无意义网络刷新）。
func (r *Runtime) IsPlatformClientRunning(ctx context.Context, platformID string) bool {
	plug, ok := r.Plugin(platformID)
	if !ok {
		return false
	}
	plat := plug.Descriptor().ID
	r.mu.RLock()
	cached, hit := r.reconcileCache[plat]
	r.mu.RUnlock()
	if hit && time.Since(cached.at) < 30*time.Second {
		return cached.status.Running
	}
	accs, _ := r.Repo.ListAccounts(ctx, plat)
	activeID := r.Repo.GetActiveAccountID(ctx, plat)
	st, _ := r.resolveClientReconcile(ctx, plug, accs, activeID, false)
	return st.Running
}

// IsPlatformClientRunningFresh 绕过 30s 对账缓存与 OS 进程快照缓存，实时探测指定平台客户端运行态（供切号前判定与切后就绪探测）。
func (r *Runtime) IsPlatformClientRunningFresh(ctx context.Context, platformID string) bool {
	plug, ok := r.Plugin(platformID)
	if !ok {
		return false
	}
	process.InvalidateProcessSnapshotCache()
	plat := plug.Descriptor().ID
	accs, _ := r.Repo.ListAccounts(ctx, plat)
	activeID := r.Repo.GetActiveAccountID(ctx, plat)
	if plug.Descriptor().CredentialsOnly {
		return false
	}
	st, _ := plug.ReconcileClient(ctx, accs, activeID)
	return safety.ClientRunning(st, activeID)
}

func (r *Runtime) ReconcileAll(ctx context.Context) spi.OverviewSnapshot {
	r.InvalidateReconcileCache()
	plugins := r.AllPlugins()
	if len(plugins) > 0 {
		var wg sync.WaitGroup
		wg.Add(len(plugins))
		for _, plug := range plugins {
			go func(id string) {
				defer wg.Done()
				r.ReconcilePlatform(ctx, id)
			}(plug.Descriptor().ID)
		}
		wg.Wait()
	}
	ov := r.BuildOverview(ctx)
	r.BroadcastOverviewWith(ov)
	return ov
}

// BuildOverview 构建轻量级全平台聚合快照（仅含 AccountProjection，并行刷新客户端对账缓存）。
func (r *Runtime) BuildOverview(ctx context.Context) spi.OverviewSnapshot {
	return r.buildOverviewInternal(ctx, true)
}

// BuildOverviewFast 构建零外部进程探测的轻量聚合快照（供托盘菜单、任务栏监控条等同步热路径使用）。
func (r *Runtime) BuildOverviewFast(ctx context.Context) spi.OverviewSnapshot {
	rev := r.Repo.OverviewRevision()
	if cached, ok := r.fastOvCache.get(rev); ok && r.OAuth.Snapshot() == nil {
		return cached
	}
	ov := r.buildOverviewInternal(ctx, false)
	if ov.OAuthSession == nil {
		r.fastOvCache.put(ov.Revision, ov)
	}
	return ov
}

type overviewPlatData struct {
	desc     spi.PlatformDescriptor
	accs     []spi.StoredAccount
	activeID string
	client   spi.ClientStatus
}

func buildPublicAccountEnvelope(a spi.StoredAccount, proj spi.AccountProjection) spi.PublicAccountEnvelope {
	return spi.PublicAccountEnvelope{
		ID: a.ID, Platform: a.Platform, Identity: a.Identity, DisplayName: a.DisplayName,
		PartitionKey: a.PartitionKey, GroupID: a.GroupID, Tags: a.Tags, Notes: a.Notes,
		Priority: a.Priority, Status: a.Status, RequiresReauth: a.RequiresReauth,
		ReauthReason: a.ReauthReason, QuotaError: a.QuotaError,
		HasCredentials: strings.TrimSpace(a.CredentialsSealed) != "",
		Payload:        a.Payload, Quota: a.Quota, Projection: proj,
		CreatedAt: a.CreatedAt, LastUsedAt: a.LastUsedAt,
		LastSwitchedAt: a.LastSwitchedAt, LastRefreshedAt: a.LastRefreshedAt,
	}
}

func projectStoredAccount(plug spi.PlatformPlugin, a spi.StoredAccount, nowMs int64) spi.AccountProjection {
	proj := plug.ProjectAccount(a, nowMs)
	proj.GroupID = a.GroupID
	proj.Tags = a.Tags
	proj.Notes = a.Notes
	proj.Priority = a.Priority
	proj.LastUsedAt = a.LastUsedAt
	return proj
}

func (r *Runtime) populateOverviewClients(ctx context.Context, plugins []spi.PlatformPlugin, items []overviewPlatData, reconcileClients bool) {
	if reconcileClients && len(plugins) > 0 {
		var wg sync.WaitGroup
		wg.Add(len(plugins))
		for i, plug := range plugins {
			go func(idx int, p spi.PlatformPlugin) {
				defer wg.Done()
				client, matchedID := r.resolveClientReconcile(ctx, p, items[idx].accs, items[idx].activeID, false)
				items[idx].client = client
				if matchedID != "" {
					items[idx].activeID = matchedID
				}
			}(i, plug)
		}
		wg.Wait()
		return
	}
	r.mu.RLock()
	for i := range items {
		if c, ok := r.reconcileCache[items[i].desc.ID]; ok {
			items[i].client = c.status
			if c.matchedID != "" {
				items[i].activeID = c.matchedID
			}
		} else {
			items[i].client = spi.ClientStatus{Platform: items[i].desc.ID, DisplayName: items[i].desc.DisplayName}
		}
	}
	r.mu.RUnlock()
}

func (r *Runtime) buildOverviewInternal(ctx context.Context, reconcileClients bool) spi.OverviewSnapshot {
	nowMs := time.Now().UnixMilli()
	plugins := r.AllPlugins()
	gs := r.Repo.GetGlobalSettings(ctx)
	activeMap := r.Repo.ListActiveAccountIDs(ctx)

	items := make([]overviewPlatData, len(plugins))
	for i, plug := range plugins {
		d := plug.Descriptor()
		accs, _ := r.Repo.ListAccounts(ctx, d.ID)
		items[i] = overviewPlatData{desc: d, accs: accs, activeID: activeMap[d.ID]}
	}
	r.populateOverviewClients(ctx, plugins, items, reconcileClients)

	ov := spi.OverviewSnapshot{
		Revision: r.Repo.OverviewRevision(), Catalog: make([]spi.PlatformDescriptor, 0, len(plugins)),
		GlobalSettings: gs, Platforms: make([]spi.OverviewPlatformCard, 0, len(plugins)),
		RecycledCount: r.Repo.CountRecycled(ctx), OAuthSession: r.OAuth.Snapshot(),
		LiveQuotaLogPath: r.Automation.LiveQuotaLogPath(), UpdatedAtMs: nowMs,
	}
	for i, plug := range plugins {
		it := items[i]
		ov.Catalog = append(ov.Catalog, it.desc)
		if it.client.Detected {
			ov.DetectedClients++
		}
		projs := make([]spi.AccountProjection, len(it.accs))
		var activeEnv *spi.PublicAccountEnvelope
		for j, a := range it.accs {
			proj := projectStoredAccount(plug, a, nowMs)
			projs[j] = proj
			if it.activeID != "" && a.ID == it.activeID {
				env := buildPublicAccountEnvelope(a, proj)
				activeEnv = &env
			}
		}
		sum := plug.ProjectSummary(it.accs, it.activeID, nowMs)
		if sum.ActiveAccount != nil && sum.ActiveAccount.ID != "" && sum.ActiveAccount.ID != it.activeID {
			activeEnv = nil
		}
		ov.TotalAccounts += sum.Total
		ov.HealthyAccounts += sum.Healthy
		ov.AbnormalAccounts += sum.Abnormal
		groups, _ := r.Repo.ListGroups(ctx, it.desc.ID)
		ov.Platforms = append(ov.Platforms, spi.OverviewPlatformCard{
			Descriptor: it.desc, Revision: r.Repo.PlatformRevision(it.desc.ID), ActiveAccountID: it.activeID,
			ActiveEnvelope: activeEnv, Summary: sum, Client: it.client, Accounts: projs, Groups: groups,
		})
	}
	return ov
}

// BuildPlatformSnapshot 构建单个 AI 平台工作台的完整强类型数据切片。
func (r *Runtime) BuildPlatformSnapshot(ctx context.Context, platformID string) (spi.PlatformSnapshot, error) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	plug, ok := r.Plugin(plat)
	if !ok {
		return spi.PlatformSnapshot{}, fmt.Errorf("%s", i18n.T("ai.runtime.unregisteredPlatform", i18n.Vars{"platform": plat}))
	}
	nowMs := time.Now().UnixMilli()
	accs, _ := r.Repo.ListAccounts(ctx, plat)
	activeID := r.Repo.GetActiveAccountID(ctx, plat)
	client, matchedID := r.resolveClientReconcile(ctx, plug, accs, activeID, false)
	if matchedID != "" {
		activeID = matchedID
	}
	envelopes := make([]spi.PublicAccountEnvelope, len(accs))
	for i, a := range accs {
		envelopes[i] = buildPublicAccountEnvelope(a, projectStoredAccount(plug, a, nowMs))
	}

	rawCfg := r.resolveNormalizedPlatformSettings(ctx, plug, plat)
	cleanedProxies, platProxy := r.loadPlatformProxySnapshot(ctx, plat)
	var oauthSnap *spi.OAuthSessionView
	if s := r.OAuth.Snapshot(); s != nil && s.Platform == plat {
		oauthSnap = s
	}
	groups, _ := r.Repo.ListGroups(ctx, plat)
	tags, _ := r.Repo.ListTags(ctx, plat)
	wakeups, _ := r.Repo.ListWakeupTasks(ctx, plat)
	sum := plug.ProjectSummary(accs, activeID, nowMs)
	if sum.ActiveAccount != nil && sum.ActiveAccount.ID != "" && sum.ActiveAccount.ID != activeID {
		activeID = sum.ActiveAccount.ID
	}

	return spi.PlatformSnapshot{
		Platform: plat, Revision: r.Repo.PlatformRevision(plat), Descriptor: plug.Descriptor(),
		ActiveAccountID: activeID, Accounts: envelopes, Summary: sum,
		Client: client, Groups: groups, Tags: tags, Instances: r.Instances.List(ctx, plat), WakeupTasks: wakeups,
		PlatformSettings: rawCfg, GlobalSettings: r.Repo.GetGlobalSettings(ctx),
		ProxyProfiles: r.Proxy.ListProfiles(ctx), FingerprintProfiles: r.Fingerprint.ListProfiles(ctx),
		AccountProxies: cleanedProxies, AccountFingerprints: r.Repo.ListFingerprintBindingsByPlatform(ctx, plat),
		PlatformProxy: platProxy, OAuthSession: oauthSnap, LastTaskResume: r.Automation.LastTaskResume(plat),
		AutoSwitchView: r.Automation.BuildAutoSwitchRuntimeView(ctx, plat, accs, activeID, nowMs), UpdatedAtMs: nowMs,
	}, nil
}

func (r *Runtime) resolveNormalizedPlatformSettings(ctx context.Context, plug spi.PlatformPlugin, plat string) json.RawMessage {
	rawCfg := r.Repo.GetPlatformSettings(ctx, plat)
	if sc := spi.ResolveCapabilities(plug).Meta.Settings; sc != nil {
		if len(rawCfg) == 0 {
			rawCfg = sc.DefaultPlatformSettings()
		} else {
			rawCfg = sc.NormalizePlatformSettings(rawCfg)
		}
	}
	if len(rawCfg) == 0 {
		return json.RawMessage(`{}`)
	}
	return rawCfg
}

func (r *Runtime) loadPlatformProxySnapshot(ctx context.Context, plat string) (map[string]spi.ProxyBindingConfig, *spi.ProxyBindingConfig) {
	prefix := "account:" + plat + ":"
	accProxies := r.Repo.ListProxyBindingsByPrefix(ctx, prefix)
	cleanedProxies := make(map[string]spi.ProxyBindingConfig, len(accProxies))
	for k, v := range accProxies {
		cleanedProxies[strings.TrimPrefix(k, prefix)] = v
	}
	var platProxy *spi.ProxyBindingConfig
	if pb, exists := r.Repo.GetProxyBinding(ctx, "platform:"+plat); exists {
		cp := pb
		platProxy = &cp
	}
	return cleanedProxies, platProxy
}

func (r *Runtime) BroadcastPlatform(platformID string) {
	if r == nil || r.Env == nil {
		return
	}
	if snap, err := r.BuildPlatformSnapshot(context.Background(), platformID); err == nil {
		r.Env.Broadcast("ai.platform.updated", snap)
	}
}

func (r *Runtime) BroadcastOverview() {
	if r == nil {
		return
	}
	r.BroadcastOverviewWith(r.BuildOverview(context.Background()))
}

func (r *Runtime) BroadcastOverviewWith(ov spi.OverviewSnapshot) {
	if ov.OAuthSession == nil {
		r.fastOvCache.put(ov.Revision, ov)
	}
	if r.Env != nil {
		r.Env.Broadcast("ai.overview.updated", ov)
	}
	r.taskbarMu.RLock()
	obs := r.taskbarObserver
	r.taskbarMu.RUnlock()
	if obs != nil {
		obs(r.buildTaskbarQuotaForOverview(context.Background(), ov))
	}
}
