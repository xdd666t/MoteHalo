package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/process"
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

	status, matchedID := plug.ReconcileClient(ctx, accs, activeID)
	call.status = status
	call.matchedID = matchedID

	r.mu.Lock()
	r.reconcileCache[plat] = cachedClientState{status: status, matchedID: matchedID, at: time.Now()}
	r.mu.Unlock()
	r.fastOvCache.bumpReconcile()
	if matchedID != "" && matchedID != activeID {
		_ = r.Repo.SetActiveAccountID(ctx, plat, matchedID)
	}
	if matchedID != "" {
		if uc := spi.ResolveCapabilities(plug).Usage.Core; uc != nil {
			for _, a := range accs {
				if a.ID == matchedID {
					scope := plat
					scopeCount := len(accs)
					if a.PartitionKey != "" {
						scope = a.PartitionKey
						scopeCount = 0
						for _, other := range accs {
							if other.PartitionKey == a.PartitionKey {
								scopeCount++
							}
						}
					}
					r.RecordUsageTimeline(scope, uc.UsageAccountKey(a), time.Now().UnixMilli(), scopeCount)
					break
				}
			}
		}
	}
	return status, matchedID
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
	st, _ := r.resolveClientReconcile(ctx, plug, accs, activeID, true)
	return st.Running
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

func (r *Runtime) buildOverviewInternal(ctx context.Context, reconcileClients bool) spi.OverviewSnapshot {
	nowMs := time.Now().UnixMilli()
	plugins := r.AllPlugins()
	gs := r.Repo.GetGlobalSettings(ctx)
	activeMap := r.Repo.ListActiveAccountIDs(ctx)

	type platData struct {
		desc     spi.PlatformDescriptor
		accs     []spi.StoredAccount
		activeID string
		client   spi.ClientStatus
	}
	items := make([]platData, len(plugins))
	for i, plug := range plugins {
		d := plug.Descriptor()
		accs, _ := r.Repo.ListAccounts(ctx, d.ID)
		items[i] = platData{
			desc:     d,
			accs:     accs,
			activeID: activeMap[d.ID],
		}
	}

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
	} else {
		r.mu.RLock()
		for i := range items {
			if c, ok := r.reconcileCache[items[i].desc.ID]; ok {
				items[i].client = c.status
				if c.matchedID != "" {
					items[i].activeID = c.matchedID
				}
			} else {
				items[i].client = spi.ClientStatus{
					Platform:    items[i].desc.ID,
					DisplayName: items[i].desc.DisplayName,
				}
			}
		}
		r.mu.RUnlock()
	}

	ov := spi.OverviewSnapshot{
		Revision:         r.Repo.OverviewRevision(),
		Catalog:          make([]spi.PlatformDescriptor, 0, len(plugins)),
		GlobalSettings:   gs,
		Platforms:        make([]spi.OverviewPlatformCard, 0, len(plugins)),
		RecycledCount:    r.Repo.CountRecycled(ctx),
		OAuthSession:     r.OAuth.Snapshot(),
		LiveQuotaLogPath: r.Automation.LiveQuotaLogPath(),
		UpdatedAtMs:      nowMs,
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
			proj := plug.ProjectAccount(a, nowMs)
			proj.GroupID = a.GroupID
			proj.Tags = a.Tags
			proj.Notes = a.Notes
			proj.Priority = a.Priority
			proj.LastUsedAt = a.LastUsedAt
			projs[j] = proj
			if it.activeID != "" && a.ID == it.activeID {
				env := spi.PublicAccountEnvelope{
					ID:              a.ID,
					Platform:        a.Platform,
					Identity:        a.Identity,
					DisplayName:     a.DisplayName,
					PartitionKey:    a.PartitionKey,
					GroupID:         a.GroupID,
					Tags:            a.Tags,
					Notes:           a.Notes,
					Priority:        a.Priority,
					Status:          a.Status,
					RequiresReauth:  a.RequiresReauth,
					ReauthReason:    a.ReauthReason,
					QuotaError:      a.QuotaError,
					HasCredentials:  strings.TrimSpace(a.CredentialsSealed) != "",
					Payload:         a.Payload,
					Quota:           a.Quota,
					Projection:      proj,
					CreatedAt:       a.CreatedAt,
					LastUsedAt:      a.LastUsedAt,
					LastSwitchedAt:  a.LastSwitchedAt,
					LastRefreshedAt: a.LastRefreshedAt,
				}
				activeEnv = &env
			}
		}
		sum := plug.ProjectSummary(it.accs, it.activeID, nowMs)
		ov.TotalAccounts += sum.Total
		ov.HealthyAccounts += sum.Healthy
		ov.AbnormalAccounts += sum.Abnormal

		groups, _ := r.Repo.ListGroups(ctx, it.desc.ID)
		ov.Platforms = append(ov.Platforms, spi.OverviewPlatformCard{
			Descriptor:      it.desc,
			Revision:        r.Repo.PlatformRevision(it.desc.ID),
			ActiveAccountID: it.activeID,
			ActiveEnvelope:  activeEnv,
			Summary:         sum,
			Client:          it.client,
			Accounts:        projs,
			Groups:          groups,
		})
	}
	return ov
}

