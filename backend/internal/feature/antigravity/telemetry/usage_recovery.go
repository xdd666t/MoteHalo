package telemetry

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/antigravity/convdb"
	"motehalo/backend/internal/feature/antigravity/proto"
)

var (
	reAGLogEmail = regexp.MustCompile(`(?i)applyAuthResult:\s*email=([A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,})`)
	reAGLogTS    = regexp.MustCompile(`(20\d{2}[-/]\d{2}[-/]\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?)`)
)

func TierPoolKey(tier, period, pool string) string { return agTierPoolKey(tier, period, pool) }

func agTierPoolKey(tier, period, pool string) string {
	t := proto.NormalizeSubscriptionTier(tier)
	if t == "" {
		t = "FREE"
	}
	return proto.PlatformID + "::" + t + "::" + strings.ToLower(strings.TrimSpace(pool)) + "::" + strings.ToLower(strings.TrimSpace(period))
}

func (e *Engine) boundInstanceScanDirs(ctx context.Context) []convdb.BoundConvDir {
	if e.deps.Svc.Store == nil {
		return nil
	}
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
	var out []convdb.BoundConvDir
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
				out = append(out, convdb.BoundConvDir{Dir: cl, AccountKey: accKey})
			}
		}
	}
	return out
}

// ProbeLocalUsageSources 仅执行目录项与 stat 轻量探测，供重装/首次启动弹窗判定。
func (e *Engine) ProbeLocalUsageSources(ctx context.Context) spi.UsageSourceProbe {
	probe := spi.UsageSourceProbe{SourceLabel: i18n.T("antigravity.usageSourceLabel")}
	if e.Scanner == nil {
		return probe
	}
	seen := make(map[string]bool)
	for _, d := range e.Scanner.DataDirs() {
		probeConvDir(d, seen, &probe)
	}
	instDirSeen := map[string]bool{}
	for _, b := range e.boundInstanceScanDirs(ctx) {
		if !instDirSeen[strings.ToLower(b.Dir)] {
			instDirSeen[strings.ToLower(b.Dir)] = true
			if st, err := os.Stat(filepath.Join(b.Dir, "conversations")); err == nil && st.IsDir() {
				probe.InstanceDirs++
			}
		}
		probeConvDir(b.Dir, seen, &probe)
	}
	return probe
}

func probeConvDir(baseDir string, seen map[string]bool, probe *spi.UsageSourceProbe) {
	convDir := filepath.Join(baseDir, "conversations")
	entries, err := os.ReadDir(convDir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() || !convdb.ReConvDBFile.MatchString(ent.Name()) {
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
			probe.NewestFileMs = max(probe.NewestFileMs, info.ModTime().UnixMilli())
		}
		if walInfo, wErr := os.Stat(full + "-wal"); wErr == nil && !walInfo.IsDir() {
			probe.TotalBytes += walInfo.Size()
			probe.NewestFileMs = max(probe.NewestFileMs, walInfo.ModTime().UnixMilli())
		}
	}
}

// ReconstructHistoricalAttribution 利用 4 层强证据重建重装后的本地会话归属时间线。
func (e *Engine) ReconstructHistoricalAttribution(ctx context.Context, accs []spi.StoredAccount, activeID string, events []spi.UsageEvent) spi.UsageAttributionReport {
	var rep spi.UsageAttributionReport
	if len(accs) == 0 {
		return rep
	}
	knownEmails, activeKey := e.indexKnownEmails(accs, activeID)
	for _, b := range e.boundInstanceScanDirs(ctx) {
		if st, err := os.Stat(filepath.Join(b.Dir, "conversations")); err == nil && st.IsDir() {
			rep.InstanceBoundDirs++
		}
	}
	var hints []spi.UsageTimelineHint
	logHints := e.collectLogAttributionHints(knownEmails)
	rep.LogAnchors = len(logHints)
	hints = append(hints, logHints...)

	nowMs := time.Now().UnixMilli()
	winHints := e.collectWindowAnchorHints(accs, events, nowMs)
	rep.WindowAnchors = len(winHints)
	hints = append(hints, winHints...)

	if credHint, ok := e.collectCredMtimeHint(activeKey, nowMs); ok {
		hints = append(hints, credHint)
		rep.CredMtimeAnchors = 1
	}
	if e.deps.Svc.Events != nil && len(hints) > 0 {
		e.deps.Svc.Events.RecordUsageTimelineHints(proto.PlatformID, hints)
	}
	return rep
}

