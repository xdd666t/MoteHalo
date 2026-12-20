package revproxy

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process"
	"motehalo/backend/internal/feature/codex/proto"
	"motehalo/backend/internal/feature/codex/revproxy/gateway"
	"motehalo/backend/internal/feature/codex/revproxy/meter"
	"motehalo/backend/internal/feature/codex/revproxy/policy"
	"motehalo/backend/internal/feature/codex/revproxy/probe"
)

type restoringKey struct{}

func Restoring(ctx context.Context) bool                { return ctx.Value(restoringKey{}) == true }
func (m *Manager) FlushCredentials(ctx context.Context) { m.syncBackRotatedTokens(ctx) }
func supportsAdvanced(e EngineInfo) bool                { return e.Source == "managed" && gateway.Advanced(e.Version) }

func keepService(c Config) bool {
	if c.Independent {
		return true
	}
	for _, client := range c.Clients {
		if client.Enabled {
			return true
		}
	}
	return false
}

func (m *Manager) publicClients(c Config) []PublicClient {
	now := time.Now()
	defSpend := m.guard.SpendForClient("default", now)
	out := []PublicClient{{
		Client:       gateway.Client{ID: "default", Name: i18n.T("codex.svcDefaultClientName"), Enabled: true},
		DayTokens:    defSpend.DayTokens,
		DayCostUSD:   defSpend.DayCost,
		MonthCostUSD: defSpend.MonthCost,
	}}
	for _, v := range c.Clients {
		v.Sealed = ""
		sp := m.guard.SpendForClient(v.ID, now)
		out = append(out, PublicClient{
			Client:       v,
			DayTokens:    sp.DayTokens,
			DayCostUSD:   sp.DayCost,
			MonthCostUSD: sp.MonthCost,
		})
	}
	return out
}

func (m *Manager) clientKeys(c Config) map[string]string {
	out := map[string]string{}
	for _, v := range c.Clients {
		if !v.Enabled {
			continue
		}
		if plain := openWithHost(m.deps.Svc.Host, v.Sealed); plain != "" {
			out[v.ID] = plain
		}
	}
	return out
}

func (m *Manager) refreshPolicyGuard(cfg Config) {
	m.guard.Configure(cfg.Options, cfg.Clients)
}

func (m *Manager) seedGuardSpend() {
	now := time.Now()
	dayFrom := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).UnixMilli()
	monthFrom := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).UnixMilli()
	today := map[string]policy.ClientSpendSnapshot{}
	month := map[string]policy.ClientSpendSnapshot{}
	if rep, err := m.store.log.Report(meter.Filter{From: dayFrom}, true); err == nil {
		for id, t := range rep.Clients {
			today[id] = policy.ClientSpendSnapshot{DayTokens: t.Tokens, DayCost: t.Cost}
		}
	}
	if rep, err := m.store.log.Report(meter.Filter{From: monthFrom}, true); err == nil {
		for id, t := range rep.Clients {
			month[id] = policy.ClientSpendSnapshot{MonthCost: t.Cost}
		}
	}
	m.guard.SeedSpend(now, today, month)
}

