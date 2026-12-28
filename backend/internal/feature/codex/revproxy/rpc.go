package revproxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/proto"
	"motehalo/backend/internal/feature/codex/revproxy/gateway"
	"motehalo/backend/internal/feature/codex/revproxy/meter"
	"motehalo/backend/internal/feature/codex/revproxy/policy"
	"motehalo/backend/internal/feature/codex/revproxy/probe"
)

// StatusSnapshot 聚合实时进程态、号池策略与动态权重、5h/7d 聚合配额、调用统计与模型明细。
func (m *Manager) StatusSnapshot(ctx context.Context) StatusSnapshot {
	nowMs := time.Now().UnixMilli()
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	report, err := m.store.log.Report(meter.Filter{}, true)
	stats, accAggs, modelStats := breakdown(report)
	var meterErr string
	if err != nil {
		meterErr = err.Error()
	}
	var accs []spi.StoredAccount
	if m.deps.Svc.Store != nil {
		accs, _ = m.deps.Svc.Store.ListAccounts(ctx)
	}

	m.mu.Lock()
	running := m.obs != nil && m.proc != nil && m.proc.IsRunning()
	startedAt := m.startedAtMs
	pid := 0
	if m.proc != nil && m.proc.IsRunning() {
		pid = m.proc.PID()
	}
	lastErr := m.lastError
	if meterErr == "" {
		meterErr = m.meterError
	}
	obs := m.obs
	eng := m.inspectEngineLocked(cfg)
	mgmtCopy := m.runtimeHealthLocked(running)
	probesCopy := maps.Clone(m.probeCache)
	procLogs := make([]string, len(m.procLogs))
	copy(procLogs, m.procLogs)
	m.mu.Unlock()

	decisions := policy.EvaluatePool(m.buildPoolCandidates(accs, nowMs), cfg.WhitelistAccountIDs, cfg.PoolPolicy, cfg.Options)
	poolAccounts, poolQuota := m.buildPoolAccountsAndQuota(accs, decisions, accAggs, mgmtCopy, probesCopy, nowMs)
	boundOAuth := m.buildBoundOAuthInfo(cfg.BoundOAuthAccountID, accs, decisions, nowMs)
	uptime := int64(0)
	if running && startedAt > 0 {
		uptime = max(0, (nowMs-startedAt)/1000)
	}
	plainKey := openWithHost(m.deps.Svc.Host, cfg.APIKeySealed)
	baseURL := fmt.Sprintf("http://127.0.0.1:%d/v1", cfg.Port)
	return StatusSnapshot{
		Running: running, MeterError: meterErr, Active: obs.Active(),
		ActiveMode:  cfg.ActiveMode,
		StartedAtMs: startedAt,
		UptimeSec:   uptime,
		ListenAddr:  fmt.Sprintf("127.0.0.1:%d", cfg.Port),
		BaseURL:     baseURL,
		PID:         pid,
		LastError:   lastErr,
		Watchdog:    m.watchdog.Snapshot(),
		Config: PublicConfig{
			Clients: m.publicClients(cfg), Options: cfg.Options, PoolPolicy: cfg.PoolPolicy,
			Advanced: supportsAdvanced(eng), Independent: cfg.Independent,
			Port:                cfg.Port,
			RoutingStrategy:     cfg.RoutingStrategy,
			WhitelistAccountIDs: cfg.WhitelistAccountIDs,
			BoundOAuthAccountID: cfg.BoundOAuthAccountID,
			AutoRestartCodex:    cfg.AutoRestartCodex,
			SyncWSL:             cfg.SyncWSL,
			CustomBinaryPath:    cfg.CustomBinaryPath,
			APIKeyMasked:        spi.MaskSecret(plainKey),
			BaseURL:             baseURL,
		},
		BoundOAuth:        boundOAuth,
		Engine:            eng,
		PoolQuota:         poolQuota,
		Stats:             stats,
		PoolAccounts:      poolAccounts,
		ModelStats:        modelStats,
		RecentProcessLogs: procLogs,
		UpdatedAtMs:       nowMs,
	}
}

