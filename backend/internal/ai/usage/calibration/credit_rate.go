package calibration

import (
	"math"
	"strings"

	"motehalo/backend/internal/ai/spi"
)

type calibratedCreditRate struct {
	UsdPer100Credits  float64 `json:"usdPer100Credits"`
	UpdatedAt         int64   `json:"updatedAt"`
	Confidence        string  `json:"confidence"`
	SampleWeight      float64 `json:"sampleWeight,omitempty"`
	CleanCostUsd      float64 `json:"cleanCostUsd,omitempty"`
	CleanDeltaCredits float64 `json:"cleanDeltaCredits,omitempty"`
	CleanRequests     int     `json:"cleanRequests,omitempty"`
	PricingMode       string  `json:"pricingMode,omitempty"`
}

func isCreditBucket(in QuotaBucketInput) bool {
	return in.CreditsTotal > 0
}

func creditRatePoolKey(platform, pricingMode string) string {
	plat := strings.ToLower(strings.TrimSpace(platform))
	if plat == "" {
		return ""
	}
	return plat + "::m=" + normalizePricingTag(pricingMode)
}

func (c *QuotaCalibrator) lookupCreditRateLocked(in QuotaBucketInput) (calibratedCreditRate, bool) {
	if !isCreditBucket(in) || len(c.creditRates) == 0 {
		return calibratedCreditRate{}, false
	}
	k := creditRatePoolKey(in.Platform, in.PricingMode)
	if k == "" {
		return calibratedCreditRate{}, false
	}
	if r, ok := c.creditRates[k]; ok && r.UsdPer100Credits > 0 {
		return r, true
	}
	return calibratedCreditRate{}, false
}

func creditScaledBudget(usdPer100, creditsTotal float64) float64 {
	if usdPer100 <= 0 || creditsTotal <= 0 {
		return 0
	}
	return round2(usdPer100 * (creditsTotal / 100.0))
}

func computeUsdPer100(budgetUsd, creditsTotal float64) float64 {
	if budgetUsd <= 0 || creditsTotal <= 0 {
		return 0
	}
	return round4(budgetUsd / (creditsTotal / 100.0))
}

func effectiveCreditPrior(in QuotaBucketInput, basePrior float64, rate calibratedCreditRate, hasRate bool) float64 {
	if !isCreditBucket(in) {
		return basePrior
	}
	if hasRate && rate.UsdPer100Credits > 0 {
		if scaled := creditScaledBudget(rate.UsdPer100Credits, in.CreditsTotal); scaled > 0 {
			return scaled
		}
	}
	return basePrior
}

func creditSanityBounds(in QuotaBucketInput, prior float64, totalDelta float64, totalReqs int) (float64, float64) {
	lo, hi := prior*sanityMinFactor, prior*sanityMaxFactor
	if totalDelta >= 0.25 && totalReqs >= 15 {
		lo, hi = prior*strongSanityMinFactor, prior*strongSanityMaxFactor
	}
	if !isCreditBucket(in) {
		return lo, hi
	}
	creditHi := math.Max(hi, (in.CreditsTotal/100.0)*50.0)
	creditLo := math.Min(lo, math.Max(0.05, (in.CreditsTotal/100.0)*0.005))
	return creditLo, creditHi
}

func (c *QuotaCalibrator) updateCreditRateMemoryLocked(
	in QuotaBucketInput,
	usdPer100, deltaCredits, cleanCost float64,
	reqs int,
	confidence string,
	nowMs int64,
) {
	if !isCreditBucket(in) || usdPer100 <= 0 || deltaCredits <= 0 {
		return
	}
	k := creditRatePoolKey(in.Platform, in.PricingMode)
	if k == "" {
		return
	}
	if c.creditRates == nil {
		c.creditRates = make(map[string]calibratedCreditRate)
	}
	prev := c.creditRates[k]
	nextRate := usdPer100
	nextW := deltaCredits
	nextCost := cleanCost
	if prev.UsdPer100Credits > 0 {
		oldW := math.Max(20.0, prev.SampleWeight)
		alpha := math.Max(0.12, math.Min(0.50, deltaCredits/(deltaCredits+oldW*0.7)))
		nextRate = alpha*usdPer100 + (1.0-alpha)*prev.UsdPer100Credits
		nextW = math.Min(50000.0, oldW*0.85+deltaCredits)
		nextCost = math.Max(prev.CleanCostUsd, cleanCost)
	}
	c.creditRates[k] = calibratedCreditRate{
		UsdPer100Credits:  round4(nextRate),
		UpdatedAt:         nowMs,
		Confidence:        higherConfidence(prev.Confidence, confidence),
		SampleWeight:      round2(nextW),
		CleanCostUsd:      round2(nextCost),
		CleanDeltaCredits: round2(nextW),
		CleanRequests:     max(prev.CleanRequests, reqs),
		PricingMode:       normalizePricingTag(in.PricingMode),
	}
}

