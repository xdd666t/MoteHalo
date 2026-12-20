package telemetry

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/proto"
)

const (
	codexYellowBandMarginPct    = 10
	codexPrewarmTokenLeadSec    = 15 * 60
	codexShortBurnWindowMs      = 3 * 60 * 1000
	codexUrgentRawRemainingPct  = 5.0
	codexUrgentEtaToZeroSeconds = 90
)

// WatchTargets 声明 Codex 主实例本地 rollout 会话目录（严格排除多开独立实例目录，避免旁路实例串扰主客户端切号）。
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
	return out
}

// InvalidateUsageIndex 同一条会话事件补齐路由归属时，事件 ID 与时间不变，也需要重建账号索引。
func (e *Engine) InvalidateUsageIndex() {
	e.invalidateAccountKeyCache()
	e.liveCache.mu.Lock()
	e.liveCache.lastBuiltAt = time.Time{}
	e.liveCache.mu.Unlock()
	e.liveCache.epoch.Add(1)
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
		e.InvalidateUsageIndex()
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
	if mismatchMsg := proto.CheckCredentialIdentityMismatch(acc, pl, creds); mismatchMsg != "" {
		e.deps.RecordAuthError(ctx, acc, pl, mismatchMsg, true, false)
		return spi.AccountMutation{}, false, proto.IdentityMismatchError{Message: mismatchMsg}
	}
	if strings.TrimSpace(creds.RefreshToken) == "" {
		return spi.AccountMutation{}, false, nil
	}
	expSec := hostenv.JWTExpUnix(creds.AccessToken)
	nowSec := nowMs / 1000
	if strings.TrimSpace(creds.AccessToken) != "" && expSec > nowSec+codexPrewarmTokenLeadSec {
		return spi.AccountMutation{}, false, nil
	}
	refreshed, errCode, err := e.deps.RefreshAccountToken(ctx, acc)
	if err != nil {
		class, reauth, revoked, friendly := proto.ClassifyAuthError(errCode, err.Error())
		if class != proto.AuthErrTransient && class != proto.AuthErrReused {
			e.deps.RecordAuthError(ctx, acc, pl, friendly, reauth, revoked)
		}
		return spi.AccountMutation{}, false, errors.New(i18n.T("codex.prewarmRefreshFailed", friendly))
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
	pricingMode    string
	nowMs          int64
	acctDescEvents []spi.UsageEvent
	rateMatcher    *usage.RateMatcher
}

// InspectPreGuardState 输出 Codex 黄区预警带、归零紧急远端核验线索与速率 ETA（绝不跳过远端确认盲切）。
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
	ec := e.buildPreGuardEvalContext(ctx, acc, nowMs)
	evalPreGuardWindow(&res, ec, q.HourlyPresent, "5h", q.HourlyPercentage, q.HourlyRemotePercentage, q.HourlyLive, cfg.PrimaryThreshold)
	evalPreGuardWindow(&res, ec, q.WeeklyPresent, "7d", q.WeeklyPercentage, q.WeeklyRemotePercentage, q.WeeklyLive, cfg.SecondaryThreshold)
	return res
}

func (e *Engine) buildPreGuardEvalContext(ctx context.Context, acc spi.StoredAccount, nowMs int64) preGuardEvalContext {
	acctKey := e.UsageAccountKey(acc)
	_, pricingMode := e.strategyAndPricing(ctx)
	ec := preGuardEvalContext{pricingMode: pricingMode, nowMs: nowMs}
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

func evalPreGuardWindow(
	res *spi.PreGuardCheckResult,
	ec preGuardEvalContext,
	present bool,
	label string,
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

	if rawPct <= float64(th+codexYellowBandMarginPct) || (res.EtaSeconds > 0 && res.EtaSeconds <= 180) {
		res.InYellowBand = true
	}
	if live == nil || !live.Projected || rawPct > float64(th) {
		return
	}
	rPct := proto.RemoteAnchorPct(pct, remotePtr, live)
	if rPct <= th || rawPct > float64(th) {
		return
	}
	res.Needed = true
	if res.Reason == "" {
		res.Reason = i18n.T("codex.preGuardVerify", label, pct, th)
	}
	if live.FloorClamped || rawPct <= codexUrgentRawRemainingPct || (etaToZeroSec > 0 && etaToZeroSec <= codexUrgentEtaToZeroSeconds) {
		res.Urgent = true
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