func (m *Manager) handleProcessExit(exited *process.ManagedProcess, code int, exitErr error) {
	m.mu.Lock()
	shouldHeal := !m.stopping && m.proc == exited && exited != nil && !exited.IsRunning()
	m.mu.Unlock()
	if !shouldHeal {
		return
	}
	allow, backoff := m.watchdog.RecordCrash(time.Now())
	if !allow {
		m.recordLastError(i18n.T("codex.svcCrashCircuit", code))
		return
	}
	m.appendProcessLogLine(i18n.T("codex.svcCrashRecoverScheduled", code, backoff))
	m.recordLastError(i18n.T("codex.svcCrashRecovering", code))
	go func() {
		time.Sleep(backoff)
		m.op.Lock()
		defer m.op.Unlock()
		m.mu.Lock()
		stillStale := !m.stopping && m.proc == exited
		m.mu.Unlock()
		if !stillStale {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := m.startRuntimeLockedWrap(ctx); err != nil {
			m.recordLastError(i18n.T("codex.svcAutoHealFailed", err.Error()))
			return
		}
		m.watchdog.RecordRecovered(time.Now())
		m.appendProcessLogLine(i18n.T("codex.svcAutoHealOk"))
		m.notifyAllChanged()
	}()
}

// BlueGreenReload 主动触发一次无断流蓝绿重载（用于热恢复或释放旧连接）。
func (m *Manager) BlueGreenReload(ctx context.Context) (StatusSnapshot, error) {
	m.op.Lock()
	defer m.op.Unlock()
	if !m.IsRunning() {
		return m.StatusSnapshot(ctx), errors.New(i18n.T("codex.svcNotRunning"))
	}
	if err := m.startRuntimeLockedWrap(ctx); err != nil {
		m.recordLastError(i18n.T("codex.svcReloadFailed", err.Error()))
		return m.StatusSnapshot(ctx), err
	}
	m.notifyAllChanged()
	return m.StatusSnapshot(ctx), nil
}

func (m *Manager) startService(ctx context.Context) (StatusSnapshot, error) {
	m.op.Lock()
	defer m.op.Unlock()
	running := m.IsRunning()
	if !running {
		if err := m.startRuntimeLockedWrap(ctx); err != nil {
			m.recordLastError(err.Error())
			return m.StatusSnapshot(ctx), err
		}
	}
	_, err := m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error { c.Independent = c.Independent || !c.ActiveMode; c.Resume = true; return nil })
	if err != nil && !running {
		_ = m.stopProcessesOnly()
	}
	m.notifyAllChanged()
	return m.StatusSnapshot(ctx), err
}

type clientPatch struct {
	Action              string            `json:"action"`
	ID                  string            `json:"id,omitempty"`
	Name                string            `json:"name,omitempty"`
	Enabled             bool              `json:"enabled,omitempty"`
	DailyCostLimitUSD   float64           `json:"dailyCostLimitUsd,omitempty"`
	MonthlyCostLimitUSD float64           `json:"monthlyCostLimitUsd,omitempty"`
	DailyTokenLimit     int64             `json:"dailyTokenLimit,omitempty"`
	AllowedModels       []string          `json:"allowedModels,omitempty"`
	ModelAliases        map[string]string `json:"modelAliases,omitempty"`
	DefaultReasoning    string            `json:"defaultReasoning,omitempty"`
	DefaultServiceTier  string            `json:"defaultServiceTier,omitempty"`
}

func (m *Manager) updateClient(ctx context.Context, in clientPatch) (StatusSnapshot, error) {
	m.op.Lock()
	defer m.op.Unlock()
	prev := m.store.GetConfig(m.deps.Svc.Host)
	in.Name = strings.TrimSpace(in.Name)
	if (in.Action == "create" || in.Action == "rename") && (in.Name == "" || len([]rune(in.Name)) > 40) {
		return m.StatusSnapshot(ctx), errors.New(i18n.T("codex.svcClientNameLen"))
	}
	next, err := m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
		if in.Action == "create" {
			sealed, err := m.deps.Svc.Host.SealSecret(generateRandomSecret("sk-motehalo-client-", 24))
			if err != nil || sealed == "" {
				return errors.New(i18n.T("codex.svcSealClientFailed"))
			}
			c.Clients = append(c.Clients, gateway.Client{ID: generateRandomSecret("tool-", 8), Name: in.Name, Enabled: true, Sealed: sealed})
			return nil
		}
		for i, v := range c.Clients {
			if v.ID != in.ID {
				continue
			}
			switch in.Action {
			case "remove":
				c.Clients = append(c.Clients[:i], c.Clients[i+1:]...)
			case "toggle":
				c.Clients[i].Enabled = in.Enabled
			case "rename":
				c.Clients[i].Name = in.Name
			case "policy":
				updated := c.Clients[i]
				updated.DailyCostLimitUSD = in.DailyCostLimitUSD
				updated.MonthlyCostLimitUSD = in.MonthlyCostLimitUSD
				updated.DailyTokenLimit = in.DailyTokenLimit
				updated.AllowedModels = in.AllowedModels
				updated.ModelAliases = in.ModelAliases
				updated.DefaultReasoning = strings.TrimSpace(in.DefaultReasoning)
				updated.DefaultServiceTier = strings.TrimSpace(in.DefaultServiceTier)
				if err := updated.ValidatePolicy(); err != nil {
					return err
				}
				c.Clients[i] = updated
			default:
				return errors.New(i18n.T("codex.svcUnknownOp"))
			}
			return nil
		}
		return errors.New(i18n.T("codex.svcClientNotFound"))
	})
	if err == nil {
		m.refreshPolicyGuard(next)
	}
	if err == nil && m.IsRunning() && in.Action != "rename" && in.Action != "policy" {
		err = m.reloadClients(ctx, prev, next)
	}
	if err == nil {
		m.emitUpdated()
	}
	return m.StatusSnapshot(ctx), err
}

