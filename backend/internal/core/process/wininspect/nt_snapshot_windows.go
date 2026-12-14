//go:build windows

package wininspect

import (
	"encoding/binary"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ProcessMetricsEntry 描述单次 NtQuerySystemInformation(SystemProcessInformation) 返回的进程快照。
type ProcessMetricsEntry struct {
	PID             uint32
	PPID            uint32
	Name            string
	LowerName       string
	Threads         uint32
	Handles         uint32
	CreateTime100ns int64
	KernelTime100ns int64
	UserTime100ns   int64
	WorkingSetBytes uint64
	PrivateBytes    uint64
}

const (
	ntSystemProcessInformation = 5
	DefaultProcessCacheTTL     = 450 * time.Millisecond
	statusInfoLenMismatch      = 0xC0000004
	statusBufferTooSmall       = 0xC0000023
)

var (
	ntdllDLL              = windows.NewLazySystemDLL("ntdll.dll")
	procNtQuerySystemInfo = ntdllDLL.NewProc("NtQuerySystemInformation")

	ntSnapMu      sync.Mutex
	ntSnapBuf     []byte
	ntSnapAt      time.Time
	ntSnapEntries []ProcessMetricsEntry
)

// ntSystemProcessInfo 对应 Windows amd64/arm64 SYSTEM_PROCESS_INFORMATION 前缀布局。
type ntSystemProcessInfo struct {
	NextEntryOffset              uint32
	NumberOfThreads              uint32
	WorkingSetPrivateSize        int64
	HardFaultCount               uint32
	NumberOfThreadsHighWatermark uint32
	CycleTime                    uint64
	CreateTime                   int64
	UserTime                     int64
	KernelTime                   int64
	ImageName                    windows.NTUnicodeString
	BasePriority                 int32
	_pad0                        uint32
	UniqueProcessID              uintptr
	InheritedFromUniqueProcessID uintptr
	HandleCount                  uint32
	SessionID                    uint32
	UniqueProcessKey             uintptr
	PeakVirtualSize              uintptr
	VirtualSize                  uintptr
	PageFaultCount               uint32
	_pad1                        uint32
	PeakWorkingSetSize           uintptr
	WorkingSetSize               uintptr
	QuotaPeakPagedPoolUsage      uintptr
	QuotaPagedPoolUsage          uintptr
	QuotaPeakNonPagedPoolUsage   uintptr
	QuotaNonPagedPoolUsage       uintptr
	PagefileUsage                uintptr
	PeakPagefileUsage            uintptr
	PrivatePageCount             uintptr
}

// InvalidateProcessSnapshotCache 主动失效进程快照缓存（在启动或强杀进程后立即调用，杜绝读到陈旧 PID）。
func InvalidateProcessSnapshotCache() {
	ntSnapMu.Lock()
	ntSnapAt = time.Time{}
	ntSnapEntries = nil
	ntSnapMu.Unlock()
}

// SnapshotProcessMetrics 返回只读共享的进程指标快照；maxAge > 0 时命中缓存免除重复内核调用。
// 调用方严禁修改返回的切片元素。
func SnapshotProcessMetrics(maxAge time.Duration) []ProcessMetricsEntry {
	ntSnapMu.Lock()
	defer ntSnapMu.Unlock()

	if maxAge > 0 && len(ntSnapEntries) > 0 && time.Since(ntSnapAt) < maxAge {
		return ntSnapEntries
	}

	entries, ok := queryNtProcessMetricsLocked()
	if !ok {
		entries = fallbackToolhelpMetrics()
	}
	ntSnapEntries = entries
	ntSnapAt = time.Now()
	return entries
}

func queryNtProcessMetricsLocked() ([]ProcessMetricsEntry, bool) {
	if len(ntSnapBuf) < 512*1024 {
		ntSnapBuf = make([]byte, 1024*1024)
	}
	for attempt := 0; attempt < 6; attempt++ {
		var retLen uint32
		r1, _, _ := procNtQuerySystemInfo.Call(
			uintptr(ntSystemProcessInformation),
			uintptr(unsafe.Pointer(&ntSnapBuf[0])),
			uintptr(len(ntSnapBuf)),
			uintptr(unsafe.Pointer(&retLen)),
		)
		status := uint32(r1)
		if status == statusInfoLenMismatch || status == statusBufferTooSmall {
			need := int(retLen) + 64*1024
			if need < len(ntSnapBuf)*2 {
				need = len(ntSnapBuf) * 2
			}
			if need > 64*1024*1024 {
				return nil, false
			}
			ntSnapBuf = make([]byte, need)
			continue
		}
		if status != 0 {
			return nil, false
		}
		return parseNtProcessBuffer(ntSnapBuf), true
	}
	return nil, false
}

func decodeNtImageName(buf []byte, baseAddr uintptr, info *ntSystemProcessInfo, scratch *[260]uint16) string {
	if info.ImageName.Length == 0 || info.ImageName.Buffer == nil {
		return ""
	}
	nBytes := int(info.ImageName.Length)
	nChars := nBytes / 2
	bufPtr := uintptr(unsafe.Pointer(info.ImageName.Buffer))
	if nChars <= 0 || nChars > 512 || bufPtr < baseAddr || bufPtr+uintptr(nBytes) > baseAddr+uintptr(len(buf)) {
		return ""
	}
	strOff := int(bufPtr - baseAddr)
	if nChars <= len(scratch) {
		for i := 0; i < nChars; i++ {
			scratch[i] = binary.LittleEndian.Uint16(buf[strOff+i*2:])
		}
		return windows.UTF16ToString(scratch[:nChars])
	}
	tmp := make([]uint16, nChars)
	for i := 0; i < nChars; i++ {
		tmp[i] = binary.LittleEndian.Uint16(buf[strOff+i*2:])
	}
	return windows.UTF16ToString(tmp)
}

func parseNtProcessBuffer(buf []byte) []ProcessMetricsEntry {
	minSize := int(unsafe.Sizeof(ntSystemProcessInfo{}))
	if len(buf) < minSize {
		return nil
	}
	out := make([]ProcessMetricsEntry, 0, 256)
	baseAddr := uintptr(unsafe.Pointer(&buf[0]))
	limit := len(buf)
	offset := 0
	var utf16Scratch [260]uint16
	for offset+minSize <= limit {
		info := (*ntSystemProcessInfo)(unsafe.Pointer(&buf[offset]))
		pid := uint32(info.UniqueProcessID)
		name := decodeNtImageName(buf, baseAddr, info, &utf16Scratch)
		if name == "" && pid == 0 {
			name = "System Idle Process"
		}
		priv := uint64(info.PrivatePageCount)
		if info.WorkingSetPrivateSize > 0 {
			priv = uint64(info.WorkingSetPrivateSize)
		}
		out = append(out, ProcessMetricsEntry{
			PID:             pid,
			PPID:            uint32(info.InheritedFromUniqueProcessID),
			Name:            name,
			LowerName:       strings.ToLower(name),
			Threads:         info.NumberOfThreads,
			Handles:         info.HandleCount,
			CreateTime100ns: info.CreateTime,
			KernelTime100ns: info.KernelTime,
			UserTime100ns:   info.UserTime,
			WorkingSetBytes: uint64(info.WorkingSetSize),
			PrivateBytes:    priv,
		})
		if info.NextEntryOffset == 0 {
			break
		}
		next := offset + int(info.NextEntryOffset)
		if next <= offset || next >= limit {
			break
		}
		offset = next
	}
	return out
}

func fallbackToolhelpMetrics() []ProcessMetricsEntry {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err = windows.Process32First(snap, &entry); err != nil {
		return nil
	}
	out := make([]ProcessMetricsEntry, 0, 256)
	for {
		name := windows.UTF16ToString(entry.ExeFile[:])
		out = append(out, ProcessMetricsEntry{
			PID:       entry.ProcessID,
			PPID:      entry.ParentProcessID,
			Name:      name,
			LowerName: strings.ToLower(name),
			Threads:   entry.Threads,
		})
		if err = windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	return out
}