func (m *Manager) runtimeHealthLocked(running bool) map[string]mgmtAuthRuntime {
	if !running {
		return nil
	}
	return maps.Clone(m.mgmtRuntime)
}

func (m *Manager) buildSinglePoolAccountItem(
	acc spi.StoredAccount,
	dec policy.PoolDecision,
	ag *accountAgg,
	mgmt map[string]mgmtAuthRuntime,
	probes map[string]probe.AccountProbeResult,
	nowMs int64,
) PoolAccountItem {
	pl := proto.DecodePayload(acc)
	creds := proto.Credentials{}
	if m.deps.OpenCredentials != nil {
		creds = m.deps.OpenCredentials(acc)
	}
	eligible, reason := isEligibleForProxy(acc, pl, creds)
	q := proto.DecodeQuota(acc)
	if q == nil {
		q = &proto.Quota{}
	}
	hasH, hPct, hasW, wPct := proto.EffectiveQuota(q, nowMs)

	health, detail, cooldownUntil := "healthy", "", int64(0)
	switch {
	case !eligible:
		health, detail = "abnormal", reason
	case dec.HardProtected:
		health, detail = "protected", i18n.T("codex.rpcLowQuotaProtected")
	case dec.InPool && mgmt != nil && (!hasMgmt(mgmt, acc.ID) || mgmt[acc.ID].Unknown):
		health, detail = "unknown", i18n.T("codex.rpcWaitingEngine")
	case hasMgmt(mgmt, acc.ID) && mgmt[acc.ID].Unavailable:
		rt := mgmt[acc.ID]
		health = "cooldown"
		detail = spi.NonEmptyOr(rt.StatusDetail, i18n.T("codex.rpcCoolingDown"))
		cooldownUntil = rt.CooldownUntil
		if cooldownUntil == 0 && !rt.Cooling {
			health = "abnormal"
			detail = spi.NonEmptyOr(rt.StatusDetail, i18n.T("codex.rpcEngineUnavailable"))
		}
	}

	var lastProbe *probe.AccountProbeResult
	if p, ok := probes[acc.ID]; ok {
		cp := p
		lastProbe = &cp
	}
	item := PoolAccountItem{
		AccountID:         acc.ID,
		Email:             spi.NonEmptyOr(acc.Identity, acc.DisplayName),
		WorkspaceName:     pl.AccountName,
		PlanType:          strings.ToUpper(strings.TrimSpace(pl.PlanType)),
		GroupID:           acc.GroupID,
		Tags:              append([]string(nil), acc.Tags...),
		Whitelisted:       dec.InPool,
		AutoIncluded:      dec.AutoIncluded,
		Eligible:          eligible,
		IneligibleReason:  reason,
		Health:            health,
		CooldownUntil:     cooldownUntil,
		StatusDetail:      detail,
		EffectiveWeight:   dec.EffectiveWeight,
		EffectivePriority: dec.EffectivePriority,
		LowQuota:          dec.LowQuota,
		HardProtected:     dec.HardProtected,
		LastProbe:         lastProbe,
		HasHourly:         hasH,
		HourlyPct:         hPct,
		HourlyResetAt:     q.HourlyResetAt,
		HasWeekly:         hasW,
		WeeklyPct:         wPct,
		WeeklyResetAt:     q.WeeklyResetAt,
	}
	if ag != nil {
		item.Requests, item.Errors = ag.requests, ag.errors
		item.TotalTokens, item.InputTokens = ag.totalTokens, ag.inputTokens
		item.OutputTokens, item.CachedTokens = ag.outputTokens, ag.cachedTokens
		item.EstimatedCostUSD, item.LastRequestAt = ag.costUSD, ag.lastRequestAt
	}
	return item
}

func hasMgmt(mgmt map[string]mgmtAuthRuntime, id string) bool {
	if mgmt == nil {
		return false
	}
	_, ok := mgmt[id]
	return ok
}

