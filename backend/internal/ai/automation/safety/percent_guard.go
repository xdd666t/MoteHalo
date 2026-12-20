package safety

import (
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

type percentGuardActiveCtx struct {
	idx          int
	part         string
	abnormal     bool
	brokenReason string
	remainPtr    *int
}

type percentCandMeta struct {
	cand   spi.AutoGuardCandidate
	proj   spi.AccountProjection
	effPct *int
}

// EvaluatePercentGuard 是全平台通用的自动切号评估纯函数，强制执行 PartitionKey 渠道隔离与选号策略排序。
func EvaluatePercentGuard(cfg spi.PercentAutoSwitchConfig, accs []spi.StoredAccount, projs []spi.AccountProjection, activeID string) spi.AutoSwitchDecision {
	return EvaluatePercentGuardAt(cfg, accs, projs, activeID, time.Now().UnixMilli())
}

// EvaluatePercentGuardAt 允许注入当前时间戳（毫秒），支持候选账号重置到期恢复、异常号故障接管与 FEFO 防浪费排序。
func EvaluatePercentGuardAt(cfg spi.PercentAutoSwitchConfig, accs []spi.StoredAccount, projs []spi.AccountProjection, activeID string, nowMs int64) spi.AutoSwitchDecision {
	return InspectPercentGuardAt(cfg, accs, projs, activeID, nowMs).Decision
}

// InspectPercentGuardAt 返回全平台通用百分比守卫的完整只读评估（决策 + 权威候选顺位 + 跳过原因），供执行器与 UI 视图共用。
func InspectPercentGuardAt(cfg spi.PercentAutoSwitchConfig, accs []spi.StoredAccount, projs []spi.AccountProjection, activeID string, nowMs int64) spi.AutoGuardInspection {
	threshold := normalizePercentThreshold(cfg.Threshold)
	execMode := spi.NormalizeAutoSwitchExecutionMode(cfg.ExecutionMode)
	insp := spi.AutoGuardInspection{
		Enabled:           cfg.AutoSwitchEnabled,
		ExecutionMode:     execMode,
		SelectionStrategy: spi.NormalizeAutoSwitchSelectionStrategy(cfg.SelectionStrategy),
		TriggerHint:       i18n.T("ai.automation.pctTriggerHint", i18n.Vars{"pct": threshold}),
	}
	if len(accs) != len(projs) {
		return insp
	}

	act := resolvePercentGuardActive(accs, projs, activeID)
	cands, metaByID, skipped := collectPercentGuardCandidates(cfg, accs, projs, act, threshold, nowMs)
	insp.Skipped = skipped

	ranked := spi.RankAutoGuardCandidates(cfg.SelectionStrategy, cands, nowMs)
	insp.RankedCandidates = buildPercentCandidateViews(cfg.SelectionStrategy, ranked, metaByID, nowMs)

	if !cfg.AutoSwitchEnabled || act.idx < 0 {
		return insp
	}
	reason, urgent, shouldTrigger := resolvePercentSwitchTrigger(cfg, projs[act.idx], act, threshold, nowMs)
	insp.ActiveHealthy = !shouldTrigger && (projs[act.idx].Unlimited || projs[act.idx].RemainingPct != nil)
	if !shouldTrigger || len(ranked) == 0 {
		return insp
	}
	insp.Decision = buildPercentSwitchDecision(cfg, execMode, ranked, reason, urgent, act.abnormal)
	return insp
}

func normalizePercentThreshold(threshold int) int {
	if threshold <= 0 || threshold > 100 {
		return 15
	}
	return threshold
}

func resolvePercentGuardActive(accs []spi.StoredAccount, projs []spi.AccountProjection, activeID string) percentGuardActiveCtx {
	act := percentGuardActiveCtx{idx: -1}
	for i := range accs {
		if accs[i].ID == activeID {
			act.idx = i
			break
		}
	}
	if act.idx < 0 {
		return act
	}
	cur := projs[act.idx]
	act.part = strings.ToLower(strings.TrimSpace(spi.NonEmptyOr(cur.PartitionKey, accs[act.idx].PartitionKey)))
	act.abnormal, act.brokenReason = spi.IsActiveAccountBroken(accs[act.idx])
	act.remainPtr = cur.RemainingPct
	return act
}

func collectPercentGuardCandidates(
	cfg spi.PercentAutoSwitchConfig,
	accs []spi.StoredAccount,
	projs []spi.AccountProjection,
	act percentGuardActiveCtx,
	threshold int,
	nowMs int64,
) ([]spi.AutoGuardCandidate, map[string]percentCandMeta, []spi.AutoSwitchSkippedAccount) {
	minCand := spi.ClampMinCandidateRemaining(cfg.MinCandidateRemaining)
	cands := make([]spi.AutoGuardCandidate, 0, len(accs))
	metaByID := make(map[string]percentCandMeta, len(accs))
	var skipped []spi.AutoSwitchSkippedAccount

	for i := range accs {
		if i == act.idx {
			continue
		}
		meta, skip := evaluatePercentCandidate(cfg, accs[i], projs[i], act, threshold, minCand, nowMs)
		if skip != nil {
			skipped = append(skipped, *skip)
			continue
		}
		cands = append(cands, meta.cand)
		metaByID[accs[i].ID] = meta
	}
	return cands, metaByID, skipped
}

func evaluatePercentCandidate(
	cfg spi.PercentAutoSwitchConfig,
	acc spi.StoredAccount,
	p spi.AccountProjection,
	act percentGuardActiveCtx,
	threshold, minCand int,
	nowMs int64,
) (percentCandMeta, *spi.AutoSwitchSkippedAccount) {
	title := spi.NonEmptyOr(p.Title, acc.Identity)
	if !p.CanSwitch || !p.EligibleForAuto || p.Health == "abnormal" {
		return percentCandMeta{}, &spi.AutoSwitchSkippedAccount{
			ID: acc.ID, Title: title, Reason: "abnormal",
			Detail: spi.NonEmptyOr(p.StatusWarning, i18n.T("ai.automation.pctAbnormalFallback")),
		}
	}
	candPart := strings.ToLower(strings.TrimSpace(spi.NonEmptyOr(p.PartitionKey, acc.PartitionKey)))
	if act.part != "" && candPart != act.part {
		return percentCandMeta{}, &spi.AutoSwitchSkippedAccount{
			ID: acc.ID, Title: title, Reason: "wrong_partition", Detail: i18n.T("ai.automation.pctWrongPartition"),
		}
	}
	if !MatchPercentScope(acc, cfg) {
		return percentCandMeta{}, &spi.AutoSwitchSkippedAccount{
			ID: acc.ID, Title: title, Reason: "out_of_scope", Detail: i18n.T("ai.automation.pctOutOfScope"),
		}
	}
	effScore, candResetAt, effPctPtr, skip := resolveCandidateQuotaEligibility(acc.ID, title, p, act, threshold, minCand, nowMs)
	if skip != nil {
		return percentCandMeta{}, skip
	}
	cand := spi.AutoGuardCandidate{
		ID:          acc.ID,
		Score:       effScore,
		ResetAtMs:   candResetAt,
		ExpiresAtMs: p.ExpiresAtMs,
		Priority:    acc.Priority,
		Unlimited:   p.Unlimited,
		Expiring:    p.ExpiringSoon,
	}
	return percentCandMeta{cand: cand, proj: p, effPct: effPctPtr}, nil
}

func resolveCandidateQuotaEligibility(
	id, title string,
	p spi.AccountProjection,
	act percentGuardActiveCtx,
	threshold, minCand int,
	nowMs int64,
) (effScore float64, candResetAt int64, effPctPtr *int, skip *spi.AutoSwitchSkippedAccount) {
	effScore = p.Score
	candResetAt = p.ResetAtMs
	if p.Unlimited {
		return effScore, candResetAt, nil, nil
	}
	var effPct int
	switch {
	case p.ResetAtMs > 0 && nowMs >= p.ResetAtMs:
		effPct = 100
		if effScore < 100 {
			effScore = 100
		}
		candResetAt = 0
	case p.RemainingPct == nil:
		return 0, 0, nil, &spi.AutoSwitchSkippedAccount{
			ID: id, Title: title, Reason: "low_quota", Detail: i18n.T("ai.automation.pctNoQuota"),
		}
	default:
		effPct = *p.RemainingPct
	}
	v := effPct
	effPctPtr = &v
	if effPct <= threshold {
		return 0, 0, nil, &spi.AutoSwitchSkippedAccount{
			ID: id, Title: title, Reason: "low_quota",
			Detail: i18n.T("ai.automation.pctBelowThreshold", i18n.Vars{"pct": effPct, "threshold": threshold}),
		}
	}
	if !act.abnormal && act.remainPtr != nil && effPct <= *act.remainPtr {
		return 0, 0, nil, &spi.AutoSwitchSkippedAccount{
			ID: id, Title: title, Reason: "low_quota",
			Detail: i18n.T("ai.automation.pctNotHigher", i18n.Vars{"pct": effPct, "activePct": *act.remainPtr}),
		}
	}
	if minCand > 0 && effPct < minCand {
		return 0, 0, nil, &spi.AutoSwitchSkippedAccount{
			ID: id, Title: title, Reason: "low_quota",
			Detail: i18n.T("ai.automation.pctBelowMinCand", i18n.Vars{"pct": effPct, "min": minCand}),
		}
	}
	return effScore, candResetAt, effPctPtr, nil
}

func buildPercentCandidateViews(
	strategy string,
	ranked []string,
	metaByID map[string]percentCandMeta,
	nowMs int64,
) []spi.AutoSwitchCandidateView {
	views := make([]spi.AutoSwitchCandidateView, 0, len(ranked))
	for idx, cid := range ranked {
		m := metaByID[cid]
		metric := m.proj.PrimaryMetric
		if m.effPct != nil && m.proj.ResetAtMs > 0 && nowMs >= m.proj.ResetAtMs {
			metric = "100%"
		}
		views = append(views, spi.AutoSwitchCandidateView{
			ID:            cid,
			Title:         spi.NonEmptyOr(m.proj.Title, cid),
			Subtitle:      m.proj.Subtitle,
			PlanLabel:     m.proj.PlanLabel,
			PrimaryMetric: metric,
			EffectivePct:  m.effPct,
			ReasonTag:     spi.FormatAutoGuardCandidateReason(strategy, idx, m.cand, metric, nowMs),
		})
	}
	return views
}

func resolvePercentSwitchTrigger(
	cfg spi.PercentAutoSwitchConfig,
	cur spi.AccountProjection,
	act percentGuardActiveCtx,
	threshold int,
	nowMs int64,
) (reason string, urgent, shouldTrigger bool) {
	if act.abnormal {
		return act.brokenReason, true, true
	}
	if cur.Unlimited || cur.RemainingPct == nil {
		return "", false, false
	}
	if cur.ResetAtMs > 0 && nowMs >= cur.ResetAtMs {
		return "", false, false
	}
	if *cur.RemainingPct > threshold {
		return "", false, false
	}
	reason = i18n.T("ai.automation.pctTriggerReason", i18n.Vars{"pct": *cur.RemainingPct, "threshold": threshold})
	urgent = *cur.RemainingPct <= 0 && spi.EffectiveUrgentBypass(cfg.UrgentBypassCooldown)
	return reason, urgent, true
}

func buildPercentSwitchDecision(
	cfg spi.PercentAutoSwitchConfig,
	execMode string,
	ranked []string,
	reason string,
	urgent, activeAbnormal bool,
) spi.AutoSwitchDecision {
	return spi.AutoSwitchDecision{
		ShouldSwitch:         true,
		CandidateID:          ranked[0],
		CandidateIDs:         ranked,
		Reason:               reason,
		ExecutionMode:        execMode,
		Urgent:               urgent,
		ActiveAbnormal:       activeAbnormal,
		CooldownSec:          cfg.CooldownSeconds,
		FailQuarantineMin:    cfg.FailQuarantineMinutes,
		AutoResumeEnabled:    spi.EffectiveTaskResumeEnabled(cfg.AutoResumeEnabled),
		AutoResumeMode:       spi.NormalizeTaskResumeMode(cfg.AutoResumeMode),
		AutoResumePrompt:     cfg.AutoResumePrompt,
		AutoResumeMaxRelays:  spi.ClampTaskResumeMaxRelays(cfg.AutoResumeMaxRelays),
		AutoResumeIncludeGit: spi.EffectiveTaskResumeIncludeGit(cfg.AutoResumeIncludeGit),
	}
}

// MatchPercentScope 检查账号是否符合自动切号候选池作用域（all / group / selected）。
func MatchPercentScope(acc spi.StoredAccount, cfg spi.PercentAutoSwitchConfig) bool {
	switch strings.ToLower(strings.TrimSpace(cfg.ScopeMode)) {
	case "group":
		return strings.TrimSpace(cfg.CandidateGroupID) != "" && strings.TrimSpace(acc.GroupID) == strings.TrimSpace(cfg.CandidateGroupID)
	case "selected":
		for _, id := range cfg.CandidateAccountIDs {
			if strings.TrimSpace(id) == acc.ID {
				return true
			}
		}
		return false
	default:
		return true
	}
}

// MatchAccountScope 检查账号是否符合分组与标签筛选条件（供通用与平台自定义守卫复用）。
func MatchAccountScope(groupID string, tags []string, targetGroup string, targetTags []string) bool {
	if tg := strings.TrimSpace(targetGroup); tg != "" && strings.TrimSpace(groupID) != tg {
		return false
	}
	if len(targetTags) == 0 {
		return true
	}
	have := make(map[string]struct{}, len(tags))
	for _, t := range tags {
		have[strings.ToLower(strings.TrimSpace(t))] = struct{}{}
	}
	for _, req := range targetTags {
		if _, ok := have[strings.ToLower(strings.TrimSpace(req))]; ok {
			return true
		}
	}
	return false
}