func (m *Manager) reloadClients(ctx context.Context, prev, next Config) error {
	m.mu.Lock()
	obs, port := m.obs, m.internalPort
	m.mu.Unlock()
	if obs == nil {
		return errors.New(i18n.T("codex.svcGatewayStopped"))
	}
	write := func(cfg Config) error {
		_, err := m.writeCLIProxyConfigYAML(port, m.PlainAPIKey(), openWithHost(m.deps.Svc.Host, cfg.MgmtKeySealed), cfg.RoutingStrategy, m.resolveEffectiveProxyURL(""))
		return err
	}
	if err := write(next); err != nil {
		return errors.Join(err, m.restoreConfig(prev))
	}
	keys := m.clientKeys(next)
	obs.Watch(keys, m.emitActivity)
	for id, key := range keys {
		if m.clientKeys(prev)[id] == key {
			continue
		}
		if err := gateway.AwaitModels(ctx, port, key); err != nil {
			rollback := m.restoreConfig(prev)
			obs.Watch(m.clientKeys(prev), m.emitActivity)
			return errors.Join(err, rollback, write(prev))
		}
	}
	return nil
}

func (m *Manager) restoreConfig(prev Config) error {
	_, err := m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error { *c = prev; return nil })
	return err
}

func (m *Manager) waitForIdle(ctx context.Context) error {
	m.mu.Lock()
	obs := m.obs
	m.mu.Unlock()
	if obs == nil {
		return nil
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(obs.Active()) > 0 {
		if time.Now().After(deadline) {
			return errors.New(i18n.T("codex.svcActiveRequests"))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
	return nil
}

func (m *Manager) applyRestart(ctx context.Context, prev, next Config, force bool) error {
	// 外端口未变化时使用蓝绿热切，无需中断外层连接，也不必阻断等待空闲。
	portChanged := prev.Port != next.Port
	if portChanged && !force {
		if err := m.waitForIdle(ctx); err != nil {
			return errors.Join(err, m.restoreConfig(prev))
		}
	}
	err := m.startRuntimeLockedWrap(ctx)
	changed := portChanged || prev.APIKeySealed != next.APIKeySealed
	rewrite := func(c Config) error {
		pl, creds, label, e := m.resolveBoundOAuthForApply(ctx, c.BoundOAuthAccountID)
		if e != nil {
			return e
		}
		return m.hotApplyBoundOAuth(ctx, c, pl, creds, label, "")
	}
	applied := err == nil && next.ActiveMode && changed
	if applied {
		err = rewrite(next)
	}
	if err == nil {
		return nil
	}
	rollback := m.restoreConfig(prev)
	if rollback == nil {
		rollback = m.startRuntimeLockedWrap(context.WithoutCancel(ctx))
	}
	if rollback == nil && applied {
		rollback = rewrite(prev)
	}
	if rollback != nil {
		err = fmt.Errorf("%w%s", err, i18n.T("codex.svcRollbackFailedSuffix", rollback.Error()))
		m.recordLastError(err.Error())
	}
	m.emitUpdated()
	return err
}

func (m *Manager) pollLoop(ctx context.Context, internalPort int, mgmtKey string) {
	defer m.bgWG.Done()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	usageTick := time.NewTicker(2 * time.Second)
	defer usageTick.Stop()
	day := time.Now().YearDay()
	m.pollManagementAuthFiles(ctx, internalPort, mgmtKey)
	for {
		select {
		case <-ctx.Done():
			drain, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			m.pollUsage(drain, internalPort, mgmtKey)
			cancel()
			return
		case <-usageTick.C:
			m.pollUsage(ctx, internalPort, mgmtKey)
		case now := <-ticker.C:
			if now.YearDay() != day {
				day = now.YearDay()
				m.emitUpdated()
			}
			m.pollManagementAuthFiles(ctx, internalPort, mgmtKey)
			m.syncBackRotatedTokens(ctx)
			m.syncLocalAuthorityToPool(ctx)
		}
	}
}

func (m *Manager) pollManagementAuthFiles(ctx context.Context, internalPort int, mgmtKey string) {
	files, err := meter.FetchAuthFiles(ctx, internalPort, mgmtKey)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		files = nil
	}
	indexes := make(map[string]string, len(files))
	next := make(map[string]mgmtAuthRuntime, len(files))
	m.mu.Lock()
	for _, f := range files {
		if ref, ok := m.syncedAuthRefs[f.Name]; ok {
			if f.Index != "" {
				indexes[f.Index] = f.Name
			}
			detail, until, cooling := f.Health()
			unavailable := f.Unavailable || cooling || detail == i18n.T("codex.reauthRequired") || strings.EqualFold(f.Status, "error") || strings.EqualFold(f.Status, "disabled")
			next[ref.AccountID] = mgmtAuthRuntime{Cooling: cooling, CooldownUntil: until, StatusDetail: detail, Unavailable: unavailable, Unknown: !unavailable && !strings.EqualFold(f.Status, "active")}
		}
	}
	changed := !maps.Equal(m.mgmtRuntime, next)
	m.mgmtRuntime = next
	m.usageIndexes = indexes
	m.mu.Unlock()
	if changed {
		m.notifyAllChanged()
	}
}

func (m *Manager) emitActivity() {
	if b, ok := m.deps.Svc.Host.(interface{ Broadcast(string, any) }); ok {
		m.mu.Lock()
		obs := m.obs
		m.mu.Unlock()
		b.Broadcast("codex.revproxy.activity", map[string]any{"active": obs.Active()})
	}
}

func (m *Manager) pollUsage(ctx context.Context, port int, key string) {
	for range 8 {
		items, err := meter.PopUsage(ctx, port, key)
		if ctx.Err() != nil {
			return
		}
		m.mu.Lock()
		before := m.meterError
		m.meterError = ""
		if err != nil {
			m.meterError = err.Error()
		}
		changed := before != m.meterError
		m.mu.Unlock()
		if changed {
			m.emitUpdated()
		}
		if err != nil || len(items) == 0 {
			return
		}
		cfg := m.store.GetConfig(m.deps.Svc.Host)
		keys := m.clientKeys(cfg)
		keys["default"] = m.PlainAPIKey()
		quotaChanged := false
		records := make([]RequestLogRecord, 0, len(items))
		for _, item := range items {
			rec, ok := item.Record(m.deps.EstimateModelCost)
			if !ok {
				continue
			}
			m.attribute(&rec, item.AuthID, item.AuthIndex, item.Source)
			if changed, err := meter.ApplyEngineQuota(ctx, m.deps.Svc, rec.AccountID, item); err != nil {
				m.appendProcessLogLine(i18n.T("codex.svcSaveQuotaFailed", err.Error()))
			} else if changed {
				quotaChanged = true
			}
			rec.ClientID = clientForKey(keys, item.ClientKey)
			records = append(records, rec)
		}
		if len(records) > 0 {
			m.commitUsage(records, true)
		}
		if quotaChanged {
			m.maybeHotResyncQuotaWeights(ctx, cfg)
			m.notifyAllChanged()
		}
		if len(items) < 64 {
			return
		}
	}
}

func (m *Manager) maybeHotResyncQuotaWeights(ctx context.Context, cfg Config) {
	if !cfg.Options.QuotaAware || !m.IsRunning() {
		return
	}
	m.mu.Lock()
	if time.Since(m.lastHotSync) < 5*time.Second {
		m.mu.Unlock()
		return
	}
	m.lastHotSync = time.Now()
	m.mu.Unlock()
	_, _, _ = m.syncWhitelistAuthFiles(ctx, cfg)
}

// ProbeAccounts 对指定账号（或当前入池全部账号，限并发 <= 3）执行零 Token 连通性与延迟拨测。
func (m *Manager) ProbeAccounts(ctx context.Context, accountID string) ([]probe.AccountProbeResult, error) {
	if m.deps.Svc.Store == nil {
		return nil, errors.New(i18n.T("codex.accountStoreNotReady"))
	}
	accs, err := m.deps.Svc.Store.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	decisions := policy.EvaluatePool(m.buildPoolCandidates(accs, time.Now().UnixMilli()), cfg.WhitelistAccountIDs, cfg.PoolPolicy, cfg.Options)
	var targets []probe.AccountProbeInput
	for _, acc := range accs {
		if accountID != "" && acc.ID != accountID {
			continue
		}
		if accountID == "" && !decisions[acc.ID].InPool {
			continue
		}
		pl := proto.DecodePayload(acc)
		creds := m.deps.OpenCredentials(acc)
		targets = append(targets, probe.AccountProbeInput{
			AccountID:    acc.ID,
			AccessToken:  creds.AccessToken,
			ChatGPTAccID: pl.AccountID,
			ProxyURL:     m.resolveEffectiveProxyURL(acc.ID),
			EndpointURL:  m.deps.ProbeEndpointURL,
		})
	}
	results := make([]probe.AccountProbeResult, len(targets))
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	baseClient := m.httpClient(12 * time.Second)
	for i, in := range targets {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, input probe.AccountProbeInput) {
			defer wg.Done()
			defer func() { <-sem }()
			results[idx] = probe.ProbeAccount(ctx, baseClient, input)
		}(i, in)
	}
	wg.Wait()
	m.mu.Lock()
	for _, r := range results {
		m.probeCache[r.AccountID] = r
	}
	m.mu.Unlock()
	m.emitUpdated()
	return results, nil
}

// Doctor 生成结构化反代全链路健康体检报告。
func (m *Manager) Doctor(ctx context.Context) probe.DoctorReport {
	snap := m.StatusSnapshot(ctx)
	boundStatus, boundDetail := "", ""
	if snap.BoundOAuth != nil {
		boundStatus = snap.BoundOAuth.Status
		boundDetail = snap.BoundOAuth.StatusDetail
	}
	return probe.BuildDoctorReport(probe.DoctorInput{
		EngineInstalled:  snap.Engine.Installed,
		EngineVersion:    snap.Engine.Version,
		AdvancedEngine:   snap.Config.Advanced,
		UpdateAvailable:  snap.Engine.UpdateAvailable,
		Running:          snap.Running,
		ActiveMode:       snap.ActiveMode,
		LastError:        snap.LastError,
		MeterError:       snap.MeterError,
		WatchdogCrashes:  snap.Watchdog.CrashCount,
		WatchdogCircuit:  snap.Watchdog.CircuitOpen,
		WatchdogReloads:  snap.Watchdog.ReloadCount,
		BoundOAuthStatus: boundStatus,
		BoundOAuthDetail: boundDetail,
		PoolTotal:        snap.PoolQuota.TotalCount,
		PoolHealthy:      snap.PoolQuota.HealthyCount,
		PoolCooldown:     snap.PoolQuota.CooldownCount,
		PoolAbnormal:     snap.PoolQuota.AbnormalCount,
		PoolProtected:    snap.PoolQuota.ProtectedCount,
		QuotaAware:       snap.Config.Options.QuotaAware,
		Affinity:         snap.Config.Options.Affinity,
		RoutingStrategy:  snap.Config.RoutingStrategy,
	})
}

func clientForKey(keys map[string]string, key string) string {
	if key != "" {
		for id, k := range keys {
			if k == key {
				return id
			}
		}
	}
	return ""
}

func (m *Manager) undoSwitch(ctx context.Context, applied ApplyProxyResult, keep bool, cause error) error {
	if safety := m.deps.Svc.SwitchSafety; safety != nil && applied.SnapshotID != "" {
		if _, err := safety.RollbackSnapshot(context.WithoutCancel(ctx), applied.SnapshotID); err != nil {
			return errors.Join(cause, fmt.Errorf("%s: %w", i18n.T("codex.svcRestoreSnapFailed"), err))
		}
	}
	if !keep {
		return errors.Join(cause, m.stopProcessesOnly())
	}
	return cause
}