// BuildPlatformSnapshot 构建单个 AI 平台工作台的完整强类型数据切片。
func (r *Runtime) BuildPlatformSnapshot(ctx context.Context, platformID string) (spi.PlatformSnapshot, error) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	plug, ok := r.Plugin(plat)
	if !ok {
		return spi.PlatformSnapshot{}, fmt.Errorf("未注册的 AI 平台: %s", plat)
	}
	nowMs := time.Now().UnixMilli()
	d := plug.Descriptor()
	accs, _ := r.Repo.ListAccounts(ctx, plat)
	activeID := r.Repo.GetActiveAccountID(ctx, plat)
	client, matchedID := r.resolveClientReconcile(ctx, plug, accs, activeID, false)
	if matchedID != "" {
		activeID = matchedID
	}

	envelopes := make([]spi.PublicAccountEnvelope, len(accs))
	for i, a := range accs {
		proj := plug.ProjectAccount(a, nowMs)
		proj.GroupID = a.GroupID
		proj.Tags = a.Tags
		proj.Notes = a.Notes
		proj.Priority = a.Priority
		proj.LastUsedAt = a.LastUsedAt
		envelopes[i] = spi.PublicAccountEnvelope{
			ID:              a.ID,
			Platform:        a.Platform,
			Identity:        a.Identity,
			DisplayName:     a.DisplayName,
			PartitionKey:    a.PartitionKey,
			GroupID:         a.GroupID,
			Tags:            a.Tags,
			Notes:           a.Notes,
			Priority:        a.Priority,
			Status:          a.Status,
			RequiresReauth:  a.RequiresReauth,
			ReauthReason:    a.ReauthReason,
			QuotaError:      a.QuotaError,
			HasCredentials:  strings.TrimSpace(a.CredentialsSealed) != "",
			Payload:         a.Payload,
			Quota:           a.Quota,
			Projection:      proj,
			CreatedAt:       a.CreatedAt,
			LastUsedAt:      a.LastUsedAt,
			LastSwitchedAt:  a.LastSwitchedAt,
			LastRefreshedAt: a.LastRefreshedAt,
		}
	}

	groups, _ := r.Repo.ListGroups(ctx, plat)
	tags, _ := r.Repo.ListTags(ctx, plat)
	insts := r.Instances.List(ctx, plat)
	wakeups, _ := r.Repo.ListWakeupTasks(ctx, plat)
	rawCfg := r.Repo.GetPlatformSettings(ctx, plat)
	if sc := spi.ResolveCapabilities(plug).Meta.Settings; sc != nil {
		if len(rawCfg) == 0 {
			rawCfg = sc.DefaultPlatformSettings()
		} else {
			rawCfg = sc.NormalizePlatformSettings(rawCfg)
		}
	}
	if len(rawCfg) == 0 {
		rawCfg = json.RawMessage(`{}`)
	}

	accProxies := r.Repo.ListProxyBindingsByPrefix(ctx, "account:"+plat+":")
	cleanedProxies := make(map[string]spi.ProxyBindingConfig, len(accProxies))
	prefix := "account:" + plat + ":"
	for k, v := range accProxies {
		cleanedProxies[strings.TrimPrefix(k, prefix)] = v
	}
	var platProxy *spi.ProxyBindingConfig
	if pb, exists := r.Repo.GetProxyBinding(ctx, "platform:"+plat); exists {
		cp := pb
		platProxy = &cp
	}
	accFPs := r.Repo.ListFingerprintBindingsByPlatform(ctx, plat)

	var oauthSnap *spi.OAuthSessionView
	if s := r.OAuth.Snapshot(); s != nil && s.Platform == plat {
		oauthSnap = s
	}

	return spi.PlatformSnapshot{
		Platform:            plat,
		Revision:            r.Repo.PlatformRevision(plat),
		Descriptor:          d,
		ActiveAccountID:     activeID,
		Accounts:            envelopes,
		Summary:             plug.ProjectSummary(accs, activeID, nowMs),
		Client:              client,
		Groups:              groups,
		Tags:                tags,
		Instances:           insts,
		WakeupTasks:         wakeups,
		PlatformSettings:    rawCfg,
		GlobalSettings:      r.Repo.GetGlobalSettings(ctx),
		ProxyProfiles:       r.Proxy.ListProfiles(ctx),
		FingerprintProfiles: r.Fingerprint.ListProfiles(ctx),
		AccountProxies:      cleanedProxies,
		AccountFingerprints: accFPs,
		PlatformProxy:       platProxy,
		OAuthSession:        oauthSnap,
		LastTaskResume:      r.Automation.LastTaskResume(plat),
		AutoSwitchView:      r.Automation.BuildAutoSwitchRuntimeView(ctx, plat, accs, activeID, nowMs),
		UpdatedAtMs:         nowMs,
	}, nil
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
