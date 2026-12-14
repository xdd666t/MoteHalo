package codex

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
)

func codexTierPoolKey(planType, period string) string {
	u := strings.ToUpper(strings.TrimSpace(planType))
	norm := "FREE"
	switch {
	case strings.Contains(u, "PRO"):
		norm = "PRO"
	case strings.Contains(u, "TEAM") || strings.Contains(u, "ENTERPRISE") || strings.Contains(u, "BUSINESS"):
		norm = "TEAM"
	case strings.Contains(u, "PLUS"):
		norm = "PLUS"
	}
	return PlatformID + "::" + norm + "::codex::" + strings.ToLower(strings.TrimSpace(period))
}

func (p *Plugin) boundInstanceRoots(ctx context.Context) []boundRolloutRoot {
	if p.svc.Store == nil {
		return nil
	}
	insts, err := p.svc.Store.ListInstances(ctx)
	if err != nil || len(insts) == 0 {
		return nil
	}
	accs, _ := p.svc.Store.ListAccounts(ctx)
	accKeyByID := make(map[string]string, len(accs))
	for _, a := range accs {
		if k := p.UsageAccountKey(a); k != "" {
			accKeyByID[a.ID] = k
		}
	}
	seen := make(map[string]bool)
	var out []boundRolloutRoot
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
			out = append(out, boundRolloutRoot{Dir: cl, AccountKey: accKey})
		}
	}
	return out
}

