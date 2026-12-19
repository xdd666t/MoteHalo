//go:build windows

package process

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"motehalo/backend/internal/core/process/wininspect"
)

// ProcessMetricsEntry 为 wininspect.ProcessMetricsEntry 的类型别名，保持 core/process 公开门面稳定。
type ProcessMetricsEntry = wininspect.ProcessMetricsEntry

const defaultProcessCacheTTL = wininspect.DefaultProcessCacheTTL

// InvalidateProcessSnapshotCache 主动失效进程快照缓存。
func InvalidateProcessSnapshotCache() { wininspect.InvalidateProcessSnapshotCache() }

// SnapshotProcessMetrics 返回只读共享的进程指标快照。
func SnapshotProcessMetrics(maxAge time.Duration) []ProcessMetricsEntry {
	return wininspect.SnapshotProcessMetrics(maxAge)
}

// LaunchIdentity 返回 Windows 进程的 (PID + 创建时间) 稳定标识。
func LaunchIdentity(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var birth, exit, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &birth, &exit, &kernel, &user) != nil || exit != (windows.Filetime{}) {
		return ""
	}
	return fmt.Sprintf("%d:%d:%d", pid, birth.HighDateTime, birth.LowDateTime)
}

const (
	createNoWindowFlag                 = 0x08000000
	jobObjectExtendedLimitInformation  = 9
	jobObjectLimitKillOnJobClose       = 0x00002000
	processAllAccessForJob             = 0x1F0FFF
)

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobObjectBasicLimitInformation struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type jobObjectExtendedLimitInfo struct {
	BasicLimitInformation jobObjectBasicLimitInformation
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

var (
	kernel32DLL                 = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW        = kernel32DLL.NewProc("CreateJobObjectW")
	procSetInformationJobObject = kernel32DLL.NewProc("SetInformationJobObject")
	procAssignProcessToJobObj   = kernel32DLL.NewProc("AssignProcessToJobObject")
	procTerminateJobObject      = kernel32DLL.NewProc("TerminateJobObject")
)

type platformJobHandle uintptr

func zeroJobHandle() platformJobHandle { return 0 }

func configurePlatformCommand(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindowFlag,
	}
}

func attachProcessTreeGuard(proc *os.Process) platformJobHandle {
	if proc == nil || proc.Pid <= 0 {
		return 0
	}
	job, _, _ := procCreateJobObjectW.Call(0, 0)
	if job == 0 {
		return 0
	}
	var info jobObjectExtendedLimitInfo
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose
	ret, _, _ := procSetInformationJobObject.Call(
		job,
		jobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)
	if ret == 0 {
		_ = syscall.CloseHandle(syscall.Handle(job))
		return 0
	}
	procHandle, err := syscall.OpenProcess(processAllAccessForJob, false, uint32(proc.Pid))
	if err != nil {
		_ = syscall.CloseHandle(syscall.Handle(job))
		return 0
	}
	defer syscall.CloseHandle(procHandle)

	assignRet, _, _ := procAssignProcessToJobObj.Call(job, uintptr(procHandle))
	if assignRet == 0 {
		_ = syscall.CloseHandle(syscall.Handle(job))
		return 0
	}
	return platformJobHandle(job)
}

func releaseProcessTreeGuard(job platformJobHandle) {
	if job != 0 {
		_ = syscall.CloseHandle(syscall.Handle(job))
	}
}

func sendGracefulStopSignal(_ *os.Process) bool {
	return false
}

func terminateProcessTree(proc *os.Process, job platformJobHandle) error {
	if job != 0 {
		ret, _, _ := procTerminateJobObject.Call(uintptr(job), 1)
		if ret != 0 {
			return nil
		}
	}
	if proc != nil {
		return proc.Kill()
	}
	return nil
}
