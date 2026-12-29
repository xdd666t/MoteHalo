package spi

// AuthFacet 聚合平台认证与后台静默令牌保活能力。
type AuthFacet struct {
	OAuth          OAuthCapable
	TokenKeepalive TokenKeepaliveCapable
}

// TransferFacet 聚合加密包导入导出、Cockpit 兼容与跨机配置清洗能力。
type TransferFacet struct {
	Transfer              TransferCapable
	CockpitImport         CockpitImportCapable
	CockpitExport         CockpitExportCapable
	SettingsSyncSanitizer SettingsSyncSanitizer
}

// InstanceFacet 聚合独立 Profile 多开隔离与客户端进程探测能力。
type InstanceFacet struct {
	Lifecycle InstanceCapable
	Process   InstanceProcessCapable
}

// UsageFacet 聚合用量扫描、周期、模型分组、历史归属恢复、预算校准与在线价目表能力。
type UsageFacet struct {
	Core            UsageCapable
	Cycle           UsageCycleCapable
	ModelGroup      UsageModelGroupCapable
	Recovery        UsageRecoveryCapable
	Calibration     UsageCalibrationCapable
	PricingRefresh  PricingRefreshCapable
	PricingResolver PricingModelResolver
}

// LiveQuotaFacet 聚合本地实时配额外推、重置核验、毫秒级活动监听与预检信号能力。
type LiveQuotaFacet struct {
	Projector     LiveQuotaCapable
	Verify        LiveQuotaVerifyCapable
	ActivityWatch LocalActivityWatchCapable
	PreGuard      LivePreGuardSignalCapable
}

// AutoGuardFacet 聚合低额自动接棒、候选预热、任务续跑与定时唤醒能力。
type AutoGuardFacet struct {
	Guard      AutoGuardCapable
	Inspect    AutoGuardInspectCapable
	Prewarm    CandidatePrewarmCapable
	TaskResume TaskResumeCapable
	Wakeup     WakeupCapable
}

// CheckinFacet 聚合每日协议签到与定时自动签到能力。
type CheckinFacet struct {
	Checkin CheckinCapable
}

// MetaFacet 聚合平台通用配置、自定义 RPC、刷新过滤/节奏控制、生命周期与任务栏配额格式化能力。
type MetaFacet struct {
	Settings      SettingsCapable
	CustomRPC     CustomRPCCapable
	CLIManage     CLIManageCapable
	RefreshFilter RefreshFilterCapable
	RefreshPacing RefreshPacingCapable
	TaskbarQuota  TaskbarQuotaCapable
	Lifecycle     PluginLifecycleCapable
}

// PlatformCapabilities 以显式 7+1 能力域结构体暴露平台支持的全部可选扩展，
// 取代全微内核分散的 80+ 处运行时 `plug.(spi.XxxCapable)` 动态断言。
type PlatformCapabilities struct {
	Auth      AuthFacet
	Transfer  TransferFacet
	Instances InstanceFacet
	Usage     UsageFacet
	LiveQuota LiveQuotaFacet
	AutoGuard AutoGuardFacet
	Checkin   CheckinFacet
	Meta      MetaFacet
}

// CapabilitiesProvider 允许平台插件直接返回聚合后的显式能力装配表。
type CapabilitiesProvider interface {
	Capabilities() PlatformCapabilities
}

// ResolveCapabilities 返回平台插件的显式能力装配表（优先走 CapabilitiesProvider，
// 未显式实现时自动一次性收敛装配，确保微内核其余模块零裸类型断言）。
func ResolveCapabilities(p PlatformPlugin) PlatformCapabilities {
	if p == nil {
		return PlatformCapabilities{}
	}
	if cp, ok := p.(CapabilitiesProvider); ok {
		return cp.Capabilities()
	}
	var caps PlatformCapabilities
	caps.Auth.OAuth, _ = p.(OAuthCapable)
	caps.Auth.TokenKeepalive, _ = p.(TokenKeepaliveCapable)
	caps.Transfer.Transfer, _ = p.(TransferCapable)
	caps.Transfer.CockpitImport, _ = p.(CockpitImportCapable)
	caps.Transfer.CockpitExport, _ = p.(CockpitExportCapable)
	caps.Transfer.SettingsSyncSanitizer, _ = p.(SettingsSyncSanitizer)
	caps.Instances.Lifecycle, _ = p.(InstanceCapable)
	caps.Instances.Process, _ = p.(InstanceProcessCapable)
	caps.Usage.Core, _ = p.(UsageCapable)
	caps.Usage.Cycle, _ = p.(UsageCycleCapable)
	caps.Usage.ModelGroup, _ = p.(UsageModelGroupCapable)
	caps.Usage.Recovery, _ = p.(UsageRecoveryCapable)
	caps.Usage.Calibration, _ = p.(UsageCalibrationCapable)
	caps.Usage.PricingRefresh, _ = p.(PricingRefreshCapable)
	caps.Usage.PricingResolver, _ = p.(PricingModelResolver)
	caps.LiveQuota.Projector, _ = p.(LiveQuotaCapable)
	caps.LiveQuota.Verify, _ = p.(LiveQuotaVerifyCapable)
	caps.LiveQuota.ActivityWatch, _ = p.(LocalActivityWatchCapable)
	caps.LiveQuota.PreGuard, _ = p.(LivePreGuardSignalCapable)
	caps.AutoGuard.Guard, _ = p.(AutoGuardCapable)
	caps.AutoGuard.Inspect, _ = p.(AutoGuardInspectCapable)
	caps.AutoGuard.Prewarm, _ = p.(CandidatePrewarmCapable)
	caps.AutoGuard.TaskResume, _ = p.(TaskResumeCapable)
	caps.AutoGuard.Wakeup, _ = p.(WakeupCapable)
	caps.Checkin.Checkin, _ = p.(CheckinCapable)
	caps.Meta.Settings, _ = p.(SettingsCapable)
	caps.Meta.CustomRPC, _ = p.(CustomRPCCapable)
	caps.Meta.CLIManage, _ = p.(CLIManageCapable)
	caps.Meta.RefreshFilter, _ = p.(RefreshFilterCapable)
	caps.Meta.RefreshPacing, _ = p.(RefreshPacingCapable)
	caps.Meta.TaskbarQuota, _ = p.(TaskbarQuotaCapable)
	caps.Meta.Lifecycle, _ = p.(PluginLifecycleCapable)
	return caps
}
