package radar

import (
	"context"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/systools/locales"
	"motehalo/backend/internal/feature/systools/metrics"
)

// ActiveAdapterDetail 描述当前主活跃网卡的身份与链路信息。
type ActiveAdapterDetail struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	IPv4        string `json:"ipv4"`
	Gateway     string `json:"gateway"`
	SpeedMbps   uint64 `json:"speedMbps"`
	Physical    bool   `json:"physical"`
	IsWireless  bool   `json:"isWireless"`
}

// SystemProxyStatus 描述本机系统代理与活跃 TUN/VPN 接管状态。
type SystemProxyStatus struct {
	Enabled       bool   `json:"enabled"`
	Server        string `json:"server"`
	Bypass        string `json:"bypass"`
	CanToggle     bool   `json:"canToggle"`
	ActiveTunName string `json:"activeTunName"`
}

// ProcessConnSummary 描述单个进程的活跃外部 TCP 连接聚合摘要。
type ProcessConnSummary struct {
	ProcessName string `json:"processName"`
	Count       int    `json:"count"`
	SamplePID   int    `json:"samplePid"`
	RemoteHint  string `json:"remoteHint"`
}

// HostsProfileSummary 描述可供任务栏网络浮窗快速勾选的 Hosts 方案精简项。
type HostsProfileSummary struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Enabled    bool   `json:"enabled"`
	EntryCount int    `json:"entryCount"`
}

// NetworkRadarSnapshot 描述点击任务栏网速区弹出的全能网络雷达浮窗快照。
type NetworkRadarSnapshot struct {
	Latest         contract.SystemMetricsSample   `json:"latest"`
	History        []contract.SystemMetricsSample `json:"history"`
	Unit           string                         `json:"unit"`
	AdapterName    string                         `json:"adapterName"`
	Adapters       []metrics.NetworkAdapterInfo           `json:"adapters"`
	ActiveAdapter  ActiveAdapterDetail            `json:"activeAdapter"`
	Proxy          SystemProxyStatus              `json:"proxy"`
	SessionRxBytes uint64                         `json:"sessionRxBytes"`
	SessionTxBytes uint64                         `json:"sessionTxBytes"`
	PeakUpBps      float64                        `json:"peakUpBps"`
	PeakDownBps    float64                        `json:"peakDownBps"`
	ActiveConns    []ProcessConnSummary           `json:"activeConns"`
	ListeningPorts []metrics.PortEntry                    `json:"listeningPorts"`
	HostsProfiles  []HostsProfileSummary          `json:"hostsProfiles"`
	UpdatedAtMs    int64                          `json:"updatedAtMs"`
}

// LatencyProbeItem 描述单个探测目标的 TCP 握手延迟结果。
type LatencyProbeItem struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Target    string `json:"target"`
	LatencyMs int    `json:"latencyMs"`
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
}

// LatencyProbeReport 描述一次按需网络延迟探测结果。
type LatencyProbeReport struct {
	Items     []LatencyProbeItem `json:"items"`
	CheckedAt int64              `json:"checkedAt"`
}

// DetectTunAdapterName 从已发现的网卡列表中识别处于 UP 状态的 TUN/VPN 虚拟接口。
func DetectTunAdapterName(adapters []metrics.NetworkAdapterInfo) string {
	tunHints := []string{"clash", "mihomo", "sing-box", "wintun", "wireguard", "tailscale", "zerotier", "openvpn", "meta", "flclash", "nekobox"}
	for _, a := range adapters {
		if !a.Up {
			continue
		}
		low := strings.ToLower(a.Name + " " + a.Description)
		for _, hint := range tunHints {
			if strings.Contains(low, hint) {
				return a.Name
			}
		}
	}
	return ""
}

// CountHostsRules 统计单份 Hosts 文本中的有效映射规则行数（跳过空行与注释）。
func CountHostsRules(content string) int {
	n := 0
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if len(strings.Fields(trimmed)) >= 2 {
			n++
		}
	}
	return n
}

