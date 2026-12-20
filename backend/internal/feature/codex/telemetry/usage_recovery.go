package telemetry

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/proto"
	"motehalo/backend/internal/feature/codex/rollout"
)

func (e *Engine) BoundInstanceRoots(ctx context.Context) []rollout.BoundRolloutRoot {
	if e.deps.Svc.Store == nil {
		return nil
	}
	e.refreshAccountKeyCache(ctx)
	insts, err := e.deps.Svc.Store.ListInstances(ctx)
	if err != nil || len(insts) == 0 {
		return nil
	}
	accs, _ := e.deps.Svc.Store.ListAccounts(ctx)
	accKeyByID := make(map[string]string, len(accs))
	for _, a := range accs {
		if k := e.UsageAccountKey(a); k != "" {
			accKeyByID[a.ID] = k
		}
	}
	seen := make(map[string]bool)
	var out []rollout.BoundRolloutRoot
	for _, inst := range insts {
		prof := strings.TrimSpace(inst.ProfileDir)
		accKey := accKeyByID[strings.TrimSpace(inst.BindAccountID)]
		if prof == "" || accKey == "" {
			continue
		}
		cl := filepath.Clean(prof)
		lk := strings.ToLower(cl)
		if !seen[lk] {
			seen[lk] = true
			out = append(out, rollout.BoundRolloutRoot{Dir: cl, AccountKey: accKey})
		}
	}
	return out
}

// ProbeLocalUsageSources 执行轻量目录遍历探测 Codex 本机与隔离实例 rollout-*.jsonl 记录。
func (e *Engine) ProbeLocalUsageSources(ctx context.Context) spi.UsageSourceProbe {
	probe := spi.UsageSourceProbe{SourceLabel: "Codex rollout JSONL"}
	roots := []string{e.deps.CodexHomeDir()}
	if cfg := e.deps.LoadSettings(ctx); cfg.SyncWSL && cfg.WSLConfigDir != "" {
		roots = append(roots, cfg.WSLConfigDir)
	}
	bound := e.BoundInstanceRoots(ctx)
	seenFiles := map[string]bool{}
	for _, r := range roots {
		walkProbeRoot(ctx, r, seenFiles, &probe)
	}
	for _, b := range bound {
		if walkProbeRoot(ctx, b.Dir, seenFiles, &probe) {
			probe.InstanceDirs++
		}
	}
	return probe
}

func walkProbeRoot(ctx context.Context, root string, seenFiles map[string]bool, probe *spi.UsageSourceProbe) bool {
	if strings.TrimSpace(root) == "" {
		return false
	}
	foundInRoot := false
	for _, sub := range []string{"sessions", "archived_sessions"} {
		dir := filepath.Join(root, sub)
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if ctx != nil && ctx.Err() != nil {
				return fs.SkipAll
			}
			if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".jsonl") {
				return nil
			}
			lk := strings.ToLower(filepath.Clean(path))
			if seenFiles[lk] {
				return nil
			}
			seenFiles[lk] = true
			foundInRoot = true
			probe.CandidateFiles++
			probe.HasLocalData = true
			if info, iErr := d.Info(); iErr == nil {
				probe.TotalBytes += info.Size()
				if ms := info.ModTime().UnixMilli(); ms > probe.NewestFileMs {
					probe.NewestFileMs = ms
				}
			}
			return nil
		})
	}
	return foundInRoot
}

// ReconstructHistoricalAttribution 通过隔离实例目录、5h/7d 官方窗口起点指纹与 auth.json mtime 重建历史归属。
func (e *Engine) ReconstructHistoricalAttribution(ctx context.Context, accs []spi.StoredAccount, activeID string, events []spi.UsageEvent) spi.UsageAttributionReport {
	var rep spi.UsageAttributionReport
	if len(accs) == 0 {
		return rep
	}
	for _, b := range e.BoundInstanceRoots(ctx) {
		if hasRolloutSessionDir(b.Dir) {
			rep.InstanceBoundDirs++
		}
	}

	nowMs := time.Now().UnixMilli()
	cands, activeKey := e.collectWindowAnchorCandidates(accs, activeID, nowMs)
	hints := usage.MatchWindowStartAnchors(cands, events, nil)
	rep.WindowAnchors = len(hints)

	if activeKey != "" {
		if hint, ok := credMtimeHint(e.deps.CodexHomeDir(), activeKey, nowMs); ok {
			hints = append(hints, hint)
			rep.CredMtimeAnchors = 1
		}
	}
	if e.deps.Svc.Events != nil && len(hints) > 0 {
		e.deps.Svc.Events.RecordUsageTimelineHints(proto.PlatformID, hints)
	}
	return rep
}

