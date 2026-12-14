//go:build windows

package systools

import (
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"mote/backend/internal/core/contract"
)

var (
	stIphlpapi             = syscall.NewLazyDLL("iphlpapi.dll")
	stKernel32             = syscall.NewLazyDLL("kernel32.dll")
	procGetIfTable2        = stIphlpapi.NewProc("GetIfTable2")
	procGetIfEntry2        = stIphlpapi.NewProc("GetIfEntry2")
	procFreeMibTable       = stIphlpapi.NewProc("FreeMibTable")
	procGetSystemTimes     = stKernel32.NewProc("GetSystemTimes")
	procGlobalMemoryStatus = stKernel32.NewProc("GlobalMemoryStatusEx")
	procGetTickCount64     = stKernel32.NewProc("GetTickCount64")
)

const (
	ifTypeSoftwareLoopback = 24
	ifTypeTunnel           = 131
	ifOperStatusUp         = 1
	mibIfRow2Size          = 1352
)

// NetworkAdapterInfo 描述本机单个网络接口摘要，供前端选择监听网卡。
type NetworkAdapterInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Up          bool   `json:"up"`
	Physical    bool   `json:"physical"`
	SpeedMbps   uint64 `json:"speedMbps"`
}

// mibIfRow2 与 Windows SDK netioapi.h 中 MIB_IF_ROW2 精确字节对齐（1352 bytes）。
type mibIfRow2 struct {
	InterfaceLuid               uint64
	InterfaceIndex              uint32
	InterfaceGuid               [16]byte
	Alias                       [257]uint16
	Description                 [257]uint16
	PhysicalAddressLength       uint32
	PhysicalAddress             [32]byte
	PermanentPhysicalAddress    [32]byte
	Mtu                         uint32
	Type                        uint32
	TunnelType                  uint32
	MediaType                   uint32
	PhysicalMediumType          uint32
	AccessType                  uint32
	DirectionType               uint32
	InterfaceAndOperStatusFlags byte
	_padFlags                   [3]byte
	OperStatus                  uint32
	AdminStatus                 uint32
	MediaConnectState           uint32
	NetworkGuid                 [16]byte
	ConnectionType              uint32
	_padConn                    uint32
	TransmitLinkSpeed           uint64
	ReceiveLinkSpeed            uint64
	InOctets                    uint64
	InUcastPkts                 uint64
	InNUcastPkts                uint64
	InDiscards                  uint64
	InErrors                    uint64
	InUnknownProtos             uint64
	InUcastOctets               uint64
	InMulticastOctets           uint64
	InBroadcastOctets           uint64
	OutOctets                   uint64
	OutUcastPkts                uint64
	OutNUcastPkts               uint64
	OutDiscards                 uint64
	OutErrors                   uint64
	OutUcastOctets              uint64
	OutMulticastOctets          uint64
	OutBroadcastOctets          uint64
	OutQLen                     uint64
}

type winFILETIME struct {
	LowDateTime  uint32
	HighDateTime uint32
}

func (ft winFILETIME) uint64() uint64 {
	return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
}

type winMEMORYSTATUSEX struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

const netAdapterCacheTTL = 30 * time.Second

type metricsCollector struct {
	mu             sync.Mutex
	hasPrev        bool
	prevTime       time.Time
	prevAdapter    string
	prevIn         uint64
	prevOut        uint64
	sessionRxBytes uint64
	sessionTxBytes uint64
	prevIdle       uint64
	prevKernel     uint64
	prevUser       uint64
	lastSample     contract.SystemMetricsSample

	cachedFilter string
	cachedLUIDs  []uint64
	cachedLabel  string
	cachedLUIDAt time.Time
}

func newMetricsCollector() *metricsCollector {
	return &metricsCollector{}
}

func (c *metricsCollector) ListAdapters() []NetworkAdapterInfo {
	return filterSelectableAdapters(readMibIfRows())
}

func isFilterDriverInterface(r mibIfRow2, name, desc string) bool {
	// Windows NDIS LightWeight Filter (LWF) 子接口会附着在真实网卡上且 OperStatus 同为 Up，不应污染网卡下拉列表。
	if (r.InterfaceAndOperStatusFlags & 0x02) != 0 {
		return true
	}
	low := strings.ToLower(name + " " + desc)
	filterHints := []string{
		"qos packet scheduler",
		"wfp 802.3",
		"wfp native mac",
		"lightweight filter",
		"filter driver",
		"switch extension filter",
	}
	for _, h := range filterHints {
		if strings.Contains(low, h) {
			return true
		}
	}
	return false
}

