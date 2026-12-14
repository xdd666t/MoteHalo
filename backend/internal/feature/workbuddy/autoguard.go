package workbuddy

import (
	"context"
	"fmt"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
)

func (p *Plugin) EvaluateAutoGuard(ctx context.Context, accs []spi.StoredAccount, activeID string, nowMs int64) spi.AutoSwitchDecision {
	return p.InspectAutoGuard(ctx, accs, activeID, nowMs).Decision
}

type wbAutoGuardCandMeta struct {
	cand spi.AutoGuardCandidate
	proj spi.AccountProjection
}

type wbActiveGuardState struct {
	cur            *spi.StoredAccount
	curPart        string
	curLeft        float64
	hasCurQuota    bool
	activeAbnormal bool
	brokenReason   string
}

func (p *Plugin) resolveActiveGuardState(accs []spi.StoredAccount, activeID string, nowMs int64) wbActiveGuardState {
	var st wbActiveGuardState
	for i := range accs {
		if accs[i].ID != activeID {
			continue
		}
		st.cur = &accs[i]
		curProj := p.ProjectAccount(accs[i], nowMs)
		st.curPart = decodePayload(accs[i]).Partition
		if broken, msg := spi.IsActiveAccountBroken(accs[i], curProj); broken {
			st.activeAbnormal, st.brokenReason = true, msg
		}
		if q := decodeQuota(accs[i]); q != nil {
			st.curLeft, st.hasCurQuota = q.TotalLeft, !q.Unlimited
		}
		break
	}
	return st
}

func (p *Plugin) evalAutoGuardCandidate(a spi.StoredAccount, cfg AlertConfig, st wbActiveGuardState, minCand int, nowMs int64) (*wbAutoGuardCandMeta, *spi.AutoSwitchSkippedAccount) {
	proj := p.ProjectAccount(a, nowMs)
	title := spi.NonEmptyOr(proj.Title, a.Identity)
	if st.curPart != "" && decodePayload(a).Partition != st.curPart {
		return nil, &spi.AutoSwitchSkippedAccount{ID: a.ID, Title: title, Reason: "wrong_partition", Detail: "渠道分区与当前活跃账号不同"}
	}
	if !proj.EligibleForAuto {
		return nil, &spi.AutoSwitchSkippedAccount{ID: a.ID, Title: title, Reason: "abnormal", Detail: spi.NonEmptyOr(proj.StatusWarning, "账号异常或需重新登录")}
	}
	if skip := checkWBAutoGuardScope(a, title, cfg); skip != nil {
		return nil, skip
	}
	cq := decodeQuota(a)
	if cq == nil {
		return nil, &spi.AutoSwitchSkippedAccount{ID: a.ID, Title: title, Reason: "low_quota", Detail: "尚未拉取积分数据"}
	}
	candLeft := cq.TotalLeft
	if cq.Unlimited {
		candLeft = 1e9
	}
	if candLeft <= cfg.CreditLeftThreshold || (!st.activeAbnormal && st.hasCurQuota && candLeft <= st.curLeft) {
		return nil, &spi.AutoSwitchSkippedAccount{ID: a.ID, Title: title, Reason: "low_quota", Detail: fmt.Sprintf("剩余积分 %s 未高于触发阈值", hostenv.FormatCompactCredits(cq.TotalLeft))}
	}
	if minCand > 0 && !cq.Unlimited && proj.RemainingPct != nil && *proj.RemainingPct < minCand {
		return nil, &spi.AutoSwitchSkippedAccount{ID: a.ID, Title: title, Reason: "low_quota", Detail: fmt.Sprintf("剩余占比 %d%% < 最低起跳 %d%%", *proj.RemainingPct, minCand)}
	}
	cand := spi.AutoGuardCandidate{ID: a.ID, Score: candLeft, ExpiresAtMs: cq.NextExpiryAt, Priority: a.Priority, Unlimited: cq.Unlimited, Expiring: cq.Expiring24h > 0}
	return &wbAutoGuardCandMeta{cand: cand, proj: proj}, nil
}

