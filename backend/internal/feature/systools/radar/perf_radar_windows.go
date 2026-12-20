//go:build windows

package radar

import (
	"fmt"
	"math"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process"
	"motehalo/backend/internal/feature/systools/metrics"
)

var (
	stNtdll                     = syscall.NewLazyDLL("ntdll.dll")
	radarKernel32               = syscall.NewLazyDLL("kernel32.dll")
	radarShell32                = syscall.NewLazyDLL("shell32.dll")
	procNtQuerySystemInfo       = stNtdll.NewProc("NtQuerySystemInformation")
	procK32EmptyWorkingSet      = radarKernel32.NewProc("K32EmptyWorkingSet")
	procGetLogicalDriveStringsW = radarKernel32.NewProc("GetLogicalDriveStringsW")
	procShellExecuteExW         = radarShell32.NewProc("ShellExecuteExW")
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
	HKeyClass    uintptr
	DwHotKey     uint32
	HIcon        uintptr
	HProcess     uintptr
}

const (
	sysInfoClassProcessorPerf = 8
	processSetQuota           = 0x0100
)

// systemProcessorPerformanceInfo 对应 Windows SDK winternl.h 中 SYSTEM_PROCESSOR_PERFORMANCE_INFORMATION（48 字节）。
type systemProcessorPerformanceInfo struct {
	IdleTime       int64
	KernelTime     int64
	UserTime       int64
	DpcTime        int64
	InterruptTime  int64
	InterruptCount uint32
	_pad           uint32
}

type procTimeSnap struct {
	total100ns uint64
	createTime uint64
	exePath    string
}

type PerfCollector struct {
	mu          sync.Mutex
	hasPrev     bool
	prevWall    time.Time
	prevCores   []systemProcessorPerformanceInfo
	prevProcs   map[uint32]procTimeSnap
	cachedDisks []DiskSpaceEntry
	disksAt     time.Time
}

func NewPerfCollector() *PerfCollector {
	return &PerfCollector{
		prevProcs: make(map[uint32]procTimeSnap),
	}
}

func (c *PerfCollector) Sample(sortBy string) (perCore []float64, totalProcs int, groups []ProcessGroupEntry, disks []DiskSpaceEntry) {
	c.mu.Lock()
	cold := !c.hasPrev || time.Since(c.prevWall) > 30*time.Second
	prevSnapCopy := make(map[uint32]procTimeSnap, len(c.prevProcs))
	for k, v := range c.prevProcs {
		prevSnapCopy[k] = v
	}
	c.mu.Unlock()

	if cold {
		c.primeSnapshot()
		time.Sleep(55 * time.Millisecond)
		c.mu.Lock()
		prevSnapCopy = make(map[uint32]procTimeSnap, len(c.prevProcs))
		for k, v := range c.prevProcs {
			prevSnapCopy[k] = v
		}
		c.mu.Unlock()
	}

	now := time.Now()
	coresNow := readPerCoreTimes()
	rawList, procTimesNow := readProcessSnapshot(prevSnapCopy)

	c.mu.Lock()
	wallDelta100ns := float64(now.Sub(c.prevWall).Nanoseconds()) / 100.0
	if wallDelta100ns < 1 {
		wallDelta100ns = 1
	}
	numCPU := runtime.NumCPU()
	if numCPU < 1 {
		numCPU = 1
	}

	// 1. 分核心实时 CPU%
	if len(coresNow) > 0 {
		perCore = make([]float64, len(coresNow))
		for i, cur := range coresNow {
			if i < len(c.prevCores) {
				prev := c.prevCores[i]
				dIdle := cur.IdleTime - prev.IdleTime
				dKernel := cur.KernelTime - prev.KernelTime
				dUser := cur.UserTime - prev.UserTime
				total := dKernel + dUser
				if total > 0 && total >= dIdle {
					pct := float64(total-dIdle) * 100.0 / float64(total)
					perCore[i] = math.Round(clampPct100(pct)*10) / 10
				}
			}
		}
	}

	// 2. 进程增量 CPU%
	for i := range rawList {
		pid := uint32(rawList[i].PID)
		if curSnap, ok := procTimesNow[pid]; ok {
			if prevSnap, had := c.prevProcs[pid]; had && curSnap.total100ns >= prevSnap.total100ns {
				delta := float64(curSnap.total100ns - prevSnap.total100ns)
				pct := delta * 100.0 / (wallDelta100ns * float64(numCPU))
				rawList[i].CPUPercent = math.Round(clampPct100(pct)*10) / 10
			}
			if rawList[i].ExePath == "" && curSnap.exePath != "" {
				rawList[i].ExePath = curSnap.exePath
			}
		}
	}

	c.hasPrev = true
	c.prevWall = now
	c.prevCores = coresNow
	c.prevProcs = procTimesNow

	// 3. 磁盘余量缓存 10 秒，避免高频 IO 查询
	if time.Since(c.disksAt) > 10*time.Second || len(c.cachedDisks) == 0 {
		c.cachedDisks = listFixedDisks()
		c.disksAt = now
	}
	disks = append([]DiskSpaceEntry(nil), c.cachedDisks...)
	c.mu.Unlock()

	totalProcs = len(rawList)
	groups = GroupAndSortProcesses(rawList, sortBy, 12)
	c.hydrateTopGroupExePaths(groups)
	return perCore, totalProcs, groups, disks
}