func filterSelectableAdapters(rows []mibIfRow2) []NetworkAdapterInfo {
	out := make([]NetworkAdapterInfo, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, r := range rows {
		if r.Type == ifTypeSoftwareLoopback || r.Type == ifTypeTunnel {
			continue
		}
		name := strings.TrimSpace(syscall.UTF16ToString(r.Alias[:]))
		desc := strings.TrimSpace(syscall.UTF16ToString(r.Description[:]))
		if name == "" {
			continue
		}
		if isFilterDriverInterface(r, name, desc) {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		phys := isLikelyPhysicalAdapter(r, name, desc)
		if !phys && r.OperStatus != ifOperStatusUp {
			continue
		}
		speed := r.ReceiveLinkSpeed
		if r.TransmitLinkSpeed > speed {
			speed = r.TransmitLinkSpeed
		}
		out = append(out, NetworkAdapterInfo{
			Name:        name,
			Description: desc,
			Up:          r.OperStatus == ifOperStatusUp,
			Physical:    phys,
			SpeedMbps:   speed / 1_000_000,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Up != out[j].Up {
			return out[i].Up
		}
		if out[i].Physical != out[j].Physical {
			return out[i].Physical
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func (c *metricsCollector) Sample(adapterName string) contract.SystemMetricsSample {
	now := time.Now()
	inBytes, outBytes, activeLabel := c.readNetworkTotalsCached(adapterName, now)
	idle, kernel, user := readCPUTimes()
	memPct, memUsedMB, memTotalMB, commitUsedMB, commitTotalMB := readMemoryStats()
	uptimeSec := readSystemUptimeSec()

	c.mu.Lock()
	defer c.mu.Unlock()

	var upBps, downBps, cpuPct float64
	if c.hasPrev {
		if c.prevAdapter == adapterName {
			dt := now.Sub(c.prevTime).Seconds()
			if dt >= 0.15 {
				if inBytes >= c.prevIn {
					deltaIn := inBytes - c.prevIn
					downBps = float64(deltaIn) / dt
					c.sessionRxBytes += deltaIn
				}
				if outBytes >= c.prevOut {
					deltaOut := outBytes - c.prevOut
					upBps = float64(deltaOut) / dt
					c.sessionTxBytes += deltaOut
				}
			}
		}
		totalDelta := (kernel - c.prevKernel) + (user - c.prevUser)
		idleDelta := idle - c.prevIdle
		if totalDelta > 0 && totalDelta >= idleDelta {
			cpuPct = float64(totalDelta-idleDelta) * 100.0 / float64(totalDelta)
		}
	}

	c.hasPrev = true
	c.prevTime = now
	c.prevAdapter = adapterName
	c.prevIn = inBytes
	c.prevOut = outBytes
	c.prevIdle = idle
	c.prevKernel = kernel
	c.prevUser = user

	sample := contract.SystemMetricsSample{
		UploadBps:      upBps,
		DownloadBps:    downBps,
		CPUPercent:     cpuPct,
		MemPercent:     memPct,
		MemUsedMB:      memUsedMB,
		MemTotalMB:     memTotalMB,
		CommitUsedMB:   commitUsedMB,
		CommitTotalMB:  commitTotalMB,
		SessionRxBytes: c.sessionRxBytes,
		SessionTxBytes: c.sessionTxBytes,
		UptimeSec:      uptimeSec,
		AdapterName:    activeLabel,
		TimestampMs:    now.UnixMilli(),
	}
	c.lastSample = sample
	return sample
}

func readMibIfRows() []mibIfRow2 {
	var tablePtr uintptr
	ret, _, _ := procGetIfTable2.Call(uintptr(unsafe.Pointer(&tablePtr)))
	if ret != 0 || tablePtr == 0 {
		return nil
	}
	defer procFreeMibTable.Call(tablePtr)

	numEntries := *(*uint32)(unsafe.Pointer(tablePtr))
	if numEntries == 0 || numEntries > 4096 {
		return nil
	}
	// MIB_IF_TABLE2: NumEntries (4 bytes) + 4-byte padding + Table[] at offset 8
	base := unsafe.Add(unsafe.Pointer(tablePtr), 8)
	rows := unsafe.Slice((*mibIfRow2)(base), int(numEntries))
	out := make([]mibIfRow2, len(rows))
	copy(out, rows)
	return out
}

func (c *metricsCollector) readNetworkTotalsCached(adapterFilter string, now time.Time) (inOctets, outOctets uint64, label string) {
	filter := strings.TrimSpace(adapterFilter)

	c.mu.Lock()
	canFast := len(c.cachedLUIDs) > 0 &&
		c.cachedFilter == filter &&
		now.Sub(c.cachedLUIDAt) < netAdapterCacheTTL
	var luids []uint64
	if canFast {
		luids = append(luids, c.cachedLUIDs...)
		label = c.cachedLabel
	}
	c.mu.Unlock()

	if canFast && procGetIfEntry2.Find() == nil {
		var inSum, outSum uint64
		allHealthy := true
		var row mibIfRow2
		for _, luid := range luids {
			row = mibIfRow2{InterfaceLuid: luid}
			ret, _, _ := procGetIfEntry2.Call(uintptr(unsafe.Pointer(&row)))
			if ret != 0 || (filter == "" && row.OperStatus != ifOperStatusUp) {
				allHealthy = false
				break
			}
			inSum += row.InOctets
			outSum += row.OutOctets
		}
		if allHealthy {
			return inSum, outSum, label
		}
	}

	inOctets, outOctets, label, newLUIDs := readNetworkTotalsWithLUIDs(filter)
	c.mu.Lock()
	c.cachedFilter = filter
	c.cachedLUIDs = newLUIDs
	c.cachedLabel = label
	c.cachedLUIDAt = now
	c.mu.Unlock()
	return inOctets, outOctets, label
}

func readNetworkTotals(adapterFilter string) (inOctets, outOctets uint64, label string) {
	inOctets, outOctets, label, _ = readNetworkTotalsWithLUIDs(strings.TrimSpace(adapterFilter))
	return inOctets, outOctets, label
}

func readNetworkTotalsWithLUIDs(filter string) (inOctets, outOctets uint64, label string, luids []uint64) {
	rows := readMibIfRows()
	var activeNames []string

	for _, r := range rows {
		if r.Type == ifTypeSoftwareLoopback || r.Type == ifTypeTunnel {
			continue
		}
		name := strings.TrimSpace(syscall.UTF16ToString(r.Alias[:]))
		desc := strings.TrimSpace(syscall.UTF16ToString(r.Description[:]))
		if filter != "" {
			if !strings.EqualFold(name, filter) {
				continue
			}
			inOctets += r.InOctets
			outOctets += r.OutOctets
			luids = append(luids, r.InterfaceLuid)
			label = name
			continue
		}
		if r.OperStatus != ifOperStatusUp {
			continue
		}
		if !isLikelyPhysicalAdapter(r, name, desc) {
			continue
		}
		inOctets += r.InOctets
		outOctets += r.OutOctets
		luids = append(luids, r.InterfaceLuid)
		if name != "" {
			activeNames = append(activeNames, name)
		}
	}

	if filter == "" {
		if len(activeNames) == 1 {
			label = activeNames[0]
		} else if len(activeNames) > 1 {
			label = strings.Join(activeNames[:min(2, len(activeNames))], " + ")
		} else {
			label = "自动聚合"
		}
	} else if label == "" {
		label = filter
	}
	return inOctets, outOctets, label, luids
}

func isLikelyPhysicalAdapter(r mibIfRow2, name, desc string) bool {
	// InterfaceAndOperStatusFlags bit 0 = HardwareInterface, bit 1 = FilterInterface
	isHardware := (r.InterfaceAndOperStatusFlags & 0x01) != 0
	isFilter := (r.InterfaceAndOperStatusFlags & 0x02) != 0
	if isFilter {
		return false
	}
	low := strings.ToLower(name + " " + desc)
	virtualHints := []string{
		"loopback", "teredo", "isatap", "miniport", "wintun", "wireguard",
		"clash", "mihomo", "sing-box", "vethernet", "hyper-v", "vmware",
		"virtualbox", "npcap", "bluetooth", "tap-windows", "tailscale",
		"zerotier", "qos packet scheduler", "wfp ", "filter",
	}
	for _, h := range virtualHints {
		if strings.Contains(low, h) {
			return false
		}
	}
	return isHardware || r.PhysicalAddressLength > 0
}

func readCPUTimes() (idle, kernel, user uint64) {
	var ftIdle, ftKernel, ftUser winFILETIME
	ok, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&ftIdle)),
		uintptr(unsafe.Pointer(&ftKernel)),
		uintptr(unsafe.Pointer(&ftUser)),
	)
	if ok == 0 {
		return 0, 0, 0
	}
	return ftIdle.uint64(), ftKernel.uint64(), ftUser.uint64()
}

func readMemoryStats() (pct float64, usedMB, totalMB, commitUsedMB, commitTotalMB uint64) {
	var ms winMEMORYSTATUSEX
	ms.Length = uint32(unsafe.Sizeof(ms))
	ok, _, _ := procGlobalMemoryStatus.Call(uintptr(unsafe.Pointer(&ms)))
	if ok == 0 || ms.TotalPhys == 0 {
		return 0, 0, 0, 0, 0
	}
	used := ms.TotalPhys - ms.AvailPhys
	pct = float64(used) * 100.0 / float64(ms.TotalPhys)
	var cUsed uint64
	if ms.TotalPageFile >= ms.AvailPageFile {
		cUsed = ms.TotalPageFile - ms.AvailPageFile
	}
	return pct, used / (1024 * 1024), ms.TotalPhys / (1024 * 1024), cUsed / (1024 * 1024), ms.TotalPageFile / (1024 * 1024)
}

func readSystemUptimeSec() uint64 {
	ms, _, _ := procGetTickCount64.Call()
	return uint64(ms) / 1000
}

// 编译期验证 MIB_IF_ROW2 字节尺寸与 Windows SDK 精确一致。
var _ [mibIfRow2Size]byte = [unsafe.Sizeof(mibIfRow2{})]byte{}
