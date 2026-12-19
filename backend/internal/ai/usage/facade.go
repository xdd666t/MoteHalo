package usage

import (
	"motehalo/backend/internal/ai/usage/analytics"
	"motehalo/backend/internal/ai/usage/calibration"
)

// Public Facade 类型别名：保持 @motehalo ai/usage 稳定对外边界，零运行时转发开销。
type (
	DateWindow            = analytics.DateWindow
	DashboardMetrics      = analytics.DashboardMetrics
	ResolvedRate          = analytics.ResolvedRate
	RateMatcher           = analytics.RateMatcher
	FXStore               = analytics.FXStore
	TimelineEntry         = analytics.TimelineEntry
	ScopeBootstrap        = analytics.ScopeBootstrap
	TimelineStore         = analytics.TimelineStore
	ResolvedSpeed         = analytics.ResolvedSpeed
	QuotaCheckpointInput  = calibration.QuotaCheckpointInput
	QuotaBucketInput      = calibration.QuotaBucketInput
	CrossWindowRef        = calibration.CrossWindowRef
	QuotaCalibrator       = calibration.QuotaCalibrator
	GapSegment            = calibration.GapSegment
	WindowAnchorCandidate = calibration.WindowAnchorCandidate
)

// Public Facade 函数引用：统一由 analytics / calibration 子包提供实现。
var (
	DefaultStandardLLMRates     = analytics.DefaultStandardLLMRates
	MergePricingRates           = analytics.MergePricingRates
	NormalizeModelID            = analytics.NormalizeModelID
	NewRateMatcher              = analytics.NewRateMatcher
	ResolveRate                 = analytics.ResolveRate
	ResolveRateWithKey          = analytics.ResolveRateWithKey
	EstimateEventCost           = analytics.EstimateEventCost
	EstimateEventCostWithKey    = analytics.EstimateEventCostWithKey
	EstimateCacheSavings        = analytics.EstimateCacheSavings
	EstimateCacheSavingsWithKey = analytics.EstimateCacheSavingsWithKey
	NewFXStore                  = analytics.NewFXStore
	AnnotateCacheAnomalies      = analytics.AnnotateCacheAnomalies
	ResolveDateRange            = analytics.ResolveDateRange
	ComputeDashboardMetrics     = analytics.ComputeDashboardMetrics
	ComputeDashboardMetricsWith = analytics.ComputeDashboardMetricsWith
	NewTimelineStore            = analytics.NewTimelineStore
	ResolveRequestSpeed         = analytics.ResolveRequestSpeed
	ResolveWallClockSpeed       = analytics.ResolveWallClockSpeed

	NewQuotaCalibrator          = calibration.NewQuotaCalibrator
	ApplyPostAnchorSpend        = calibration.ApplyPostAnchorSpend
	PresetShortLabel            = calibration.PresetShortLabel
	EstimateWindowGapCost       = calibration.EstimateWindowGapCost
	FormatBucketCalibrationNote = calibration.FormatBucketCalibrationNote
	MatchWindowStartAnchors     = calibration.MatchWindowStartAnchors
)