func (m *Manager) buildPoolAccountsAndQuota(
	accs []spi.StoredAccount,
	decisions map[string]policy.PoolDecision,
	accAggs map[string]*accountAgg,
	mgmt map[string]mgmtAuthRuntime,
	probes map[string]probe.AccountProbeResult,
	nowMs int64,
) ([]PoolAccountItem, PoolQuotaSummary) {
	items := make([]PoolAccountItem, 0, len(accs))
	var pq PoolQuotaSummary
	var sumH, cntH, sumW, cntW int

	for _, acc := range accs {
		dec := decisions[acc.ID]
		item := m.buildSinglePoolAccountItem(acc, dec, accAggs[acc.ID], mgmt, probes, nowMs)
		items = append(items, item)
		if !dec.InPool {
			continue
		}
		pq.TotalCount++
		countable := item.Health == "healthy" || item.Health == "cooldown" || item.Health == "protected"
		if countable && item.HasHourly {
			sumH += item.HourlyPct
			cntH++
		}
		if countable && item.HasWeekly {
			sumW += item.WeeklyPct
			cntW++
		}
		switch item.Health {
		case "healthy":
			pq.HealthyCount++
			if item.HasHourly {
				pq.HourlyAvailable += item.HourlyPct
			}
			if item.HasWeekly {
				pq.WeeklyAvailable += item.WeeklyPct
			}
		case "cooldown":
			pq.CooldownCount++
		case "protected":
			pq.ProtectedCount++
		case "unknown":
			pq.UnknownCount++
		default:
			pq.AbnormalCount++
		}
	}

	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Whitelisted != items[j].Whitelisted {
			return items[i].Whitelisted
		}
		if items[i].Eligible != items[j].Eligible {
			return items[i].Eligible
		}
		return items[i].HourlyPct > items[j].HourlyPct
	})
	if cntH > 0 {
		pq.HourlySamples, pq.HasHourly, pq.HourlyTotalPct = cntH, true, sumH
	}
	if cntW > 0 {
		pq.WeeklySamples, pq.HasWeekly, pq.WeeklyTotalPct = cntW, true, sumW
	}
	return items, pq
}

// ProjectActivePoolSummary 在反代激活时为总览页、系统托盘与任务栏胶囊生成虚拟聚合投影。
func (m *Manager) ProjectActivePoolSummary(accs []spi.StoredAccount, nowMs int64) (spi.AccountProjection, bool) {
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	if !cfg.ActiveMode {
		return spi.AccountProjection{}, false
	}
	m.mu.Lock()
	running := m.obs != nil && m.proc != nil && m.proc.IsRunning()
	mgmtCopy := m.runtimeHealthLocked(running)
	m.mu.Unlock()

	decisions := policy.EvaluatePool(m.buildPoolCandidates(accs, nowMs), cfg.WhitelistAccountIDs, cfg.PoolPolicy, cfg.Options)
	_, pq := m.buildPoolAccountsAndQuota(accs, decisions, nil, mgmtCopy, nil, nowMs)
	title := i18n.T("codex.rpcPoolTitle", pq.HealthyCount, pq.TotalCount)
	health := "healthy"
	if !running || pq.HealthyCount == 0 {
		health = "abnormal"
	}
	chips := make([]spi.QuotaChip, 0, 2)
	var remPct *int
	primary, secondary := "--", ""
	if pq.HasHourly {
		v := pq.HourlyTotalPct / max(1, pq.HourlySamples)
		remPct = &v
		primary = fmt.Sprintf("5h %d%%", pq.HourlyTotalPct)
		chips = append(chips, spi.QuotaChip{Key: "5h", Label: "5h", Percentage: v, ValueText: fmt.Sprintf("%d%%", pq.HourlyTotalPct)})
	}
	if pq.HasWeekly {
		secondary = fmt.Sprintf("7d %d%%", pq.WeeklyTotalPct)
		chips = append(chips, spi.QuotaChip{Key: "7d", Label: "7d", Percentage: pq.WeeklyTotalPct / max(1, pq.WeeklySamples), ValueText: fmt.Sprintf("%d%%", pq.WeeklyTotalPct)})
	}
	return spi.AccountProjection{
		ID:              VirtualActiveID,
		Platform:        "codex",
		Title:           title,
		Subtitle:        fmt.Sprintf("127.0.0.1:%d · %s", cfg.Port, cfg.RoutingStrategy),
		PlanLabel:       "PROXY",
		Health:          health,
		RemainingPct:    remPct,
		PrimaryMetric:   primary,
		SecondaryMetric: secondary,
		QuotaChips:      chips,
		CanRefresh:      false,
	}, true
}

