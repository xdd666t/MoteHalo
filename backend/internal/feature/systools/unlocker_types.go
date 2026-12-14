package systools

// LockedHandleInfo 描述单个被进程持有的文件或目录句柄。
type LockedHandleInfo struct {
	HandleValue      uint64 `json:"handleValue"`
	ObjectPath       string `json:"objectPath"`
	AccessMask       uint32 `json:"accessMask"`
	CanCloseDirectly bool   `json:"canCloseDirectly"`
}

// LockingProcessInfo 描述占用目标文件或文件夹的单个本地进程详情。
type LockingProcessInfo struct {
	PID                   int                `json:"pid"`
	Name                  string             `json:"name"`
	DisplayName           string             `json:"displayName,omitempty"`
	ExePath               string             `json:"exePath,omitempty"`
	AppType               string             `json:"appType"` // "application" | "service" | "explorer" | "system" | "console"
	MemoryKB              int64              `json:"memoryKb,omitempty"`
	Handles               []LockedHandleInfo `json:"handles"`
	HandleCount           int                `json:"handleCount"`
	CanUnlockWithoutAdmin bool               `json:"canUnlockWithoutAdmin"`
	RequiresAdmin         bool               `json:"requiresAdmin"`
	IsCriticalSystem      bool               `json:"isCriticalSystem"`
	IsExplorer            bool               `json:"isExplorer"`
	Source                string             `json:"source"` // "nt+rm" | "nt" | "rm"
}

// UnlockerScanResult 描述对单个文件或文件夹的占用扫描完整快照。
type UnlockerScanResult struct {
	TargetPath        string               `json:"targetPath"`
	Exists            bool                 `json:"exists"`
	IsDir             bool                 `json:"isDir"`
	IsReadOnly        bool                 `json:"isReadOnly"`
	SizeBytes         int64                `json:"sizeBytes"`
	IsElevated        bool                 `json:"isElevated"`
	HasProtectedLocks bool                 `json:"hasProtectedLocks"`
	ScanDurationMs    int64                `json:"scanDurationMs"`
	Processes         []LockingProcessInfo `json:"processes"`
	Notice            string               `json:"notice,omitempty"`
}

// UnlockerActionRequest 描述解除占用 / 强制删除 / 重命名请求。
type UnlockerActionRequest struct {
	TargetPath        string `json:"targetPath"`
	Action            string `json:"action"` // "unlock" | "terminate" | "delete" | "rename"
	DeleteMode        string `json:"deleteMode,omitempty"` // "trash" | "permanent" | "reboot"
	NewName           string `json:"newName,omitempty"`
	PIDs              []int  `json:"pids,omitempty"`
	TerminateIfLocked bool   `json:"terminateIfLocked,omitempty"`
}

// UnlockerActionResult 描述解除占用 / 删除 / 重命名的结构化执行反馈。
type UnlockerActionResult struct {
	Success               bool     `json:"success"`
	Message               string   `json:"message"`
	ClosedHandles         int      `json:"closedHandles"`
	TerminatedPIDs        []int    `json:"terminatedPids,omitempty"`
	RemainingLockedPIDs   []int    `json:"remainingLockedPids,omitempty"`
	NeedsAdminForResidual bool     `json:"needsAdminForResidual"`
	UsedElevation         bool     `json:"usedElevation"`
	Deleted               bool     `json:"deleted"`
	ScheduledRebootDelete bool     `json:"scheduledRebootDelete"`
	NewPath               string   `json:"newPath,omitempty"`
	Warnings              []string `json:"warnings,omitempty"`
}

//nolint:unused // invoked by unlocker_action_windows.go on Windows builds
var criticalSystemProcessNames = map[string]struct{}{
	"system":       {},
	"registry":     {},
	"smss.exe":     {},
	"csrss.exe":    {},
	"wininit.exe":  {},
	"services.exe": {},
	"lsass.exe":    {},
	"winlogon.exe": {},
	"svchost.exe":  {},
}
