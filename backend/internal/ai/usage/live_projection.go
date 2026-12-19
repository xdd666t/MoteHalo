package usage

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/logging"
)

const (
	LiveQuotaLogFileName = "ai_live_quota_debug.jsonl"
	liveQuotaLogMaxBytes = 10 * 1024 * 1024 // 10MB 轮转上限
	resetTimeJitterMs    = 10 * 60 * 1000   // 10 分钟重置时间抖动容忍
)

var liveLogPathLocks sync.Map // cleaned path -> *sync.Mutex

func lockForLiveLogPath(p string) *sync.Mutex {
	key := filepath.Clean(strings.TrimSpace(p))
	v, _ := liveLogPathLocks.LoadOrStore(key, &sync.Mutex{})
	return v.(*sync.Mutex)
}

// LiveReconcileRecord 记录单窗口最近一次远端核验对齐与误差修正详情。
type LiveReconcileRecord struct {
	AtMs               int64
	CorrectionDeltaPct float64
	Kind               string
}

// ClampFloat 将浮点值截断到 [lo, hi] 区间。
func ClampFloat(v, lo, hi float64) float64 {
	if math.IsNaN(v) || v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ClampQuotaInt 将整数百分比截断到 [0, 100]。
func ClampQuotaInt(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// ProjectWindowQuota 无状态纯函数：以远端权威锚点（或跨过 ResetAt 后的虚拟 100% 起点）为基础，
// 扣除锚点后本机新增消费，执行防抖取整与可配置安全封底（远端基准本就为 0% 时保持 0%）。
func ProjectWindowQuota(
	anchorFrac float64,
	anchorPct int,
	anchorAtMs, resetAtMs, nowMs int64,
	deltaCost float64,
	deltaReqs, unpricedReqs int,
	budgetUsd float64,
	budgetSrc, budgetConf string,
	lastRec *LiveReconcileRecord,
	floorClampPct int,
	crossResetVirtualAnchor bool,
) (int, float64, spi.LiveQuotaWindowMeta) {
	anchorFrac = ClampFloat(anchorFrac, 0, 1)
	anchorPct = ClampQuotaInt(anchorPct)
	if floorClampPct < 0 {
		floorClampPct = 0
	} else if floorClampPct > 10 {
		floorClampPct = 10
	}
	anchorFromReset := crossResetVirtualAnchor && resetAtMs > 0 && nowMs >= resetAtMs && anchorAtMs < resetAtMs

	effAnchorFrac := anchorFrac
	effAnchorPct := anchorPct
	effAnchorAtMs := anchorAtMs
	if anchorFromReset {
		effAnchorFrac = 1.0
		effAnchorPct = 100
		effAnchorAtMs = resetAtMs
	}

	meta := spi.LiveQuotaWindowMeta{
		Projected:        false,
		AnchorPercentage: effAnchorPct,
		AnchorFraction:   round4(effAnchorFrac),
		AnchorAtMs:       effAnchorAtMs,
		AnchorFromReset:  anchorFromReset,
		DeltaCostUsd:     round4(math.Max(0, deltaCost)),
		DeltaRequests:    deltaReqs,
		BudgetUsd:        round2(math.Max(0, budgetUsd)),
		BudgetSource:     spi.NonEmptyOr(budgetSrc, "prior"),
		BudgetConfidence: spi.NonEmptyOr(budgetConf, "prior"),
		UnpricedRequests: unpricedReqs,
	}
	if lastRec != nil && lastRec.AtMs > 0 {
		meta.LastReconciledAtMs = lastRec.AtMs
		meta.LastCorrectionDeltaPct = lastRec.CorrectionDeltaPct
		meta.LastReconcileKind = lastRec.Kind
	}

	if deltaCost <= 0 || budgetUsd <= 0 {
		if anchorFromReset {
			meta.Projected = true
		}
		return effAnchorPct, round4(effAnchorFrac), meta
	}

	estDropPct := (deltaCost / budgetUsd) * 100.0
	meta.EstimatedDropPct = round2(estDropPct)

	if effAnchorPct <= 0 {
		return 0, 0, meta
	}

	floorPct := floorClampPct
	floorFrac := float64(floorPct) / 100.0
	projFrac := effAnchorFrac - (estDropPct / 100.0)
	floorClamped := false
	if floorPct > 0 {
		if projFrac <= floorFrac {
			projFrac = floorFrac
			floorClamped = true
		}
	} else if projFrac < 0 {
		projFrac = 0
	}
	if projFrac > effAnchorFrac {
		projFrac = effAnchorFrac
	}

	projPct := int(math.Floor(effAnchorFrac*100.0 - estDropPct + 0.5))
	if floorPct > 0 {
		if projPct <= floorPct {
			projPct = floorPct
			floorClamped = true
		}
	} else if projPct < 0 {
		projPct = 0
	}
	if projPct > effAnchorPct {
		projPct = effAnchorPct
	}

	meta.Projected = true
	meta.FloorClamped = floorClamped
	return projPct, round4(projFrac), meta
}

// ClassifyReconcileOutcome 对比远端刷新前的实时推算值与远端返回真实值，
// 利用跨端消耗只会使真实跌幅异常偏大的物理不对称性识别纯跨端断层与并发双端大跳水，阻断污染校准记忆。
func ClassifyReconcileOutcome(
	prevAnchorFrac, prevProjectedFrac, nextFrac float64,
	prevResetAt, nextResetAt int64,
	deltaReqs int,
) (kind string, correctionDeltaPct float64, suppressMemoryWrite bool) {
	prevAnchorFrac = ClampFloat(prevAnchorFrac, 0, 1)
	prevProjectedFrac = ClampFloat(prevProjectedFrac, 0, 1)
	nextFrac = ClampFloat(nextFrac, 0, 1)
	correctionDeltaPct = math.Round((nextFrac-prevProjectedFrac)*10000) / 100

	if (prevResetAt > 0 && nextResetAt > prevResetAt+resetTimeJitterMs) || (nextFrac-prevAnchorFrac >= 0.05) {
		return "reset_aligned", correctionDeltaPct, false
	}

	realDrop := prevAnchorFrac - nextFrac
	if deltaReqs == 0 && realDrop >= 0.005 {
		return "remote_gap", correctionDeltaPct, true
	}

	estDrop := math.Max(0, prevAnchorFrac-prevProjectedFrac)
	if deltaReqs > 0 && realDrop >= 0.05 && realDrop > math.Max(estDrop*2.5, estDrop+0.08) {
		return "suspected_remote_gap", correctionDeltaPct, true
	}

	return "aligned", correctionDeltaPct, false
}

// SumEventsWindow 汇总满足过滤条件与时间区间的事件费用、Token、请求数与未计价数。
func SumEventsWindow(
	events []spi.UsageEvent,
	matchFn func(spi.UsageEvent) bool,
	timeFn func(spi.UsageEvent) int64,
	afterMs, endMs int64,
	rates []spi.PricingRate,
	pricingMode string,
) (cost float64, tokens int64, reqs, unpriced int) {
	if len(events) == 0 {
		return 0, 0, 0, 0
	}
	matcher := NewRateMatcher(rates)
	for _, ev := range events {
		if matchFn != nil && !matchFn(ev) {
			continue
		}
		ts := ev.TimestampMs
		if timeFn != nil {
			ts = timeFn(ev)
		}
		if ts <= afterMs || (endMs > 0 && ts > endMs) {
			continue
		}
		tok := ev.InputTokens + ev.CacheReadTokens + ev.OutputTokens
		if tok <= 0 {
			continue
		}
		if ev.CostUsd != nil && *ev.CostUsd > 0 {
			cost += *ev.CostUsd
		} else if c, ok := EstimateEventCostWithMatcher(ev, "", matcher, pricingMode); ok && c > 0 {
			cost += c
		} else if ev.Status != "error" {
			unpriced++
		}
		tokens += tok
		reqs++
	}
	return cost, tokens, reqs, unpriced
}

// HasUnattributedEventsWindow 检测 (afterMs, endMs] 区间内是否存在同池未归属事件，
// 用于阻断全周期除法误将归因时间线之前的缺失消费当作预算缩水。
func HasUnattributedEventsWindow(
	events []spi.UsageEvent,
	matchPoolFn func(spi.UsageEvent) bool,
	afterMs, endMs int64,
) bool {
	for _, ev := range events {
		if strings.TrimSpace(ev.AccountEmail) != "" {
			continue
		}
		if matchPoolFn != nil && !matchPoolFn(ev) {
			continue
		}
		if ev.TimestampMs <= afterMs || (endMs > 0 && ev.TimestampMs > endMs) {
			continue
		}
		if ev.InputTokens+ev.CacheReadTokens+ev.OutputTokens > 0 {
			return true
		}
	}
	return false
}

// LiveQuotaLogRecord 为单条本地实时配额推算/校验/决策结构化日志。
type LiveQuotaLogRecord struct {
	Ts                      string   `json:"ts"`
	TsMs                    int64    `json:"tsMs"`
	Event                   string   `json:"event"` // "projection" | "reconcile" | "trigger" | "skip" | "recompute"
	Platform                string   `json:"platform"`
	AccountID               string   `json:"accountId,omitempty"`
	Account                 string   `json:"account,omitempty"`
	Tier                    string   `json:"tier,omitempty"`
	Bucket                  string   `json:"bucket,omitempty"`
	PricingMode             string   `json:"pricingMode,omitempty"`
	BudgetMode              string   `json:"budgetMode,omitempty"`
	BudgetUsd               float64  `json:"budgetUsd,omitempty"`
	BudgetSource            string   `json:"budgetSource,omitempty"`
	BudgetConfidence        string   `json:"budgetConfidence,omitempty"`
	AnchorPct               *int     `json:"anchorPct,omitempty"`
	AnchorFrac              *float64 `json:"anchorFrac,omitempty"`
	AnchorAtMs              int64    `json:"anchorAtMs,omitempty"`
	AnchorFromReset         bool     `json:"anchorFromReset,omitempty"`
	ResetAtMs               int64    `json:"resetAtMs,omitempty"`
	DeltaCostUsd            float64  `json:"deltaCostUsd,omitempty"`
	DeltaReqs               int      `json:"deltaReqs,omitempty"`
	UnpricedReqs            int      `json:"unpricedReqs,omitempty"`
	CycleCostUsd            float64  `json:"cycleCostUsd,omitempty"`
	CycleReqs               int      `json:"cycleReqs,omitempty"`
	CycleTokens             int64    `json:"cycleTokens,omitempty"`
	EstDropPct              float64  `json:"estDropPct,omitempty"`
	ProjectedPct            *int     `json:"projectedPct,omitempty"`
	ProjectedFrac           *float64 `json:"projectedFrac,omitempty"`
	FloorClampPct           *int     `json:"floorClampPct,omitempty"`
	FloorClamped            bool     `json:"floorClamped,omitempty"`
	RemoteNextPct           *int     `json:"remoteNextPct,omitempty"`
	RemoteNextFrac          *float64 `json:"remoteNextFrac,omitempty"`
	RealDropPct             *float64 `json:"realDropPct,omitempty"`
	CorrectionDeltaPct      *float64 `json:"correctionDeltaPct,omitempty"`
	ImpliedBudgetUsd        *float64 `json:"impliedBudgetUsd,omitempty"`
	ReconcileKind           string   `json:"reconcileKind,omitempty"`
	AntiPollutionSuppressed bool     `json:"antiPollutionSuppressed,omitempty"`
	Reason                  string   `json:"reason,omitempty"`
}

// ResolveLiveQuotaLogPath 返回实时推算调试 JSONL 日志路径。
func ResolveLiveQuotaLogPath(paths foundation.AppPaths) string {
	dir := strings.TrimSpace(paths.LogsDir)
	if dir == "" && strings.TrimSpace(paths.DataDir) != "" {
		dir = filepath.Join(strings.TrimSpace(paths.DataDir), "logs")
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, LiveQuotaLogFileName)
}

// LiveQuotaDebugLogger 负责按需追加写入 10MB 轮转的结构化 JSONL 调试日志（关闭时零 I/O）。
type LiveQuotaDebugLogger struct {
	logPath  string
	maxBytes int64
	logger   *logging.Logger
}

func NewLiveQuotaDebugLogger(paths foundation.AppPaths, logger *logging.Logger) *LiveQuotaDebugLogger {
	return NewLiveQuotaDebugLoggerWithPath(ResolveLiveQuotaLogPath(paths), logger)
}

func NewLiveQuotaDebugLoggerWithPath(logPath string, logger *logging.Logger) *LiveQuotaDebugLogger {
	return &LiveQuotaDebugLogger{
		logPath:  strings.TrimSpace(logPath),
		maxBytes: liveQuotaLogMaxBytes,
		logger:   logger,
	}
}

func (l *LiveQuotaDebugLogger) LogPath() string {
	if l == nil {
		return ""
	}
	return l.logPath
}

func (l *LiveQuotaDebugLogger) EmitDebugLog(enabled bool, rec LiveQuotaLogRecord, summary string) {
	if l == nil || !enabled {
		return
	}
	if rec.TsMs <= 0 {
		rec.TsMs = time.Now().UnixMilli()
	}
	rec.Ts = time.UnixMilli(rec.TsMs).Format("2006-01-02T15:04:05.000Z07:00")

	if l.logger != nil && strings.TrimSpace(summary) != "" {
		l.logger.Info("ai.live_quota", "%s", summary)
	}
	if l.logPath == "" {
		return
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return
	}
	line = append(line, '\n')

	maxBytes := l.maxBytes
	if maxBytes <= 0 {
		maxBytes = liveQuotaLogMaxBytes
	}

	mu := lockForLiveLogPath(l.logPath)
	mu.Lock()
	defer mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(l.logPath), 0o755); err != nil {
		return
	}
	if fi, statErr := os.Stat(l.logPath); statErr == nil && fi.Size() >= maxBytes {
		backup := strings.TrimSuffix(l.logPath, ".jsonl") + ".1.jsonl"
		_ = os.Remove(backup)
		_ = os.Rename(l.logPath, backup)
	}
	f, err := os.OpenFile(l.logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(line)
	_ = f.Close()
}

func (l *LiveQuotaDebugLogger) LogProjection(
	enabled bool,
	platform, accountID, account, tier, bucket, pricingMode, budgetMode string,
	anchorAtMs, resetAtMs, nowMs int64,
	cycleCost float64, cycleReqs int, cycleTokens int64,
	projPct int, projFrac float64, floorClampPct int,
	meta spi.LiveQuotaWindowMeta,
) {
	if l == nil || !enabled {
		return
	}
	rec := LiveQuotaLogRecord{
		TsMs:             nowMs,
		Event:            "projection",
		Platform:         platform,
		AccountID:        accountID,
		Account:          account,
		Tier:             tier,
		Bucket:           bucket,
		PricingMode:      pricingMode,
		BudgetMode:       budgetMode,
		BudgetUsd:        meta.BudgetUsd,
		BudgetSource:     meta.BudgetSource,
		BudgetConfidence: meta.BudgetConfidence,
		AnchorPct:        intPtr(meta.AnchorPercentage),
		AnchorFrac:       float64Ptr(meta.AnchorFraction),
		AnchorAtMs:       anchorAtMs,
		AnchorFromReset:  meta.AnchorFromReset,
		ResetAtMs:        resetAtMs,
		DeltaCostUsd:     meta.DeltaCostUsd,
		DeltaReqs:        meta.DeltaRequests,
		UnpricedReqs:     meta.UnpricedRequests,
		CycleCostUsd:     round4(cycleCost),
		CycleReqs:        cycleReqs,
		CycleTokens:      cycleTokens,
		EstDropPct:       meta.EstimatedDropPct,
		ProjectedPct:     intPtr(projPct),
		ProjectedFrac:    float64Ptr(projFrac),
		FloorClampPct:    intPtr(floorClampPct),
		FloorClamped:     meta.FloorClamped,
	}
	summary := fmt.Sprintf("[PROJECT] %s %s %s anchor=%d%%->proj=%d%% drop=%.2f%% delta=$%.4f/%dreq bud=$%.2f(%s/%s) clamp=%v",
		platform, account, bucket, meta.AnchorPercentage, projPct, meta.EstimatedDropPct,
		meta.DeltaCostUsd, meta.DeltaRequests, meta.BudgetUsd, meta.BudgetSource, budgetMode, meta.FloorClamped)
	l.EmitDebugLog(true, rec, summary)
}

func (l *LiveQuotaDebugLogger) LogReconcile(
	enabled bool,
	platform, accountID, account, tier, bucket, pricingMode, budgetMode string,
	prevAnchorPct int, prevAnchorFrac float64, prevAnchorAtMs, nextResetAtMs, nowMs int64,
	prevProjFrac, nextFrac float64, nextPct int,
	deltaCost float64, deltaReqs, unpriced int,
	budgetUsd float64, budgetSrc, kind string, corrPct float64, suppressed bool,
) {
	if l == nil || !enabled {
		return
	}
	realDrop := round2((prevAnchorFrac - nextFrac) * 100.0)
	estDrop := round2(math.Max(0, prevAnchorFrac-prevProjFrac) * 100.0)
	prevProjPct := ClampQuotaInt(int(math.Round(prevProjFrac * 100.0)))
	var implied *float64
	if (prevAnchorFrac-nextFrac) >= 0.01 && deltaCost > 0 {
		v := round2(deltaCost / (prevAnchorFrac - nextFrac))
		implied = &v
	}
	rec := LiveQuotaLogRecord{
		TsMs:                    nowMs,
		Event:                   "reconcile",
		Platform:                platform,
		AccountID:               accountID,
		Account:                 account,
		Tier:                    tier,
		Bucket:                  bucket,
		PricingMode:             pricingMode,
		BudgetMode:              budgetMode,
		BudgetUsd:               round2(budgetUsd),
		BudgetSource:            budgetSrc,
		AnchorPct:               intPtr(prevAnchorPct),
		AnchorFrac:              float64Ptr(round4(prevAnchorFrac)),
		AnchorAtMs:              prevAnchorAtMs,
		ResetAtMs:               nextResetAtMs,
		DeltaCostUsd:            round4(deltaCost),
		DeltaReqs:               deltaReqs,
		UnpricedReqs:            unpriced,
		EstDropPct:              estDrop,
		ProjectedPct:            intPtr(prevProjPct),
		ProjectedFrac:           float64Ptr(round4(prevProjFrac)),
		RemoteNextPct:           intPtr(nextPct),
		RemoteNextFrac:          float64Ptr(round4(nextFrac)),
		RealDropPct:             float64Ptr(realDrop),
		CorrectionDeltaPct:      float64Ptr(corrPct),
		ImpliedBudgetUsd:        implied,
		ReconcileKind:           kind,
		AntiPollutionSuppressed: suppressed,
	}
	impliedStr := "-"
	if implied != nil {
		impliedStr = fmt.Sprintf("$%.2f", *implied)
	}
	summary := fmt.Sprintf("[RECONCILE] %s %s %s anchor=%d%%->proj=%d%%->remote=%d%% err=%+.2f%% realDrop=%.2f%% estDrop=%.2f%% delta=$%.4f/%dreq bud=$%.2f implied=%s kind=%s blockMem=%v",
		platform, account, bucket, prevAnchorPct, prevProjPct, nextPct, corrPct, realDrop, estDrop,
		deltaCost, deltaReqs, budgetUsd, impliedStr, kind, suppressed)
	l.EmitDebugLog(true, rec, summary)
}

func (l *LiveQuotaDebugLogger) LogDecision(
	enabled bool,
	event, platform, accountID, account, reason string,
	deltaCost float64, deltaReqs int, estDropPct float64, nowMs int64,
) {
	if l == nil || !enabled {
		return
	}
	rec := LiveQuotaLogRecord{
		TsMs:         nowMs,
		Event:        event,
		Platform:     platform,
		AccountID:    accountID,
		Account:      account,
		DeltaCostUsd: round4(deltaCost),
		DeltaReqs:    deltaReqs,
		EstDropPct:   round2(estDropPct),
		Reason:       reason,
	}
	summary := fmt.Sprintf("[%s] %s %s reason=%s delta=$%.4f/%dreq estDrop=%.2f%%",
		strings.ToUpper(event), platform, account, reason, deltaCost, deltaReqs, estDropPct)
	l.EmitDebugLog(true, rec, summary)
}

func intPtr(v int) *int             { return &v }
func float64Ptr(v float64) *float64 { return &v }
func round4(v float64) float64      { return math.Round(v*10000) / 10000 }
func round2(v float64) float64      { return math.Round(v*100) / 100 }
