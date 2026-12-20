//go:build windows

package radar

import (
	"encoding/binary"
	"fmt"
	"net"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows/registry"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process"
	"motehalo/backend/internal/feature/systools/metrics"
)

var (
	radarIphlpapi           = syscall.NewLazyDLL("iphlpapi.dll")
	stWininet               = syscall.NewLazyDLL("wininet.dll")
	procGetBestRoute        = radarIphlpapi.NewProc("GetBestRoute")
	procGetExtendedTcpTable = radarIphlpapi.NewProc("GetExtendedTcpTable")
	procInternetSetOptionW  = stWininet.NewProc("InternetSetOptionW")
)

const (
	afInet                    = 2
	afInet6                   = 23
	tcpTableOwnerPidAll       = 5
	MibTcpStateListen         = 2
	mibTcpStateEstab          = 5
	internetOptionSettingsChg = 39
	internetOptionRefresh     = 37
)

// mibIpForwardRow 对应 Windows SDK ipmib.h 中 MIB_IPFORWARDROW（固定 56 字节）。
type mibIpForwardRow struct {
	Dest      uint32
	Mask      uint32
	Policy    uint32
	NextHop   uint32
	IfIndex   uint32
	Type      uint32
	Proto     uint32
	Age       uint32
	NextHopAS uint32
	Metric1   int32
	Metric2   int32
	Metric3   int32
	Metric4   int32
	Metric5   int32
}

type MibTcpRowOwnerPid struct {
	State      uint32
	LocalAddr  uint32
	LocalPort  uint32
	RemoteAddr uint32
	RemotePort uint32
	OwningPid  uint32
}

type MibTcp6RowOwnerPid struct {
	LocalAddr     [16]byte
	LocalScopeID  uint32
	LocalPort     uint32
	RemoteAddr    [16]byte
	RemoteScopeID uint32
	RemotePort    uint32
	State         uint32
	OwningPid     uint32
}

func ReadActiveAdapterDetail(selectedName string, adapters []metrics.NetworkAdapterInfo) ActiveAdapterDetail {
	gwIP, bestIfIdx := readDefaultGatewayIPv4()
	rows := metrics.ReadMibIfRows()

	var chosenRow *metrics.MibIfRow2
	filter := strings.TrimSpace(selectedName)
	for i := range rows {
		r := &rows[i]
		name := strings.TrimSpace(syscall.UTF16ToString(r.Alias[:]))
		if filter != "" && strings.EqualFold(name, filter) {
			chosenRow = r
			break
		}
	}
	if chosenRow == nil && bestIfIdx != 0 {
		for i := range rows {
			if rows[i].InterfaceIndex == bestIfIdx {
				chosenRow = &rows[i]
				break
			}
		}
	}
	if chosenRow == nil {
		for i := range rows {
			r := &rows[i]
			if r.OperStatus != metrics.IfOperStatusUp || r.Type == metrics.IfTypeSoftwareLoopback || r.Type == metrics.IfTypeTunnel {
				continue
			}
			name := strings.TrimSpace(syscall.UTF16ToString(r.Alias[:]))
			desc := strings.TrimSpace(syscall.UTF16ToString(r.Description[:]))
			if metrics.IsLikelyPhysicalAdapter(*r, name, desc) {
				chosenRow = r
				break
			}
		}
	}

	detail := ActiveAdapterDetail{
		Name:    i18n.T("systools.autoAggregate"),
		Gateway: gwIP,
	}
	if chosenRow != nil {
		name := strings.TrimSpace(syscall.UTF16ToString(chosenRow.Alias[:]))
		desc := strings.TrimSpace(syscall.UTF16ToString(chosenRow.Description[:]))
		speed := chosenRow.ReceiveLinkSpeed
		if chosenRow.TransmitLinkSpeed > speed {
			speed = chosenRow.TransmitLinkSpeed
		}
		low := strings.ToLower(name + " " + desc)
		detail = ActiveAdapterDetail{
			Name:        name,
			Description: desc,
			IPv4:        lookupInterfaceIPv4(name, int(chosenRow.InterfaceIndex)),
			Gateway:     gwIP,
			SpeedMbps:   speed / 1_000_000,
			Physical:    metrics.IsLikelyPhysicalAdapter(*chosenRow, name, desc),
			IsWireless:  strings.Contains(low, "wi-fi") || strings.Contains(low, "wlan") || strings.Contains(low, "wireless"),
		}
	} else if len(adapters) > 0 {
		detail.Name = adapters[0].Name
		detail.Description = adapters[0].Description
		detail.SpeedMbps = adapters[0].SpeedMbps
		detail.Physical = adapters[0].Physical
		detail.IPv4 = lookupInterfaceIPv4(adapters[0].Name, 0)
	}
	if detail.IPv4 == "" {
		detail.IPv4 = fallbackLocalIPv4()
	}
	return detail
}

