package usage

import (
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
	"motehalo/backend/internal/core/persistence"
)

const (
	creditsLedgerMinRecordGapMs = 10 * 60 * 1000
	creditsLedgerRetentionMs    = 90 * 24 * 60 * 60 * 1000
	creditsLedgerMaxEntries     = 4000
	creditsLedgerBurnWindowMs   = 7 * 24 * 60 * 60 * 1000
)

// CreditPackageSnapshot 描述单个积分包的瞬时已耗/总额，用于隔离加量包新增或旧包到期带来的总量跳变。
type CreditPackageSnapshot struct {
	ID    string  `json:"id"`
	Used  float64 `json:"used"`
	Total float64 `json:"total"`
}

// CreditSnapshotInput 描述一次配额刷新观测到的账号积分状态。
type CreditSnapshotInput struct {
	Platform         string
	AccountID        string
	AccountKey       string
	AccountLabel     string
	CreditsUsed      float64
	CreditsTotal     float64
	BonusUsed        float64
	RemainingPercent int
	ResetAtMs        int64
	Packages         []CreditPackageSnapshot
}

type creditsLedgerDisk struct {
	Version  int                                 `json:"version"`
	Entries  []spi.CreditsDeltaEntry             `json:"entries"`
	LastPkgs map[string][]CreditPackageSnapshot  `json:"lastPkgs,omitempty"`
}

// CreditsLedger 跨平台持久化积分快照与真实扣减流水账本（零平台硬编码）。
type CreditsLedger struct {
	mu       sync.RWMutex
	path     string
	entries  []spi.CreditsDeltaEntry
	lastPkgs map[string][]CreditPackageSnapshot
}

// NewCreditsLedger 创建或加载指定缓存目录下的持久化积分扣减账本。
func NewCreditsLedger(cacheDir string) *CreditsLedger {
	p := ""
	if strings.TrimSpace(cacheDir) != "" {
		p = filepath.Join(cacheDir, "credits_ledger_v1.json")
	}
	l := &CreditsLedger{path: p, lastPkgs: make(map[string][]CreditPackageSnapshot)}
	if p != "" {
		if raw, err := os.ReadFile(p); err == nil {
			var disk creditsLedgerDisk
			if json.Unmarshal(raw, &disk) == nil && disk.Version >= 1 {
				l.entries = disk.Entries
				if disk.LastPkgs != nil {
					l.lastPkgs = disk.LastPkgs
				}
			}
		}
	}
	return l
}

func (l *CreditsLedger) saveLocked() {
	if l.path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(l.path), 0o700)
	if b, err := json.Marshal(creditsLedgerDisk{Version: 1, Entries: l.entries, LastPkgs: l.lastPkgs}); err == nil {
		_ = persistence.AtomicWriteFile(l.path, b, 0o600)
	}
}