// hydrateTopGroupExePaths 仅对最终展示的 Top 12 进程组按需解析并缓存可执行路径，免除全机 300+ 进程 OpenProcess 扫描。
func (c *PerfCollector) hydrateTopGroupExePaths(groups []ProcessGroupEntry) {
	if len(groups) == 0 {
		return
	}
	var pathBuf [windows.MAX_PATH]uint16
	resolved := make(map[uint32]string, len(groups))
	for gi := range groups {
		if groups[gi].ExePath != "" || groups[gi].PrimaryPID <= 0 {
			continue
		}
		pid := uint32(groups[gi].PrimaryPID)
		if cached, ok := resolved[pid]; ok {
			groups[gi].ExePath = cached
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
		if err != nil {
			continue
		}
		n := uint32(len(pathBuf))
		if windows.QueryFullProcessImageName(h, 0, &pathBuf[0], &n) == nil && n > 0 {
			exe := windows.UTF16ToString(pathBuf[:n])
			groups[gi].ExePath = exe
			resolved[pid] = exe
		}
		_ = windows.CloseHandle(h)
	}
	if len(resolved) > 0 {
		c.mu.Lock()
		for pid, exe := range resolved {
			if snap, ok := c.prevProcs[pid]; ok {
				snap.exePath = exe
				c.prevProcs[pid] = snap
			}
		}
		c.mu.Unlock()
	}
}

func (c *PerfCollector) primeSnapshot() {
	now := time.Now()
	cores := readPerCoreTimes()
	_, procs := readProcessSnapshot(nil)
	c.mu.Lock()
	c.hasPrev = true
	c.prevWall = now
	c.prevCores = cores
	c.prevProcs = procs
	c.mu.Unlock()
}

func readPerCoreTimes() []systemProcessorPerformanceInfo {
	n := runtime.NumCPU()
	if n < 1 {
		n = 1
	}
	buf := make([]systemProcessorPerformanceInfo, n)
	bufBytes := uint32(len(buf) * int(unsafe.Sizeof(systemProcessorPerformanceInfo{})))
	var retLen uint32
	status, _, _ := procNtQuerySystemInfo.Call(
		sysInfoClassProcessorPerf,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(bufBytes),
		uintptr(unsafe.Pointer(&retLen)),
	)
	if status != 0 {
		return nil
	}
	count := int(retLen) / int(unsafe.Sizeof(systemProcessorPerformanceInfo{}))
	if count <= 0 {
		return nil
	}
	if count > len(buf) {
		count = len(buf)
	}
	return buf[:count]
}

func readProcessSnapshot(prevCache map[uint32]procTimeSnap) ([]RawProcessSample, map[uint32]procTimeSnap) {
	metrics := process.SnapshotProcessMetrics(0)
	if len(metrics) == 0 {
		return nil, map[uint32]procTimeSnap{}
	}
	samples := make([]RawProcessSample, 0, len(metrics))
	timesMap := make(map[uint32]procTimeSnap, len(metrics))
	for _, m := range metrics {
		if m.PID == 0 || m.Name == "" {
			continue
		}
		var totalCPU uint64
		if sum := m.KernelTime100ns + m.UserTime100ns; sum > 0 {
			totalCPU = uint64(sum)
		}
		var createU64 uint64
		if m.CreateTime100ns > 0 {
			createU64 = uint64(m.CreateTime100ns)
		}
		exePath := ""
		if prevCache != nil && createU64 != 0 {
			if prev, ok := prevCache[m.PID]; ok && prev.createTime == createU64 && prev.exePath != "" {
				exePath = prev.exePath
			}
		}
		memMB := math.Round(float64(m.WorkingSetBytes)/(1024*1024)*10) / 10
		timesMap[m.PID] = procTimeSnap{
			total100ns: totalCPU,
			createTime: createU64,
			exePath:    exePath,
		}
		samples = append(samples, RawProcessSample{
			PID:      int(m.PID),
			Name:     m.Name,
			MemoryMB: memMB,
			ExePath:  exePath,
		})
	}
	return samples, timesMap
}

// TrimUserWorkingSets 温和整理普通用户态非系统进程的工作集，将闲置内存回收到系统待机缓存（免 UAC 安全操作）。
func TrimUserWorkingSets() MemoryTrimResult {
	beforeAvail := metrics.ReadAvailMemoryMB()
	trimmed := trimNonProtectedWorkingSets()

	time.Sleep(120 * time.Millisecond)
	afterAvail := metrics.ReadAvailMemoryMB()
	var freed uint64
	if afterAvail > beforeAvail {
		freed = afterAvail - beforeAvail
	}
	return MemoryTrimResult{
		TrimmedCount:  trimmed,
		FreedMB:       freed,
		BeforeAvailMB: beforeAvail,
		AfterAvailMB:  afterAvail,
	}
}

func trimNonProtectedWorkingSets() int {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if windows.Process32First(snap, &pe) != nil {
		return 0
	}
	trimmed := 0
	for {
		name := strings.TrimSpace(windows.UTF16ToString(pe.ExeFile[:]))
		if !IsProtectedSystemProcess(int(pe.ProcessID), name) && tryEmptyProcessWorkingSet(pe.ProcessID) {
			trimmed++
		}
		if windows.Process32Next(snap, &pe) != nil {
			break
		}
	}
	return trimmed
}

func tryEmptyProcessWorkingSet(pid uint32) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|processSetQuota, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	ok, _, _ := procK32EmptyWorkingSet.Call(uintptr(h))
	return ok != 0
}