func checkWBAutoGuardScope(a spi.StoredAccount, title string, cfg AlertConfig) *spi.AutoSwitchSkippedAccount {
	if cfg.ScopeMode == "group" && (cfg.CandidateGroupID == "" || a.GroupID != cfg.CandidateGroupID) {
		return &spi.AutoSwitchSkippedAccount{ID: a.ID, Title: title, Reason: "out_of_scope", Detail: "不在指定候选分组内"}
	}
	if cfg.ScopeMode == "selected" {
		for _, id := range cfg.CandidateAccountIDs {
			if id == a.ID {
				return nil
			}
		}
		return &spi.AutoSwitchSkippedAccount{ID: a.ID, Title: title, Reason: "out_of_scope", Detail: "未入选指定账号池"}
	}
	return nil
}

// InspectAutoGuard 输出 WorkBuddy 自动切号的完整权威评估（严格隔离国内版/国际版分区 + 积分阈值 + 异常故障接管）。
func (p *Plugin) InspectAutoGuard(ctx context.Context, accs []spi.StoredAccount, activeID string, nowMs int64) spi.AutoGuardInspection {
	cfg := p.loadSettings(ctx).Alert
	execMode := spi.NormalizeAutoSwitchExecutionMode(cfg.ExecutionMode)
	insp := spi.AutoGuardInspection{
		Enabled: cfg.AutoSwitchEnabled, ExecutionMode: execMode,
		SelectionStrategy: spi.NormalizeAutoSwitchSelectionStrategy(cfg.SelectionStrategy),
		TriggerHint:       fmt.Sprintf("剩余积分 ≤ %s", hostenv.FormatCompactCredits(cfg.CreditLeftThreshold)),
	}
	st := p.resolveActiveGuardState(accs, activeID, nowMs)
	minCand := spi.ClampMinCandidateRemaining(cfg.MinCandidateRemaining)
	cands := make([]spi.AutoGuardCandidate, 0, len(accs))
	metaByID := make(map[string]wbAutoGuardCandMeta, len(accs))

	for _, a := range accs {
		if a.ID == activeID {
			continue
		}
		meta, skip := p.evalAutoGuardCandidate(a, cfg, st, minCand, nowMs)
		if skip != nil {
			insp.Skipped = append(insp.Skipped, *skip)
			continue
		}
		cands = append(cands, meta.cand)
		metaByID[a.ID] = *meta
	}

	ranked := spi.RankAutoGuardCandidates(cfg.SelectionStrategy, cands, nowMs)
	insp.RankedCandidates = make([]spi.AutoSwitchCandidateView, 0, len(ranked))
	for idx, cid := range ranked {
		m := metaByID[cid]
		insp.RankedCandidates = append(insp.RankedCandidates, spi.AutoSwitchCandidateView{
			ID: cid, Title: spi.NonEmptyOr(m.proj.Title, cid), Subtitle: m.proj.Subtitle,
			PlanLabel: m.proj.PlanLabel, PrimaryMetric: m.proj.PrimaryMetric, EffectivePct: m.proj.RemainingPct,
			ReasonTag: spi.FormatAutoGuardCandidateReason(cfg.SelectionStrategy, idx, m.cand, m.proj.PrimaryMetric, nowMs),
		})
	}
	if !cfg.AutoSwitchEnabled || st.cur == nil || len(ranked) == 0 {
		return insp
	}
	reason, urgent := resolveWBAutoSwitchTrigger(cfg, st)
	if reason == "" {
		return insp
	}
	insp.Decision = spi.AutoSwitchDecision{
		ShouldSwitch: true, CandidateID: ranked[0], CandidateIDs: ranked, Reason: reason,
		ExecutionMode: execMode, Urgent: urgent, ActiveAbnormal: st.activeAbnormal,
		CooldownSec: cfg.CooldownSeconds, FailQuarantineMin: cfg.FailQuarantineMinutes,
	}
	return insp
}

func resolveWBAutoSwitchTrigger(cfg AlertConfig, st wbActiveGuardState) (string, bool) {
	if st.activeAbnormal {
		return st.brokenReason, true
	}
	if q := decodeQuota(*st.cur); q != nil && !q.Unlimited && q.TotalLeft <= cfg.CreditLeftThreshold {
		return fmt.Sprintf("WorkBuddy 剩余积分 %.0f ≤ 阈值 %.0f", q.TotalLeft, cfg.CreditLeftThreshold),
			q.TotalLeft <= 0 && spi.EffectiveUrgentBypass(cfg.UrgentBypassCooldown)
	}
	return "", false
}
