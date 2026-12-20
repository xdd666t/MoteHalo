//go:build windows

package unlocker

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"motehalo/backend/internal/core/i18n"
)

var (
	ulNtdll                       = syscall.NewLazyDLL("ntdll.dll")
	ulRstrtmgr                    = syscall.NewLazyDLL("rstrtmgr.dll")
	ulKernel32                    = syscall.NewLazyDLL("kernel32.dll")
	ulPsapi                       = syscall.NewLazyDLL("psapi.dll")
	procNtQuerySystemInformation  = ulNtdll.NewProc("NtQuerySystemInformation")
	procNtQueryInformationFile    = ulNtdll.NewProc("NtQueryInformationFile")
	procRmStartSession            = ulRstrtmgr.NewProc("RmStartSession")
	procRmRegisterResources       = ulRstrtmgr.NewProc("RmRegisterResources")
	procRmGetList                 = ulRstrtmgr.NewProc("RmGetList")
	procRmEndSession              = ulRstrtmgr.NewProc("RmEndSession")
	procGetFinalPathNameByHandleW = ulKernel32.NewProc("GetFinalPathNameByHandleW")
	procGetFileType               = ulKernel32.NewProc("GetFileType")
	procGetProcessMemoryInfo      = ulPsapi.NewProc("GetProcessMemoryInfo")
)

const (
	systemExtendedHandleInformation = 64
	statusInfoLengthMismatch        = 0xC0000004
	fileTypeDisk                    = 1
	rmSessionKeyLen                 = 33 // CCH_RM_SESSION_KEY + 1
	maxRmDirSampleFiles             = 240
)

type systemHandleTableEntryEx struct {
	Object                uintptr
	UniqueProcessID       uintptr
	HandleValue           uintptr
	GrantedAccess         uint32
	CreatorBackTraceIndex uint16
	ObjectTypeIndex       uint16
	HandleAttributes      uint32
	Reserved              uint32
}

type rmUniqueProcess struct {
	DwProcessID      uint32
	ProcessStartTime windows.Filetime
}

type rmProcessInfo struct {
	Process          rmUniqueProcess
	StrAppName       [256]uint16
	StrServiceShort  [64]uint16
	ApplicationType  uint32
	AppStatus        uint32
	TSSessionID      uint32
	BRestartable     int32
}

type processMemoryCounters struct {
	Cb                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

// IsCurrentProcessElevated 检测当前 MoteHalo 进程是否处于管理员提权态（只读检测，绝不触发 UAC）。
func IsCurrentProcessElevated() bool {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		return false
	}
	defer token.Close()
	return token.IsElevated()
}

func tryEnableDebugPrivilege() {
	if !IsCurrentProcessElevated() {
		return
	}
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &token); err != nil {
		return
	}
	defer token.Close()

	var luid windows.LUID
	name, err := syscall.UTF16PtrFromString("SeDebugPrivilege")
	if err != nil {
		return
	}
	if err := windows.LookupPrivilegeValue(nil, name, &luid); err != nil {
		return
	}
	tp := windows.Tokenprivileges{
		PrivilegeCount: 1,
		Privileges: [1]windows.LUIDAndAttributes{
			{Luid: luid, Attributes: windows.SE_PRIVILEGE_ENABLED},
		},
	}
	_ = windows.AdjustTokenPrivileges(token, false, &tp, 0, nil, nil)
}