// ComputePeakSpeeds 计算历史采样序列中的上/下行峰值速率。
func ComputePeakSpeeds(history []contract.SystemMetricsSample) (peakUp, peakDown float64) {
	for _, s := range history {
		if s.UploadBps > peakUp {
			peakUp = s.UploadBps
		}
		if s.DownloadBps > peakDown {
			peakDown = s.DownloadBps
		}
	}
	return peakUp, peakDown
}

// ProbeNetworkLatency 并发对默认网关、国内节点与国际节点执行轻量 TCP 握手延迟探测（无后台常驻流量）。
func ProbeNetworkLatency(ctx context.Context, gatewayIP string) LatencyProbeReport {
	type probeSpec struct {
		id         string
		label      string
		targets    []string
		acceptRefu bool
	}

	specs := make([]probeSpec, 0, 3)
	if gw := strings.TrimSpace(gatewayIP); gw != "" {
		specs = append(specs, probeSpec{
			id:         "gateway",
			label:      i18n.T("systools.gateway"),
			targets:    []string{net.JoinHostPort(gw, "53"), net.JoinHostPort(gw, "80")},
			acceptRefu: true,
		})
	}
	specs = append(specs,
		probeSpec{
			id:      "cn",
			label:   i18n.T("systools.domestic"),
			targets: []string{"223.5.5.5:53", "119.29.29.29:53"},
		},
		probeSpec{
			id:      "global",
			label:   i18n.T("systools.international"),
			targets: []string{"1.1.1.1:443", "8.8.8.8:53"},
		},
	)

	results := make([]LatencyProbeItem, len(specs))
	var wg sync.WaitGroup
	for i, sp := range specs {
		wg.Add(1)
		go func(idx int, spec probeSpec) {
			defer wg.Done()
			results[idx] = runTCPProbe(ctx, spec.id, spec.label, spec.targets, spec.acceptRefu)
		}(i, sp)
	}
	wg.Wait()

	return LatencyProbeReport{
		Items:     results,
		CheckedAt: time.Now().UnixMilli(),
	}
}

func runTCPProbe(ctx context.Context, id, label string, targets []string, acceptRefused bool) LatencyProbeItem {
	dialer := &net.Dialer{Timeout: 1500 * time.Millisecond}
	var lastErr string
	for _, target := range targets {
		start := time.Now()
		conn, err := dialer.DialContext(ctx, "tcp", target)
		elapsed := int(time.Since(start).Milliseconds())
		if elapsed < 1 {
			elapsed = 1
		}
		if err == nil {
			_ = conn.Close()
			return LatencyProbeItem{
				ID:        id,
				Label:     label,
				Target:    target,
				LatencyMs: elapsed,
				OK:        true,
			}
		}
		low := strings.ToLower(err.Error())
		// 局域网网关主动拒绝连接（RST）说明数据包已往返网关，可视作链路可达
		if acceptRefused && (strings.Contains(low, "refused") || strings.Contains(low, "actively refused")) {
			return LatencyProbeItem{
				ID:        id,
				Label:     label,
				Target:    target,
				LatencyMs: elapsed,
				OK:        true,
			}
		}
		lastErr = i18n.T("systools.timeout")
	}
	return LatencyProbeItem{
		ID:        id,
		Label:     label,
		Target:    targets[0],
		LatencyMs: -1,
		OK:        false,
		Error:     lastErr,
	}
}

//nolint:unused // invoked by network_radar_windows.go on Windows builds
func sortActiveConnSummaries(list []ProcessConnSummary, limit int) []ProcessConnSummary {
	sort.Slice(list, func(i, j int) bool {
		if list[i].Count != list[j].Count {
			return list[i].Count > list[j].Count
		}
		return strings.ToLower(list[i].ProcessName) < strings.ToLower(list[j].ProcessName)
	})
	if limit > 0 && len(list) > limit {
		return list[:limit]
	}
	return list
}