func listFixedDisks() []DiskSpaceEntry {
	var buf [256]uint16
	n, _, _ := procGetLogicalDriveStringsW.Call(uintptr(len(buf)-1), uintptr(unsafe.Pointer(&buf[0])))
	if n == 0 || int(n) >= len(buf) {
		return []DiskSpaceEntry{}
	}

	var drives []string
	start := 0
	for i := 0; i < int(n); i++ {
		if buf[i] == 0 {
			if i > start {
				drives = append(drives, windows.UTF16ToString(buf[start:i]))
			}
			start = i + 1
		}
	}

	out := make([]DiskSpaceEntry, 0, len(drives))
	for _, root := range drives {
		rootPtr, err := windows.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		if windows.GetDriveType(rootPtr) != windows.DRIVE_FIXED {
			continue
		}
		var freeAvail, totalBytes, totalFree uint64
		if err := windows.GetDiskFreeSpaceEx(rootPtr, &freeAvail, &totalBytes, &totalFree); err != nil || totalBytes == 0 {
			continue
		}
		var volBuf [128]uint16
		var fsBuf [64]uint16
		var serial, maxComp, flags uint32
		_ = windows.GetVolumeInformation(rootPtr, &volBuf[0], uint32(len(volBuf)), &serial, &maxComp, &flags, &fsBuf[0], uint32(len(fsBuf)))
		label := strings.TrimSpace(windows.UTF16ToString(volBuf[:]))

		usedBytes := totalBytes - freeAvail
		totalGB := math.Round(float64(totalBytes)/(1024*1024*1024)*10) / 10
		freeGB := math.Round(float64(freeAvail)/(1024*1024*1024)*10) / 10
		usedGB := math.Round(float64(usedBytes)/(1024*1024*1024)*10) / 10
		usedPct := math.Round(float64(usedBytes)*1000.0/float64(totalBytes)) / 10

		out = append(out, DiskSpaceEntry{
			Drive:       strings.TrimRight(root, `\`),
			Label:       label,
			UsedGB:      usedGB,
			FreeGB:      freeGB,
			TotalGB:     totalGB,
			UsedPercent: usedPct,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Drive < out[j].Drive
	})
	return out
}

// OpenDriveInExplorer 在 Windows 资源管理器中打开指定本地盘符目录。
func OpenDriveInExplorer(drive string) error {
	clean := strings.TrimSpace(drive)
	if len(clean) < 2 || clean[1] != ':' {
		return fmt.Errorf("%s", i18n.T("systools.invalidDrive", drive))
	}
	target := strings.ToUpper(clean[:2]) + `\`
	filePtr, err := syscall.UTF16PtrFromString("explorer.exe")
	if err != nil {
		return err
	}
	paramPtr, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	sei := shellExecuteInfoW{
		CbSize:       uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		LpFile:       filePtr,
		LpParameters: paramPtr,
		NShow:        1,
	}
	ok, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if ok == 0 {
		return fmt.Errorf("%s: %w", i18n.T("systools.openDriveFailed", target), callErr)
	}
	return nil
}

// LaunchTaskManager 一键唤起 Windows 系统任务管理器。
func LaunchTaskManager() error {
	filePtr, err := syscall.UTF16PtrFromString("taskmgr.exe")
	if err != nil {
		return err
	}
	sei := shellExecuteInfoW{
		CbSize: uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		LpFile: filePtr,
		NShow:  1,
	}
	ok, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if ok == 0 {
		return fmt.Errorf("%s: %w", i18n.T("systools.launchTaskMgrFailed"), callErr)
	}
	return nil
}

func clampPct100(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

var _ [48]byte = [unsafe.Sizeof(systemProcessorPerformanceInfo{})]byte{}