func hasRolloutSessionDir(dir string) bool {
	for _, sub := range []string{"sessions", "archived_sessions"} {
		if st, err := os.Stat(filepath.Join(dir, sub)); err == nil && st.IsDir() {
			return true
		}
	}
	return false
}

func (e *Engine) collectWindowAnchorCandidates(accs []spi.StoredAccount, activeID string, nowMs int64) ([]usage.WindowAnchorCandidate, string) {
	var cands []usage.WindowAnchorCandidate
	var activeKey string
	for _, a := range accs {
		key := e.UsageAccountKey(a)
		if key == "" {
			continue
		}
		if a.ID == activeID {
			activeKey = key
		}
		if proto.DecodePayload(a).AuthMode == "apikey" {
			continue
		}
		q := proto.DecodeQuota(a)
		if q == nil {
			continue
		}
		if q.HourlyPresent && q.HourlyResetAt > nowMs {
			winMs := resolveWindowSpanMs(q.HourlyWindowMinutes, proto.FiveHoursMs)
			if start := q.HourlyResetAt - winMs; start > 0 && start < nowMs {
				cands = append(cands, usage.WindowAnchorCandidate{AccountKey: key, WindowStartMs: start})
			}
		}
		if q.WeeklyPresent && q.WeeklyResetAt > nowMs && q.WeeklyPercentage < 100 {
			winMs := resolveWindowSpanMs(q.WeeklyWindowMinutes, proto.SevenDaysMs)
			if start := q.WeeklyResetAt - winMs; start > 0 && start < nowMs {
				cands = append(cands, usage.WindowAnchorCandidate{AccountKey: key, WindowStartMs: start})
			}
		}
	}
	return cands, activeKey
}

func resolveWindowSpanMs(winMins, defMs int64) int64 {
	if winMins > 0 {
		return winMins * 60 * 1000
	}
	return defMs
}

func credMtimeHint(codexHome, activeKey string, nowMs int64) (spi.UsageTimelineHint, bool) {
	authPath := filepath.Join(codexHome, "auth.json")
	st, err := os.Stat(authPath)
	if err != nil || st.IsDir() {
		return spi.UsageTimelineHint{}, false
	}
	ms := st.ModTime().UnixMilli()
	if ms <= 0 || ms > nowMs {
		return spi.UsageTimelineHint{}, false
	}
	return spi.UsageTimelineHint{AccountKey: activeKey, SinceMs: ms, Source: "cred_mtime"}, true
}

// RebuildUsageCalibration 回算 Codex 账号 5h/7d 检查点，解除误锁并更新套餐群体校准记忆。
func (e *Engine) RebuildUsageCalibration(ctx context.Context, accs []spi.StoredAccount, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) int {
	if e.Calibrator == nil || len(accs) == 0 {
		return 0
	}
	e.refreshAccountKeyCache(ctx)
	calibrated := 0
	for _, acc := range accs {
		if e.rebuildSingleAccountCalibration(acc, events, rates, pricingMode, nowMs) {
			calibrated++
		}
	}
	return calibrated
}