func (m *Manager) buildBoundOAuthInfo(boundID string, accs []spi.StoredAccount, decisions map[string]policy.PoolDecision, nowMs int64) *BoundOAuthInfo {
	id := strings.TrimSpace(boundID)
	if id == "" {
		return nil
	}
	suggested := m.suggestReplacementOAuth(accs, id)
	for _, acc := range accs {
		if acc.ID != id {
			continue
		}
		pl := proto.DecodePayload(acc)
		creds := proto.Credentials{}
		if m.deps.OpenCredentials != nil {
			creds = m.deps.OpenCredentials(acc)
		}
		eligible, reason := isEligibleForProxy(acc, pl, creds)
		status, detail := "healthy", ""
		if !eligible {
			status, detail = "warning", reason
		} else if exp, expDetail := policy.EvaluateBoundOAuthExpiry(creds.AccessToken, time.UnixMilli(nowMs)); exp {
			status, detail = "expiring", expDetail
		}
		return &BoundOAuthInfo{
			AccountID:          acc.ID,
			Email:              spi.NonEmptyOr(acc.Identity, acc.DisplayName),
			WorkspaceName:      pl.AccountName,
			PlanType:           strings.ToUpper(strings.TrimSpace(pl.PlanType)),
			Status:             status,
			StatusDetail:       detail,
			InPool:             decisions[acc.ID].InPool,
			SuggestedAccountID: suggested,
		}
	}
	return &BoundOAuthInfo{
		AccountID:          id,
		Email:              i18n.T("codex.rpcDeletedAccount"),
		Status:             "missing",
		StatusDetail:       i18n.T("codex.rpcBoundOAuthMissing"),
		SuggestedAccountID: suggested,
	}
}

func (m *Manager) suggestReplacementOAuth(accs []spi.StoredAccount, excludeID string) string {
	for _, acc := range accs {
		if acc.ID == excludeID {
			continue
		}
		pl := proto.DecodePayload(acc)
		creds := proto.Credentials{}
		if m.deps.OpenCredentials != nil {
			creds = m.deps.OpenCredentials(acc)
		}
		if ok, _ := isEligibleForProxy(acc, pl, creds); ok {
			if exp, _ := policy.EvaluateBoundOAuthExpiry(creds.AccessToken, time.Now()); !exp {
				return acc.ID
			}
		}
	}
	return ""
}

func RPCSchemas() []contract.RPCSchemaEntry { return gateway.RPCSchemas() }

func MergeTraceDefaults(dst map[string]string) map[string]string { return gateway.MergeTraceDefaults(dst) }

func (m *Manager) RegisterRPC(reg contract.RPCRegistrar) {
	contract.HandleNoParams(reg, "codex.revproxyStartService", m.startService)
	contract.Handle(reg, "codex.revproxyClient", m.updateClient)
	contract.Handle(reg, "codex.revproxyCheck", func(ctx context.Context, p gateway.Probe) (gateway.Result, error) {
		if !m.IsRunning() {
			return gateway.Result{}, errors.New(i18n.T("codex.svcNotRunning"))
		}
		return gateway.Check(ctx, m.store.GetConfig(m.deps.Svc.Host).Port, m.PlainAPIKey(), p.Model)
	})
	contract.Handle(reg, "codex.revproxyProbeAccount", func(ctx context.Context, in struct {
		AccountID string `json:"accountId"`
	}) (struct {
		Results []probe.AccountProbeResult `json:"results"`
	}, error) {
		res, err := m.ProbeAccounts(ctx, strings.TrimSpace(in.AccountID))
		return struct {
			Results []probe.AccountProbeResult `json:"results"`
		}{Results: res}, err
	})
	contract.HandleNoParams(reg, "codex.revproxyDoctor", func(ctx context.Context) (probe.DoctorReport, error) {
		return m.Doctor(ctx), nil
	})
	contract.HandleNoParams(reg, "codex.revproxyReload", m.BlueGreenReload)
	m.registerCoreRPC(reg)
	m.registerEngineAndLogRPC(reg)
}

