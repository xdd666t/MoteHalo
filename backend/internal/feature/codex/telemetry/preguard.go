package telemetry

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
	"mote/backend/internal/feature/codex/proto"
)

const (
	codexYellowBandMarginPct     = 10
	codexDirectMaxAnchorAgeMs    = 30 * 60 * 1000
	codexDirectMaxDriftPct       = 2.0
	codexPrewarmTokenLeadSec     = 15 * 60
	codexShortBurnWindowMs       = 3 * 60 * 1000
	codexUrgentRawRemainingPct   = 5.0
	codexUrgentEtaToZeroSeconds  = 90
	codexFastBurnThresholdPctMin = 1.5
	codexMaxDynamicCushionPct    = 10
)

// WatchTargets 声明 Codex 本地 rollout 会话目录，供 OS 内核文件监听器零轮询监听。
func (e *Engine) WatchTargets(ctx context.Context) []spi.WatchDirSpec {
	var out []spi.WatchDirSpec
	seen := make(map[string]struct{})
	addDir := func(dir string) {
		cl := filepath.Clean(strings.TrimSpace(dir))
		if cl == "" {
			return
		}
		k := strings.ToLower(cl)
		if _, dup := seen[k]; dup {
			return
		}
		seen[k] = struct{}{}
		out = append(out, spi.WatchDirSpec{
			Dir: cl, Recursive: true, Suffixes: []string{".jsonl"},
		})
	}
	if home := e.deps.CodexHomeDir(); home != "" {
		addDir(filepath.Join(home, "sessions"))
	}
	if cfg := e.deps.LoadSettings(ctx); cfg.SyncWSL && strings.TrimSpace(cfg.WSLConfigDir) != "" {
		addDir(filepath.Join(cfg.WSLConfigDir, "sessions"))
	}
	for _, b := range e.BoundInstanceRoots(ctx) {
		addDir(filepath.Join(b.Dir, "sessions"))
	}
	return out
}

// OnLocalActivity 响应 OS 内核事件：仅从变更的 rollout .jsonl 字节偏移处增量续读，嗅探 429 与回合边界。
func (e *Engine) OnLocalActivity(_ context.Context, changedPaths []string, nowMs int64) spi.LocalActivitySignal {
	sig := spi.LocalActivitySignal{ObservedAtMs: nowMs}
	if e.Scanner == nil || len(changedPaths) == 0 {
		return sig
	}
	newEvs, turnInProgress, turnCompleted, errMsgs := e.Scanner.IngestChangedPaths(changedPaths, nowMs)
	sig.UsageChanged = len(newEvs) > 0
	sig.TurnInProgress = turnInProgress
	sig.TurnCompleted = turnCompleted
	if sig.UsageChanged {
		e.liveCache.mu.Lock()
		e.liveCache.lastBuiltAt = time.Time{}
		e.liveCache.mu.Unlock()
		e.liveCache.epoch.Add(1)
	}
	for _, m := range errMsgs {
		if !sig.RateLimitHit && spi.ContainsRateLimitSignal(m) {
			sig.RateLimitHit = true
			sig.RateLimitMsg = m
		}
		if !sig.AuthErrorHit && spi.ContainsAuthFailureSignal(m) {
			sig.AuthErrorHit = true
			sig.AuthErrorMsg = m
		}
	}
	return sig
}

// PrewarmCandidate 在黄区预警带提前刷新顺位备用号的临期 Codex OAuth JWT，消除切号关键路径网络 RTT。
func (e *Engine) PrewarmCandidate(ctx context.Context, acc spi.StoredAccount, nowMs int64) (spi.AccountMutation, bool, error) {
	pl := proto.DecodePayload(acc)
	if pl.AuthMode == "apikey" {
		return spi.AccountMutation{}, false, nil
	}
	creds := e.deps.OpenCredentials(acc)
	if strings.TrimSpace(creds.RefreshToken) == "" {
		return spi.AccountMutation{}, false, nil
	}
	expSec := hostenv.JWTExpUnix(creds.AccessToken)
	nowSec := nowMs / 1000
	if strings.TrimSpace(creds.AccessToken) != "" && expSec > nowSec+codexPrewarmTokenLeadSec {
		return spi.AccountMutation{}, false, nil
	}
	refreshed, errCode, err := e.deps.RefreshToken(ctx, creds.RefreshToken, creds.IDToken, creds.AccessToken)
	if err != nil {
		class, reauth, revoked, friendly := proto.ClassifyAuthError(errCode, err.Error())
		if class != proto.AuthErrTransient && class != proto.AuthErrReused {
			e.deps.RecordAuthError(ctx, acc, pl, friendly, reauth, revoked)
		}
		return spi.AccountMutation{}, false, fmt.Errorf("预热刷新 Codex Token 失败: %s", friendly)
	}
	creds.AccessToken = refreshed.AccessToken
	if refreshed.RefreshToken != "" {
		creds.RefreshToken = refreshed.RefreshToken
	}
	if refreshed.IDToken != "" {
		creds.IDToken = refreshed.IDToken
	}
	pl.TokenGeneration++
	pl.TokenUpdatedAt = nowSec
	sealed := e.deps.SealCredentials(creds)
	return spi.AccountMutation{
		CredentialsSealed: &sealed,
		Payload:           hostenv.MustMarshalJSON(pl),
		RequiresReauth:    hostenv.BoolPtr(false),
		ReauthReason:      hostenv.StrPtr(""),
	}, true, nil
}