func (e *Engine) indexKnownEmails(accs []spi.StoredAccount, activeID string) (map[string]bool, string) {
	known := make(map[string]bool, len(accs))
	var activeKey string
	for _, a := range accs {
		k := e.UsageAccountKey(a)
		if k == "" {
			continue
		}
		known[k] = true
		if a.ID == activeID {
			activeKey = k
		}
	}
	return known, activeKey
}

func (e *Engine) collectLogAttributionHints(knownEmails map[string]bool) []spi.UsageTimelineHint {
	if e.Scanner == nil {
		return nil
	}
	var hints []spi.UsageTimelineHint
	logPaths := map[string]bool{}
	for _, d := range e.Scanner.DataDirs() {
		lp := filepath.Join(d, "cli.log")
		if logPaths[strings.ToLower(lp)] {
			continue
		}
		logPaths[strings.ToLower(lp)] = true
		hints = append(hints, parseAGClientLogHints(lp, knownEmails)...)
	}
	return hints
}

func (e *Engine) collectWindowAnchorHints(accs []spi.StoredAccount, events []spi.UsageEvent, nowMs int64) []spi.UsageTimelineHint {
	var cands []usage.WindowAnchorCandidate
	for _, a := range accs {
		q := proto.DecodeQuota(a)
		key := e.UsageAccountKey(a)
		if q == nil || key == "" {
			continue
		}
		for _, b := range q.Buckets {
			pool := proto.BucketPoolKey(b.Group, b.Key)
			if pool == "" || b.ResetAt <= nowMs {
				continue
			}
			period := proto.NormalizeBucketPeriod(b)
			_, rFrac := proto.RemoteBucketAnchor(b)
			if period == "weekly" && rFrac >= 0.999 {
				continue
			}
			startMs := b.ResetAt - bucketWindowMs(period)
			if startMs > 0 && startMs < nowMs {
				cands = append(cands, usage.WindowAnchorCandidate{AccountKey: key, PoolKey: pool, WindowStartMs: startMs})
			}
		}
	}
	return usage.MatchWindowStartAnchors(cands, events, proto.EventPoolKey)
}

func (e *Engine) collectCredMtimeHint(activeKey string, nowMs int64) (spi.UsageTimelineHint, bool) {
	if activeKey == "" || e.deps.Svc.Host == nil {
		return spi.UsageTimelineHint{}, false
	}
	home := e.deps.Svc.Host.HomeDir()
	credFiles := []string{
		filepath.Join(home, ".gemini", proto.FallbackFileName),
		filepath.Join(home, ".gemini", "antigravity-cli", proto.CLISessionFileName),
	}
	if e.deps.StateDBPaths != nil {
		credFiles = append(credFiles, e.deps.StateDBPaths()...)
	}
	var bestMtime int64
	for _, fp := range credFiles {
		if st, err := os.Stat(fp); err == nil && !st.IsDir() {
			if ms := st.ModTime().UnixMilli(); ms > bestMtime && ms <= nowMs {
				bestMtime = ms
			}
		}
	}
	if bestMtime <= 0 {
		return spi.UsageTimelineHint{}, false
	}
	return spi.UsageTimelineHint{AccountKey: activeKey, SinceMs: bestMtime, Source: "cred_mtime"}, true
}

