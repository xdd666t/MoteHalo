//go:build windows

package unlocker

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/platform"
)

var (
	ulShell32            = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteExW  = ulShell32.NewProc("ShellExecuteExW")
	procMoveFileExW      = ulKernel32.NewProc("MoveFileExW")
)

const (
	seeMaskNoCloseProcess     = 0x00000040
	swHide                    = 0
	movefileDelayUntilReboot  = 0x00000004
	duplicateCloseSource      = 0x00000001
)

type shellExecuteInfoW struct {
	CbSize       uint32
	FMask        uint32
	Hwnd         uintptr
	LpVerb       *uint16
	LpFile       *uint16
	LpParameters *uint16
	LpDirectory  *uint16
	NShow        int32
	HInstApp     uintptr
	LpIDList     uintptr
	LpClass      *uint16
	HkeyClass    uintptr
	DwHotKey     uint32
	HIcon        uintptr
	HProcess     windows.Handle
}

type elevatedJobPayload struct {
	Request    UnlockerActionRequest `json:"request"`
	ResultPath string                `json:"resultPath"`
}

// ExecuteUnlockerAction 在当前权限下最大限度执行解除占用、结束进程、强制删除或重命名。
func ExecuteUnlockerAction(ctx context.Context, req UnlockerActionRequest) (UnlockerActionResult, error) {
	elevated := IsCurrentProcessElevated()
	if elevated {
		tryEnableDebugPrivilege()
	}

	target := filepath.Clean(strings.TrimSpace(req.TargetPath))
	if target == "" || target == "." {
		return UnlockerActionResult{}, fmt.Errorf("%s", i18n.T("systools.unlocker.emptyTarget"))
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return UnlockerActionResult{}, err
	}

	res := UnlockerActionResult{
		UsedElevation: elevated,
	}

	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "unlock":
		return executeUnlockOnly(ctx, absTarget, req.PIDs, req.TerminateIfLocked, elevated)
	case "terminate":
		return executeTerminatePIDs(ctx, req.PIDs, elevated)
	case "rename":
		return executeRenameTarget(ctx, absTarget, req.NewName, elevated)
	case "delete":
		return executeDeleteTarget(ctx, absTarget, req.DeleteMode, req.TerminateIfLocked, elevated)
	default:
		return res, fmt.Errorf("%s", i18n.T("systools.unlocker.unsupportedAction", req.Action))
	}
}

func executeUnlockOnly(ctx context.Context, target string, pidFilter []int, terminateIfLocked bool, elevated bool) (UnlockerActionResult, error) {
	scan, err := ScanFileLocks(ctx, target)
	if err != nil {
		return UnlockerActionResult{}, err
	}

	filterSet := make(map[int]struct{}, len(pidFilter))
	for _, pid := range pidFilter {
		if pid > 0 {
			filterSet[pid] = struct{}{}
		}
	}

	res := UnlockerActionResult{UsedElevation: elevated}
	for _, proc := range scan.Processes {
		if len(filterSet) > 0 {
			if _, ok := filterSet[proc.PID]; !ok {
				continue
			}
		}
		if proc.IsCriticalSystem {
			res.RemainingLockedPIDs = append(res.RemainingLockedPIDs, proc.PID)
			res.Warnings = append(res.Warnings, i18n.T("systools.unlocker.skippedCoreProc", proc.Name, proc.PID))
			continue
		}

		closedHere := closeRemoteHandles(proc.PID, proc.Handles)
		res.ClosedHandles += closedHere

		if closedHere == 0 && proc.RequiresAdmin {
			res.RemainingLockedPIDs = append(res.RemainingLockedPIDs, proc.PID)
			res.NeedsAdminForResidual = true
			continue
		}

		// 若仍无句柄被关闭（例如 Restart Manager 检出但属于 CWD/DLL 映射）且显式允许终止，则温和/强制结束该非关键进程
		if closedHere == 0 && terminateIfLocked && !proc.IsExplorer && !proc.IsCriticalSystem {
			if allowed, _ := CanTerminateProcess(proc.PID, proc.Name); !allowed {
				res.RemainingLockedPIDs = append(res.RemainingLockedPIDs, proc.PID)
				continue
			}
			if tErr := terminateOneProcess(proc.PID); tErr == nil {
				res.TerminatedPIDs = append(res.TerminatedPIDs, proc.PID)
			} else {
				res.RemainingLockedPIDs = append(res.RemainingLockedPIDs, proc.PID)
				if !elevated {
					res.NeedsAdminForResidual = true
				}
			}
		}
	}

	// 二次复检是否已完全释放
	recheck, rErr := ScanFileLocks(ctx, target)
	if rErr == nil && len(recheck.Processes) > 0 {
		for _, p := range recheck.Processes {
			if len(filterSet) > 0 {
				if _, ok := filterSet[p.PID]; !ok {
					continue
				}
			}
			if !containsInt(res.RemainingLockedPIDs, p.PID) {
				res.RemainingLockedPIDs = append(res.RemainingLockedPIDs, p.PID)
			}
			if p.RequiresAdmin {
				res.NeedsAdminForResidual = true
			}
		}
	}

	res.Success = len(res.RemainingLockedPIDs) == 0
	switch {
	case res.Success && res.ClosedHandles > 0:
		res.Message = i18n.T("systools.unlocker.releasedHandles", res.ClosedHandles)
	case res.Success && len(res.TerminatedPIDs) > 0:
		res.Message = i18n.T("systools.unlocker.killedProcs", len(res.TerminatedPIDs))
	case res.Success:
		res.Message = i18n.T("systools.unlocker.notLocked")
	case res.NeedsAdminForResidual:
		res.Message = i18n.T("systools.unlocker.releasedPartialElevated", res.ClosedHandles, len(res.RemainingLockedPIDs))
	default:
		res.Message = i18n.T("systools.unlocker.releasedPartialMapped", res.ClosedHandles, len(res.RemainingLockedPIDs))
	}
	return res, nil
}