func (m *Manager) registerCoreRPC(reg contract.RPCRegistrar) {
	reg.Register("codex.revproxyStatus", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return m.StatusSnapshot(ctx), nil
	})
	reg.Register("codex.revproxyUpdateConfig", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[UpdateConfigInput](raw)
		if err != nil {
			return nil, err
		}
		return m.UpdateConfig(ctx, in)
	})
	reg.Register("codex.revproxyUpdateWhitelist", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			AccountIDs []string `json:"accountIds"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return m.UpdateWhitelist(ctx, in.AccountIDs)
	})
	reg.Register("codex.revproxyBindOAuth", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			AccountID string `json:"accountId"`
			TaskID    string `json:"taskId"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return m.BindOAuthAccount(ctx, in.AccountID, in.TaskID)
	})
	reg.Register("codex.revproxySwitchAndStart", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, _ := contract.DecodeParams[struct {
			LaunchCodex bool   `json:"launchCodex"`
			TaskID      string `json:"taskId"`
		}](raw)
		return m.SwitchAndStartWithTask(ctx, in.LaunchCodex, in.TaskID)
	})
	reg.Register("codex.revproxyStop", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, _ := contract.DecodeParams[struct {
			All          bool   `json:"all"`
			RestoreCodex *bool  `json:"restoreCodex"`
			TaskID       string `json:"taskId"`
		}](raw)
		restore := true
		if in.RestoreCodex != nil {
			restore = *in.RestoreCodex
		}
		return m.StopWithTask(ctx, restore, in.TaskID, in.All)
	})
	reg.Register("codex.revproxyOpenCodex", func(ctx context.Context, _ json.RawMessage) (any, error) {
		if err := m.OpenCodex(ctx); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
}

func (m *Manager) registerEngineAndLogRPC(reg contract.RPCRegistrar) {
	contract.Handle(reg, "codex.revproxyLogs", func(_ context.Context, f meter.Filter) (meter.Page, error) { return m.store.log.Query(f) })
	contract.Handle(reg, "codex.revproxyReport", func(_ context.Context, f meter.Filter) (meter.Report, error) {
		return m.store.log.Report(meter.Filter{From: f.From, To: f.To, AccountID: f.AccountID, ClientID: f.ClientID, Model: f.Model}, false)
	})
	reg.Register("codex.revproxyClearLogs", func(_ context.Context, _ json.RawMessage) (any, error) {
		if err := m.store.log.Clear(); err != nil {
			return nil, err
		}
		m.guard.ResetSpend()
		m.usageChanged()
		return map[string]any{"ok": true}, nil
	})
	reg.Register("codex.revproxyCheckEngine", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return m.CheckEngine(ctx)
	})
	reg.Register("codex.revproxyDownloadEngine", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return m.DownloadEngine(ctx)
	})
	reg.Register("codex.revproxyUninstallEngine", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return m.UninstallEngine(ctx)
	})
	reg.Register("codex.revproxyRevealKey", func(_ context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct{ ID string }](raw)
		if err != nil {
			return nil, err
		}
		key := m.PlainAPIKey()
		if in.ID != "" && in.ID != "default" {
			key = m.clientKeys(m.store.GetConfig(m.deps.Svc.Host))[in.ID]
			if key == "" {
				return nil, errors.New(i18n.T("codex.rpcClientDisabled"))
			}
		}
		return map[string]any{
			"apiKey":  key,
			"baseUrl": m.BaseURL(),
		}, nil
	})
}
