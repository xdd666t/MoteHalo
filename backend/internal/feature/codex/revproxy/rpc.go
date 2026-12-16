package revproxy

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/contract"
	"mote/backend/internal/feature/codex/proto"
	"mote/backend/internal/feature/codex/revproxy/gateway"
	"mote/backend/internal/feature/codex/revproxy/meter"
)

// StatusSnapshot 聚合实时进程态、白名单号池、5h/7d 聚合配额、调用统计与模型明细。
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
	procLogs := make([]string, len(m.procLogs))
	copy(procLogs, m.procLogs)
	m.mu.Unlock()

	whitelist := make(map[string]bool, len(cfg.WhitelistAccountIDs))
	for _, id := range cfg.WhitelistAccountIDs {
		whitelist[id] = true
	}

	poolAccounts, poolQuota := m.buildPoolAccountsAndQuota(accs, whitelist, accAggs, mgmtCopy, nowMs)
	boundOAuth := m.buildBoundOAuthInfo(cfg.BoundOAuthAccountID, accs, whitelist)
	uptime := int64(0)
	if running && startedAt > 0 {
		uptime = (nowMs - startedAt) / 1000
		if uptime < 0 {
			uptime = 0
		}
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
		Config: PublicConfig{
			Clients: publicClients(cfg), Options: cfg.Options, Advanced: supportsAdvanced(eng), Independent: cfg.Independent,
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

// 停机时按本地账号状态展示；运行中须等引擎确认入池账号的状态。
func (m *Manager) runtimeHealthLocked(running bool) map[string]mgmtAuthRuntime {
	if !running {
		return nil
	}
	return maps.Clone(m.mgmtRuntime)
}

func (m *Manager) buildSinglePoolAccountItem(
	acc spi.StoredAccount,
	inPool bool,
	ag *accountAgg,
	mgmt map[string]mgmtAuthRuntime,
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
	if !eligible {
		health, detail = "abnormal", reason
	} else if rt, ok := mgmt[acc.ID]; inPool && mgmt != nil && (!ok || rt.Unknown) {
		health, detail = "unknown", "等待引擎确认"
	} else if ok && rt.Unavailable {
		health = "cooldown"
		detail = spi.NonEmptyOr(rt.StatusDetail, "限流冷却中")
		cooldownUntil = rt.CooldownUntil
		if cooldownUntil == 0 && !rt.Cooling {
			health = "abnormal"
			detail = spi.NonEmptyOr(rt.StatusDetail, "引擎暂不可用")
		}
	}

	item := PoolAccountItem{
		AccountID:        acc.ID,
		Email:            spi.NonEmptyOr(acc.Identity, acc.DisplayName),
		WorkspaceName:    pl.AccountName,
		PlanType:         strings.ToUpper(strings.TrimSpace(pl.PlanType)),
		GroupID:          acc.GroupID,
		Whitelisted:      inPool,
		Eligible:         eligible,
		IneligibleReason: reason,
		Health:           health,
		CooldownUntil:    cooldownUntil,
		StatusDetail:     detail,
		HasHourly:        hasH,
		HourlyPct:        hPct,
		HourlyResetAt:    q.HourlyResetAt,
		HasWeekly:        hasW,
		WeeklyPct:        wPct,
		WeeklyResetAt:    q.WeeklyResetAt,
	}
	if ag != nil {
		item.Requests = ag.requests
		item.Errors = ag.errors
		item.TotalTokens = ag.totalTokens
		item.InputTokens = ag.inputTokens
		item.OutputTokens = ag.outputTokens
		item.CachedTokens = ag.cachedTokens
		item.EstimatedCostUSD = ag.costUSD
		item.LastRequestAt = ag.lastRequestAt
	}
	return item
}

func (m *Manager) buildPoolAccountsAndQuota(
	accs []spi.StoredAccount,
	whitelist map[string]bool,
	accAggs map[string]*accountAgg,
	mgmt map[string]mgmtAuthRuntime,
	nowMs int64,
) ([]PoolAccountItem, PoolQuotaSummary) {
	items := make([]PoolAccountItem, 0, len(accs))
	var pq PoolQuotaSummary
	var sumH, cntH, sumW, cntW int

	for _, acc := range accs {
		inPool := whitelist[acc.ID]
		item := m.buildSinglePoolAccountItem(acc, inPool, accAggs[acc.ID], mgmt, nowMs)
		items = append(items, item)
		if !inPool {
			continue
		}
		pq.TotalCount++
		countable := item.Health == "healthy" || item.Health == "cooldown"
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
		pq.HourlySamples = cntH
		pq.HasHourly, pq.HourlyTotalPct = true, sumH
	}
	if cntW > 0 {
		pq.WeeklySamples = cntW
		pq.HasWeekly, pq.WeeklyTotalPct = true, sumW
	}
	return items, pq
}

// ProjectActivePoolSummary 在反代激活时为总览页、系统托盘与任务栏胶囊生成虚拟聚合投影。
func (m *Manager) ProjectActivePoolSummary(accs []spi.StoredAccount, nowMs int64) (spi.AccountProjection, bool) {
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	if !cfg.ActiveMode {
		return spi.AccountProjection{}, false
	}
	whitelist := make(map[string]bool, len(cfg.WhitelistAccountIDs))
	for _, id := range cfg.WhitelistAccountIDs {
		whitelist[id] = true
	}
	m.mu.Lock()
	running := m.obs != nil && m.proc != nil && m.proc.IsRunning()
	mgmtCopy := m.runtimeHealthLocked(running)
	m.mu.Unlock()

	_, pq := m.buildPoolAccountsAndQuota(accs, whitelist, nil, mgmtCopy, nowMs)
	title := fmt.Sprintf("反代池 · %d/%d号", pq.HealthyCount, pq.TotalCount)
	health := "healthy"
	if !running || pq.HealthyCount == 0 {
		health = "abnormal"
	}
	chips := make([]spi.QuotaChip, 0, 2)
	var remPct *int
	primary := "--"
	secondary := ""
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

func (m *Manager) buildBoundOAuthInfo(boundID string, accs []spi.StoredAccount, whitelist map[string]bool) *BoundOAuthInfo {
	id := strings.TrimSpace(boundID)
	if id == "" {
		return nil
	}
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
		}
		return &BoundOAuthInfo{
			AccountID:     acc.ID,
			Email:         spi.NonEmptyOr(acc.Identity, acc.DisplayName),
			WorkspaceName: pl.AccountName,
			PlanType:      strings.ToUpper(strings.TrimSpace(pl.PlanType)),
			Status:        status,
			StatusDetail:  detail,
			InPool:        whitelist[acc.ID],
		}
	}
	return &BoundOAuthInfo{
		AccountID:    id,
		Email:        "已删除账号",
		Status:       "missing",
		StatusDetail: "原绑定 OAuth 账号已不存在，请重新选择",
	}
}

func RPCSchemas() []contract.RPCSchemaEntry {
	const logTS = "{ id: string; timestampMs: number; method: string; path: string; model: string; accountId?: string; accountLabel?: string; statusCode: number; outcome: string; latencyMs: number; inputTokens: number; outputTokens: number; cachedTokens: number; totalTokens: number; estimatedCostUsd: number; stream: boolean; errorMessage?: string; clientId?: string; requestModel?: string; responseModel?: string; reasoning?: string; tier?: string; reasoningTokens?: number; ttftMs?: number; savedUsd?: number }"

	const optsTS = "{ affinity: boolean; minutes: number; inherit: boolean; retries: number; wait: number; sse: number; keepAlive: number; tls: number; weights: Record<string, number>; priorities: Record<string, number> }"
	const totals = "{ n: number; errors: number; canceled: number; tokens: number; input: number; cached: number; output: number; latency: number; cost: number; saved: number; last: number; p50: number; p95: number; totalP50: number; totalP95: number }"
	const keyed = "Record<string, " + totals + ">"
	const pubCfgTS = "{ independent: boolean; advanced: boolean; clients: Array<{ id: string; name: string; enabled: boolean }>; options: " + optsTS + "; port: number; routingStrategy: string; whitelistAccountIds: string[]; boundOAuthAccountId?: string; autoRestartCodex: boolean; syncWsl: boolean; customBinaryPath?: string; apiKeyMasked: string; baseUrl: string }"
	const boundOAuthTS = "{ accountId: string; email: string; workspaceName?: string; planType?: string; status: string; statusDetail?: string; inPool: boolean }"
	const engTS = "{ installed: boolean; binaryPath?: string; source: string; version?: string; latestVersion?: string; updateAvailable: boolean; downloading: boolean; downloadPercent: number; downloadStage?: string; downloadError?: string; assetName?: string; checkedAt?: number }"
	const pqTS = "{ totalCount: number; healthyCount: number; cooldownCount: number; abnormalCount: number; unknownCount: number; hourlySamples: number; weeklySamples: number; hourlyAvailable: number; weeklyAvailable: number; hasHourly: boolean; hourlyTotalPct: number; hasWeekly: boolean; weeklyTotalPct: number }"
	const statsTS = "{ totalRequests: number; successRequests: number; errorRequests: number; canceledRequests: number; successRatePct: number; totalTokens: number; inputTokens: number; outputTokens: number; cachedTokens: number; cacheHitRatePct: number; estimatedCostUsd: number; avgLatencyMs: number; todayRequests: number; todayTokens: number; todayCostUsd: number }"
	const accTS = "{ accountId: string; email: string; workspaceName?: string; planType?: string; groupId?: string; whitelisted: boolean; eligible: boolean; ineligibleReason?: string; health: string; cooldownUntil?: number; statusDetail?: string; hasHourly: boolean; hourlyPct: number; hourlyResetAt?: number; hasWeekly: boolean; weeklyPct: number; weeklyResetAt?: number; requests: number; errors: number; totalTokens: number; inputTokens: number; outputTokens: number; cachedTokens: number; estimatedCostUsd: number; lastRequestAt?: number }"
	const modTS = "{ model: string; requests: number; errors: number; totalTokens: number; inputTokens: number; outputTokens: number; cachedTokens: number; estimatedCostUsd: number; avgLatencyMs: number }"
	const snapTS = "{ active: Array<" + logTS + ">; meterError?: string; running: boolean; activeMode: boolean; startedAtMs?: number; uptimeSec: number; listenAddr: string; baseUrl: string; pid?: number; lastError?: string; config: " + pubCfgTS + "; boundOAuth?: " + boundOAuthTS + "; engine: " + engTS + "; poolQuota: " + pqTS + "; stats: " + statsTS + "; poolAccounts: Array<" + accTS + ">; modelStats: Array<" + modTS + ">; recentProcessLogs: string[]; updatedAtMs: number }"
	return []contract.RPCSchemaEntry{
		{Method: "codex.revproxyStartService", ReqTS: "Record<string, never>", RespTS: snapTS},
		{Method: "codex.revproxyCheck", ReqTS: "{ model?: string }", RespTS: "{ models: string[]; latency: number }"},
		{Method: "codex.revproxyClient", ReqTS: "{ action: string; id?: string; name?: string; enabled?: boolean }", RespTS: snapTS},
		{Method: "codex.revproxyReport", ReqTS: "{ from: number; to?: number; accountId?: string; clientId?: string; model?: string }", RespTS: "{ total: " + totals + "; today: " + totals + "; series: " + keyed + "; clients: " + keyed + "; accounts: " + keyed + "; models: " + keyed + "; outcomes: " + keyed + "; since: number; bytes: number; step: number }"},
		{Method: "codex.revproxyStatus", ReqTS: "Record<string, never>", RespTS: snapTS},
		{Method: "codex.revproxyLogs", ReqTS: "{ outcome?: string; model?: string; accountId?: string; search?: string; before?: number; beforeId?: string; clientId?: string; from?: number; to?: number; minLatency?: number; missOnly?: boolean; limit?: number }", RespTS: "{ items: Array<" + logTS + ">; total: number; hasMore: boolean }"},
		{Method: "codex.revproxyClearLogs", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean }"},
		{Method: "codex.revproxyUpdateConfig", ReqTS: "{ options?: " + optsTS + "; force?: boolean; port?: number; routingStrategy?: string; boundOAuthAccountId?: string; autoRestartCodex?: boolean; syncWsl?: boolean; customBinaryPath?: string; regenerateApiKey?: boolean }", RespTS: snapTS},
		{Method: "codex.revproxyBindOAuth", ReqTS: "{ accountId: string; taskId?: string }", RespTS: snapTS},
		{Method: "codex.revproxyUpdateWhitelist", ReqTS: "{ accountIds: string[] }", RespTS: snapTS},
		{Method: "codex.revproxySwitchAndStart", ReqTS: "{ launchCodex?: boolean; taskId?: string }", RespTS: snapTS},
		{Method: "codex.revproxyStop", ReqTS: "{ all?: boolean; restoreCodex?: boolean; taskId?: string }", RespTS: snapTS},
		{Method: "codex.revproxyOpenCodex", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean }"},
		{Method: "codex.revproxyCheckEngine", ReqTS: "Record<string, never>", RespTS: engTS},
		{Method: "codex.revproxyDownloadEngine", ReqTS: "Record<string, never>", RespTS: engTS},
		{Method: "codex.revproxyUninstallEngine", ReqTS: "Record<string, never>", RespTS: engTS},
		{Method: "codex.revproxyRevealKey", ReqTS: "{ id?: string }", RespTS: "{ apiKey: string; baseUrl: string }"},
	}
}

func MergeTraceDefaults(dst map[string]string) map[string]string {
	dst["codex.revproxy_pool_search"] = ""
	dst["codex.revproxy_pool_filter"] = "all"
	dst["codex.revproxy_pool_group"] = ""
	dst["codex.revproxy_filters"] = "{}"
	dst["codex.revproxy_range"] = "1h"
	dst["codex.revproxy_metric"] = "n"
	dst["codex.revproxy_access_tab"] = "clients"
	dst["codex.revproxy_advanced"] = "false"
	dst["codex.revproxy_columns"] = "default"
	dst[TraceModalTabKey] = "overview"
	dst[TraceRiskNoticeReadKey] = "false"
	dst[TraceCardHiddenKey] = "false"
	return dst
}

func (m *Manager) RegisterRPC(reg contract.RPCRegistrar) {
	contract.HandleNoParams(reg, "codex.revproxyStartService", m.startService)
	contract.Handle(reg, "codex.revproxyClient", m.updateClient)
	contract.Handle(reg, "codex.revproxyCheck", func(ctx context.Context, p gateway.Probe) (gateway.Result, error) {
		if !m.IsRunning() {
			return gateway.Result{}, fmt.Errorf("服务尚未运行")
		}
		return gateway.Check(ctx, m.store.GetConfig(m.deps.Svc.Host).Port, m.PlainAPIKey(), p.Model)
	})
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
				return nil, fmt.Errorf("客户端未启用")
			}
		}
		return map[string]any{
			"apiKey":  key,
			"baseUrl": m.BaseURL(),
		}, nil
	})
}