func (e *Engine) rebuildSingleAccountCalibration(acc spi.StoredAccount, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) bool {
	pl := proto.DecodePayload(acc)
	q := proto.DecodeQuota(acc)
	if pl.AuthMode == "apikey" || q == nil {
		return false
	}
	key := e.UsageAccountKey(acc)
	tier := spi.NonEmptyOr(pl.PlanType, "FREE")
	obsAtMs := q.UpdatedAt
	if obsAtMs <= 0 || obsAtMs > nowMs {
		obsAtMs = nowMs
	}
	accCal := false
	if q.HourlyPresent && e.reevalCalibrationWindow(q, key, tier, pricingMode, "5h", "5h", i18n.T("codex.usageLabel5h"), q.HourlyPercentage, q.HourlyRemotePercentage, q.HourlyLive, q.HourlyResetAt, q.HourlyWindowMinutes, proto.FiveHoursMs, events, rates, obsAtMs) {
		accCal = true
	}
	if q.WeeklyPresent && e.reevalCalibrationWindow(q, key, tier, pricingMode, "7d", "weekly", i18n.T("codex.usageLabel7d"), q.WeeklyPercentage, q.WeeklyRemotePercentage, q.WeeklyLive, q.WeeklyResetAt, q.WeeklyWindowMinutes, proto.SevenDaysMs, events, rates, obsAtMs) {
		accCal = true
	}
	return accCal
}

func (e *Engine) reevalCalibrationWindow(
	q *proto.Quota,
	key, tier, pricingMode, bucketKey, period, label string,
	pct int,
	remotePtr *int,
	live *spi.LiveQuotaWindowMeta,
	resetAt, winMins, defWinMs int64,
	events []spi.UsageEvent,
	rates []spi.PricingRate,
	obsAtMs int64,
) bool {
	winMs := resolveWindowSpanMs(winMins, defWinMs)
	cycStart := obsAtMs - winMs
	if resetAt > obsAtMs {
		cycStart = resetAt - winMs
	}
	histTrunc := usage.HasUnattributedEventsWindow(events, nil, cycStart, obsAtMs)
	remaining := float64(proto.RemoteAnchorPct(pct, remotePtr, live)) / 100
	var extraCPs []usage.QuotaCheckpointInput
	var firstEv int64
	if bucketKey == "7d" {
		remaining = 1 - q.WeeklyUsed()/100
		extraCPs, firstEv = e.codexWeeklyStreamCheckpoints(q, key, events, cycStart, obsAtMs, rates, pricingMode)
	} else {
		firstEv = codexFirstEventInWindow(events, key, cycStart, obsAtMs)
	}
	in := e.buildCodexBucketInput(q, key, tier, pricingMode, bucketKey, period, label, remaining, resetAt, winMs, histTrunc, firstEv, extraCPs)
	matchAcc := func(ev spi.UsageEvent) bool { return strings.EqualFold(ev.AccountEmail, key) }
	est := e.Calibrator.ReevaluateCycleCheckpoints(in, func(sMs, eMs int64) (float64, int64, int, int) {
		return usage.SumEventsWindow(events, matchAcc, nil, sMs, eMs, rates, pricingMode)
	}, obsAtMs)
	return est.Source == "calibrated" || est.Source == "ewma" || est.Source == "tier_pool"
}

func (e *Engine) ExportUsageCalibrationBundle() spi.PortableCalibrationBundle {
	if e.Calibrator == nil {
		return spi.PortableCalibrationBundle{}
	}
	return e.Calibrator.ExportPortableBundle(proto.PlatformID)
}

func (e *Engine) ImportUsageCalibrationBundle(bundle spi.PortableCalibrationBundle, mode string) int {
	if e.Calibrator == nil {
		return 0
	}
	return e.Calibrator.ImportPortableBundle(bundle, mode)
}

func (e *Engine) GetWeeklyBudgetHistory(accountKey string) spi.WeeklyBudgetHistoryResult {
	if e.Calibrator == nil {
		return spi.WeeklyBudgetHistoryResult{Platform: proto.PlatformID, AccountKey: spi.NonEmptyOr(accountKey, "all")}
	}
	return e.Calibrator.GetWeeklyBudgetHistory(proto.PlatformID, accountKey)
}

func (e *Engine) ResetAccountCalibration(accountKey string) int {
	if e.Calibrator == nil {
		return 0
	}
	return e.Calibrator.ResetAccountCalibration(proto.PlatformID, accountKey)
}
