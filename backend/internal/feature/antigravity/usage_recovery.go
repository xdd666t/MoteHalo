package antigravity

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
)

type boundConvDir struct {
	Dir        string
	AccountKey string
}

var (
	reAGLogEmail = regexp.MustCompile(`(?i)applyAuthResult:\s*email=([A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,})`)
	reAGLogTS    = regexp.MustCompile(`(20\d{2}[-/]\d{2}[-/]\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?)`)
)

func agTierPoolKey(tier, period, pool string) string {
	t := normalizeSubscriptionTier(tier)
	if t == "" {
		t = "FREE"
	}
	return PlatformID + "::" + t + "::" + strings.ToLower(strings.TrimSpace(pool)) + "::" + strings.ToLower(strings.TrimSpace(period))
}

func (p *Plugin) boundInstanceScanDirs(ctx context.Context) []boundConvDir {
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
	var out []boundConvDir
	for _, inst := range insts {
		prof := strings.TrimSpace(inst.ProfileDir)
		accKey := accKeyByID[strings.TrimSpace(inst.BindAccountID)]
		if prof == "" || accKey == "" {
			continue
		}
		for _, sub := range []string{
			filepath.Join(prof, ".gemini", "antigravity"),
			filepath.Join(prof, ".gemini", "antigravity-cli"),
		} {
			cl := filepath.Clean(sub)
			lk := strings.ToLower(cl)
			if !seen[lk] {
				seen[lk] = true
				out = append(out, boundConvDir{Dir: cl, AccountKey: accKey})
			}
		}
	}
	return out
}

// ProbeLocalUsageSources 仅执行目录项与 stat 轻量探测，供重装/首次启动弹窗判定。
func (p *Plugin) ProbeLocalUsageSources(ctx context.Context) spi.UsageSourceProbe {
	probe := spi.UsageSourceProbe{
		SourceLabel: "Antigravity 会话库 (.db)",
	}
	if p.scanner == nil {
		return probe
	}
	seen := make(map[string]bool)
	scanDir := func(baseDir string) {
		convDir := filepath.Join(baseDir, "conversations")
		entries, err := os.ReadDir(convDir)
		if err != nil {
			return
		}
		for _, ent := range entries {
			if ent.IsDir() || !reConvDBFile.MatchString(ent.Name()) {
				continue
			}
			full := filepath.Join(convDir, ent.Name())
			lk := strings.ToLower(filepath.Clean(full))
			if seen[lk] {
				continue
			}
			seen[lk] = true
			probe.CandidateFiles++
			probe.HasLocalData = true
			if info, sErr := ent.Info(); sErr == nil {
				probe.TotalBytes += info.Size()
				if ms := info.ModTime().UnixMilli(); ms > probe.NewestFileMs {
					probe.NewestFileMs = ms
				}
			}
			if walInfo, wErr := os.Stat(full + "-wal"); wErr == nil && !walInfo.IsDir() {
				probe.TotalBytes += walInfo.Size()
				if ms := walInfo.ModTime().UnixMilli(); ms > probe.NewestFileMs {
					probe.NewestFileMs = ms
				}
			}
		}
	}
	for _, d := range p.scanner.dataDirs() {
		scanDir(d)
	}
	bound := p.boundInstanceScanDirs(ctx)
	instDirSeen := map[string]bool{}
	for _, b := range bound {
		if !instDirSeen[strings.ToLower(b.Dir)] {
			instDirSeen[strings.ToLower(b.Dir)] = true
			if st, err := os.Stat(filepath.Join(b.Dir, "conversations")); err == nil && st.IsDir() {
				probe.InstanceDirs++
			}
		}
		scanDir(b.Dir)
	}
	return probe
}

