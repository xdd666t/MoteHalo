package calibration

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/persistence"
)

const (
	maxQuotaSamples    = 160
	maxCheckpoints     = 96
	maxCycleHistory    = 52
	maxOfficialShifts  = 64
	deviceLedgerMaxAge = 14 * 24 * 60 * 60 * 1000
)

// QuotaCheckpointInput 允许平台向校准器注入高密度内置读数（如本地会话日志自带的官方百分比轨迹）。
type QuotaCheckpointInput struct {
	AtMs             int64
	Fraction         float64
	ObservedCost     float64
	ObservedTokens   int64
	ObservedRequests int
	UnpricedRequests int
}

// QuotaBucketInput 是跨平台通用的单个配额桶校准输入。
type QuotaBucketInput struct {
	HistoryID           string
	Platform            string
	AccountKey          string
	Tier                string
	PricingMode         string
	TierPoolKey         string
	BucketKey           string
	PoolKey             string
	Period              string
	Label               string
	RemainingFraction   float64
	CreditsUsed         float64
	CreditsTotal        float64
	ResetTimeMs         int64
	WindowMs            int64
	PriorBudgetUsd      float64
	HistoryTruncated    bool
	FirstLocalEventMs   int64
	CrossCheckBudgetUsd float64
	CrossCheckSource    string
	ExtraCheckpoints    []QuotaCheckpointInput
}

type quotaCheckpoint struct {
	AtMs             int64   `json:"atMs"`
	Fraction         float64 `json:"fraction"`
	CreditsUsed      float64 `json:"creditsUsed,omitempty"`
	CreditsTotal     float64 `json:"creditsTotal,omitempty"`
	ObservedCost     float64 `json:"observedCost"`
	ObservedTokens   int64   `json:"observedTokens"`
	ObservedRequests int     `json:"observedRequests"`
	UnpricedRequests int     `json:"unpricedRequests"`
}

type quotaSample struct {
	HistoryID       string            `json:"historyId"`
	CycleStartMs    int64             `json:"cycleStartMs"`
	ResetTimeMs     int64             `json:"resetTimeMs"`
	RemoteGapLocked bool              `json:"remoteGapLocked,omitempty"`
	Checkpoints     []quotaCheckpoint `json:"checkpoints,omitempty"`
	GapSegments     []GapSegment      `json:"gapSegments,omitempty"`
}

type calibratedMemory struct {
	BudgetUsd         float64 `json:"budgetUsd"`
	UsdPer100Credits  float64 `json:"usdPer100Credits,omitempty"`
	UpdatedAt         int64   `json:"updatedAt"`
	Confidence        string  `json:"confidence"`
	SampleWeight      float64 `json:"sampleWeight,omitempty"`
	CleanCostUsd      float64 `json:"cleanCostUsd,omitempty"`
	CleanDeltaFrac    float64 `json:"cleanDeltaFraction,omitempty"`
	CleanDeltaCredits float64 `json:"cleanDeltaCredits,omitempty"`
	CleanRequests     int     `json:"cleanRequests,omitempty"`
	CycleCount        int     `json:"cycleCount,omitempty"`
	Tier              string  `json:"tier,omitempty"`
	PricingMode       string  `json:"pricingMode,omitempty"`
	AccountKey        string  `json:"accountKey,omitempty"`
}

type calibratedRatio struct {
	Ratio        float64 `json:"ratio"`
	UpdatedAt    int64   `json:"updatedAt"`
	SampleWeight float64 `json:"sampleWeight,omitempty"`
}