// ScanFileLocks 使用 Restart Manager + Native NT Handle 双引擎扫描占用目标文件/文件夹的进程。
func ScanFileLocks(ctx context.Context, rawTarget string) (UnlockerScanResult, error) {
	started := time.Now()
	clean := filepath.Clean(strings.TrimSpace(rawTarget))
	if clean == "" || clean == "." {
		return UnlockerScanResult{}, fmt.Errorf("%s", i18n.T("systools.unlocker.selectTargetFirst"))
	}
	absPath, err := filepath.Abs(clean)
	if err != nil {
		return UnlockerScanResult{}, fmt.Errorf("%s: %w", i18n.T("systools.unlocker.resolveTargetFailed"), err)
	}

	elevated := IsCurrentProcessElevated()
	if elevated {
		tryEnableDebugPrivilege()
	}

	res := UnlockerScanResult{
		TargetPath: absPath,
		IsElevated: elevated,
		Processes:  []LockingProcessInfo{},
	}

	info, statErr := os.Stat(absPath)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			res.Exists = false
			res.ScanDurationMs = time.Since(started).Milliseconds()
			res.Notice = i18n.T("systools.unlocker.targetMissing")
			return res, nil
		}
		res.Exists = true
		if !elevated {
			res.HasProtectedLocks = true
		}
		res.Notice = i18n.T("systools.unlocker.readAttrRestricted", statErr)
	} else {
		res.Exists = true
		res.IsDir = info.IsDir()
		res.SizeBytes = info.Size()
		if attrs, aErr := syscall.GetFileAttributes(mustUTF16Ptr(absPath)); aErr == nil {
			res.IsReadOnly = (attrs & syscall.FILE_ATTRIBUTE_READONLY) != 0
		}
	}

	canonicalTarget := canonicalizeDiskPath(absPath)

	// 引擎 1（Restart Manager）与引擎 2（多核 NT 扩展句柄表）并行扫描后合并
	procMap := runDualEngineScan(ctx, absPath, canonicalTarget, res.IsDir, elevated)

	// 补全进程路径、内存、关键进程标记与权限状态
	list := make([]LockingProcessInfo, 0, len(procMap))
	for _, p := range procMap {
		hydrateProcessMeta(p, elevated)
		p.HandleCount = len(p.Handles)
		if p.RequiresAdmin {
			res.HasProtectedLocks = true
		}
		list = append(list, *p)
	}

	sort.Slice(list, func(i, j int) bool {
		if list[i].CanUnlockWithoutAdmin != list[j].CanUnlockWithoutAdmin {
			return list[i].CanUnlockWithoutAdmin
		}
		if list[i].HandleCount != list[j].HandleCount {
			return list[i].HandleCount > list[j].HandleCount
		}
		return list[i].PID < list[j].PID
	})

	res.Processes = list
	res.ScanDurationMs = time.Since(started).Milliseconds()
	return res, nil
}

func getOrCreateLockProc(m map[int]*LockingProcessInfo, pid int) *LockingProcessInfo {
	if existing, ok := m[pid]; ok {
		return existing
	}
	p := &LockingProcessInfo{
		PID:     pid,
		AppType: "application",
		Handles: []LockedHandleInfo{},
		Source:  "nt",
	}
	m[pid] = p
	return p
}

func scanWithRestartManager(targetPath string, isDir bool) []LockingProcessInfo {
	targets := []string{targetPath}
	if isDir {
		targets = collectSampleFilesInDir(targetPath, maxRmDirSampleFiles)
		if len(targets) == 0 {
			return nil
		}
	}

	var session uint32
	var sessionKey [rmSessionKeyLen]uint16
	r, _, _ := procRmStartSession.Call(
		uintptr(unsafe.Pointer(&session)),
		0,
		uintptr(unsafe.Pointer(&sessionKey[0])),
	)
	if r != 0 {
		return nil
	}
	defer procRmEndSession.Call(uintptr(session))

	ptrs := make([]*uint16, 0, len(targets))
	for _, p := range targets {
		if ptr, err := syscall.UTF16PtrFromString(p); err == nil {
			ptrs = append(ptrs, ptr)
		}
	}
	if len(ptrs) == 0 {
		return nil
	}

	r, _, _ = procRmRegisterResources.Call(
		uintptr(session),
		uintptr(len(ptrs)),
		uintptr(unsafe.Pointer(&ptrs[0])),
		0, 0, 0, 0,
	)
	if r != 0 {
		return nil
	}

	var needed, count, reason uint32
	r, _, _ = procRmGetList.Call(
		uintptr(session),
		uintptr(unsafe.Pointer(&needed)),
		uintptr(unsafe.Pointer(&count)),
		0,
		uintptr(unsafe.Pointer(&reason)),
	)
	const errMoreData = 234
	if r != errMoreData || needed == 0 {
		return nil
	}

	buf := make([]rmProcessInfo, needed+8)
	count = uint32(len(buf))
	r, _, _ = procRmGetList.Call(
		uintptr(session),
		uintptr(unsafe.Pointer(&needed)),
		uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&reason)),
	)
	if r != 0 || count == 0 {
		return nil
	}

	out := make([]LockingProcessInfo, 0, count)
	for i := uint32(0); i < count; i++ {
		item := buf[i]
		appName := strings.TrimSpace(syscall.UTF16ToString(item.StrAppName[:]))
		appType := "application"
		switch item.ApplicationType {
		case 3:
			appType = "service"
		case 4:
			appType = "explorer"
		case 5:
			appType = "console"
		case 1000:
			appType = "system"
		}
		out = append(out, LockingProcessInfo{
			PID:         int(item.Process.DwProcessID),
			DisplayName: appName,
			Name:        appName,
			AppType:     appType,
			Source:      "rm",
		})
	}
	return out
}

