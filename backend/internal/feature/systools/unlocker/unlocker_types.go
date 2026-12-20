package unlocker

import (
	"fmt"
	"os"
	"strings"

	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/systools/locales"
)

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

var criticalSystemProcessNames = map[string]struct{}{
	"system":              {},
	"system idle process": {},
	"registry":            {},
	"smss.exe":            {},
	"csrss.exe":           {},
	"wininit.exe":         {},
	"services.exe":        {},
	"lsass.exe":           {},
	"winlogon.exe":        {},
	"svchost.exe":         {},
	"dwm.exe":             {},
	"sihost.exe":          {},
	"fontdrvhost.exe":     {},
	"memory compression":  {},
}

// IsCriticalSystemProcess 判断进程是否属于系统核心/桌面合成基础设施或 MoteHalo 自身，严禁解除句柄或终止。
func IsCriticalSystemProcess(pid int, name string) bool {
	if pid <= 4 || pid == os.Getpid() {
		return true
	}
	low := strings.ToLower(strings.TrimSpace(name))
	if _, crit := criticalSystemProcessNames[low]; crit {
		return true
	}
	return strings.HasPrefix(low, "motehalo") && strings.HasSuffix(low, ".exe")
}

// IsExplorerProcessName 判断进程名是否为 Windows 资源管理器/桌面外壳 explorer.exe。
func IsExplorerProcessName(name string) bool {
	return strings.EqualFold(strings.TrimSpace(name), "explorer.exe")
}

// CanTerminateProcess 校验目标进程是否允许被文件解除占用模块强制终止。
// 系统核心进程、MoteHalo 自身以及 explorer.exe（桌面与任务栏外壳）一律禁止终止；explorer.exe 仅允许温和释放句柄。
func CanTerminateProcess(pid int, name string) (bool, string) {
	label := strings.TrimSpace(name)
	if label == "" {
		label = fmt.Sprintf("PID %d", pid)
	}
	if IsCriticalSystemProcess(pid, name) {
		return false, i18n.T("systools.unlocker.forbidKillCore", label, pid)
	}
	if IsExplorerProcessName(name) {
		return false, i18n.T("systools.unlocker.forbidKillExplorer", pid)
	}
	return true, ""
}
