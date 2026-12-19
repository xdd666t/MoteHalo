//go:build windows

package systools

import (
	"fmt"
	"net"
	"sort"
	"syscall"
	"time"
	"unsafe"

	"motehalo/backend/internal/core/process"
	"motehalo/backend/internal/feature/systools/radar"
)

var (
	hpIphlpapi              = syscall.NewLazyDLL("iphlpapi.dll")
	procGetExtendedUdpTable = hpIphlpapi.NewProc("GetExtendedUdpTable")
)

const (
	afInet                = 2
	afInet6               = 23
	udpTableOwnerPid      = 1
	errInsufficientBuffer = 122
)

type mibUdpRowOwnerPid struct {
	LocalAddr uint32
	LocalPort uint32
	OwningPid uint32
}

type mibUdp6RowOwnerPid struct {
	LocalAddr    [16]byte
	LocalScopeID uint32
	LocalPort    uint32
	OwningPid    uint32
}

var _ [12]byte = [unsafe.Sizeof(mibUdpRowOwnerPid{})]byte{}
var _ [28]byte = [unsafe.Sizeof(mibUdp6RowOwnerPid{})]byte{}

// listWindowsPortsNative 使用纯 Win32 GetExtendedTcpTable + GetExtendedUdpTable + Toolhelp32 + K32GetProcessMemoryInfo
// 零子进程毫秒级采集本机 TCP 监听与 UDP 绑定端口，替代串行拉起 netstat.exe + tasklist.exe。
func listWindowsPortsNative() ([]PortEntry, bool) {
	tcp4 := radar.ReadExtendedTcp4Rows()
	tcp6 := radar.ReadExtendedTcp6Rows()
	udp4 := readExtendedUdp4Rows()
	udp6 := readExtendedUdp6Rows()
	if len(tcp4) == 0 && len(tcp6) == 0 && len(udp4) == 0 && len(udp6) == 0 {
		return nil, false
	}

	metrics := process.SnapshotProcessMetrics(450 * time.Millisecond)
	pidNames := make(map[uint32]string, len(metrics)+2)
	pidMem := make(map[int]int64, len(metrics)+2)
	pidNames[0] = "System Idle"
	pidNames[4] = "System"
	for _, m := range metrics {
		if m.Name != "" {
			pidNames[m.PID] = m.Name
		}
		pidMem[int(m.PID)] = int64(m.WorkingSetBytes / 1024)
	}
	lookupMemKB := func(pid int) int64 {
		return pidMem[pid]
	}

	entries := make([]PortEntry, 0, len(tcp4)+len(udp4))
	seen := make(map[string]struct{}, len(tcp4)+len(udp4))
	addEntry := func(proto, localAddr, state string, port, pid int) {
		if port <= 0 || pid <= 0 {
			return
		}
		key := fmt.Sprintf("%s:%d:%d", proto, port, pid)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		name := pidNames[uint32(pid)]
		if name == "" {
			name = "System/Unknown"
		}
		entries = append(entries, PortEntry{
			Protocol:    proto,
			LocalAddr:   localAddr,
			Port:        port,
			State:       state,
			PID:         pid,
			ProcessName: name,
			MemoryKB:    lookupMemKB(pid),
		})
	}

	for _, r := range tcp4 {
		if r.State != radar.MibTcpStateListen {
			continue
		}
		port := radar.Ntohs(r.LocalPort)
		addEntry("TCP", fmt.Sprintf("%s:%d", radar.Ipv4FromUint32(r.LocalAddr), port), "LISTENING", port, int(r.OwningPid))
	}
	for _, r := range tcp6 {
		if r.State != radar.MibTcpStateListen {
			continue
		}
		port := radar.Ntohs(r.LocalPort)
		addEntry("TCP", fmt.Sprintf("[%s]:%d", net.IP(r.LocalAddr[:]).String(), port), "LISTENING", port, int(r.OwningPid))
	}
	for _, r := range udp4 {
		port := radar.Ntohs(r.LocalPort)
		addEntry("UDP", fmt.Sprintf("%s:%d", radar.Ipv4FromUint32(r.LocalAddr), port), "BOUND", port, int(r.OwningPid))
	}
	for _, r := range udp6 {
		port := radar.Ntohs(r.LocalPort)
		addEntry("UDP", fmt.Sprintf("[%s]:%d", net.IP(r.LocalAddr[:]).String(), port), "BOUND", port, int(r.OwningPid))
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Port != entries[j].Port {
			return entries[i].Port < entries[j].Port
		}
		if entries[i].Protocol != entries[j].Protocol {
			return entries[i].Protocol < entries[j].Protocol
		}
		return entries[i].PID < entries[j].PID
	})
	return entries, true
}

func readExtendedUdp4Rows() []mibUdpRowOwnerPid {
	buf := queryExtendedUdpTable(afInet)
	if len(buf) < 4 {
		return nil
	}
	num := int(*(*uint32)(unsafe.Pointer(&buf[0])))
	rowSize := int(unsafe.Sizeof(mibUdpRowOwnerPid{}))
	if num <= 0 || 4+num*rowSize > len(buf) {
		return nil
	}
	rows := unsafe.Slice((*mibUdpRowOwnerPid)(unsafe.Pointer(&buf[4])), num)
	out := make([]mibUdpRowOwnerPid, num)
	copy(out, rows)
	return out
}

func readExtendedUdp6Rows() []mibUdp6RowOwnerPid {
	buf := queryExtendedUdpTable(afInet6)
	if len(buf) < 4 {
		return nil
	}
	num := int(*(*uint32)(unsafe.Pointer(&buf[0])))
	rowSize := int(unsafe.Sizeof(mibUdp6RowOwnerPid{}))
	if num <= 0 || 4+num*rowSize > len(buf) {
		return nil
	}
	rows := unsafe.Slice((*mibUdp6RowOwnerPid)(unsafe.Pointer(&buf[4])), num)
	out := make([]mibUdp6RowOwnerPid, num)
	copy(out, rows)
	return out
}

func queryExtendedUdpTable(af uintptr) []byte {
	var size uint32
	_, _, _ = procGetExtendedUdpTable.Call(0, uintptr(unsafe.Pointer(&size)), 0, af, udpTableOwnerPid, 0)
	if size < 4 || size > 16*1024*1024 {
		return nil
	}
	for attempt := 0; attempt < 2; attempt++ {
		alloc := size + 4096
		buf := make([]byte, alloc)
		curSize := alloc
		ret, _, _ := procGetExtendedUdpTable.Call(
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&curSize)),
			0,
			af,
			udpTableOwnerPid,
			0,
		)
		if ret == 0 {
			return buf[:curSize]
		}
		if ret != errInsufficientBuffer || curSize > 16*1024*1024 {
			return nil
		}
		size = curSize
	}
	return nil
}