func collectSampleFilesInDir(root string, limit int) []string {
	files := make([]string, 0, min(64, limit))
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		files = append(files, p)
		if len(files) >= limit {
			return fs.SkipAll
		}
		return nil
	})
	return files
}

func scanWithNTHandles(ctx context.Context, target string, isDir bool, elevated bool, procMap map[int]*LockingProcessInfo, allowedPIDs map[int]struct{}) {
	// 通过当前进程内真实打开的文件探测当前 Windows 内核的 File ObjectTypeIndex
	exePath, _ := os.Executable()
	probeFile, err := os.Open(exePath)
	if err != nil {
		return
	}
	probeHandle := uintptr(probeFile.Fd())
	defer probeFile.Close()

	entries, err := queryExtendedSystemHandles()
	if err != nil || len(entries) == 0 {
		return
	}

	selfPID := uintptr(os.Getpid())
	var fileTypeIdx uint16
	foundType := false
	for i := range entries {
		if entries[i].UniqueProcessID == selfPID && entries[i].HandleValue == probeHandle {
			fileTypeIdx = entries[i].ObjectTypeIndex
			foundType = true
			break
		}
	}
	if !foundType {
		return
	}

	byPID := make(map[int][]systemHandleTableEntryEx)
	for i := range entries {
		e := entries[i]
		if e.ObjectTypeIndex != fileTypeIdx {
			continue
		}
		pid := int(e.UniqueProcessID)
		if pid <= 4 || pid == os.Getpid() {
			continue
		}
		if len(allowedPIDs) > 0 {
			if _, ok := allowedPIDs[pid]; !ok {
				continue
			}
		}
		byPID[pid] = append(byPID[pid], e)
	}

	scanNTHandlesParallel(ctx, byPID, target, isDir, elevated, procMap)
}

func queryExtendedSystemHandles() ([]systemHandleTableEntryEx, error) {
	size := uint32(2 * 1024 * 1024)
	const maxSize = 64 * 1024 * 1024
	for size <= maxSize {
		buf := make([]byte, size)
		var retLen uint32
		st, _, _ := procNtQuerySystemInformation.Call(
			systemExtendedHandleInformation,
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(size),
			uintptr(unsafe.Pointer(&retLen)),
		)
		if uint32(st) == statusInfoLengthMismatch {
			if retLen > size {
				size = retLen + 512*1024
			} else {
				size *= 2
			}
			continue
		}
		if st != 0 {
			return nil, fmt.Errorf("NtQuerySystemInformation failed: 0x%x", st)
		}
		if len(buf) < 16 {
			return nil, nil
		}
		count := *(*uintptr)(unsafe.Pointer(&buf[0]))
		headerSize := int(unsafe.Sizeof(uintptr(0)) * 2) // NumberOfHandles + Reserved
		entrySize := int(unsafe.Sizeof(systemHandleTableEntryEx{}))
		maxCount := (len(buf) - headerSize) / entrySize
		if int(count) > maxCount {
			count = uintptr(maxCount)
		}
		if count == 0 {
			return nil, nil
		}
		raw := unsafe.Slice((*systemHandleTableEntryEx)(unsafe.Add(unsafe.Pointer(&buf[0]), headerSize)), int(count))
		out := make([]systemHandleTableEntryEx, len(raw))
		copy(out, raw)
		return out, nil
	}
	return nil, fmt.Errorf("%s", i18n.T("systools.unlocker.handleTableLimit"))
}