type cycleLedgerRecord struct {
	HistoryID         string  `json:"historyId"`
	Platform          string  `json:"platform"`
	AccountKey        string  `json:"accountKey"`
	BucketKey         string  `json:"bucketKey"`
	PoolKey           string  `json:"poolKey,omitempty"`
	Period            string  `json:"period,omitempty"`
	Label             string  `json:"label,omitempty"`
	Tier              string  `json:"tier,omitempty"`
	PricingMode       string  `json:"pricingMode,omitempty"`
	CycleStartMs      int64   `json:"cycleStartMs"`
	ResetTimeMs       int64   `json:"resetTimeMs"`
	CleanCostUsd      float64 `json:"cleanCostUsd"`
	CleanDeltaFrac    float64 `json:"cleanDeltaFraction"`
	CleanRequests     int     `json:"cleanRequests"`
	CleanSegments     int     `json:"cleanSegments"`
	ImpliedBudgetUsd  float64 `json:"impliedBudgetUsd"`
	FinalBudgetUsd    float64 `json:"finalBudgetUsd"`
	BaselineBeforeUsd float64 `json:"baselineBeforeUsd,omitempty"`
	ShiftKind         string  `json:"shiftKind,omitempty"`
	ShiftPct          float64 `json:"shiftPct,omitempty"`
	Confidence        string  `json:"confidence"`
	HasRemoteGap      bool    `json:"hasRemoteGap,omitempty"`
	ObservedLocalUsd  float64 `json:"observedLocalUsd,omitempty"`
	SyncedOtherUsd    float64 `json:"syncedOtherUsd,omitempty"`
	EstimatedGapUsd   float64 `json:"estimatedGapUsd,omitempty"`
	CreditsUsed       float64 `json:"creditsUsed,omitempty"`
	CreditsTotal      float64 `json:"creditsTotal,omitempty"`
	CleanDeltaCredits float64 `json:"cleanDeltaCredits,omitempty"`
	UsdPer100Credits  float64 `json:"usdPer100Credits,omitempty"`
	UpdatedAt         int64   `json:"updatedAt"`
}

type calibratorDisk struct {
	Version        int                                       `json:"version,omitempty"`
	LocalDeviceID  string                                    `json:"localDeviceId,omitempty"`
	Samples        []quotaSample                             `json:"samples"`
	Memories       map[string]calibratedMemory               `json:"memories"`
	TierMemories   map[string]calibratedMemory               `json:"tierMemories,omitempty"`
	CreditRates    map[string]calibratedCreditRate           `json:"creditRates,omitempty"`
	PairRatios     map[string]calibratedRatio                `json:"pairRatios,omitempty"`
	CycleLedger    map[string][]cycleLedgerRecord            `json:"cycleLedger,omitempty"`
	DeviceLedgers  map[string]spi.PortableDeviceCycleSummary `json:"deviceLedgers,omitempty"`
	OfficialShifts []spi.OfficialQuotaShiftEvent             `json:"officialShifts,omitempty"`
}

// QuotaCalibrator 提供跨平台可复用的多周期累积统计校准、双层换机断档弥补与官方暗改检测。
type QuotaCalibrator struct {
	mu              sync.RWMutex
	path            string
	localDeviceID   string
	localDeviceName string
	samples         []quotaSample
	memories        map[string]calibratedMemory
	tierMemories    map[string]calibratedMemory
	creditRates     map[string]calibratedCreditRate
	pairRatios      map[string]calibratedRatio
	cycleLedger     map[string][]cycleLedgerRecord
	deviceLedgers   map[string]spi.PortableDeviceCycleSummary
	officialShifts  []spi.OfficialQuotaShiftEvent
	dirty           bool
	flushTimer      *time.Timer
}

func NewQuotaCalibrator(cacheDir string) *QuotaCalibrator {
	p := ""
	if strings.TrimSpace(cacheDir) != "" {
		p = filepath.Join(cacheDir, "ai_quota_calibration_v1.json")
	}
	hostName, _ := os.Hostname()
	hostName = strings.TrimSpace(hostName)
	if hostName == "" {
		hostName = "MoteHalo-Desktop"
	}
	c := &QuotaCalibrator{
		path:            p,
		localDeviceName: hostName,
		memories:        make(map[string]calibratedMemory),
		tierMemories:    make(map[string]calibratedMemory),
		creditRates:     make(map[string]calibratedCreditRate),
		pairRatios:      make(map[string]calibratedRatio),
		cycleLedger:     make(map[string][]cycleLedgerRecord),
		deviceLedgers:   make(map[string]spi.PortableDeviceCycleSummary),
	}
	c.load()
	if strings.TrimSpace(c.localDeviceID) == "" {
		c.localDeviceID = "dev_" + spi.RandomHex(8)
	}
	return c
}