func readDefaultGatewayIPv4() (string, uint32) {
	var row mibIpForwardRow
	// 目标 0.0.0.0 查询默认路由出口
	ret, _, _ := procGetBestRoute.Call(0, 0, uintptr(unsafe.Pointer(&row)))
	if ret != 0 || row.NextHop == 0 {
		return "", 0
	}
	return Ipv4FromUint32(row.NextHop), row.IfIndex
}

func lookupInterfaceIPv4(name string, ifIndex int) string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		matched := (ifIndex > 0 && iface.Index == ifIndex) ||
			(name != "" && strings.EqualFold(iface.Name, name))
		if !matched {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			v4 := ipNet.IP.To4()
			if v4 != nil && !v4.IsLoopback() && !v4.IsLinkLocalUnicast() {
				return v4.String()
			}
		}
	}
	return ""
}

func fallbackLocalIPv4() string {
	conn, err := net.Dial("udp4", "223.5.5.5:53")
	if err != nil {
		return ""
	}
	defer conn.Close()
	if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok && addr.IP != nil {
		return addr.IP.String()
	}
	return ""
}

func ReadSystemProxyStatus(adapters []metrics.NetworkAdapterInfo) SystemProxyStatus {
	st := SystemProxyStatus{
		ActiveTunName: DetectTunAdapterName(adapters),
	}
	key, err := registry.OpenKey(
		registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Internet Settings`,
		registry.QUERY_VALUE,
	)
	if err != nil {
		return st
	}
	defer key.Close()

	if v, _, err := key.GetIntegerValue("ProxyEnable"); err == nil {
		st.Enabled = v != 0
	}
	if s, _, err := key.GetStringValue("ProxyServer"); err == nil {
		st.Server = strings.TrimSpace(s)
	}
	if b, _, err := key.GetStringValue("ProxyOverride"); err == nil {
		st.Bypass = strings.TrimSpace(b)
	}
	st.CanToggle = st.Server != ""
	return st
}

// SetSystemProxyEnabled 切换当前用户 Windows 系统代理开关并立即通知系统与浏览器生效。
func SetSystemProxyEnabled(enabled bool, adapters []metrics.NetworkAdapterInfo) (SystemProxyStatus, error) {
	key, err := registry.OpenKey(
		registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Internet Settings`,
		registry.QUERY_VALUE|registry.SET_VALUE,
	)
	if err != nil {
		return ReadSystemProxyStatus(adapters), fmt.Errorf("%s: %w", i18n.T("systools.openProxyRegFailed"), err)
	}
	defer key.Close()

	server, _, _ := key.GetStringValue("ProxyServer")
	if enabled && strings.TrimSpace(server) == "" {
		return ReadSystemProxyStatus(adapters), fmt.Errorf("%s", i18n.T("systools.proxyServerMissing"))
	}

	val := uint32(0)
	if enabled {
		val = 1
	}
	if err := key.SetDWordValue("ProxyEnable", val); err != nil {
		return ReadSystemProxyStatus(adapters), fmt.Errorf("%s: %w", i18n.T("systools.writeProxySwitchFailed"), err)
	}
	_, _, _ = procInternetSetOptionW.Call(0, internetOptionSettingsChg, 0, 0)
	_, _, _ = procInternetSetOptionW.Call(0, internetOptionRefresh, 0, 0)
	return ReadSystemProxyStatus(adapters), nil
}