// Observe 记录一次积分快照并计算真实扣减增量；首次观测仅建锚点（Delta=0）避免把历史存量误记为单日消耗。
func (l *CreditsLedger) Observe(in CreditSnapshotInput, nowMs int64) float64 {
	accID := strings.TrimSpace(in.AccountID)
	accKey := strings.ToLower(strings.TrimSpace(in.AccountKey))
	if l == nil || (accID == "" && accKey == "") || in.CreditsTotal <= 0 {
		return 0
	}
	if accID == "" {
		accID = accKey
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	var last *spi.CreditsDeltaEntry
	for i := len(l.entries) - 1; i >= 0; i-- {
		if l.entries[i].AccountID == accID || (accKey != "" && strings.EqualFold(l.entries[i].AccountKey, accKey)) {
			last = &l.entries[i]
			break
		}
	}

	delta := computeCreditsSnapshotDelta(last, l.lastPkgs[accID], in)
	if len(in.Packages) > 0 {
		l.lastPkgs[accID] = append([]CreditPackageSnapshot(nil), in.Packages...)
	}
	if last != nil && delta == 0 && math.Abs(last.CreditsTotal-round2(in.CreditsTotal)) < 0.01 && nowMs-last.TimestampMs < creditsLedgerMinRecordGapMs {
		return 0
	}

	prefix := strings.ToLower(strings.TrimSpace(in.Platform))
	if prefix == "" {
		prefix = "cr"
	}
	entry := spi.CreditsDeltaEntry{
		ID:               fmt.Sprintf("%s:%s:%d", prefix, accID, nowMs),
		AccountID:        accID,
		AccountKey:       accKey,
		AccountLabel:     spi.NonEmptyOr(strings.TrimSpace(in.AccountLabel), accKey),
		TimestampMs:      nowMs,
		CreditsUsed:      round2(in.CreditsUsed),
		DeltaCredits:     round2(delta),
		CreditsTotal:     round2(in.CreditsTotal),
		BonusUsed:        round2(in.BonusUsed),
		RemainingPercent: in.RemainingPercent,
		ResetAtMs:        in.ResetAtMs,
	}
	l.entries = append(l.entries, entry)
	l.pruneLocked(nowMs)
	l.saveLocked()
	return entry.DeltaCredits
}

func computeCreditsSnapshotDelta(last *spi.CreditsDeltaEntry, prevPkgs []CreditPackageSnapshot, in CreditSnapshotInput) float64 {
	if last == nil {
		return 0
	}
	if len(in.Packages) > 0 && len(prevPkgs) > 0 {
		prevByID := make(map[string]CreditPackageSnapshot, len(prevPkgs))
		for _, p := range prevPkgs {
			if strings.TrimSpace(p.ID) != "" {
				prevByID[p.ID] = p
			}
		}
		var sum float64
		for _, cur := range in.Packages {
			if strings.TrimSpace(cur.ID) == "" {
				continue
			}
			if prev, ok := prevByID[cur.ID]; ok {
				if cur.Used > prev.Used {
					sum += cur.Used - prev.Used
				}
			} else if cur.Used > 0 {
				sum += cur.Used
			}
		}
		return round2(sum)
	}
	usedTotal := in.CreditsUsed + in.BonusUsed
	prevTotal := last.CreditsUsed + last.BonusUsed
	diffReset := in.ResetAtMs - last.ResetAtMs
	if diffReset < 0 {
		diffReset = -diffReset
	}
	sameCycle := in.ResetAtMs == 0 || last.ResetAtMs == 0 || diffReset <= 24*3600*1000
	if sameCycle {
		if usedTotal > prevTotal {
			return round2(usedTotal - prevTotal)
		}
		return 0
	}
	if usedTotal > 0 {
		return round2(usedTotal)
	}
	return 0
}

func (l *CreditsLedger) pruneLocked(nowMs int64) {
	cutoff := nowMs - creditsLedgerRetentionMs
	kept := l.entries[:0]
	for _, e := range l.entries {
		if e.TimestampMs >= cutoff {
			kept = append(kept, e)
		}
	}
	if len(kept) > creditsLedgerMaxEntries {
		kept = kept[len(kept)-creditsLedgerMaxEntries:]
	}
	l.entries = kept
}

func ledgerEntryMatches(e spi.CreditsDeltaEntry, filter string) bool {
	f := strings.TrimSpace(filter)
	if f == "" || strings.EqualFold(f, "all") {
		return true
	}
	return strings.EqualFold(e.AccountID, f) ||
		strings.EqualFold(e.AccountKey, f) ||
		strings.EqualFold(e.AccountLabel, f)
}

// Query 返回指定账号在时间区间内的积分快照流水（按时间倒序）。
func (l *CreditsLedger) Query(accountFilter string, startMs, endMs int64) []spi.CreditsDeltaEntry {
	if l == nil {
		return nil
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]spi.CreditsDeltaEntry, 0, len(l.entries))
	for _, e := range l.entries {
		if !ledgerEntryMatches(e, accountFilter) {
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

// EnsureBaseline 在该账号尚未建立积分账本锚点时惰性写入初始快照（Delta=0），避免首次刷新前的历史存量被误算为当期消耗。
func (l *CreditsLedger) EnsureBaseline(in CreditSnapshotInput, nowMs int64) bool {
	accID := strings.TrimSpace(in.AccountID)
	accKey := strings.ToLower(strings.TrimSpace(in.AccountKey))
	if l == nil || (accID == "" && accKey == "") || in.CreditsTotal <= 0 {
		return false
	}
	l.mu.RLock()
	for i := len(l.entries) - 1; i >= 0; i-- {
		if (accID != "" && l.entries[i].AccountID == accID) || (accKey != "" && strings.EqualFold(l.entries[i].AccountKey, accKey)) {
			l.mu.RUnlock()
			return false
		}
	}
	l.mu.RUnlock()
	l.Observe(in, nowMs)
	return true
}

// WindowStats 返回指定账号在 [startMs, endMs] 内观测到的真实扣减总量与最早快照锚点时间。
func (l *CreditsLedger) WindowStats(accountFilter string, startMs, endMs int64) (sumDelta float64, firstTs int64, hasEntries bool) {
	entries := l.Query(accountFilter, startMs, endMs)
	if len(entries) == 0 {
		return 0, 0, false
	}
	for _, e := range entries {
		if e.DeltaCredits > 0 {
			sumDelta += e.DeltaCredits
		}
		if firstTs == 0 || e.TimestampMs < firstTs {
			firstTs = e.TimestampMs
		}
	}
	return round2(sumDelta), firstTs, true
}

// SumDelta 汇总指定账号在 [startMs, endMs] 区间内记录到的真实积分扣减总量。
func (l *CreditsLedger) SumDelta(accountFilter string, startMs, endMs int64) (float64, bool) {
	entries := l.Query(accountFilter, startMs, endMs)
	if len(entries) == 0 {
		return 0, false
	}
	var sum float64
	hasDelta := false
	for _, e := range entries {
		if e.DeltaCredits > 0 {
			sum += e.DeltaCredits
			hasDelta = true
		}
	}
	if !hasDelta {
		return 0, len(entries) >= 2
	}
	return round2(sum), true
}

// BurnStats 基于近 7 天真实扣减流水（或本周期已用积分兜底）计算日均消耗与预计可用天数。
func (l *CreditsLedger) BurnStats(accountFilter string, creditsUsed, creditsRemaining float64, resetAtMs, nowMs int64) (dailyBurn, estDaysLeft float64, ok bool) {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	entries := l.Query(accountFilter, nowMs-creditsLedgerBurnWindowMs, nowMs)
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
			ok = true
		}
	}
	if !ok && creditsUsed > 0 && resetAtMs > nowMs {
		elapsedDays := float64(nowMs-(resetAtMs-DefaultMonthSpanMs)) / float64(24*time.Hour.Milliseconds())
		if elapsedDays >= 0.2 {
			dailyBurn = math.Round((creditsUsed/math.Max(elapsedDays, 1.0))*10) / 10
			ok = true
		}
	}
	if ok && dailyBurn > 0 && creditsRemaining >= 0 {
		estDaysLeft = math.Round((creditsRemaining/dailyBurn)*10) / 10
	}
	return dailyBurn, estDaysLeft, ok
}