// LocalDeviceID 返回本机持久化稳定设备标识（仅本机生成与保留，跨机导入绝不覆盖）。
func (c *QuotaCalibrator) LocalDeviceID() string {
	if c == nil {
		return ""
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.localDeviceID
}

// SetLocalDeviceID 仅用于测试或多机模拟场景注入固定设备 ID。
func (c *QuotaCalibrator) SetLocalDeviceID(id, name string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	if strings.TrimSpace(id) != "" {
		c.localDeviceID = strings.TrimSpace(id)
	}
	if strings.TrimSpace(name) != "" {
		c.localDeviceName = strings.TrimSpace(name)
	}
	c.mu.Unlock()
}

func (c *QuotaCalibrator) load() {
	if c.path == "" {
		return
	}
	raw, err := os.ReadFile(c.path)
	if err != nil {
		return
	}
	var d calibratorDisk
	if json.Unmarshal(raw, &d) == nil {
		c.localDeviceID = strings.TrimSpace(d.LocalDeviceID)
		c.samples = d.Samples
		if d.Memories != nil {
			c.memories = d.Memories
		}
		if d.TierMemories != nil {
			c.tierMemories = d.TierMemories
		}
		if d.CreditRates != nil {
			c.creditRates = d.CreditRates
		}
		if d.PairRatios != nil {
			c.pairRatios = d.PairRatios
		}
		if d.CycleLedger != nil {
			c.cycleLedger = d.CycleLedger
		}
		if d.DeviceLedgers != nil {
			c.deviceLedgers = d.DeviceLedgers
		}
		if len(d.OfficialShifts) > 0 {
			c.officialShifts = d.OfficialShifts
		}
		c.compactSamplesLocked(0)
	}
}

const calibratorFlushDelay = 150 * time.Millisecond

func (c *QuotaCalibrator) scheduleSaveLocked() {
	if c.path == "" {
		return
	}
	c.dirty = true
	if c.flushTimer == nil {
		c.flushTimer = time.AfterFunc(calibratorFlushDelay, func() {
			c.Flush()
		})
	}
}

// Flush 立即将内存中待合并的校准记忆原子落盘（供优雅退出或备份导入使用）。
func (c *QuotaCalibrator) Flush() {
	if c == nil || c.path == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dirty {
		c.saveLocked()
	}
}

func (c *QuotaCalibrator) saveLocked() {
	if c.path == "" {
		return
	}
	c.dirty = true
	if c.flushTimer != nil {
		c.flushTimer.Stop()
		c.flushTimer = nil
	}
	b, err := json.Marshal(calibratorDisk{
		Version:        4,
		LocalDeviceID:  c.localDeviceID,
		Samples:        c.samples,
		Memories:       c.memories,
		TierMemories:   c.tierMemories,
		CreditRates:    c.creditRates,
		PairRatios:     c.pairRatios,
		CycleLedger:    c.cycleLedger,
		DeviceLedgers:  c.deviceLedgers,
		OfficialShifts: c.officialShifts,
	})
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(c.path), 0o700) == nil && persistence.AtomicWriteFile(c.path, b, 0o600) == nil {
		c.dirty = false
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }

// ResetAccountCalibration、RecordLocalCycleSummary 与设备周期账本辅助方法位于 calibration_device.go。

// ObserveAndEstimate 记录桶配额快照并估算本周期总美元预算，写回多周期统计记忆。
func (c *QuotaCalibrator) ObserveAndEstimate(in QuotaBucketInput, obsCost float64, obsTokens int64, obsReqs, unpriced int, nowMs int64) spi.BucketEstimate {
	return c.ObserveAndEstimateWithOpts(in, obsCost, obsTokens, obsReqs, unpriced, nowMs, false)
}

// ObserveAndEstimateWithOpts 记录桶配额快照，支持在检测到跨端消费断层时阻断写入统计记忆。
func (c *QuotaCalibrator) ObserveAndEstimateWithOpts(in QuotaBucketInput, obsCost float64, obsTokens int64, obsReqs, unpriced int, nowMs int64, suppressMemoryWrite bool) spi.BucketEstimate {
	cycleStart := nowMs - in.WindowMs
	if in.ResetTimeMs > 0 && in.WindowMs > 0 {
		cycleStart = in.ResetTimeMs - in.WindowMs
	}
	cp := quotaCheckpoint{
		AtMs: nowMs, Fraction: clamp01(in.RemainingFraction),
		CreditsUsed: round2(in.CreditsUsed), CreditsTotal: round2(in.CreditsTotal),
		ObservedCost: obsCost, ObservedTokens: obsTokens,
		ObservedRequests: obsReqs, UnpricedRequests: unpriced,
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	scopedID := scopedHistoryID(in)
	idx := c.findSampleIndexLocked(scopedID, in.HistoryID, in.ResetTimeMs)
	if idx < 0 && isIdleCheckpoint(cp) {
		for i := range c.samples {
			if (c.samples[i].HistoryID == scopedID || c.samples[i].HistoryID == in.HistoryID) && isIdleSample(c.samples[i]) {
				idx = i
				c.samples[i].HistoryID = scopedID
				c.samples[i].CycleStartMs = cycleStart
				c.samples[i].ResetTimeMs = in.ResetTimeMs
				break
			}
		}
	}
	if idx < 0 {
		if len(c.samples) >= maxQuotaSamples {
			c.trimSamplesLocked(maxQuotaSamples-1, nowMs)
		}
		c.samples = append(c.samples, quotaSample{
			HistoryID: scopedID, CycleStartMs: cycleStart, ResetTimeMs: in.ResetTimeMs,
		})
		idx = len(c.samples) - 1
	}
	s := &c.samples[idx]
	s.HistoryID = scopedID
	otherUsd, otherDevs := c.sumOtherDeviceSpendLocked(in, nowMs)
	est, hasGap, gapSegs := c.computeEstimateLocked(in, scopedID, s.CycleStartMs, nowMs, cp, s.Checkpoints, s.RemoteGapLocked, otherUsd, otherDevs, !suppressMemoryWrite)
	s.RemoteGapLocked = s.RemoteGapLocked || hasGap || suppressMemoryWrite
	if len(gapSegs) > 0 {
		s.GapSegments = gapSegs
	}
	if isIdleSample(*s) && isIdleCheckpoint(cp) {
		s.CycleStartMs = cycleStart
		s.ResetTimeMs = in.ResetTimeMs
		s.Checkpoints = []quotaCheckpoint{cp}
	} else if len(s.Checkpoints) == 0 ||
		math.Abs(s.Checkpoints[len(s.Checkpoints)-1].Fraction-cp.Fraction) > 1e-6 ||
		s.Checkpoints[len(s.Checkpoints)-1].ObservedRequests != cp.ObservedRequests {
		s.Checkpoints = append(s.Checkpoints, cp)
		if len(s.Checkpoints) > maxCheckpoints {
			s.Checkpoints = compactCheckpoints(s.Checkpoints, maxCheckpoints)
		}
	}
	if in.ResetTimeMs > 0 && (obsCost > 0 || obsReqs > 0) && strings.TrimSpace(in.Platform) != "" && strings.TrimSpace(in.AccountKey) != "" {
		c.upsertLocalDeviceLedgerLocked(in, obsCost, obsTokens, obsReqs, nowMs)
	}
	c.scheduleSaveLocked()
	return est
}

// ReevaluateCycleCheckpoints 在历史扫描或手动归并后回算当前周期的全部检查点，
// 自动解除重装前空扫描导致的 RemoteGapLocked 误锁，并立即产出/更新多周期统计记忆。
func (c *QuotaCalibrator) ReevaluateCycleCheckpoints(
	in QuotaBucketInput,
	measureFn func(startMs, endMs int64) (cost float64, tokens int64, reqs, unpriced int),
	nowMs int64,
) spi.BucketEstimate {
	cycleStart := nowMs - in.WindowMs
	if in.ResetTimeMs > 0 && in.WindowMs > 0 {
		cycleStart = in.ResetTimeMs - in.WindowMs
	}
	curCost, curTok, curReqs, curUnp := measureFn(cycleStart, nowMs)
	curCP := quotaCheckpoint{
		AtMs: nowMs, Fraction: clamp01(in.RemainingFraction),
		CreditsUsed: round2(in.CreditsUsed), CreditsTotal: round2(in.CreditsTotal),
		ObservedCost: curCost, ObservedTokens: curTok,
		ObservedRequests: curReqs, UnpricedRequests: curUnp,
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	scopedID := scopedHistoryID(in)
	idx := c.findSampleIndexLocked(scopedID, in.HistoryID, in.ResetTimeMs)
	if idx < 0 && isIdleCheckpoint(curCP) {
		for i := range c.samples {
			if (c.samples[i].HistoryID == scopedID || c.samples[i].HistoryID == in.HistoryID) && isIdleSample(c.samples[i]) {
				idx = i
				c.samples[i].HistoryID = scopedID
				c.samples[i].CycleStartMs = cycleStart
				c.samples[i].ResetTimeMs = in.ResetTimeMs
				break
			}
		}
	}
	if idx < 0 {
		if len(c.samples) >= maxQuotaSamples {
			c.trimSamplesLocked(maxQuotaSamples-1, nowMs)
		}
		c.samples = append(c.samples, quotaSample{
			HistoryID: scopedID, CycleStartMs: cycleStart, ResetTimeMs: in.ResetTimeMs,
		})
		idx = len(c.samples) - 1
	}
	s := &c.samples[idx]
	s.HistoryID = scopedID
	if s.CycleStartMs <= 0 {
		s.CycleStartMs = cycleStart
	}
	for i := range s.Checkpoints {
		at := s.Checkpoints[i].AtMs
		if at <= s.CycleStartMs {
			continue
		}
		cc, ct, cr, cu := measureFn(s.CycleStartMs, at)
		s.Checkpoints[i].ObservedCost = cc
		s.Checkpoints[i].ObservedTokens = ct
		s.Checkpoints[i].ObservedRequests = cr
		s.Checkpoints[i].UnpricedRequests = cu
	}
	s.RemoteGapLocked = false
	otherUsd, otherDevs := c.sumOtherDeviceSpendLocked(in, nowMs)
	est, hasGap, gapSegs := c.computeEstimateLocked(in, scopedID, s.CycleStartMs, nowMs, curCP, s.Checkpoints, false, otherUsd, otherDevs, true)
	s.RemoteGapLocked = hasGap
	s.GapSegments = gapSegs
	if len(s.Checkpoints) == 0 ||
		math.Abs(s.Checkpoints[len(s.Checkpoints)-1].Fraction-curCP.Fraction) > 1e-6 ||
		s.Checkpoints[len(s.Checkpoints)-1].ObservedRequests != curCP.ObservedRequests {
		s.Checkpoints = append(s.Checkpoints, curCP)
		if len(s.Checkpoints) > maxCheckpoints {
			s.Checkpoints = compactCheckpoints(s.Checkpoints, maxCheckpoints)
		}
	}
	if in.ResetTimeMs > 0 && (curCost > 0 || curReqs > 0) && strings.TrimSpace(in.Platform) != "" && strings.TrimSpace(in.AccountKey) != "" {
		c.upsertLocalDeviceLedgerLocked(in, curCost, curTok, curReqs, nowMs)
	}
	c.scheduleSaveLocked()
	return est
}

// ResolveBudgetForMode 按用户选择的预算口径（auto | ewma_prior | prior_only）返回外推参考预算与置信度。
func (c *QuotaCalibrator) ResolveBudgetForMode(in QuotaBucketInput, obsCost float64, obsTokens int64, obsReqs, unpriced int, nowMs int64, budgetSourceMode string) (budgetUsd float64, source, confidence string) {
	prior := in.PriorBudgetUsd
	if prior <= 0 {
		prior = 50.0
	}
	mode := strings.ToLower(strings.TrimSpace(budgetSourceMode))
	if mode == "prior_only" {
		return round2(prior), "prior", "prior"
	}
	if mode == "ewma_prior" {
		if c != nil {
			scopedID := scopedHistoryID(in)
			scopedTier := scopedTierPoolKey(in)
			c.mu.RLock()
			mem, ok := c.lookupAccountMemoryLocked(scopedID, in.HistoryID, in.PricingMode)
			tmem, tok := calibratedMemory{}, false
			if !ok {
				tmem, tok = c.lookupTierMemoryLocked(scopedTier, in.TierPoolKey, in.PricingMode)
			}
			c.mu.RUnlock()
			if ok && mem.BudgetUsd > 0 {
				clamped := math.Max(prior*sanityMinFactor, math.Min(prior*sanityMaxFactor, mem.BudgetUsd))
				return round2(clamped), "ewma", spi.NonEmptyOr(mem.Confidence, "medium")
			}
			if in.CrossCheckBudgetUsd > 0 {
				clamped := math.Max(prior*sanityMinFactor, math.Min(prior*sanityMaxFactor, in.CrossCheckBudgetUsd))
				return round2(clamped), "cross_window", "medium"
			}
			if tok && tmem.BudgetUsd > 0 {
				clamped := math.Max(prior*sanityMinFactor, math.Min(prior*sanityMaxFactor, tmem.BudgetUsd))
				return round2(clamped), "tier_pool", "medium"
			}
		}
		return round2(prior), "prior", "prior"
	}
	if c == nil {
		return round2(prior), "prior", "prior"
	}
	est := c.EstimateOnly(in, obsCost, obsTokens, obsReqs, unpriced, nowMs)
	if est.PredictedTotalUsd > 0 {
		return est.PredictedTotalUsd, spi.NonEmptyOr(est.Source, "prior"), spi.NonEmptyOr(est.Confidence, "prior")
	}
	return round2(prior), "prior", "prior"
}

// EstimateOnly 只读估算，不写盘、不修改检查点或记忆。
func (c *QuotaCalibrator) EstimateOnly(in QuotaBucketInput, obsCost float64, obsTokens int64, obsReqs, unpriced int, nowMs int64) spi.BucketEstimate {
	cycleStart := nowMs - in.WindowMs
	if in.ResetTimeMs > 0 && in.WindowMs > 0 {
		cycleStart = in.ResetTimeMs - in.WindowMs
	}
	cp := quotaCheckpoint{
		AtMs: nowMs, Fraction: clamp01(in.RemainingFraction),
		CreditsUsed: round2(in.CreditsUsed), CreditsTotal: round2(in.CreditsTotal),
		ObservedCost: obsCost, ObservedTokens: obsTokens,
		ObservedRequests: obsReqs, UnpricedRequests: unpriced,
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	scopedID := scopedHistoryID(in)
	var cps []quotaCheckpoint
	locked := false
	if idx := c.findSampleIndexLocked(scopedID, in.HistoryID, in.ResetTimeMs); idx >= 0 {
		s := c.samples[idx]
		cps = s.Checkpoints
		locked = s.RemoteGapLocked
		cycleStart = s.CycleStartMs
	}
	otherUsd, otherDevs := c.sumOtherDeviceSpendLocked(in, nowMs)
	est, _, _ := c.computeEstimateLocked(in, scopedID, cycleStart, nowMs, cp, cps, locked, otherUsd, otherDevs, false)
	return est
}

// ApplyPostAnchorSpend 将锚点之后的本机新增消费实时投影到 BucketEstimate，保证「已用 + 剩余 = 预测总额」严格自洽。
func ApplyPostAnchorSpend(est *spi.BucketEstimate, nowLocalCost float64, nowLocalTokens int64, nowLocalReqs int, anchorLocalCost float64) {
	if est == nil {
		return
	}
	est.ObservedCostUsd = round4(nowLocalCost)
	est.ObservedTokens = nowLocalTokens
	est.ObservedRequests = nowLocalReqs
	postDelta := math.Max(0, nowLocalCost-anchorLocalCost)
	if postDelta > 0 && est.PredictedTotalUsd > 0 {
		est.RemainingFraction = round4(clamp01(est.RemainingFraction - postDelta/est.PredictedTotalUsd))
		est.RemainingUsd = round2(est.PredictedTotalUsd * est.RemainingFraction)
	}
	est.EstimatedTotalCostUsd = round2(nowLocalCost + est.SyncedOtherCostUsd + est.EstimatedGapCostUsd)
}

// WindowGapCost 返回指定历史桶在 [startMs, endMs] 区间内已记录的跨端断层分段估算费用。
func (c *QuotaCalibrator) WindowGapCost(historyID string, predictedBudget float64, startMs, endMs int64) float64 {
	if c == nil || predictedBudget <= 0 || endMs <= startMs {
		return 0
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	var total float64
	for _, s := range c.samples {
		if (s.HistoryID != historyID && !strings.HasPrefix(s.HistoryID, historyID+"::")) || len(s.GapSegments) == 0 {
			continue
		}
		total += EstimateWindowGapCost(s.GapSegments, predictedBudget, startMs, endMs)
	}
	return round2(total)
}

// 设备周期账本与单号重置实现见 calibration_device.go。