func closeRemoteHandles(pid int, handles []LockedHandleInfo) int {
	if len(handles) == 0 {
		return 0
	}
	hProc, err := windows.OpenProcess(windows.PROCESS_DUP_HANDLE, false, uint32(pid))
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(hProc)

	closed := 0
	for _, h := range handles {
		// 使用 DUPLICATE_CLOSE_SOURCE 直接关闭远端进程的该句柄（不杀进程）
		if dupErr := windows.DuplicateHandle(hProc, windows.Handle(h.HandleValue), 0, nil, 0, false, duplicateCloseSource); dupErr == nil {
			closed++
		}
	}
	return closed
}

func executeTerminatePIDs(_ context.Context, pids []int, elevated bool) (UnlockerActionResult, error) {
	res := UnlockerActionResult{UsedElevation: elevated}
	for _, pid := range pids {
		procName := lookupProcessNameByPID(pid)
		if allowed, reason := CanTerminateProcess(pid, procName); !allowed {
			res.RemainingLockedPIDs = append(res.RemainingLockedPIDs, pid)
			res.Warnings = append(res.Warnings, reason)
			continue
		}
		if err := terminateOneProcess(pid); err != nil {
			res.RemainingLockedPIDs = append(res.RemainingLockedPIDs, pid)
			if !elevated {
				res.NeedsAdminForResidual = true
			}
			res.Warnings = append(res.Warnings, i18n.T("systools.unlocker.killPidErr", pid, err))
		} else {
			res.TerminatedPIDs = append(res.TerminatedPIDs, pid)
		}
	}
	res.Success = len(res.RemainingLockedPIDs) == 0 && len(res.TerminatedPIDs) > 0
	switch {
	case res.Success:
		res.Message = i18n.T("systools.unlocker.killedCount", len(res.TerminatedPIDs))
	case len(res.TerminatedPIDs) == 0 && !res.NeedsAdminForResidual && len(res.Warnings) > 0:
		res.Message = res.Warnings[0]
	case res.NeedsAdminForResidual:
		res.Message = i18n.T("systools.unlocker.partialHighPriv")
	default:
		res.Message = i18n.T("systools.unlocker.killIncomplete")
	}
	return res, nil
}

func lookupProcessNameByPID(pid int) string {
	if pid <= 0 {
		return ""
	}
	if hProc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid)); err == nil {
		defer windows.CloseHandle(hProc)
		var buf [512]uint16
		sz := uint32(len(buf))
		if windows.QueryFullProcessImageName(hProc, 0, &buf[0], &sz) == nil && sz > 0 {
			if base := filepath.Base(syscall.UTF16ToString(buf[:sz])); base != "" {
				return base
			}
		}
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if windows.Process32First(snap, &pe) != nil {
		return ""
	}
	for {
		if int(pe.ProcessID) == pid {
			return strings.TrimSpace(windows.UTF16ToString(pe.ExeFile[:]))
		}
		if windows.Process32Next(snap, &pe) != nil {
			break
		}
	}
	return ""
}

func terminateOneProcess(pid int) error {
	hProc, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(hProc)
	return windows.TerminateProcess(hProc, 1)
}

