package revproxy

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/contract"
	"mote/backend/internal/feature/codex/proto"
)

// StatusSnapshot 聚合实时进程态、白名单号池、5h/7d 聚合配额、调用统计与模型明细。
func (m *Manager) StatusSnapshot(ctx context.Context) StatusSnapshot {
	nowMs := time.Now().UnixMilli()
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	logs := m.store.log.List()
	stats, accAggs, modelStats := computeStatsAndBreakdowns(logs, nowMs)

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
	eng := m.inspectEngineLocked(cfg)
	mgmtCopy := make(map[string]mgmtAuthRuntime, len(m.mgmtRuntime))
	for k, v := range m.mgmtRuntime {
		mgmtCopy[k] = v
	}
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
		Running:     running,
		ActiveMode:  cfg.ActiveMode,
		StartedAtMs: startedAt,
		UptimeSec:   uptime,
		ListenAddr:  fmt.Sprintf("127.0.0.1:%d", cfg.Port),
		BaseURL:     baseURL,
		PID:         pid,
		LastError:   lastErr,
		Config: PublicConfig{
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
	} else if rt, ok := mgmt[acc.ID]; ok && rt.Unavailable {
		health = "cooldown"
		detail = spi.NonEmptyOr(rt.StatusDetail, "限流冷却中")
		cooldownUntil = rt.CooldownUntil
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
		switch item.Health {
		case "healthy":
			pq.HealthyCount++
			if item.HasHourly {
				sumH += item.HourlyPct
				cntH++
			}
			if item.HasWeekly {
				sumW += item.WeeklyPct
				cntW++
			}
		case "cooldown":
			pq.CooldownCount++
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
		pq.HasHourly, pq.HourlyAvgPct = true, sumH/cntH
	}
	if cntW > 0 {
		pq.HasWeekly, pq.WeeklyAvgPct = true, sumW/cntW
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
	mgmtCopy := make(map[string]mgmtAuthRuntime, len(m.mgmtRuntime))
	for k, v := range m.mgmtRuntime {
		mgmtCopy[k] = v
	}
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
		v := pq.HourlyAvgPct
		remPct = &v
		primary = fmt.Sprintf("5h %d%%", v)
		chips = append(chips, spi.QuotaChip{Key: "5h", Label: "5h", Percentage: v, ValueText: fmt.Sprintf("%d%%", v)})
	}
	if pq.HasWeekly {
		secondary = fmt.Sprintf("7d %d%%", pq.WeeklyAvgPct)
		chips = append(chips, spi.QuotaChip{Key: "7d", Label: "7d", Percentage: pq.WeeklyAvgPct, ValueText: fmt.Sprintf("%d%%", pq.WeeklyAvgPct)})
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

// QueryLogs 按状态、模型、账号与关键词筛选并返回倒序分页日志。
func (m *Manager) QueryLogs(outcome, model, accountID, search string, offset, limit int) LogsPageResult {
	all := m.store.log.List()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	outFilter := strings.ToLower(strings.TrimSpace(outcome))
	modFilter := strings.ToLower(strings.TrimSpace(model))
	accFilter := strings.TrimSpace(accountID)
	q := strings.ToLower(strings.TrimSpace(search))

	matched := make([]RequestLogRecord, 0, len(all))
	for i := len(all) - 1; i >= 0; i-- {
		rec := all[i]
		if outFilter != "" && outFilter != "all" && strings.ToLower(rec.Outcome) != outFilter {
			continue
		}
		if modFilter != "" && modFilter != "all" && strings.ToLower(rec.Model) != modFilter {
			continue
		}
		if accFilter != "" && accFilter != "all" && rec.AccountID != accFilter {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(rec.Model+" "+rec.AccountLabel+" "+rec.Path+" "+rec.ErrorMessage), q) {
			continue
		}
		matched = append(matched, rec)
	}
	total := len(matched)
	if offset >= total {
		return LogsPageResult{Items: []RequestLogRecord{}, Total: total, HasMore: false}
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return LogsPageResult{
		Items:   matched[offset:end],
		Total:   total,
		HasMore: end < total,
	}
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
	const pubCfgTS = "{ port: number; routingStrategy: string; whitelistAccountIds: string[]; boundOAuthAccountId?: string; autoRestartCodex: boolean; syncWsl: boolean; customBinaryPath?: string; apiKeyMasked: string; baseUrl: string }"
	const boundOAuthTS = "{ accountId: string; email: string; workspaceName?: string; planType?: string; status: string; statusDetail?: string; inPool: boolean }"
	const engTS = "{ installed: boolean; binaryPath?: string; source: string; version?: string; latestVersion?: string; updateAvailable: boolean; downloading: boolean; downloadPercent: number; downloadStage?: string; downloadError?: string; assetName?: string; checkedAt?: number }"
	const pqTS = "{ totalCount: number; healthyCount: number; cooldownCount: number; abnormalCount: number; hasHourly: boolean; hourlyAvgPct: number; hasWeekly: boolean; weeklyAvgPct: number }"
	const statsTS = "{ totalRequests: number; successRequests: number; errorRequests: number; canceledRequests: number; successRatePct: number; totalTokens: number; inputTokens: number; outputTokens: number; cachedTokens: number; cacheHitRatePct: number; estimatedCostUsd: number; avgLatencyMs: number; todayRequests: number; todayTokens: number; todayCostUsd: number }"
	const accTS = "{ accountId: string; email: string; workspaceName?: string; planType?: string; groupId?: string; whitelisted: boolean; eligible: boolean; ineligibleReason?: string; health: string; cooldownUntil?: number; statusDetail?: string; hasHourly: boolean; hourlyPct: number; hourlyResetAt?: number; hasWeekly: boolean; weeklyPct: number; weeklyResetAt?: number; requests: number; errors: number; totalTokens: number; inputTokens: number; outputTokens: number; cachedTokens: number; estimatedCostUsd: number; lastRequestAt?: number }"
	const modTS = "{ model: string; requests: number; errors: number; totalTokens: number; inputTokens: number; outputTokens: number; cachedTokens: number; estimatedCostUsd: number; avgLatencyMs: number }"
	const snapTS = "{ running: boolean; activeMode: boolean; startedAtMs?: number; uptimeSec: number; listenAddr: string; baseUrl: string; pid?: number; lastError?: string; config: " + pubCfgTS + "; boundOAuth?: " + boundOAuthTS + "; engine: " + engTS + "; poolQuota: " + pqTS + "; stats: " + statsTS + "; poolAccounts: Array<" + accTS + ">; modelStats: Array<" + modTS + ">; recentProcessLogs: string[]; updatedAtMs: number }"
	const logTS = "{ id: string; timestampMs: number; method: string; path: string; model: string; accountId?: string; accountLabel?: string; statusCode: number; outcome: string; latencyMs: number; inputTokens: number; outputTokens: number; cachedTokens: number; totalTokens: number; estimatedCostUsd: number; stream: boolean; errorMessage?: string }"

	return []contract.RPCSchemaEntry{
		{Method: "codex.revproxyStatus", ReqTS: "Record<string, never>", RespTS: snapTS},
		{Method: "codex.revproxyLogs", ReqTS: "{ outcome?: string; model?: string; accountId?: string; search?: string; offset?: number; limit?: number }", RespTS: "{ items: Array<" + logTS + ">; total: number; hasMore: boolean }"},
		{Method: "codex.revproxyClearLogs", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean }"},
		{Method: "codex.revproxyUpdateConfig", ReqTS: "{ port?: number; routingStrategy?: string; boundOAuthAccountId?: string; autoRestartCodex?: boolean; syncWsl?: boolean; customBinaryPath?: string; regenerateApiKey?: boolean }", RespTS: snapTS},
		{Method: "codex.revproxyBindOAuth", ReqTS: "{ accountId: string; taskId?: string }", RespTS: snapTS},
		{Method: "codex.revproxyUpdateWhitelist", ReqTS: "{ accountIds: string[] }", RespTS: snapTS},
		{Method: "codex.revproxySwitchAndStart", ReqTS: "{ launchCodex?: boolean; taskId?: string }", RespTS: snapTS},
		{Method: "codex.revproxyStop", ReqTS: "{ restoreCodex?: boolean; taskId?: string }", RespTS: snapTS},
		{Method: "codex.revproxyOpenCodex", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean }"},
		{Method: "codex.revproxyCheckEngine", ReqTS: "Record<string, never>", RespTS: engTS},
		{Method: "codex.revproxyDownloadEngine", ReqTS: "Record<string, never>", RespTS: engTS},
		{Method: "codex.revproxyUninstallEngine", ReqTS: "Record<string, never>", RespTS: engTS},
		{Method: "codex.revproxyRevealKey", ReqTS: "Record<string, never>", RespTS: "{ apiKey: string; baseUrl: string }"},
	}
}

func MergeTraceDefaults(dst map[string]string) map[string]string {
	dst[TraceModalTabKey] = "overview"
	dst[TraceCardHiddenKey] = "false"
	return dst
}

func (m *Manager) RegisterRPC(reg contract.RPCRegistrar) {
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
			RestoreCodex *bool  `json:"restoreCodex"`
			TaskID       string `json:"taskId"`
		}](raw)
		restore := true
		if in.RestoreCodex != nil {
			restore = *in.RestoreCodex
		}
		return m.StopWithTask(ctx, restore, in.TaskID)
	})
	reg.Register("codex.revproxyOpenCodex", func(ctx context.Context, _ json.RawMessage) (any, error) {
		if err := m.OpenCodex(ctx); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
}

func (m *Manager) registerEngineAndLogRPC(reg contract.RPCRegistrar) {
	reg.Register("codex.revproxyLogs", func(_ context.Context, raw json.RawMessage) (any, error) {
		in, _ := contract.DecodeParams[struct {
			Outcome   string `json:"outcome"`
			Model     string `json:"model"`
			AccountID string `json:"accountId"`
			Search    string `json:"search"`
			Offset    int    `json:"offset"`
			Limit     int    `json:"limit"`
		}](raw)
		return m.QueryLogs(in.Outcome, in.Model, in.AccountID, in.Search, in.Offset, in.Limit), nil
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
	reg.Register("codex.revproxyRevealKey", func(_ context.Context, _ json.RawMessage) (any, error) {
		return map[string]any{
			"apiKey":  m.PlainAPIKey(),
			"baseUrl": m.BaseURL(),
		}, nil
	})
}
