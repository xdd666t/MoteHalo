package contract

import "context"

// TrayMenuItemSpec 描述与具体 GUI 框架解耦的系统托盘菜单项节点（支持分隔线、勾选态、动作 ID 与嵌套子菜单）。
type TrayMenuItemSpec struct {
	ID        string
	Label     string
	Checked   bool
	Separator bool
	ActionID  string
	Submenu   []TrayMenuItemSpec
}

// TrayContribution 描述业务模块向桌面系统托盘贡献的悬停摘要片段与菜单项。
type TrayContribution struct {
	TooltipFragments []string
	Items            []TrayMenuItemSpec
}

// TrayContributor 由需要扩展系统托盘的业务模块实现（如 ai），
// 使 desktophost 仅按纯数据契约渲染托盘，彻底消除对 feature/* 的依赖。
type TrayContributor interface {
	TrayContribution() TrayContribution
	HandleTrayAction(ctx context.Context, actionID string) (handled bool, err error)
}

// TraceAwareTrayContributor 供托盘贡献者声明会触发托盘与任务栏同步刷新的 OperationTrace 键前缀，
// 使 app/background 无需硬编码具体模块的 trace 键名。
type TraceAwareTrayContributor interface {
	TrayRefreshTracePrefixes() []string
}

// SyncModuleDiffEntry 描述单一可同步子模块恢复前的差异预测统计（供 WebDAV 与各模块解耦）。
type SyncModuleDiffEntry struct {
	Label     string `json:"label"`
	Added     int    `json:"added"`
	Updated   int    `json:"updated"`
	KeptLocal int    `json:"keptLocal"`
	Removed   int    `json:"removed"`
}

// DesktopReleaseInfo 描述桌面宿主原生自更新器（MyGo）返回的远端版本信息与热更新安装动作。
type DesktopReleaseInfo struct {
	Version     string
	Notes       string
	ForceUpdate bool
	Install     func(ctx context.Context, onProgress func(downloaded, total int64)) error
}

// DesktopUpdateProvider 抽象桌面 GUI 框架的自更新检查、原地热更新与重启能力，
// 使 desktophost 与 feature/updater 通过 core/contract 单向解耦。
type DesktopUpdateProvider interface {
	Enabled() bool
	Check(ctx context.Context) (*DesktopReleaseInfo, error)
	Relaunch()
	CleanupLeftovers()
}

// DesktopUpdateReasonProvider 为可选扩展接口，在 Enabled()==false 时提供面向用户的精准不可更新原因。
type DesktopUpdateReasonProvider interface {
	DisabledReason() string
}

// DesktopUpdateRelauncher 为可选扩展接口，允许桌面宿主在重启应用以完成更新前
// 启动退出后替换助手（含 Windows 按需 UAC 提权）；当用户取消授权或助手启动失败时返回错误，
// 阻止当前进程退出并向前端反馈失败原因。
type DesktopUpdateRelauncher interface {
	RelaunchWithError() error
}

// PlatformUsageWindowTarget 描述独立 AI 用量统计弹窗的初始与动态切换上下文。
type PlatformUsageWindowTarget struct {
	Platform   string `json:"platform"`
	AccountKey string `json:"accountKey"`
	Tab        string `json:"tab"`
}

// PlatformUsageWindowHost 由 desktophost 实现，用于独立拉起或复用 AI 用量统计原生弹窗（/?view=platform-usage）。
type PlatformUsageWindowHost interface {
	OpenUsageWindow(baseURL string, target PlatformUsageWindowTarget) (standalone bool, err error)
	CloseUsageWindow()
	MinimizeUsageWindow()
	MaximizeUsageWindow()
}

// OAuthWebViewRequest 描述内置隔离 OAuth 授权拦截窗口的打开参数。
type OAuthWebViewRequest struct {
	LoginID             string
	Title               string
	AuthURL             string
	CallbackSchemes     []string // 需要拦截的自定义协议 scheme（小写）
	Width               int
	Height              int
	Incognito           bool // true 时使用临时隔离 Session，不残留 Cookie 与缓存
	OnCallbackIntercept func(callbackURL string)
	OnClosed            func()
}

// OAuthWebViewHost 由 desktophost 实现，为依赖自定义协议回调的 OAuth 流程提供内置隔离授权窗口。
type OAuthWebViewHost interface {
	OpenOAuthWindow(req OAuthWebViewRequest) error
	CloseOAuthWindow(loginID string)
}