func executeDeleteTarget(ctx context.Context, target, deleteMode string, terminateIfLocked bool, elevated bool) (UnlockerActionResult, error) {
	mode := strings.ToLower(strings.TrimSpace(deleteMode))
	if mode == "" {
		mode = "trash"
	}

	if mode == "reboot" {
		ptr, err := syscall.UTF16PtrFromString(target)
		if err != nil {
			return UnlockerActionResult{}, err
		}
		ok, _, callErr := procMoveFileExW.Call(uintptr(unsafe.Pointer(ptr)), 0, movefileDelayUntilReboot)
		if ok == 0 {
			res := UnlockerActionResult{
				Success:               false,
				UsedElevation:         elevated,
				NeedsAdminForResidual: !elevated,
				Message:               i18n.T("systools.unlocker.pendingDeleteAdmin", callErr),
			}
			return res, nil
		}
		return UnlockerActionResult{
			Success:               true,
			UsedElevation:         elevated,
			ScheduledRebootDelete: true,
			Message:               i18n.T("systools.unlocker.pendingDeleteRegistered"),
		}, nil
	}

	// 1. 先温和解除占用
	unlockRes, _ := executeUnlockOnly(ctx, target, nil, terminateIfLocked, elevated)
	// 2. 清除只读/隐藏/系统属性
	clearReadOnlyAttributes(target)

	// 3. 按模式执行删除
	var delErr error
	if mode == "permanent" {
		delErr = removeAllExtended(target)
	} else {
		delErr = platform.MoveToTrash([]string{target})
	}

	if delErr == nil {
		unlockRes.Success = true
		unlockRes.Deleted = true
		if mode == "permanent" {
			unlockRes.Message = i18n.T("systools.unlocker.unlockedDeleted")
		} else {
			unlockRes.Message = i18n.T("systools.unlocker.unlockedTrashed")
		}
		return unlockRes, nil
	}

	unlockRes.Success = false
	unlockRes.Deleted = false
	if !elevated {
		unlockRes.NeedsAdminForResidual = true
	}
	unlockRes.Message = i18n.T("systools.unlocker.deleteIncomplete", delErr)
	unlockRes.Warnings = append(unlockRes.Warnings, delErr.Error())
	return unlockRes, nil
}

func executeRenameTarget(ctx context.Context, target, newName string, elevated bool) (UnlockerActionResult, error) {
	cleanName := strings.TrimSpace(newName)
	if cleanName == "" || cleanName == "." || cleanName == ".." || strings.ContainsAny(cleanName, `\/:*?"<>|`) {
		return UnlockerActionResult{}, fmt.Errorf("%s", i18n.T("systools.unlocker.invalidNewName"))
	}
	unlockRes, _ := executeUnlockOnly(ctx, target, nil, false, elevated)
	clearReadOnlyAttributes(target)
	dst := filepath.Join(filepath.Dir(target), cleanName)
	if err := os.Rename(target, dst); err != nil {
		unlockRes.Success = false
		if !elevated {
			unlockRes.NeedsAdminForResidual = true
		}
		unlockRes.Message = i18n.T("systools.unlocker.renameFailed", err)
		return unlockRes, nil
	}
	unlockRes.Success = true
	unlockRes.NewPath = dst
	unlockRes.Message = i18n.T("systools.unlocker.unlockedRenamed", cleanName)
	return unlockRes, nil
}

func clearReadOnlyAttributes(target string) {
	clearOne := func(p string) {
		ext := toWinExtendedPath(p)
		if ptr, err := syscall.UTF16PtrFromString(ext); err == nil {
			_ = syscall.SetFileAttributes(ptr, syscall.FILE_ATTRIBUTE_NORMAL)
		}
	}
	info, err := os.Stat(target)
	if err != nil {
		clearOne(target)
		return
	}
	if !info.IsDir() {
		clearOne(target)
		return
	}
	_ = filepath.WalkDir(target, func(p string, _ fs.DirEntry, _ error) error {
		clearOne(p)
		return nil
	})
}

func removeAllExtended(target string) error {
	ext := toWinExtendedPath(target)
	if err := os.RemoveAll(ext); err != nil {
		return os.RemoveAll(target)
	}
	return nil
}

