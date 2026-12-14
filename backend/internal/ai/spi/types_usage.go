package spi

import spiusage "mote/backend/internal/ai/spi/usage"

const DefaultCNYRate = spiusage.DefaultCNYRate

var CurrencyCatalog = spiusage.CurrencyCatalog

type (
	CurrencyMeta                 = spiusage.CurrencyMeta
	LiveQuotaWindowMeta          = spiusage.LiveQuotaWindowMeta
	UsageCapabilities            = spiusage.UsageCapabilities
	UsageEvent                   = spiusage.UsageEvent
	CacheAnomaly                 = spiusage.CacheAnomaly
	BucketEstimate               = spiusage.BucketEstimate
	SmartRefreshStatus           = spiusage.SmartRefreshStatus
	CreditsDeltaEntry            = spiusage.CreditsDeltaEntry
	AccountUsageSummary          = spiusage.AccountUsageSummary
	UsageSummariesResponse       = spiusage.UsageSummariesResponse
	HealthBucket                 = spiusage.HealthBucket
	SeriesPoint                  = spiusage.SeriesPoint
	HeatmapCell                  = spiusage.HeatmapCell
	ModelStat                    = spiusage.ModelStat
	UsageDashboardQuery          = spiusage.UsageDashboardQuery
	UsageDashboardResult         = spiusage.UsageDashboardResult
	UsageEventsQuery             = spiusage.UsageEventsQuery
	UsageEventsPage              = spiusage.UsageEventsPage
	PricingRate                  = spiusage.PricingRate
	PricingState                 = spiusage.PricingState
	UsageScanReq                 = spiusage.UsageScanReq
	UsageScanResult              = spiusage.UsageScanResult
	AccountUsagePref             = spiusage.AccountUsagePref
	AccountUsagePrefPatch        = spiusage.AccountUsagePrefPatch
	UsageTimelineHint            = spiusage.UsageTimelineHint
	UsageSourceProbe             = spiusage.UsageSourceProbe
	UsageRecoveryState           = spiusage.UsageRecoveryState
	UsageAttributionReport       = spiusage.UsageAttributionReport
	PlatformRecoverySummary      = spiusage.PlatformRecoverySummary
	UsageRecoveryStatus          = spiusage.UsageRecoveryStatus
	UsageRecoveryRunReq          = spiusage.UsageRecoveryRunReq
	PlatformRecoveryRunResult    = spiusage.PlatformRecoveryRunResult
	UsageRecoveryRunResult       = spiusage.UsageRecoveryRunResult
	PortableCalibrationMemory    = spiusage.PortableCalibrationMemory
	PortableDeviceCycleSummary   = spiusage.PortableDeviceCycleSummary
	WeeklyBudgetHistoryEntry     = spiusage.WeeklyBudgetHistoryEntry
	OfficialQuotaShiftEvent      = spiusage.OfficialQuotaShiftEvent
	PortableCalibrationBundle    = spiusage.PortableCalibrationBundle
	WeeklyBudgetHistoryResult    = spiusage.WeeklyBudgetHistoryResult
)
