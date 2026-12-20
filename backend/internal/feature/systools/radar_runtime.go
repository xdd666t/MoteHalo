package systools

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/systools/radar"
)

// OpenMainTool 收起任务栏浮窗，唤起主窗并直达系统工具指定子页面。
func (r *Runtime) OpenMainTool(tool string) error {
	clean := strings.TrimSpace(tool)
	if clean == "" {
		clean = "taskbar-monitor"
	}
	r.mu.RLock()
	navMain := r.navigateMainWin
	focus := r.focusMainWin
	hidePop := r.hidePopover
	r.mu.RUnlock()
	if hidePop != nil {
		hidePop()
	}
	if navMain != nil {
		return navMain("systools", clean)
	}
	if focus != nil {
		if err := focus(); err != nil {
			return err
		}
	}
	r.emit("systools.navigateTool", map[string]string{"tool": clean})
	return nil
}

// HideTaskbarPopover 请求收起当前可见的任务栏浮窗。
func (r *Runtime) HideTaskbarPopover() {
	r.mu.RLock()
	hidePop := r.hidePopover
	r.mu.RUnlock()
	if hidePop != nil {
		hidePop()
	}
}

// NetworkRadarSnapshot 返回任务栏「网络雷达」浮窗所需的全量实时快照。
func (r *Runtime) NetworkRadarSnapshot() NetworkRadarSnapshot {
	r.mu.RLock()
	cfg := r.taskbarCfg
	hist := make([]contract.SystemMetricsSample, len(r.history))
	copy(hist, r.history)
	latest := r.latestSampleLocked()
	profs := append([]HostsProfile(nil), r.hostsProfiles...)
	r.mu.RUnlock()

	var (
		adapters       []NetworkAdapterInfo
		activeAdapter  ActiveAdapterDetail
		proxy          SystemProxyStatus
		activeConns    []ProcessConnSummary
		listeningPorts []PortEntry
		wg             sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		adapters = r.collector.ListAdapters()
		activeAdapter = radar.ReadActiveAdapterDetail(cfg.AdapterName, adapters)
		proxy = radar.ReadSystemProxyStatus(adapters)
	}()
	go func() {
		defer wg.Done()
		activeConns, listeningPorts = radar.CollectFastTCPRadar()
	}()
	wg.Wait()
	peakUp, peakDown := ComputePeakSpeeds(hist)

	hostsSummaries := make([]HostsProfileSummary, 0, len(profs))
	for _, p := range profs {
		hostsSummaries = append(hostsSummaries, HostsProfileSummary{
			ID:         p.ID,
			Name:       p.Name,
			Enabled:    p.Enabled,
			EntryCount: CountHostsRules(p.Content),
		})
	}
	if activeConns == nil {
		activeConns = []ProcessConnSummary{}
	}
	if listeningPorts == nil {
		listeningPorts = []PortEntry{}
	}

	return NetworkRadarSnapshot{
		Latest:         latest,
		History:        hist,
		Unit:           cfg.Unit,
		AdapterName:    cfg.AdapterName,
		Adapters:       adapters,
		ActiveAdapter:  activeAdapter,
		Proxy:          proxy,
		SessionRxBytes: latest.SessionRxBytes,
		SessionTxBytes: latest.SessionTxBytes,
		PeakUpBps:      peakUp,
		PeakDownBps:    peakDown,
		ActiveConns:    activeConns,
		ListeningPorts: listeningPorts,
		HostsProfiles:  hostsSummaries,
		UpdatedAtMs:    time.Now().UnixMilli(),
	}
}

// ToggleHostsProfileAndApply 在任务栏浮窗内一键开关指定 Hosts 方案并立即合成写入系统 Hosts。
func (r *Runtime) ToggleHostsProfileAndApply(ctx context.Context, id string, enabled bool) (string, HostsSnapshot, error) {
	r.mu.Lock()
	found := false
	for i := range r.hostsProfiles {
		if r.hostsProfiles[i].ID == id {
			r.hostsProfiles[i].Enabled = enabled
			r.hostsProfiles[i].UpdatedAt = time.Now().UnixMilli()
			found = true
			break
		}
	}
	if !found {
		r.mu.Unlock()
		return "", r.HostsSnapshot(), fmt.Errorf("%s", i18n.T("systools.hostsProfileNotFound"))
	}
	if err := r.saveHostsProfilesLocked(ctx); err != nil {
		r.mu.Unlock()
		return "", r.HostsSnapshot(), err
	}
	r.mu.Unlock()

	content := r.ComposeEnabledHosts()
	msg, err := r.ApplyHostsContent(ctx, content)
	return msg, r.HostsSnapshot(), err
}

// PerfRadarSnapshot 返回任务栏「性能与进程」浮窗所需的全量实时快照。
func (r *Runtime) PerfRadarSnapshot(sortBy string) PerfRadarSnapshot {
	if sortBy != "cpu" {
		sortBy = "mem"
	}
	r.mu.RLock()
	hist := make([]contract.SystemMetricsSample, len(r.history))
	copy(hist, r.history)
	latest := r.latestSampleLocked()
	r.mu.RUnlock()

	perCore, totalProcs, groups, disks := r.perfCollector.Sample(sortBy)
	if perCore == nil {
		perCore = []float64{}
	}
	if groups == nil {
		groups = []ProcessGroupEntry{}
	}
	if disks == nil {
		disks = []DiskSpaceEntry{}
	}

	return PerfRadarSnapshot{
		Latest:         latest,
		History:        hist,
		LogicalCores:   runtime.NumCPU(),
		TotalProcesses: totalProcs,
		UptimeSec:      latest.UptimeSec,
		PerCoreCPU:     perCore,
		SortBy:         sortBy,
		ProcessGroups:  groups,
		Disks:          disks,
		UpdatedAtMs:    time.Now().UnixMilli(),
	}
}