func toWinExtendedPath(abs string) string {
	if strings.HasPrefix(abs, `\\?\`) {
		return abs
	}
	if strings.HasPrefix(abs, `\\`) {
		return `\\?\UNC\` + strings.TrimPrefix(abs, `\\`)
	}
	return `\\?\` + abs
}

func resolveCurrentDesktopExePath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		return real
	}
	return exe
}

// RunElevatedUnlockerAction 仅在用户显式点击按需提权时，通过原生 UAC 单次拉起自身执行受控任务。
func RunElevatedUnlockerAction(ctx context.Context, tempDir string, req UnlockerActionRequest) (UnlockerActionResult, error) {
	if IsCurrentProcessElevated() {
		return ExecuteUnlockerAction(ctx, req)
	}
	exePath := resolveCurrentDesktopExePath()
	if exePath == "" {
		return UnlockerActionResult{}, fmt.Errorf("%s", i18n.T("systools.unlocker.cannotLocateExe"))
	}

	stamp := time.Now().UnixNano()
	jobPath := filepath.Join(tempDir, fmt.Sprintf("motehalo-unlocker-job-%d.json", stamp))
	resPath := filepath.Join(tempDir, fmt.Sprintf("motehalo-unlocker-res-%d.json", stamp))
	defer func() {
		_ = os.Remove(jobPath)
		_ = os.Remove(resPath)
	}()

	rawJob, err := json.Marshal(elevatedJobPayload{Request: req, ResultPath: resPath})
	if err != nil {
		return UnlockerActionResult{}, err
	}
	if err = persistence.AtomicWriteFile(jobPath, rawJob, 0o600); err != nil {
		return UnlockerActionResult{}, err
	}

	verb, _ := syscall.UTF16PtrFromString("runas")
	filePtr, _ := syscall.UTF16PtrFromString(exePath)
	params, _ := syscall.UTF16PtrFromString(fmt.Sprintf(`--elevated-unlocker-op "%s"`, jobPath))
	sei := shellExecuteInfoW{
		CbSize:       uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		FMask:        seeMaskNoCloseProcess,
		LpVerb:       verb,
		LpFile:       filePtr,
		LpParameters: params,
		NShow:        swHide,
	}

	ok, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if ok == 0 {
		return UnlockerActionResult{
			Success:               false,
			NeedsAdminForResidual: true,
			Message:               i18n.T("systools.unlocker.uacCanceled", callErr),
		}, nil
	}
	if sei.HProcess != 0 {
		defer windows.CloseHandle(sei.HProcess)
		_, _ = windows.WaitForSingleObject(sei.HProcess, 20_000)
	}

	rawRes, readErr := os.ReadFile(resPath)
	if readErr != nil {
		return UnlockerActionResult{
			Success: false,
			Message: i18n.T("systools.unlocker.elevatedNoResult"),
		}, nil
	}
	var out UnlockerActionResult
	if err = json.Unmarshal(rawRes, &out); err != nil {
		return UnlockerActionResult{}, err
	}
	out.UsedElevation = true
	return out, nil
}

// ExecuteElevatedUnlockerJobFile 供 MoteHalo.exe --elevated-unlocker-op <jobFile> 无头单次提权模式调用。
func ExecuteElevatedUnlockerJobFile(jobPath string) error {
	raw, err := os.ReadFile(jobPath)
	if err != nil {
		return err
	}
	var job elevatedJobPayload
	if err = json.Unmarshal(raw, &job); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()

	res, execErr := ExecuteUnlockerAction(ctx, job.Request)
	if execErr != nil {
		res.Success = false
		res.Message = execErr.Error()
	}
	encoded, err := json.Marshal(res)
	if err != nil {
		return err
	}
	return persistence.AtomicWriteFile(job.ResultPath, encoded, 0o600)
}

// RevealPathInExplorer 在 Windows 资源管理器中选中并定位目标文件或程序。
func RevealPathInExplorer(ctx context.Context, targetPath string) error {
	trimmed := strings.TrimSpace(targetPath)
	if trimmed == "" {
		return fmt.Errorf("%s", i18n.T("systools.unlocker.targetEmpty"))
	}
	clean := filepath.Clean(trimmed)
	if clean == "." {
		return fmt.Errorf("%s", i18n.T("systools.unlocker.targetInvalid"))
	}
	filePtr, err := syscall.UTF16PtrFromString("explorer.exe")
	if err != nil {
		return err
	}
	paramPtr, err := syscall.UTF16PtrFromString(fmt.Sprintf(`/select,"%s"`, clean))
	if err != nil {
		return err
	}
	const swShowNormal = 1
	sei := shellExecuteInfoW{
		CbSize:       uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		LpFile:       filePtr,
		LpParameters: paramPtr,
		NShow:        swShowNormal,
	}
	ok, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if ok == 0 {
		return fmt.Errorf("%s: %w", i18n.T("systools.unlocker.openExplorerFailed"), callErr)
	}
	return nil
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