func canPersistCreditInitialSample(in QuotaBucketInput, clean cleanSummaryMetrics, hasRemoteGap bool) bool {
	if !isCreditBucket(in) || !clean.hasCurClean || hasRemoteGap {
		return false
	}
	dCr := clean.delta * in.CreditsTotal
	return clean.reqs >= 6 && (clean.delta >= 0.04 || dCr >= 25.0)
}

// EnsureCreditRateSeeded 在只读汇总阶段若本平台尚无共享积分单价且当前账号已有足够纯净实测，则惰性补种共享单价。
func (c *QuotaCalibrator) EnsureCreditRateSeeded(in QuotaBucketInput, obsCost float64, obsTokens int64, obsReqs, unpriced int, nowMs int64) bool {
	if c == nil || !isCreditBucket(in) || obsCost <= 0 || obsReqs < 6 || unpriced > 0 {
		return false
	}
	c.mu.RLock()
	_, exists := c.lookupCreditRateLocked(in)
	c.mu.RUnlock()
	if exists {
		return false
	}
	est := c.ObserveAndEstimate(in, obsCost, obsTokens, obsReqs, unpriced, nowMs)
	return est.UsdPer100Credits != nil && *est.UsdPer100Credits > 0
}

func (c *QuotaCalibrator) importPortableCreditRateLocked(k string, it spi.PortableCalibrationMemory, mode string) bool {
	if it.UsdPer100Credits <= 0 {
		return false
	}
	if c.creditRates == nil {
		c.creditRates = make(map[string]calibratedCreditRate)
	}
	cur, exists := c.creditRates[k]
	if mode == "replace" || !exists || cur.UsdPer100Credits <= 0 {
		c.creditRates[k] = calibratedCreditRate{
			UsdPer100Credits:  round4(it.UsdPer100Credits),
			UpdatedAt:         it.UpdatedAt,
			Confidence:        spi.NonEmptyOr(it.Confidence, "medium"),
			SampleWeight:      round2(it.SampleWeight),
			CleanCostUsd:      round2(it.CleanCostUsd),
			CleanDeltaCredits: round2(it.CleanDeltaCredits),
			CleanRequests:     it.CleanRequests,
			PricingMode:       normalizePricingTag(it.PricingMode),
		}
		return true
	}
	if cur.UpdatedAt == it.UpdatedAt && math.Abs(cur.UsdPer100Credits-it.UsdPer100Credits) < 0.0005 {
		return false
	}
	wCur := math.Max(20.0, cur.SampleWeight)
	wIn := math.Max(20.0, it.SampleWeight)
	if it.UpdatedAt > cur.UpdatedAt {
		wIn *= 1.15
	} else {
		wCur *= 1.15
	}
	c.creditRates[k] = calibratedCreditRate{
		UsdPer100Credits:  round4((cur.UsdPer100Credits*wCur + it.UsdPer100Credits*wIn) / (wCur + wIn)),
		UpdatedAt:         max(cur.UpdatedAt, it.UpdatedAt),
		Confidence:        higherConfidence(cur.Confidence, it.Confidence),
		SampleWeight:      round2(math.Min(50000.0, math.Max(wCur, wIn)+0.35*math.Min(wCur, wIn))),
		CleanCostUsd:      round2(math.Max(cur.CleanCostUsd, it.CleanCostUsd)),
		CleanDeltaCredits: round2(math.Max(cur.CleanDeltaCredits, it.CleanDeltaCredits)),
		CleanRequests:     max(cur.CleanRequests, it.CleanRequests),
		PricingMode:       spi.NonEmptyOr(it.PricingMode, cur.PricingMode),
	}
	return true
}
