package systools

import (
	"motehalo/backend/internal/feature/systools/metrics"
	"motehalo/backend/internal/feature/systools/radar"
	"motehalo/backend/internal/feature/systools/unlocker"
)

// Public Facade 类型别名：聚合 metrics / radar / unlocker 子包稳定对外契约。
type (
	NetworkAdapterInfo    = metrics.NetworkAdapterInfo
	PortEntry             = metrics.PortEntry
	ActiveAdapterDetail   = radar.ActiveAdapterDetail
	SystemProxyStatus     = radar.SystemProxyStatus
	ProcessConnSummary    = radar.ProcessConnSummary
	HostsProfileSummary   = radar.HostsProfileSummary
	NetworkRadarSnapshot  = radar.NetworkRadarSnapshot
	LatencyProbeItem      = radar.LatencyProbeItem
	LatencyProbeReport    = radar.LatencyProbeReport
	ProcessPIDDetail      = radar.ProcessPIDDetail
	ProcessGroupEntry     = radar.ProcessGroupEntry
	RawProcessSample      = radar.RawProcessSample
	DiskSpaceEntry        = radar.DiskSpaceEntry
	PerfRadarSnapshot     = radar.PerfRadarSnapshot
	MemoryTrimResult      = radar.MemoryTrimResult
	LockedHandleInfo      = unlocker.LockedHandleInfo
	LockingProcessInfo    = unlocker.LockingProcessInfo
	UnlockerScanResult    = unlocker.UnlockerScanResult
	UnlockerActionRequest = unlocker.UnlockerActionRequest
	UnlockerActionResult  = unlocker.UnlockerActionResult
)

var (
	DetectTunAdapterName           = radar.DetectTunAdapterName
	ComputePeakSpeeds              = radar.ComputePeakSpeeds
	CountHostsRules                = radar.CountHostsRules
	ProbeNetworkLatency            = radar.ProbeNetworkLatency
	SetSystemProxyEnabled          = radar.SetSystemProxyEnabled
	IsProtectedSystemProcess       = radar.IsProtectedSystemProcess
	GroupAndSortProcesses          = radar.GroupAndSortProcesses
	TrimUserWorkingSets            = radar.TrimUserWorkingSets
	OpenDriveInExplorer            = radar.OpenDriveInExplorer
	LaunchTaskManager              = radar.LaunchTaskManager
	ScanFileLocks                  = unlocker.ScanFileLocks
	ExecuteUnlockerAction          = unlocker.ExecuteUnlockerAction
	RunElevatedUnlockerAction      = unlocker.RunElevatedUnlockerAction
	ExecuteElevatedUnlockerJobFile = unlocker.ExecuteElevatedUnlockerJobFile
	RevealPathInExplorer           = unlocker.RevealPathInExplorer
	IsCurrentProcessElevated       = unlocker.IsCurrentProcessElevated
)