type tcpConnAgg struct {
	count      int
	samplePID  int
	remoteHint string
}

// CollectFastTCPRadar 使用纯 Win32 GetExtendedTcpTable 毫秒级采集活跃连接摘要与监听端口，免 UAC 且无子进程闪窗。
func CollectFastTCPRadar() ([]ProcessConnSummary, []metrics.PortEntry) {
	pidNames := snapshotProcessNames()
	aggByName := make(map[string]*tcpConnAgg)
	ports := make([]metrics.PortEntry, 0, 32)
	seenPort := make(map[string]struct{})

	ports = appendTCP4RadarRows(ReadExtendedTcp4Rows(), pidNames, aggByName, seenPort, ports)
	ports = appendTCP6RadarRows(ReadExtendedTcp6Rows(), pidNames, aggByName, seenPort, ports)

	conns := make([]ProcessConnSummary, 0, len(aggByName))
	for name, a := range aggByName {
		conns = append(conns, ProcessConnSummary{
			ProcessName: name,
			Count:       a.count,
			SamplePID:   a.samplePID,
			RemoteHint:  a.remoteHint,
		})
	}
	conns = sortActiveConnSummaries(conns, 10)
	sort.Slice(ports, func(i, j int) bool {
		if ports[i].Port != ports[j].Port {
			return ports[i].Port < ports[j].Port
		}
		return ports[i].PID < ports[j].PID
	})
	return conns, ports
}

func resolveRadarProcName(pidNames map[uint32]string, pid int) string {
	if name := pidNames[uint32(pid)]; name != "" {
		return name
	}
	return fmt.Sprintf("PID %d", pid)
}

func appendTCP4RadarRows(
	rows []MibTcpRowOwnerPid,
	pidNames map[uint32]string,
	aggByName map[string]*tcpConnAgg,
	seenPort map[string]struct{},
	ports []metrics.PortEntry,
) []metrics.PortEntry {
	for _, row := range rows {
		pid := int(row.OwningPid)
		if pid <= 0 {
			continue
		}
		name := resolveRadarProcName(pidNames, pid)
		localPort := Ntohs(row.LocalPort)
		switch row.State {
		case MibTcpStateListen:
			if localPort <= 0 {
				continue
			}
			key := fmt.Sprintf("TCP:%d:%d", localPort, pid)
			if _, dup := seenPort[key]; dup {
				continue
			}
			seenPort[key] = struct{}{}
			ports = append(ports, metrics.PortEntry{
				Protocol: "TCP", LocalAddr: fmt.Sprintf("%s:%d", Ipv4FromUint32(row.LocalAddr), localPort),
				Port: localPort, State: "LISTENING", PID: pid, ProcessName: name,
			})
		case mibTcpStateEstab:
			remIP := Ipv4FromUint32(row.RemoteAddr)
			if remIP == "127.0.0.1" || remIP == "0.0.0.0" {
				continue
			}
			recordActiveTCPConn(aggByName, name, pid, fmt.Sprintf("%s:%d", remIP, Ntohs(row.RemotePort)))
		}
	}
	return ports
}

func appendTCP6RadarRows(
	rows []MibTcp6RowOwnerPid,
	pidNames map[uint32]string,
	aggByName map[string]*tcpConnAgg,
	seenPort map[string]struct{},
	ports []metrics.PortEntry,
) []metrics.PortEntry {
	for _, row := range rows {
		pid := int(row.OwningPid)
		if pid <= 0 {
			continue
		}
		name := resolveRadarProcName(pidNames, pid)
		localPort := Ntohs(row.LocalPort)
		if row.State == MibTcpStateListen && localPort > 0 {
			key := fmt.Sprintf("TCP:%d:%d", localPort, pid)
			if _, dup := seenPort[key]; dup {
				continue
			}
			seenPort[key] = struct{}{}
			ports = append(ports, metrics.PortEntry{
				Protocol: "TCP", LocalAddr: fmt.Sprintf("[%s]:%d", net.IP(row.LocalAddr[:]).String(), localPort),
				Port: localPort, State: "LISTENING", PID: pid, ProcessName: name,
			})
		} else if row.State == mibTcpStateEstab {
			remIP := net.IP(row.RemoteAddr[:])
			if remIP.IsLoopback() || remIP.IsUnspecified() {
				continue
			}
			recordActiveTCPConn(aggByName, name, pid, fmt.Sprintf("[%s]:%d", remIP.String(), Ntohs(row.RemotePort)))
		}
	}
	return ports
}