func getFinalPathByHandle(h windows.Handle) string {
	var buf [512]uint16
	return getFinalPathByHandleBuf(h, buf[:])
}

func getFinalPathByHandleBuf(h windows.Handle, buf []uint16) string {
	n, _, _ := procGetFinalPathNameByHandleW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0)
	if n == 0 {
		return ""
	}
	if int(n) >= len(buf) {
		buf = make([]uint16, n+2)
		n, _, _ = procGetFinalPathNameByHandleW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0)
		if n == 0 || int(n) >= len(buf) {
			return ""
		}
	}
	return stripWinExtendedPrefix(syscall.UTF16ToString(buf[:n]))
}

func canonicalizeDiskPath(p string) string {
	h, err := windows.CreateFile(
		mustUTF16Ptr(p),
		0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if err == nil {
		defer windows.CloseHandle(h)
		if resolved := getFinalPathByHandle(h); resolved != "" {
			return filepath.Clean(resolved)
		}
	}
	return filepath.Clean(p)
}

func stripWinExtendedPrefix(p string) string {
	if strings.HasPrefix(p, `\\?\UNC\`) {
		return `\\` + p[len(`\\?\UNC\`):]
	}
	if strings.HasPrefix(p, `\\?\`) {
		return p[len(`\\?\`):]
	}
	return p
}

func matchesLockTarget(handlePath, target string, isDir bool) bool {
	hp := strings.TrimRight(filepath.Clean(handlePath), `\`)
	tp := strings.TrimRight(filepath.Clean(target), `\`)
	if strings.EqualFold(hp, tp) {
		return true
	}
	if isDir {
		prefix := tp + `\`
		return len(hp) > len(prefix) && strings.EqualFold(hp[:len(prefix)], prefix)
	}
	return false
}

func hydrateProcessMeta(p *LockingProcessInfo, elevated bool) {
	hProc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(p.PID))
	if err == nil {
		defer windows.CloseHandle(hProc)
		var buf [512]uint16
		sz := uint32(len(buf))
		if windows.QueryFullProcessImageName(hProc, 0, &buf[0], &sz) == nil && sz > 0 {
			p.ExePath = syscall.UTF16ToString(buf[:sz])
			base := filepath.Base(p.ExePath)
			if base != "" {
				p.Name = base
			}
		}
		var pmc processMemoryCounters
		pmc.Cb = uint32(unsafe.Sizeof(pmc))
		if ok, _, _ := procGetProcessMemoryInfo.Call(uintptr(hProc), uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.Cb)); ok != 0 {
			p.MemoryKB = int64(pmc.WorkingSetSize / 1024)
		}
	}
	if p.Name == "" {
		if p.DisplayName != "" {
			p.Name = p.DisplayName
		} else {
			p.Name = fmt.Sprintf("PID %d", p.PID)
		}
	}
	if IsCriticalSystemProcess(p.PID, p.Name) {
		p.IsCriticalSystem = true
	}
	if IsExplorerProcessName(p.Name) {
		p.IsExplorer = true
		p.AppType = "explorer"
	}

	// 检测当前权限是否可直接操作该进程（无需管理员）
	hTest, tErr := windows.OpenProcess(windows.PROCESS_DUP_HANDLE, false, uint32(p.PID))
	if tErr == nil {
		_ = windows.CloseHandle(hTest)
		p.CanUnlockWithoutAdmin = !p.IsCriticalSystem
		p.RequiresAdmin = false
	} else {
		p.CanUnlockWithoutAdmin = false
		p.RequiresAdmin = !elevated
	}
}

func mustUTF16Ptr(s string) *uint16 {
	ptr, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		empty, _ := syscall.UTF16PtrFromString("")
		return empty
	}
	return ptr
}