// ProbeLocalUsageSources 执行轻量目录遍历探测 Codex 本机与隔离实例 rollout-*.jsonl 记录。
func (p *Plugin) ProbeLocalUsageSources(ctx context.Context) spi.UsageSourceProbe {
	probe := spi.UsageSourceProbe{
		SourceLabel: "Codex rollout JSONL",
	}
	roots := []string{p.codexHomeDir()}
	if cfg := p.loadSettings(ctx); cfg.SyncWSL && cfg.WSLConfigDir != "" {
		roots = append(roots, cfg.WSLConfigDir)
	}
	bound := p.boundInstanceRoots(ctx)
	seenFiles := map[string]bool{}
	walkRoot := func(root string) bool {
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
	for _, r := range roots {
		walkRoot(r)
	}
	for _, b := range bound {
		if walkRoot(b.Dir) {
			probe.InstanceDirs++
		}
	}
	return probe
}

// ReconstructHistoricalAttribution 通过隔离实例目录、5h/7d 官方窗口起点指纹与 auth.json mtime 重建历史归属。
func (p *Plugin) ReconstructHistoricalAttribution(ctx context.Context, accs []spi.StoredAccount, activeID string, events []spi.UsageEvent) spi.UsageAttributionReport {
	var rep spi.UsageAttributionReport
	if len(accs) == 0 {
		return rep
	}
	bound := p.boundInstanceRoots(ctx)
	for _, b := range bound {
		for _, sub := range []string{"sessions", "archived_sessions"} {
			if st, err := os.Stat(filepath.Join(b.Dir, sub)); err == nil && st.IsDir() {
				rep.InstanceBoundDirs++
				break
			}
		}
	}

	nowMs := time.Now().UnixMilli()
	var cands []usage.WindowAnchorCandidate
	var activeKey string
	for _, a := range accs {
		key := p.UsageAccountKey(a)
		if key == "" {
			continue
		}
		if a.ID == activeID {
			activeKey = key
		}
		pl := decodePayload(a)
		if pl.AuthMode == "apikey" {
			continue
		}
		q := decodeQuota(a)
		if q == nil {
			continue
		}
		if q.HourlyPresent && q.HourlyResetAt > nowMs {
			winMs := int64(codexFiveHoursMs)
			if q.HourlyWindowMinutes > 0 {
				winMs = q.HourlyWindowMinutes * 60 * 1000
			}
			if start := q.HourlyResetAt - winMs; start > 0 && start < nowMs {
				cands = append(cands, usage.WindowAnchorCandidate{AccountKey: key, WindowStartMs: start})
			}
		}
		if q.WeeklyPresent && q.WeeklyResetAt > nowMs && q.WeeklyPercentage < 100 {
			winMs := int64(codexSevenDaysMs)
			if q.WeeklyWindowMinutes > 0 {
				winMs = q.WeeklyWindowMinutes * 60 * 1000
			}
			if start := q.WeeklyResetAt - winMs; start > 0 && start < nowMs {
				cands = append(cands, usage.WindowAnchorCandidate{AccountKey: key, WindowStartMs: start})
			}
		}
	}
	hints := usage.MatchWindowStartAnchors(cands, events, nil)
	rep.WindowAnchors = len(hints)

	if activeKey != "" {
		authPath := filepath.Join(p.codexHomeDir(), "auth.json")
		if st, err := os.Stat(authPath); err == nil && !st.IsDir() {
			if ms := st.ModTime().UnixMilli(); ms > 0 && ms <= nowMs {
				hints = append(hints, spi.UsageTimelineHint{
					AccountKey: activeKey,
					SinceMs:    ms,
					Source:     "cred_mtime",
				})
				rep.CredMtimeAnchors = 1
			}
		}
	}
	if p.svc.Events != nil && len(hints) > 0 {
		p.svc.Events.RecordUsageTimelineHints(PlatformID, hints)
	}
	return rep
}

// RebuildUsageCalibration 回算 Codex 账号 5h/7d 检查点，解除误锁并更新套餐群体校准记忆。
func (p *Plugin) RebuildUsageCalibration(_ context.Context, accs []spi.StoredAccount, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) int {
	if p.calibrator == nil || len(accs) == 0 {
		return 0
	}
	calibrated := 0
	for _, acc := range accs {
		pl := decodePayload(acc)
		q := decodeQuota(acc)
		if pl.AuthMode == "apikey" || q == nil {
			continue
		}
		key := p.UsageAccountKey(acc)
		matchAcc := func(ev spi.UsageEvent) bool { return strings.EqualFold(ev.AccountEmail, key) }
		tier := spi.NonEmptyOr(pl.PlanType, "FREE")
		obsAtMs := q.UpdatedAt
		if obsAtMs <= 0 || obsAtMs > nowMs {
			obsAtMs = nowMs
		}
		accCal := false

		reeval := func(bucketKey, period, label string, pct int, remotePtr *int, live *spi.LiveQuotaWindowMeta, resetAt, winMins, defWinMs int64) {
			winMs := defWinMs
			if winMins > 0 {
				winMs = winMins * 60 * 1000
			}
			cycStart := obsAtMs - winMs
			if resetAt > obsAtMs {
				cycStart = resetAt - winMs
			}
			histTrunc := usage.HasUnattributedEventsWindow(events, nil, cycStart, obsAtMs)
			rPct := codexRemoteAnchorPct(pct, remotePtr, live)
			remaining := float64(rPct) / 100
			var extraCPs []usage.QuotaCheckpointInput
			var firstEv int64
			if bucketKey == "7d" {
				remaining = 1 - q.weeklyUsed()/100
				extraCPs, firstEv = p.codexWeeklyStreamCheckpoints(q, key, events, cycStart, obsAtMs, rates, pricingMode)
			} else {
				firstEv = codexFirstEventInWindow(events, key, cycStart, obsAtMs)
			}
			in := p.buildCodexBucketInput(q, key, tier, pricingMode, bucketKey, period, label, remaining, resetAt, winMs, histTrunc, firstEv, extraCPs)
			est := p.calibrator.ReevaluateCycleCheckpoints(in, func(sMs, eMs int64) (float64, int64, int, int) {
				return usage.SumEventsWindow(events, matchAcc, nil, sMs, eMs, rates, pricingMode)
			}, obsAtMs)
			if est.Source == "calibrated" || est.Source == "ewma" || est.Source == "tier_pool" {
				accCal = true
			}
		}
		if q.HourlyPresent {
			reeval("5h", "5h", "5 小时窗口", q.HourlyPercentage, q.HourlyRemotePercentage, q.HourlyLive, q.HourlyResetAt, q.HourlyWindowMinutes, codexFiveHoursMs)
		}
		if q.WeeklyPresent {
			reeval("7d", "weekly", "7 天窗口", q.WeeklyPercentage, q.WeeklyRemotePercentage, q.WeeklyLive, q.WeeklyResetAt, q.WeeklyWindowMinutes, codexSevenDaysMs)
		}
		if accCal {
			calibrated++
		}
	}
	return calibrated
}

func (p *Plugin) ExportUsageCalibrationBundle() spi.PortableCalibrationBundle {
	if p.calibrator == nil {
		return spi.PortableCalibrationBundle{}
	}
	return p.calibrator.ExportPortableBundle(PlatformID)
}

func (p *Plugin) ImportUsageCalibrationBundle(bundle spi.PortableCalibrationBundle, mode string) int {
	if p.calibrator == nil {
		return 0
	}
	return p.calibrator.ImportPortableBundle(bundle, mode)
}

func (p *Plugin) GetWeeklyBudgetHistory(accountKey string) spi.WeeklyBudgetHistoryResult {
	if p.calibrator == nil {
		return spi.WeeklyBudgetHistoryResult{Platform: PlatformID, AccountKey: spi.NonEmptyOr(accountKey, "all")}
	}
	return p.calibrator.GetWeeklyBudgetHistory(PlatformID, accountKey)
}

func (p *Plugin) ResetAccountCalibration(accountKey string) int {
	if p.calibrator == nil {
		return 0
	}
	return p.calibrator.ResetAccountCalibration(PlatformID, accountKey)
}
