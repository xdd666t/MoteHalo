package kiro

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/persistence"
)

const (
	kiroLedgerMinRecordGapMs = 10 * 60 * 1000
	kiroLedgerRetentionMs    = 90 * 24 * 60 * 60 * 1000
	kiroMaxLedgerEntries     = 4000
	kiroSevenDaysMs          = 7 * 24 * 60 * 60 * 1000
)

// kiroCreditsLedger 持久化记录 Kiro 每次刷新的 Prompt Credits 快照与消耗增量。
type kiroCreditsLedger struct {
	mu      sync.RWMutex
	path    string
	entries []spi.CreditsDeltaEntry
}

func newKiroCreditsLedger(cacheDir string) *kiroCreditsLedger {
	p := ""
	if cacheDir != "" {
		p = filepath.Join(cacheDir, "kiro_credits_ledger_v1.json")
	}
	l := &kiroCreditsLedger{path: p}
	if p != "" {
		if raw, err := os.ReadFile(p); err == nil {
			var list []spi.CreditsDeltaEntry
			if json.Unmarshal(raw, &list) == nil {
				l.entries = list
			}
		}
	}
	return l
}

func (l *kiroCreditsLedger) saveLocked() {
	if l.path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(l.path), 0o700)
	if b, err := json.Marshal(l.entries); err == nil {
		_ = persistence.AtomicWriteFile(l.path, b, 0o600)
	}
}

func (l *kiroCreditsLedger) Observe(accountID, accountLabel string, q *Quota, nowMs int64) {
	if accountID == "" || q == nil || !q.HasCredits {
		return
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	var last *spi.CreditsDeltaEntry
	for i := len(l.entries) - 1; i >= 0; i-- {
		if l.entries[i].AccountID == accountID {
			last = &l.entries[i]
			break
		}
	}
	usedTotal := q.CreditsUsed + q.BonusUsed
	delta := 0.0
	if last != nil {
		prevTotal := last.CreditsUsed + last.BonusUsed
		diffReset := q.UsageResetAt - last.ResetAtMs
		if diffReset < 0 {
			diffReset = -diffReset
		}
		sameCycle := q.UsageResetAt == 0 || last.ResetAtMs == 0 || diffReset <= 24*3600*1000
		if sameCycle && usedTotal >= prevTotal {
			delta = math.Round((usedTotal-prevTotal)*100) / 100
		} else if !sameCycle && usedTotal > 0 {
			delta = math.Round(usedTotal*100) / 100
		}
		if delta == 0 && nowMs-last.TimestampMs < kiroLedgerMinRecordGapMs {
			return
		}
	}

	entry := spi.CreditsDeltaEntry{
		ID: fmt.Sprintf("kiro:%s:%d", accountID, nowMs), AccountID: accountID, AccountLabel: accountLabel,
		TimestampMs: nowMs, CreditsUsed: math.Round(q.CreditsUsed*100) / 100, DeltaCredits: delta,
		CreditsTotal: math.Round(q.CreditsTotal*100) / 100, BonusUsed: math.Round(q.BonusUsed*100) / 100,
		RemainingPercent: q.RemainingPercent, ResetAtMs: q.UsageResetAt,
	}
	l.entries = append(l.entries, entry)
	cutoff := nowMs - kiroLedgerRetentionMs
	kept := l.entries[:0]
	for _, e := range l.entries {
		if e.TimestampMs >= cutoff {
			kept = append(kept, e)
		}
	}
	if len(kept) > kiroMaxLedgerEntries {
		kept = kept[len(kept)-kiroMaxLedgerEntries:]
	}
	l.entries = kept
	l.saveLocked()
}

func (l *kiroCreditsLedger) Query(accountID string, startMs, endMs int64) []spi.CreditsDeltaEntry {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]spi.CreditsDeltaEntry, 0, len(l.entries))
	for _, e := range l.entries {
		if accountID != "" && accountID != "all" && e.AccountID != accountID && !strings.EqualFold(e.AccountLabel, accountID) {
			continue
		}
		if startMs > 0 && e.TimestampMs < startMs {
			continue
		}
		if endMs > 0 && e.TimestampMs > endMs {
			continue
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TimestampMs > out[j].TimestampMs })
	return out
}

