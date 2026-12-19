package contract

import "strings"

// TaskbarMonitorConfig 描述任务栏原生融合监控条的持久化配置。
type TaskbarMonitorConfig struct {
	Enabled          bool     `json:"enabled"`
	Style            string   `json:"style"`                 // 兼容旧字段："trio" | "capsule" | "minimal"
	Surface          string   `json:"surface,omitempty"`     // "seamless"（原生无底板融合） | "glass"（通透微玻璃）
	ShowNet          *bool    `json:"showNet,omitempty"`     // 显示实时上传/下载网速
	ShowCpuRam       *bool    `json:"showCpuRam,omitempty"`  // 显示紧凑无进度条 CPU & 内存
	ShowAiQuota      *bool    `json:"showAiQuota,omitempty"` // 显示 AI 额度微圆环仪表
	AiPlatforms      []string `json:"aiPlatforms,omitempty"` // 固定显示的 AI 平台（最多 2 个），空表示自动显示最活跃平台
	AiQuotaMode      string   `json:"aiQuotaMode,omitempty"` // "ring"（矢量微圆环+双行） | "compact"（超紧凑微点）
	Dock             string   `json:"dock"`                  // "left" | "tray-left" | "floating"
	Theme            string   `json:"theme"`                 // "auto" | "light" | "dark"
	Unit             string   `json:"unit"`                  // "bytes" | "bits"
	AdapterName      string   `json:"adapterName"`           // 空字符串表示自动聚合活跃物理网卡
	OffsetX          int      `json:"offsetX"`               // 任务栏停靠时的水平微调偏移 (DIP)
	FloatX           int      `json:"floatX"`                // 桌面自由悬浮模式 X 坐标
	FloatY           int      `json:"floatY"`                // 桌面自由悬浮模式 Y 坐标
	Locked           bool     `json:"locked"`                // 锁定位置禁止拖拽
	ClickThrough     bool     `json:"clickThrough"`          // 鼠标穿透
	HideOnFullscreen bool     `json:"hideOnFullscreen"`      // 全屏应用/游戏时自动隐藏
	AutoStart        bool     `json:"autoStart"`             // MoteHalo 启动时自动开启任务栏监控条
}

// BoolPtr 返回 bool 指针，便于构造可向后兼容序列化的配置项。
func BoolPtr(v bool) *bool { return &v }

// EffectiveShowNet 返回是否启用实时网速模块。
func (c TaskbarMonitorConfig) EffectiveShowNet() bool {
	if c.ShowNet != nil {
		return *c.ShowNet
	}
	return true
}

// EffectiveShowCpuRam 返回是否启用无进度条极简 CPU/内存模块。
func (c TaskbarMonitorConfig) EffectiveShowCpuRam() bool {
	if c.ShowCpuRam != nil {
		return *c.ShowCpuRam
	}
	return c.Style == "" || c.Style == "trio"
}

// EffectiveShowAiQuota 返回是否启用 AI 额度微仪表模块。
func (c TaskbarMonitorConfig) EffectiveShowAiQuota() bool {
	if c.ShowAiQuota != nil {
		return *c.ShowAiQuota
	}
	return c.Style == "" || c.Style == "trio"
}

// EffectiveSurface 返回最终任务栏材质（"seamless" | "glass"）。
func (c TaskbarMonitorConfig) EffectiveSurface() string {
	switch c.Surface {
	case "seamless", "glass":
		return c.Surface
	}
	if c.Style == "capsule" {
		return "glass"
	}
	return "seamless"
}

// DefaultTaskbarMonitorConfig 返回默认开箱即用的三联原生融合配置（网速 + CPU/RAM + AI 额度）。
func DefaultTaskbarMonitorConfig() TaskbarMonitorConfig {
	return TaskbarMonitorConfig{
		Enabled:          false,
		Style:            "trio",
		Surface:          "seamless",
		ShowNet:          BoolPtr(true),
		ShowCpuRam:       BoolPtr(true),
		ShowAiQuota:      BoolPtr(true),
		AiPlatforms:      []string{},
		AiQuotaMode:      "compact",
		Dock:             "left",
		Theme:            "auto",
		Unit:             "bytes",
		AdapterName:      "",
		OffsetX:          10,
		FloatX:           0,
		FloatY:           0,
		Locked:           false,
		ClickThrough:     false,
		HideOnFullscreen: true,
		AutoStart:        true,
	}
}