type preGuardEvalContext struct {
	accID          string
	cfg            proto.AutoSwitchConfig
	pricingMode    string
	nowMs          int64
	acctDescEvents []spi.UsageEvent
	rateMatcher    *usage.RateMatcher
}

// InspectPreGuardState 输出 Codex 黄区预警带、高置信红区 0-RTT 直切判定、归零紧急核验与速率 ETA。
func (e *Engine) InspectPreGuardState(ctx context.Context, acc spi.StoredAccount, nowMs int64) spi.PreGuardCheckResult {
	var res spi.PreGuardCheckResult
	pl := proto.DecodePayload(acc)
	q := proto.DecodeQuota(acc)
	if pl.AuthMode == "apikey" || q == nil {
		return res
	}
	cfg := e.deps.LoadSettings(ctx).AutoSwitch
	if !cfg.AutoSwitchEnabled && !cfg.AlertEnabled {
		return res
	}
	ec := e.buildPreGuardEvalContext(ctx, acc, cfg, nowMs)
	e.evalPreGuardWindow(&res, ec, q.HourlyPresent, "5h", "5h", q.HourlyPercentage, q.HourlyRemotePercentage, q.HourlyLive, cfg.PrimaryThreshold)
	e.evalPreGuardWindow(&res, ec, q.WeeklyPresent, "7d", "7d", q.WeeklyPercentage, q.WeeklyRemotePercentage, q.WeeklyLive, cfg.SecondaryThreshold)
	return res
}

func (e *Engine) buildPreGuardEvalContext(ctx context.Context, acc spi.StoredAccount, cfg proto.AutoSwitchConfig, nowMs int64) preGuardEvalContext {
	acctKey := e.UsageAccountKey(acc)
	_, pricingMode := e.strategyAndPricing(ctx)
	ec := preGuardEvalContext{accID: acc.ID, cfg: cfg, pricingMode: pricingMode, nowMs: nowMs}
	if e.Scanner == nil {
		return ec
	}
	if idx, m, idxErr := e.getLiveQuotaIndex(ctx, pricingMode); idxErr == nil {
		if idx != nil {
			ec.acctDescEvents = idx.ByAccountDESC[strings.ToLower(strings.TrimSpace(acctKey))]
		}
		ec.rateMatcher = m
	}
	return ec
}

func (e *Engine) evalPreGuardWindow(
	res *spi.PreGuardCheckResult,
	ec preGuardEvalContext,
	present bool,
	label, periodKey string,
	pct int,
	remotePtr *int,
	live *spi.LiveQuotaWindowMeta,
	th int,
) {
	if !present || th <= 0 {
		return
	}
	rawPct := float64(pct)
	if live != nil && live.Projected {
		rawPct = math.Max(0, live.AnchorFraction*100.0-live.EstimatedDropPct)
	}
	winRate := computeWindowBurnRate(ec, live, rawPct)
	etaToZeroSec := updateBurnRateAndETA(res, winRate, rawPct, th)
	dynCushion, effectiveTh := computeDynamicThreshold(winRate, th)

	if rawPct <= float64(effectiveTh+codexYellowBandMarginPct) || (res.EtaSeconds > 0 && res.EtaSeconds <= 180) {
		res.InYellowBand = true
	}
	if live == nil || !live.Projected || rawPct > float64(effectiveTh) {
		return
	}
	rPct := proto.RemoteAnchorPct(pct, remotePtr, live)
	if rPct <= th || rawPct > float64(effectiveTh) {
		return
	}
	res.Needed = true
	if res.Reason == "" {
		res.Reason = formatPreGuardReason(label, pct, th, dynCushion, effectiveTh, winRate, rawPct)
	}
	if live.FloorClamped || rawPct <= codexUrgentRawRemainingPct || (etaToZeroSec > 0 && etaToZeroSec <= codexUrgentEtaToZeroSeconds) {
		res.Urgent = true
	}
	if e.isHighConfidenceDirectSwitch(ec, periodKey, live) {
		res.HighConfidenceDirect = true
	}
}

