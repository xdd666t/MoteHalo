package spi

import (
	"strings"

	spiusage "motehalo/backend/internal/ai/spi/usage"
)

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

// UsageTimelineScope 返回平台与分区的全局唯一时间线作用域键，避免不同平台的同名分区（如 cn）相互覆盖。
func UsageTimelineScope(platformID, partitionKey string) string {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	part := strings.ToLower(strings.TrimSpace(partitionKey))
	if plat == "" {
		return part
	}
	if part == "" || part == plat {
		return plat
	}
	if strings.HasPrefix(part, plat+":") || strings.HasPrefix(part, plat+"_") || strings.HasPrefix(part, plat+"-") {
		return part
	}
	return plat + ":" + part
}