func (l *kiroCreditsLedger) BurnStats(accountID string, q *Quota, nowMs int64) (dailyBurn, estDaysLeft float64, hasBurn bool) {
	if q == nil || !q.HasCredits {
		return 0, 0, false
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	entries := l.Query(accountID, nowMs-kiroSevenDaysMs, nowMs)
	if len(entries) >= 2 {
		oldest, newest := entries[len(entries)-1], entries[0]
		spanDays := float64(newest.TimestampMs-oldest.TimestampMs) / float64(24*time.Hour.Milliseconds())
		var sumDelta float64
		for _, e := range entries {
			if e.DeltaCredits > 0 {
				sumDelta += e.DeltaCredits
			}
		}
		if spanDays >= 0.05 && sumDelta > 0 {
			dailyBurn = math.Round((sumDelta/math.Max(spanDays, 1.0))*10) / 10
			hasBurn = true
		}
	}
	if !hasBurn && q.CreditsUsed > 0 && q.UsageResetAt > nowMs {
		const monthMs = int64(30 * 24 * 60 * 60 * 1000)
		elapsedDays := float64(nowMs-(q.UsageResetAt-monthMs)) / float64(24*time.Hour.Milliseconds())
		if elapsedDays >= 0.2 {
			dailyBurn = math.Round((q.CreditsUsed/math.Max(elapsedDays, 1.0))*10) / 10
			hasBurn = true
		}
	}
	if hasBurn && dailyBurn > 0 {
		rem := q.CreditsRemaining + q.BonusRemaining
		estDaysLeft = math.Round((rem/dailyBurn)*10) / 10
	}
	return dailyBurn, estDaysLeft, hasBurn
}

// --- UsageCapable ---

func (p *Plugin) UsageCapabilities() spi.UsageCapabilities {
	return spi.UsageCapabilities{
		Platform: PlatformID, Mode: "credits_snapshot", SourceKind: "cloud", SourceLabel: "Kiro Prompt Credits 账本",
		CanManualSync: true,
		DataSourceHint: "基于官方 Get-Usage-Limits 刷新快照持续记录 Prompt Credits 消耗增量并推算日均消耗与续航天数",
		LimitationNotice: "Kiro 官方暂未公开逐请求 Token 明细接口，本页展示官方积分余额、快照增量账本与续航预测",
	}
}

func (p *Plugin) PricingRates() []spi.PricingRate { return nil }

func (p *Plugin) UsageAccountKey(acc spi.StoredAccount) string {
	pl := decodePayload(acc)
	return strings.ToLower(strings.TrimSpace(spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(pl.UserID, acc.ID))))
}

func (p *Plugin) ScanOrFetchEvents(_ context.Context, _ spi.UsageScanReq) (spi.UsageScanResult, error) {
	return spi.UsageScanResult{SyncStatus: "ok"}, nil
}

func (p *Plugin) BuildAccountUsageSummary(_ context.Context, acc spi.StoredAccount, _ []spi.UsageEvent, _ []spi.PricingRate, _ string, nowMs int64) spi.AccountUsageSummary {
	key := p.UsageAccountKey(acc)
	q := decodeQuota(acc)
	tier := "FREE"
	var resetAt int64
	isFull := false
	if q != nil {
		tier = spi.NonEmptyOr(q.PlanName, spi.NonEmptyOr(q.PlanTier, tier))
		resetAt = q.UsageResetAt
		isFull = q.RemainingPercent >= 100
	}
	win := usage.ResolveResetWindow(resetAt, usage.DefaultMonthSpanMs, nowMs, isFull, acc.LastRefreshedAt)
	sum := spi.AccountUsageSummary{
		AccountID: acc.ID, AccountKey: key, Email: spi.NonEmptyOr(acc.Identity, decodePayload(acc).UserID),
		Tier: strings.ToUpper(tier), WindowStatus: win.Status, WindowStartMs: win.StartMs, WindowResetMs: win.ResetMs,
		MetricMode: "credits_ledger", PeriodLabel: "积分", SyncStatus: "ready",
		SyncHint: "Kiro 官方未暴露单次 Token 与缓存明细，基于刷新快照追踪 Credits 燃尽趋势",
	}
	if p.ledger != nil {
		sum.RequestCount = len(p.ledger.Query(acc.ID, win.StartMs, nowMs))
	}
	if q != nil && q.HasCredits {
		u, t := math.Round(q.CreditsUsed*100)/100, math.Round(q.CreditsTotal*100)/100
		sum.CreditsUsed, sum.CreditsTotal = &u, &t
		if p.ledger != nil {
			if burn, days, ok := p.ledger.BurnStats(acc.ID, q, nowMs); ok {
				sum.DailyBurnCredits = &burn
				if days > 0 {
					sum.EstDaysLeft = &days
				}
			}
		}
	}
	return sum
}

func (p *Plugin) OnQuotaUpdated(_ context.Context, acc spi.StoredAccount, _ json.RawMessage, _ int64) {
	if p.ledger == nil {
		return
	}
	if q := decodeQuota(acc); q != nil {
		p.ledger.Observe(acc.ID, spi.NonEmptyOr(acc.Identity, acc.ID), q, time.Now().UnixMilli())
	}
}

func (p *Plugin) CreditsLedger(ctx context.Context, accountKey string) []spi.CreditsDeltaEntry {
	if p.ledger == nil {
		return nil
	}
	target := strings.TrimSpace(accountKey)
	if target != "" && !strings.EqualFold(target, "all") && p.svc.Store != nil {
		if accs, err := p.svc.Store.ListAccounts(ctx); err == nil {
			for _, a := range accs {
				if strings.EqualFold(a.ID, target) || strings.EqualFold(p.UsageAccountKey(a), target) || strings.EqualFold(a.Identity, target) {
					target = a.ID
					break
				}
			}
		}
	}
	return p.ledger.Query(target, 0, 0)
}

func (p *Plugin) SmartRefreshTelemetry() *spi.SmartRefreshStatus { return nil }