func recordActiveTCPConn(aggByName map[string]*tcpConnAgg, name string, pid int, remoteHint string) {
	cur := aggByName[name]
	if cur == nil {
		cur = &tcpConnAgg{samplePID: pid, remoteHint: remoteHint}
		aggByName[name] = cur
	}
	cur.count++
}

func ReadExtendedTcp4Rows() []MibTcpRowOwnerPid {
	var size uint32
	_, _, _ = procGetExtendedTcpTable.Call(0, uintptr(unsafe.Pointer(&size)), 0, afInet, tcpTableOwnerPidAll, 0)
	if size < 4 || size > 16*1024*1024 {
		return nil
	}
	buf := make([]byte, size)
	ret, _, _ := procGetExtendedTcpTable.Call(
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, afInet, tcpTableOwnerPidAll, 0,
	)
	if ret != 0 {
		return nil
	}
	num := int(*(*uint32)(unsafe.Pointer(&buf[0])))
	rowSize := int(unsafe.Sizeof(MibTcpRowOwnerPid{}))
	if num <= 0 || 4+num*rowSize > len(buf) {
		return nil
	}
	rows := unsafe.Slice((*MibTcpRowOwnerPid)(unsafe.Pointer(&buf[4])), num)
	out := make([]MibTcpRowOwnerPid, num)
	copy(out, rows)
	return out
}

func ReadExtendedTcp6Rows() []MibTcp6RowOwnerPid {
	var size uint32
	_, _, _ = procGetExtendedTcpTable.Call(0, uintptr(unsafe.Pointer(&size)), 0, afInet6, tcpTableOwnerPidAll, 0)
	if size < 4 || size > 16*1024*1024 {
		return nil
	}
	buf := make([]byte, size)
	ret, _, _ := procGetExtendedTcpTable.Call(
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, afInet6, tcpTableOwnerPidAll, 0,
	)
	if ret != 0 {
		return nil
	}
	num := int(*(*uint32)(unsafe.Pointer(&buf[0])))
	rowSize := int(unsafe.Sizeof(MibTcp6RowOwnerPid{}))
	if num <= 0 || 4+num*rowSize > len(buf) {
		return nil
	}
	rows := unsafe.Slice((*MibTcp6RowOwnerPid)(unsafe.Pointer(&buf[4])), num)
	out := make([]MibTcp6RowOwnerPid, num)
	copy(out, rows)
	return out
}

func snapshotProcessNames() map[uint32]string {
	m := process.SnapshotProcessMetrics(450 * time.Millisecond)
	out := make(map[uint32]string, len(m)+2)
	out[0] = "System Idle"
	out[4] = "System"
	for _, item := range m {
		if item.Name != "" {
			out[item.PID] = item.Name
		}
	}
	return out
}

func Ipv4FromUint32(v uint32) string {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	return fmt.Sprintf("%d.%d.%d.%d", b[0], b[1], b[2], b[3])
}

func Ntohs(port uint32) int {
	p := uint16(port)
	return int((p>>8)&0xff | (p&0xff)<<8)
}

var _ [56]byte = [unsafe.Sizeof(mibIpForwardRow{})]byte{}
var _ [24]byte = [unsafe.Sizeof(MibTcpRowOwnerPid{})]byte{}
var _ [56]byte = [unsafe.Sizeof(MibTcp6RowOwnerPid{})]byte{}