func isValidTaskbarAIPlatformSlug(p string) bool {
	if len(p) == 0 || len(p) > 32 {
		return false
	}
	for i := 0; i < len(p); i++ {
		c := p[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// NormalizeTaskbarMonitorConfig 规范化配置并平滑向后迁移旧 style 配置。
func NormalizeTaskbarMonitorConfig(in TaskbarMonitorConfig) TaskbarMonitorConfig {
	switch in.Style {
	case "trio", "capsule", "minimal":
	default:
		in.Style = "trio"
	}

	// 平滑迁移缺失的新字段
	showNet := in.EffectiveShowNet()
	showCpu := in.EffectiveShowCpuRam()
	showAI := in.EffectiveShowAiQuota()
	if !showNet && !showCpu && !showAI {
		showNet = true
	}
	in.ShowNet = BoolPtr(showNet)
	in.ShowCpuRam = BoolPtr(showCpu)
	in.ShowAiQuota = BoolPtr(showAI)

	in.Surface = in.EffectiveSurface()
	switch in.AiQuotaMode {
	case "compact", "ring":
	default:
		in.AiQuotaMode = "compact"
	}

	// 过滤非法或重复平台，最多固定 2 个避免撑爆任务栏
	if len(in.AiPlatforms) > 0 {
		seen := make(map[string]bool, 2)
		clean := make([]string, 0, 2)
		for _, raw := range in.AiPlatforms {
			p := strings.ToLower(strings.TrimSpace(raw))
			if !isValidTaskbarAIPlatformSlug(p) || seen[p] {
				continue
			}
			seen[p] = true
			clean = append(clean, p)
			if len(clean) >= 2 {
				break
			}
		}
		in.AiPlatforms = clean
	} else {
		in.AiPlatforms = []string{}
	}

	// 保持旧 style 字段语义一致，便于右键或外部兼容读取
	switch {
	case showCpu || showAI:
		in.Style = "trio"
	case in.Surface == "glass":
		in.Style = "capsule"
	default:
		in.Style = "minimal"
	}

	switch in.Dock {
	case "left", "tray-left", "floating":
	default:
		in.Dock = "left"
	}
	switch in.Theme {
	case "auto", "light", "dark":
	default:
		in.Theme = "auto"
	}
	switch in.Unit {
	case "bytes", "bits":
	default:
		in.Unit = "bytes"
	}
	if in.OffsetX < 0 {
		in.OffsetX = 0
	}
	if in.OffsetX > 1600 {
		in.OffsetX = 1600
	}
	return in
}

// TaskbarMonitorState 描述原生任务栏叠加层的实时运行态。
type TaskbarMonitorState struct {
	Config             TaskbarMonitorConfig `json:"config"`
	Visible            bool                 `json:"visible"`
	Supported          bool                 `json:"supported"`
	SystemLightTheme   bool                 `json:"systemLightTheme"`
	HiddenByFullscreen bool                 `json:"hiddenByFullscreen"`
	OwnerBound         bool                 `json:"ownerBound"`
}

// SystemMetricsSample 描述单秒实时网速与 CPU/内存采样点。
type SystemMetricsSample struct {
	UploadBps      float64 `json:"uploadBps"`
	DownloadBps    float64 `json:"downloadBps"`
	CPUPercent     float64 `json:"cpuPercent"`
	MemPercent     float64 `json:"memPercent"`
	MemUsedMB      uint64  `json:"memUsedMb"`
	MemTotalMB     uint64  `json:"memTotalMb"`
	CommitUsedMB   uint64  `json:"commitUsedMb,omitempty"`
	CommitTotalMB  uint64  `json:"commitTotalMb,omitempty"`
	SessionRxBytes uint64  `json:"sessionRxBytes,omitempty"`
	SessionTxBytes uint64  `json:"sessionTxBytes,omitempty"`
	UptimeSec      uint64  `json:"uptimeSec,omitempty"`
	AdapterName    string  `json:"adapterName"`
	TimestampMs    int64   `json:"timestampMs"`
}

// GlyphLayerSpec 描述任务栏微矢量图标的单层 SVG 路径与不透明度（由各 AI 平台插件自声明，彻底解耦 desktophost）。
type GlyphLayerSpec struct {
	Path    string  `json:"path"`
	Opacity float64 `json:"opacity"`
}

// TaskbarAIPlatformQuota 描述单个 AI 平台在任务栏微仪表上渲染所需的精炼配额摘要（纯数据契约）。
type TaskbarAIPlatformQuota struct {
	Platform        string           `json:"platform"`
	ShortName       string           `json:"shortName"`
	MicroCode       string           `json:"microCode,omitempty"`
	BrandColorLight string           `json:"brandColorLight,omitempty"`
	BrandColorDark  string           `json:"brandColorDark,omitempty"`
	GlyphKind       string           `json:"glyphKind,omitempty"`
	GlyphLayers     []GlyphLayerSpec `json:"glyphLayers,omitempty"`
	GlyphScale      float64          `json:"glyphScale,omitempty"`
	AccountID       string `json:"accountId"`
	AccountLabel    string `json:"accountLabel"`   // 已按隐私模式脱敏的短名
	PlanBadge       string `json:"planBadge"`      // "PRO" | "PLUS" | "API" ...
	PrimaryLabel    string `json:"primaryLabel"`   // 上行短标签："5h" | "余" | "额" | "API"
	PrimaryPct      int    `json:"primaryPct"`     // 0..100，-1 表示无百分比
	PrimaryText     string `json:"primaryText"`    // 上行短值："100%" | "50%" | "无限" | "1.2k" | "Key" | "--"
	SecondaryLabel  string `json:"secondaryLabel"` // 下行短标签："7d" | "24h" | "置" | "WB"
	SecondaryPct    int    `json:"secondaryPct"`   // 0..100，-1 表示非百分比
	SecondaryText   string `json:"secondaryText"`  // 下行短值："71%" | "87%" | "50" | "4h后" | "PRO"
	Unlimited       bool   `json:"unlimited"`
	AccountCount    int    `json:"accountCount"`
	HasAlert        bool   `json:"hasAlert"` // 剩余额度过低 (<20%)
}

// TaskbarAIPlatformCatalogEntry 描述已注册 AI 平台的元数据，供任务栏设置页动态渲染固定选项与矢量图标（零平台硬编码）。
type TaskbarAIPlatformCatalogEntry struct {
	Platform        string           `json:"platform"`
	DisplayName     string           `json:"displayName"`
	ShortName       string           `json:"shortName"`
	MicroCode       string           `json:"microCode,omitempty"`
	BrandColorLight string           `json:"brandColorLight,omitempty"`
	BrandColorDark  string           `json:"brandColorDark,omitempty"`
	GlyphKind       string           `json:"glyphKind,omitempty"`
	GlyphLayers     []GlyphLayerSpec `json:"glyphLayers,omitempty"`
	GlyphScale      float64          `json:"glyphScale,omitempty"`
}

// TaskbarAIQuotaSnapshot 描述全平台实时 AI 额度汇总快照。
type TaskbarAIQuotaSnapshot struct {
	Catalog   []TaskbarAIPlatformCatalogEntry `json:"catalog,omitempty"`
	Platforms []TaskbarAIPlatformQuota        `json:"platforms"`
	UpdatedAt int64                           `json:"updatedAt"`
}

// TaskbarAnchorRect 描述任务栏叠加层或交互分区在屏幕物理像素中的锚点位置，供弹出切号浮层定位。
type TaskbarAnchorRect struct {
	Left   int `json:"left"`
	Top    int `json:"top"`
	Right  int `json:"right"`
	Bottom int `json:"bottom"`
	DPI    int `json:"dpi"`
}

// TaskbarPopoverTarget 描述点击任务栏监控条任意分区后要打开的浮窗目标。
type TaskbarPopoverTarget struct {
	Kind     string `json:"kind"`               // "ai" | "net" | "perf"
	Platform string `json:"platform,omitempty"` // 仅 kind=="ai" 时有效
}

// NormalizeTaskbarPopoverTarget 规范化任务栏浮窗目标类型与平台标识。
func NormalizeTaskbarPopoverTarget(in TaskbarPopoverTarget) TaskbarPopoverTarget {
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	switch kind {
	case "net", "perf", "ai":
	default:
		kind = "ai"
	}
	platform := ""
	if kind == "ai" {
		platform = strings.ToLower(strings.TrimSpace(in.Platform))
	}
	return TaskbarPopoverTarget{Kind: kind, Platform: platform}
}

// ViewName 返回任务栏浮窗目标对应的前端 extraView 标识。
func (t TaskbarPopoverTarget) ViewName() string {
	switch NormalizeTaskbarPopoverTarget(t).Kind {
	case "net":
		return "taskbar-net-popover"
	case "perf":
		return "taskbar-perf-popover"
	default:
		return "taskbar-popover"
	}
}

// TaskbarMonitorHost 由 desktophost 实现，使 systools 后端无需反向依赖 Win32/mygo。
type TaskbarMonitorHost interface {
	State() TaskbarMonitorState
	ApplyConfig(cfg TaskbarMonitorConfig) (TaskbarMonitorState, error)
	NotifyNativeReady()
	PushSample(sample SystemMetricsSample)
	PushAIQuota(snap TaskbarAIQuotaSnapshot)
	SelectPlatform(platform string)
	SetPlatformSelectedCallback(fn func(platform string))
	SetConfigChangedCallback(fn func(TaskbarMonitorConfig))
	SetOpenSettingsCallback(fn func())
	SetQuotaMenuProvider(fn func() TrayContribution)
	SetTrayActionHandler(fn func(actionID string))
	SetOpenPopoverCallback(fn func(anchor TaskbarAnchorRect, target TaskbarPopoverTarget))
	Close()
}

// TaskbarPopoverHost 由 desktophost 实现，负责在任务栏正上方弹出无边框 Fluent 浮层（AI 切号 / 网络雷达 / 性能快控）。
type TaskbarPopoverHost interface {
	TogglePopover(baseURL string, anchor TaskbarAnchorRect, target TaskbarPopoverTarget) error
	HidePopover()
	ClosePopover()
}

// FileUnlockerWindowHost 由 desktophost 实现，用于从资源管理器右键毫秒级唤起独立精巧文件解锁窗。
type FileUnlockerWindowHost interface {
	OpenUnlocker(baseURL string, targetPath string) error
	CloseUnlocker()
}

// WakeAction 描述单实例本地 IPC 唤醒请求可携带的定向动作（如右键文件解除占用）。
type WakeAction struct {
	Action     string `json:"action,omitempty"`
	TargetPath string `json:"targetPath,omitempty"`
	SubTool    string `json:"subTool,omitempty"`
}