func computeWindowBurnRate(ec preGuardEvalContext, live *spi.LiveQuotaWindowMeta, rawPct float64) float64 {
	if live == nil || !live.Projected {
		return 0
	}
	var winRate float64
	if live.BudgetUsd > 0 && len(ec.acctDescEvents) > 0 && ec.rateMatcher != nil {
		winStart := max(ec.nowMs-codexShortBurnWindowMs, live.AnchorAtMs)
		if ec.nowMs-winStart >= 15_000 {
			c3m, _, r3m, _ := usage.SumEventsWindowDESC(ec.acctDescEvents, nil, nil, winStart, ec.nowMs, ec.rateMatcher, ec.pricingMode)
			if r3m > 0 && c3m > 0 {
				spanMin := math.Max(0.5, float64(ec.nowMs-winStart)/60_000.0)
				winRate = math.Max(winRate, ((c3m/live.BudgetUsd)*100.0)/spanMin)
			}
		}
	}
	if live.AnchorAtMs > 0 && ec.nowMs > live.AnchorAtMs {
		elapsedMin := float64(ec.nowMs-live.AnchorAtMs) / 60_000.0
		dropPct := math.Max(0, live.AnchorFraction*100.0-rawPct)
		if elapsedMin >= 0.25 && dropPct > 0.2 {
			winRate = math.Max(winRate, dropPct/elapsedMin)
		}
	}
	return winRate
}

func updateBurnRateAndETA(res *spi.PreGuardCheckResult, winRate, rawPct float64, th int) int {
	if winRate <= 0 {
		return 0
	}
	if winRate > res.BurnRatePctPerMin {
		res.BurnRatePctPerMin = math.Round(winRate*100) / 100
	}
	if remToTh := rawPct - float64(th); remToTh > 0 {
		eta := int(math.Round((remToTh / winRate) * 60.0))
		if eta > 0 && (res.EtaSeconds == 0 || eta < res.EtaSeconds) {
			res.EtaSeconds = eta
		}
	}
	if rawPct > 0 {
		return int(math.Round((rawPct / winRate) * 60.0))
	}
	return 0
}

func computeDynamicThreshold(winRate float64, th int) (int, int) {
	dynCushion := 0
	if winRate >= codexFastBurnThresholdPctMin {
		dynCushion = min(codexMaxDynamicCushionPct, int(math.Ceil(winRate)))
	}
	effectiveTh := th + dynCushion
	if effectiveTh > 50 && th <= 50 {
		effectiveTh = 50
	}
	return dynCushion, effectiveTh
}

func formatPreGuardReason(label string, pct, th, dynCushion, effectiveTh int, winRate, rawPct float64) string {
	if dynCushion > 0 && rawPct > float64(th) {
		return fmt.Sprintf("Codex %s 高速消耗 %.1f%%/min，余量 %.0f%% 触及预测安全垫 %d%%（阈值 %d%%）",
			label, winRate, rawPct, effectiveTh, th)
	}
	return fmt.Sprintf("Codex %s 实时推算余量 %d%% ≤ 阈值 %d%%", label, pct, th)
}

func (e *Engine) isHighConfidenceDirectSwitch(ec preGuardEvalContext, periodKey string, live *spi.LiveQuotaWindowMeta) bool {
	if !ec.cfg.AutoSwitchEnabled || !strings.EqualFold(live.BudgetConfidence, "high") {
		return false
	}
	if live.AnchorAtMs <= 0 || ec.nowMs-live.AnchorAtMs > codexDirectMaxAnchorAgeMs {
		return false
	}
	rec := e.lastReconcile(ec.accID + "::" + periodKey)
	return rec == nil || math.Abs(rec.CorrectionDeltaPct) <= codexDirectMaxDriftPct
}
