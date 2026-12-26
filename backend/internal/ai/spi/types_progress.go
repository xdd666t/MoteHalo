package spi

// ProgressTrack 描述双轨/分平台长耗时任务的单个轨道进度。
type ProgressTrack struct {
	Key          string `json:"key,omitempty"`
	Platform     string `json:"platform,omitempty"`
	Done         int    `json:"done"`
	Completed    int    `json:"completed"`
	Total        int    `json:"total"`
	Succeeded    int    `json:"succeeded"`
	Failed       int    `json:"failed"`
	CurrentKey   string `json:"currentKey,omitempty"`
	CurrentLabel string `json:"currentLabel,omitempty"`
	Label        string `json:"label,omitempty"`
	Status       string `json:"status"`
}

// SwitchProgressStep 描述切号弹窗时间线中的单个阶段状态。
type SwitchProgressStep struct {
	Key       string `json:"key"`                 // prepare | stop_client | write_creds | cooldown | launch_client | verify
	Title     string `json:"title"`               // 阶段标题
	Detail    string `json:"detail,omitempty"`    // 实时细粒度描述（如剩余子进程数、冷却倒计时）
	Status    string `json:"status"`              // pending | running | done | skipped | warning | failed
	ElapsedMs int64  `json:"elapsedMs,omitempty"` // 本阶段耗时（毫秒）
}

// ProgressFailureItem 描述批量任务中的单条脱敏失败摘要（最多保留前若干条）。
type ProgressFailureItem struct {
	Label  string `json:"label"`
	Reason string `json:"reason"`
}

// ProgressEvent 描述长耗时批量刷新、安全切号、导入与批量签到进度。
type ProgressEvent struct {
	TaskID       string                `json:"taskId"`
	Kind         string                `json:"kind"` // refresh_all | batch_refresh | switch_account | import | import_refresh | batch_checkin
	Platform     string                `json:"platform,omitempty"`
	AccountID    string                `json:"accountId,omitempty"`
	Trigger      string                `json:"trigger,omitempty"` // manual | auto | tray | floating | cli
	Phase        string                `json:"phase,omitempty"`
	Detail       string                `json:"detail,omitempty"`
	CooldownMs   int64                 `json:"cooldownMs,omitempty"`
	Done         int                   `json:"done"`
	Completed    int                   `json:"completed"`
	Total        int                   `json:"total"`
	Succeeded    int                   `json:"succeeded"`
	Already      int                   `json:"already,omitempty"` // 批量签到：今日已签且未重复请求的账号数（不计入 Succeeded / Failed）
	Failed       int                   `json:"failed"`
	CurrentKey   string                `json:"currentKey,omitempty"`
	CurrentLabel string                `json:"currentLabel,omitempty"`
	ActiveTrack  string                `json:"activeTrack,omitempty"`
	Label        string                `json:"label,omitempty"`
	Message      string                `json:"message,omitempty"`
	Status       string                `json:"status"` // running | completed | failed
	Tracks       []ProgressTrack       `json:"tracks,omitempty"`
	Steps        []SwitchProgressStep  `json:"steps,omitempty"`
	Failures     []ProgressFailureItem `json:"failures,omitempty"`
}

// ExternalDriftEvent 描述后台对账检测到本机客户端凭据被外部进程改写/回弹的实时告警事件。
type ExternalDriftEvent struct {
	Platform      string `json:"platform"`
	DisplayName   string `json:"displayName"`
	FromAccountID string `json:"fromAccountId,omitempty"`
	FromLabel     string `json:"fromLabel,omitempty"`
	ToAccountID   string `json:"toAccountId"`
	ToLabel       string `json:"toLabel"`
	Rebounded     bool   `json:"rebounded"`
	SyncWarning   string `json:"syncWarning,omitempty"`
	Detail        string `json:"detail,omitempty"`
	DetectedAtMs  int64  `json:"detectedAtMs"`
}
