package telemetry

import (
	"context"
	"fmt"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/feature/codex/proto"
)

const codexCandidateHysteresisPct = 5

func codexCandidateHysteresisFloor(threshold int) int {
	if threshold <= 0 {
		return 0
	}
	if threshold >= 95 {
		return threshold + 1
	}
	return min(95, threshold+codexCandidateHysteresisPct)
}

func (e *Engine) EvaluateAutoGuard(ctx context.Context, accs []spi.StoredAccount, activeID string, nowMs int64) spi.AutoSwitchDecision {
	return e.InspectAutoGuard(ctx, accs, activeID, nowMs).Decision
}

type autoGuardCandMeta struct {
	cand   spi.AutoGuardCandidate
	proj   spi.AccountProjection
	effPct *int
}

// InspectAutoGuard 输出 Codex 自动切号的完整权威评估（决策 + 候选顺位 + 跳过原因）。
func (e *Engine) InspectAutoGuard(ctx context.Context, accs []spi.StoredAccount, activeID string, nowMs int64) spi.AutoGuardInspection {
	cfg := e.deps.LoadSettings(ctx).AutoSwitch
	execMode := spi.NormalizeAutoSwitchExecutionMode(cfg.ExecutionMode)
	insp := spi.AutoGuardInspection{
		Enabled:           cfg.AutoSwitchEnabled,
		ExecutionMode:     execMode,
		SelectionStrategy: spi.NormalizeAutoSwitchSelectionStrategy(cfg.SelectionStrategy),
		TriggerHint:       fmt.Sprintf("5h ≤ %d%% · 7d ≤ %d%%", cfg.PrimaryThreshold, cfg.SecondaryThreshold),
	}

	cur, curProj := e.findActiveAccount(accs, activeID, nowMs)
	cands, metaByID, skipped := e.collectAutoGuardCandidates(accs, activeID, cfg, nowMs)
	insp.Skipped = skipped
	ranked := spi.RankAutoGuardCandidates(cfg.SelectionStrategy, cands, nowMs)
	insp.RankedCandidates = buildRankedCandidateViews(ranked, metaByID, cfg.SelectionStrategy, nowMs)

	if !cfg.AutoSwitchEnabled || cur == nil || len(ranked) == 0 || proto.DecodePayload(*cur).AuthMode == "apikey" {
		return insp
	}
	reason, urgent, activeAbnormal := resolveAutoGuardTrigger(*cur, curProj, cfg, nowMs)
	if reason == "" {
		return insp
	}
	insp.Decision = spi.AutoSwitchDecision{
		ShouldSwitch:         true,
		CandidateID:          ranked[0],
		CandidateIDs:         ranked,
		Reason:               reason,
		ExecutionMode:        execMode,
		Urgent:               urgent && (activeAbnormal || spi.EffectiveUrgentBypass(cfg.UrgentBypassCooldown)),
		ActiveAbnormal:       activeAbnormal,
		CooldownSec:          cfg.CooldownSeconds,
		FailQuarantineMin:    cfg.FailQuarantineMinutes,
		AutoResumeEnabled:    spi.EffectiveTaskResumeEnabled(cfg.AutoResumeEnabled),
		AutoResumeMode:       spi.NormalizeTaskResumeMode(cfg.AutoResumeMode),
		AutoResumePrompt:     cfg.AutoResumePrompt,
		AutoResumeMaxRelays:  spi.ClampTaskResumeMaxRelays(cfg.AutoResumeMaxRelays),
		AutoResumeIncludeGit: spi.EffectiveTaskResumeIncludeGit(cfg.AutoResumeIncludeGit),
	}
	return insp
}

func (e *Engine) findActiveAccount(accs []spi.StoredAccount, activeID string, nowMs int64) (*spi.StoredAccount, spi.AccountProjection) {
	for i := range accs {
		if accs[i].ID == activeID {
			return &accs[i], e.deps.ProjectAccount(accs[i], nowMs)
		}
	}
	return nil, spi.AccountProjection{}
}