// ReconstructHistoricalAttribution 利用 4 层强证据重建重装后的本地会话归属时间线。
func (p *Plugin) ReconstructHistoricalAttribution(ctx context.Context, accs []spi.StoredAccount, activeID string, events []spi.UsageEvent) spi.UsageAttributionReport {
	var rep spi.UsageAttributionReport
	if len(accs) == 0 {
		return rep
	}
	knownEmails := make(map[string]bool, len(accs))
	var activeKey string
	for _, a := range accs {
		k := p.UsageAccountKey(a)
		if k != "" {
			knownEmails[k] = true
			if a.ID == activeID {
				activeKey = k
			}
		}
	}

	// 1. 统计隔离多开实例绑定目录数（实际事件已在扫描时直接打标）
	bound := p.boundInstanceScanDirs(ctx)
	for _, b := range bound {
		if st, err := os.Stat(filepath.Join(b.Dir, "conversations")); err == nil && st.IsDir() {
			rep.InstanceBoundDirs++
		}
	}

	var hints []spi.UsageTimelineHint

	// 2. 解析 ~/.gemini/antigravity-cli/cli.log 中的登录邮箱切换记录
	if p.scanner != nil {
		logPaths := map[string]bool{}
		for _, d := range p.scanner.dataDirs() {
			lp := filepath.Join(d, "cli.log")
			if !logPaths[strings.ToLower(lp)] {
				logPaths[strings.ToLower(lp)] = true
				for _, h := range parseAGClientLogHints(lp, knownEmails) {
					hints = append(hints, h)
					rep.LogAnchors++
				}
			}
		}
	}

	// 3. 利用各账号已激活的 5h/7d 官方配额窗口起点指纹匹配未归属事件
	nowMs := time.Now().UnixMilli()
	var cands []usage.WindowAnchorCandidate
	for _, a := range accs {
		q := decodeQuota(a)
		if q == nil {
			continue
		}
		key := p.UsageAccountKey(a)
		if key == "" {
			continue
		}
		for _, b := range q.Buckets {
			pool := bucketPoolKey(b.Group, b.Key)
			if pool == "" || b.ResetAt <= nowMs {
				continue
			}
			period := normalizeBucketPeriod(b)
			winMs := int64(agFiveHoursMs)
			if period == "weekly" {
				winMs = agSevenDaysMs
			}
			_, rFrac := remoteBucketAnchor(b)
			if period == "weekly" && rFrac >= 0.999 {
				continue
			}
			startMs := b.ResetAt - winMs
			if startMs > 0 && startMs < nowMs {
				cands = append(cands, usage.WindowAnchorCandidate{
					AccountKey:    key,
					PoolKey:       pool,
					WindowStartMs: startMs,
				})
			}
		}
	}
	winHints := usage.MatchWindowStartAnchors(cands, events, eventPoolKey)
	rep.WindowAnchors = len(winHints)
	hints = append(hints, winHints...)

	// 4. 当前活跃账号本机凭据文件 mtime 锚点
	if activeKey != "" && p.svc.Host != nil {
		home := p.svc.Host.HomeDir()
		credFiles := []string{
			filepath.Join(home, ".gemini", agFallbackFileName),
			filepath.Join(home, ".gemini", "antigravity-cli", agCLISessionFileName),
		}
		credFiles = append(credFiles, p.stateDBPaths()...)
		var bestMtime int64
		for _, fp := range credFiles {
			if st, err := os.Stat(fp); err == nil && !st.IsDir() {
				if ms := st.ModTime().UnixMilli(); ms > bestMtime && ms <= nowMs {
					bestMtime = ms
				}
			}
		}
		if bestMtime > 0 {
			hints = append(hints, spi.UsageTimelineHint{
				AccountKey: activeKey,
				SinceMs:    bestMtime,
				Source:     "cred_mtime",
			})
			rep.CredMtimeAnchors = 1
		}
	}

	if p.svc.Events != nil && len(hints) > 0 {
		p.svc.Events.RecordUsageTimelineHints(PlatformID, hints)
	}
	return rep
}