// RebuildUsageCalibration 基于最新扫描的完整历史事件回算全部检查点、解除误锁并更新账号及套餐池周额校准记忆。
func (e *Engine) RebuildUsageCalibration(_ context.Context, accs []spi.StoredAccount, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) int {
	if e.Calibrator == nil || len(accs) == 0 {
		return 0
	}
	defer e.InvalidateCalibration()
	byAcc := make(map[string][]spi.UsageEvent)
	for _, ev := range events {
		if k := strings.ToLower(strings.TrimSpace(ev.AccountEmail)); k != "" {
			byAcc[k] = append(byAcc[k], ev)
		}
	}
	calibrated := 0
	for _, acc := range accs {
		if e.rebuildAccountCalibration(acc, byAcc[e.UsageAccountKey(acc)], events, rates, pricingMode, nowMs) {
			calibrated++
		}
	}
	return calibrated
}

func (e *Engine) rebuildAccountCalibration(acc spi.StoredAccount, mine, allEvents []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) bool {
	q := proto.DecodeQuota(acc)
	if q == nil || len(q.Buckets) == 0 {
		return false
	}
	key := e.UsageAccountKey(acc)
	tier := spi.NonEmptyOr(q.SubscriptionTier, "FREE")
	obsAtMs := resolveAnchorMs(q.UpdatedAt, nowMs, nowMs)
	accCalibrated := false
	for _, b := range q.Buckets {
		pool := proto.BucketPoolKey(b.Group, b.Key)
		if pool == "" {
			continue
		}
		period := proto.NormalizeBucketPeriod(b)
		winMs := bucketWindowMs(period)
		cycStart := resolveCycleStart(b.ResetAt, obsAtMs, winMs)
		poolCopy := pool
		histTrunc := usage.HasUnattributedEventsWindow(allEvents, func(ev spi.UsageEvent) bool {
			return proto.EventPoolKey(ev.Model) == poolCopy
		}, cycStart, obsAtMs)
		_, rFrac := proto.RemoteBucketAnchor(b)
		in := usage.QuotaBucketInput{
			HistoryID: key + "::" + b.Key, Platform: proto.PlatformID, AccountKey: key,
			Tier: proto.NormalizeSubscriptionTier(tier), PricingMode: pricingMode,
			TierPoolKey: agTierPoolKey(tier, period, pool), BucketKey: b.Key, PoolKey: pool, Period: period, Label: b.Label,
			RemainingFraction: rFrac, ResetTimeMs: b.ResetAt, WindowMs: winMs, FixedCadence: period == "weekly",
			PriorBudgetUsd: priorTierBudgetUsd(tier, period, pool), HistoryTruncated: histTrunc,
			FirstLocalEventMs: agFirstPoolEventMs(mine, poolCopy, cycStart, obsAtMs),
		}
		est := e.Calibrator.ReevaluateCycleCheckpoints(in, func(sMs, eMs int64) (float64, int64, int, int) {
			return measurePoolWindow(mine, poolCopy, sMs, eMs, rates, pricingMode)
		}, obsAtMs)
		if est.Source == "calibrated" || est.Source == "ewma" || est.Source == "tier_pool" {
			accCalibrated = true
		}
	}
	return accCalibrated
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
	defer e.InvalidateCalibration()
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
	defer e.InvalidateCalibration()
	return e.Calibrator.ResetAccountCalibration(proto.PlatformID, accountKey)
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
			hints = append(hints, spi.UsageTimelineHint{AccountKey: email, SinceMs: tsMs, Source: "client_log"})
		}
	}
	return hints
}

func parseLogTimestampMs(raw string) int64 {
	s := strings.TrimSpace(raw)
	layouts := []string{
		time.RFC3339Nano, time.RFC3339,
		"2006/01/02 15:04:05.000000", "2006/01/02 15:04:05.000", "2006/01/02 15:04:05",
		"2006-01-02 15:04:05.000000", "2006-01-02 15:04:05.000", "2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}