func (e *Engine) collectAutoGuardCandidates(
	accs []spi.StoredAccount,
	activeID string,
	cfg proto.AutoSwitchConfig,
	nowMs int64,
) ([]spi.AutoGuardCandidate, map[string]autoGuardCandMeta, []spi.AutoSwitchSkippedAccount) {
	minCand := spi.ClampMinCandidateRemaining(cfg.MinCandidateRemaining)
	cands := make([]spi.AutoGuardCandidate, 0, len(accs))
	metaByID := make(map[string]autoGuardCandMeta, len(accs))
	var skipped []spi.AutoSwitchSkippedAccount

	for _, a := range accs {
		if a.ID == activeID {
			continue
		}
		meta, skip := e.evaluateCandidateAccount(a, cfg, minCand, nowMs)
		if skip != nil {
			skipped = append(skipped, *skip)
			continue
		}
		cands = append(cands, meta.cand)
		metaByID[a.ID] = meta
	}
	return cands, metaByID, skipped
}

func (e *Engine) evaluateCandidateAccount(
	a spi.StoredAccount,
	cfg proto.AutoSwitchConfig,
	minCand int,
	nowMs int64,
) (autoGuardCandMeta, *spi.AutoSwitchSkippedAccount) {
	proj := e.deps.ProjectAccount(a, nowMs)
	title := spi.NonEmptyOr(proj.Title, a.Identity)
	if !proj.EligibleForAuto {
		return autoGuardCandMeta{}, &spi.AutoSwitchSkippedAccount{
			ID: a.ID, Title: title, Reason: "abnormal",
			Detail: spi.NonEmptyOr(proj.StatusWarning, "账号异常、受限或需重新授权"),
		}
	}
	if !matchCodexScope(a, cfg) {
		return autoGuardCandMeta{}, &spi.AutoSwitchSkippedAccount{
			ID: a.ID, Title: title, Reason: "out_of_scope", Detail: "不在指定候选池范围内",
		}
	}
	qa := proto.DecodeQuota(a)
	if qa == nil {
		return autoGuardCandMeta{}, &spi.AutoSwitchSkippedAccount{
			ID: a.ID, Title: title, Reason: "low_quota", Detail: "尚未拉取配额数据",
		}
	}
	chP, cwP := candidateEffectivePcts(qa, nowMs)
	if detail := checkCandidateQuotaGates(qa, chP, cwP, cfg, minCand); detail != "" {
		return autoGuardCandMeta{}, &spi.AutoSwitchSkippedAccount{
			ID: a.ID, Title: title, Reason: "low_quota", Detail: detail,
		}
	}
	candScore, effPct := scoreCandidateQuota(qa, proj.Score, chP, cwP)
	var activeResetAt int64
	if qa.HourlyPresent && qa.HourlyResetAt > nowMs {
		activeResetAt = qa.HourlyResetAt
	}
	cand := spi.AutoGuardCandidate{
		ID: a.ID, Score: candScore, ResetAtMs: activeResetAt,
		ExpiresAtMs: proj.ExpiresAtMs, Priority: a.Priority, Expiring: proj.ExpiringSoon,
	}
	return autoGuardCandMeta{cand: cand, proj: proj, effPct: effPct}, nil
}

func candidateEffectivePcts(qa *proto.Quota, nowMs int64) (int, int) {
	chP, cwP := EffectiveAuthoritativePcts(qa, nowMs)
	if qa.HourlyLive != nil && qa.HourlyLive.Projected && !qa.HourlyLive.AnchorFromReset && qa.HourlyPercentage < chP {
		chP = qa.HourlyPercentage
	}
	if qa.WeeklyLive != nil && qa.WeeklyLive.Projected && !qa.WeeklyLive.AnchorFromReset && qa.WeeklyPercentage < cwP {
		cwP = qa.WeeklyPercentage
	}
	return chP, cwP
}

func checkCandidateQuotaGates(qa *proto.Quota, chP, cwP int, cfg proto.AutoSwitchConfig, minCand int) string {
	if qa.HourlyPresent && cfg.PrimaryThreshold > 0 && chP <= cfg.PrimaryThreshold {
		return fmt.Sprintf("5h 余量 %d%% ≤ 触发阈值 %d%%", chP, cfg.PrimaryThreshold)
	}
	if qa.WeeklyPresent && cfg.SecondaryThreshold > 0 && cwP <= cfg.SecondaryThreshold {
		return fmt.Sprintf("7d 余量 %d%% ≤ 触发阈值 %d%%", cwP, cfg.SecondaryThreshold)
	}
	if minCand > 0 && ((qa.HourlyPresent && chP < minCand) || (qa.WeeklyPresent && cwP < minCand)) {
		return fmt.Sprintf("窗口余量低于最低起跳要求 %d%%", minCand)
	}
	if hFloor := codexCandidateHysteresisFloor(cfg.PrimaryThreshold); qa.HourlyPresent && hFloor > 0 && chP < hFloor {
		return fmt.Sprintf("5h 余量 %d%% 接近触发阈值 %d%%（需 ≥ %d%% 防抖安全余量）", chP, cfg.PrimaryThreshold, hFloor)
	}
	if wFloor := codexCandidateHysteresisFloor(cfg.SecondaryThreshold); qa.WeeklyPresent && wFloor > 0 && cwP < wFloor {
		return fmt.Sprintf("7d 余量 %d%% 接近触发阈值 %d%%（需 ≥ %d%% 防抖安全余量）", cwP, cfg.SecondaryThreshold, wFloor)
	}
	return ""
}