// RebuildUsageCalibration 基于最新扫描的完整历史事件回算全部检查点、解除误锁并更新账号及套餐池周额校准记忆。
func (p *Plugin) RebuildUsageCalibration(_ context.Context, accs []spi.StoredAccount, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) int {
	if p.calibrator == nil || len(accs) == 0 {
		return 0
	}
	defer p.invalidateCalibration()
	byAcc := make(map[string][]spi.UsageEvent)
	for _, ev := range events {
		k := strings.ToLower(strings.TrimSpace(ev.AccountEmail))
		if k != "" {
			byAcc[k] = append(byAcc[k], ev)
		}
	}
	calibrated := 0
	for _, acc := range accs {
		q := decodeQuota(acc)
		if q == nil || len(q.Buckets) == 0 {
			continue
		}
		key := p.UsageAccountKey(acc)
		mine := byAcc[key]
		tier := spi.NonEmptyOr(q.SubscriptionTier, "FREE")
		obsAtMs := q.UpdatedAt
		if obsAtMs <= 0 || obsAtMs > nowMs {
			obsAtMs = nowMs
		}
		accCalibrated := false
		for _, b := range q.Buckets {
			pool := bucketPoolKey(b.Group, b.Key)
			if pool == "" {
				continue
			}
			period := normalizeBucketPeriod(b)
			winMs := int64(agFiveHoursMs)
			if period == "weekly" {
				winMs = agSevenDaysMs
			}
			cycStart := obsAtMs - winMs
			if b.ResetAt > obsAtMs {
				cycStart = b.ResetAt - winMs
			}
			poolCopy := pool
			histTrunc := usage.HasUnattributedEventsWindow(events, func(ev spi.UsageEvent) bool {
				return eventPoolKey(ev.Model) == poolCopy
			}, cycStart, obsAtMs)
			_, rFrac := remoteBucketAnchor(b)
			in := usage.QuotaBucketInput{
				HistoryID:         key + "::" + b.Key,
				Platform:          PlatformID,
				AccountKey:        key,
				Tier:              normalizeSubscriptionTier(tier),
				PricingMode:       pricingMode,
				TierPoolKey:       agTierPoolKey(tier, period, pool),
				BucketKey:         b.Key,
				PoolKey:           pool,
				Period:            period,
				Label:             b.Label,
				RemainingFraction: rFrac,
				ResetTimeMs:       b.ResetAt,
				WindowMs:          winMs,
				PriorBudgetUsd:    priorTierBudgetUsd(tier, period, pool),
				HistoryTruncated:  histTrunc,
				FirstLocalEventMs: agFirstPoolEventMs(mine, poolCopy, cycStart, obsAtMs),
			}
			est := p.calibrator.ReevaluateCycleCheckpoints(in, func(sMs, eMs int64) (float64, int64, int, int) {
				return p.measurePoolWindow(mine, poolCopy, sMs, eMs, rates, pricingMode)
			}, obsAtMs)
			if est.Source == "calibrated" || est.Source == "ewma" || est.Source == "tier_pool" {
				accCalibrated = true
			}
		}
		if accCalibrated {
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
	defer p.invalidateCalibration()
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
	defer p.invalidateCalibration()
	return p.calibrator.ResetAccountCalibration(PlatformID, accountKey)
}

func parseAGClientLogHints(path string, knownEmails map[string]bool) []spi.UsageTimelineHint {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if st, sErr := f.Stat(); sErr == nil && st.Size() > 4*1024*1024 {
		_, _ = f.Seek(st.Size()-4*1024*1024, 0)
	}
	var hints []spi.UsageTimelineHint
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 32*1024), 512*1024)
	for sc.Scan() {
		line := sc.Text()
		em := reAGLogEmail.FindStringSubmatch(line)
		if len(em) != 2 {
			continue
		}
		email := strings.ToLower(strings.TrimSpace(em[1]))
		if len(knownEmails) > 0 && !knownEmails[email] {
			continue
		}
		tm := reAGLogTS.FindStringSubmatch(line)
		if len(tm) != 2 {
			continue
		}
		if tsMs := parseLogTimestampMs(tm[1]); tsMs > 0 {
			hints = append(hints, spi.UsageTimelineHint{
				AccountKey: email,
				SinceMs:    tsMs,
				Source:     "client_log",
			})
		}
	}
	return hints
}

func parseLogTimestampMs(raw string) int64 {
	s := strings.TrimSpace(raw)
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006/01/02 15:04:05.000000",
		"2006/01/02 15:04:05.000",
		"2006/01/02 15:04:05",
		"2006-01-02 15:04:05.000000",
		"2006-01-02 15:04:05.000",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}