func scoreCandidateQuota(qa *proto.Quota, baseScore float64, chP, cwP int) (float64, *int) {
	candScore := baseScore
	switch {
	case qa.HourlyPresent && qa.WeeklyPresent:
		if rec := float64(chP)*0.65 + float64(cwP)*0.35; rec > candScore {
			candScore = rec
		}
		v := min(chP, cwP)
		return candScore, &v
	case qa.HourlyPresent:
		if float64(chP) > candScore {
			candScore = float64(chP)
		}
		v := chP
		return candScore, &v
	case qa.WeeklyPresent:
		if float64(cwP) > candScore {
			candScore = float64(cwP)
		}
		v := cwP
		return candScore, &v
	default:
		return candScore, nil
	}
}

func buildRankedCandidateViews(ranked []string, metaByID map[string]autoGuardCandMeta, strategy string, nowMs int64) []spi.AutoSwitchCandidateView {
	views := make([]spi.AutoSwitchCandidateView, 0, len(ranked))
	for idx, cid := range ranked {
		m := metaByID[cid]
		metric := m.proj.PrimaryMetric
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

func resolveAutoGuardTrigger(cur spi.StoredAccount, curProj spi.AccountProjection, cfg proto.AutoSwitchConfig, nowMs int64) (reason string, urgent, activeAbnormal bool) {
	if broken, brokenMsg := spi.IsActiveAccountBroken(cur, curProj); broken {
		return brokenMsg, true, true
	}
	qCur := proto.DecodeQuota(cur)
	if qCur == nil {
		return "", false, false
	}
	hPct, wPct := EffectiveAuthoritativePcts(qCur, nowMs)
	if qCur.HourlyPresent && cfg.PrimaryThreshold > 0 && hPct <= cfg.PrimaryThreshold {
		return fmt.Sprintf("Codex 5h 余量 %d%% ≤ %d%%", hPct, cfg.PrimaryThreshold), hPct <= 0, false
	}
	if qCur.WeeklyPresent && cfg.SecondaryThreshold > 0 && wPct <= cfg.SecondaryThreshold {
		return fmt.Sprintf("Codex 7d 余量 %d%% ≤ %d%%", wPct, cfg.SecondaryThreshold), wPct <= 0, false
	}
	return "", false, false
}

func EffectiveAuthoritativePcts(q *proto.Quota, nowMs int64) (hPct, wPct int) {
	hPct = proto.RemoteAnchorPct(q.HourlyPercentage, q.HourlyRemotePercentage, q.HourlyLive)
	if q.HourlyResetAt > 0 && nowMs >= q.HourlyResetAt && (q.HourlyLive == nil || !q.HourlyLive.AnchorFromReset) {
		hPct = 100
	}
	wPct = proto.RemoteAnchorPct(q.WeeklyPercentage, q.WeeklyRemotePercentage, q.WeeklyLive)
	if q.WeeklyResetAt > 0 && nowMs >= q.WeeklyResetAt && (q.WeeklyLive == nil || !q.WeeklyLive.AnchorFromReset) {
		wPct = 100
	}
	return hPct, wPct
}

func matchCodexScope(acc spi.StoredAccount, cfg proto.AutoSwitchConfig) bool {
	switch cfg.ScopeMode {
	case "group":
		return cfg.CandidateGroupID != "" && acc.GroupID == cfg.CandidateGroupID
	case "selected":
		for _, id := range cfg.CandidateAccountIDs {
			if id == acc.ID {
				return true
			}
		}
		return false
	default:
		return true
	}
}
