package systools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
	_ "motehalo/backend/internal/feature/systools/locales"
	"motehalo/backend/internal/feature/systools/metrics"
	"motehalo/backend/internal/feature/systools/radar"
)

const (
	systoolsNamespace      = "systools"
	legacySysGeekNamespace = "sysgeek"
	hostsProfilesKey       = "hosts_profiles"
	taskbarConfigKey       = "taskbar_monitor_config"
	maxMetricsHistory      = 60
	trayToggleTaskbarID    = "systools.toggle_taskbar_monitor"
)

// TaskbarMonitorSnapshot 描述「任务栏网速与 AI 额度」工作台的一次性完整快照。
type TaskbarMonitorSnapshot struct {
	State    contract.TaskbarMonitorState    `json:"state"`
	Latest   contract.SystemMetricsSample    `json:"latest"`
	History  []contract.SystemMetricsSample  `json:"history"`
	Adapters []NetworkAdapterInfo            `json:"adapters"`
	AIQuota  contract.TaskbarAIQuotaSnapshot `json:"aiQuota"`
}

// RPCHostDeps 由 background 组合根注入，避免 systools 反向依赖 desktophost 或 mygo。
type RPCHostDeps struct {
	TaskbarHost        contract.TaskbarMonitorHost
	UnlockerHost       contract.FileUnlockerWindowHost
	AIQuotaProvider    func() contract.TaskbarAIQuotaSnapshot
	BaseURL            func() string
	FocusMainWindow    func() error
	NavigateMainWindow func(route string, subTab string) error
	HidePopover        func()
}

type Runtime struct {
	mu              sync.RWMutex
	paths           foundation.AppPaths
	store           *persistence.Store
	logger          *logging.Logger
	broadcast       func(topic string, payload any)
	collector       *metrics.Collector
	perfCollector   *radar.PerfCollector
	taskbarHost     contract.TaskbarMonitorHost
	unlockerHost    contract.FileUnlockerWindowHost
	aiQuotaProvider func() contract.TaskbarAIQuotaSnapshot
	baseURL         func() string
	focusMainWin    func() error
	navigateMainWin func(route string, subTab string) error
	hidePopover     func()
	taskbarCfg      contract.TaskbarMonitorConfig
	history         []contract.SystemMetricsSample
	hostsProfiles   []HostsProfile
	stopCh          chan struct{}
	stopOnce        sync.Once
}

func NewRuntime(
	paths foundation.AppPaths,
	store *persistence.Store,
	logger *logging.Logger,
	broadcast func(topic string, payload any),
) *Runtime {
	r := &Runtime{
		paths:         paths,
		store:         store,
		logger:        logger,
		broadcast:     broadcast,
		collector:     metrics.NewCollector(),
		perfCollector: radar.NewPerfCollector(),
		taskbarCfg:    contract.DefaultTaskbarMonitorConfig(),
		history:       make([]contract.SystemMetricsSample, 0, maxMetricsHistory),
		hostsProfiles: make([]HostsProfile, 0),
		stopCh:        make(chan struct{}),
	}
	r.loadHostsProfilesWithMigration()
	r.loadTaskbarConfig()
	// 初始热身采样，避免首次展示 0s 无数据
	first := r.collector.Sample(r.taskbarCfg.AdapterName)
	r.history = append(r.history, first)
	go r.metricsLoop()
	return r
}

// BindHostDeps 绑定原生桌面任务栏叠加窗与独立文件解锁窗宿主。
func (r *Runtime) BindHostDeps(deps RPCHostDeps) {
	r.mu.Lock()
	r.taskbarHost = deps.TaskbarHost
	r.unlockerHost = deps.UnlockerHost
	r.aiQuotaProvider = deps.AIQuotaProvider
	r.baseURL = deps.BaseURL
	r.focusMainWin = deps.FocusMainWindow
	r.navigateMainWin = deps.NavigateMainWindow
	r.hidePopover = deps.HidePopover
	cfg := r.taskbarCfg
	latest := r.latestSampleLocked()
	r.mu.Unlock()

	if deps.TaskbarHost != nil {
		deps.TaskbarHost.SetConfigChangedCallback(func(next contract.TaskbarMonitorConfig) {
			r.handleHostConfigChanged(next)
		})
		deps.TaskbarHost.SetOpenSettingsCallback(func() {
			r.handleOpenTaskbarSettings()
		})
		deps.TaskbarHost.PushSample(latest)
		if deps.AIQuotaProvider != nil {
			deps.TaskbarHost.PushAIQuota(deps.AIQuotaProvider())
		}
		if cfg.Enabled && cfg.AutoStart && foundation.IsDesktopNativeReady() {
			_, _ = deps.TaskbarHost.ApplyConfig(cfg)
		}
	}
}

// OnDesktopNativeReady 在 mygo 桌面原生运行时与 DPI 感知初始化完成后自动拉起任务栏融合条。
func (r *Runtime) OnDesktopNativeReady() {
	r.mu.RLock()
	cfg := r.taskbarCfg
	host := r.taskbarHost
	latest := r.latestSampleLocked()
	quotaFn := r.aiQuotaProvider
	r.mu.RUnlock()
	if host == nil {
		return
	}
	host.NotifyNativeReady()
	host.PushSample(latest)
	if quotaFn != nil {
		host.PushAIQuota(quotaFn())
	}
	if cfg.Enabled && cfg.AutoStart {
		if st, err := host.ApplyConfig(cfg); err == nil {
			r.emit("systools.taskbarState", st)
		}
	}
}

// NotifyAIQuotaUpdated 接收来自组合根的 AI 额度快照更新，实时推送到任务栏与设置页预览。
func (r *Runtime) NotifyAIQuotaUpdated(snap contract.TaskbarAIQuotaSnapshot) {
	r.mu.RLock()
	host := r.taskbarHost
	r.mu.RUnlock()
	if host != nil {
		host.PushAIQuota(snap)
	}
	r.emit("systools.taskbarQuota", snap)
}

func (r *Runtime) emit(topic string, payload any) {
	if r.broadcast != nil {
		r.broadcast(topic, payload)
	}
}

func (r *Runtime) handleHostConfigChanged(next contract.TaskbarMonitorConfig) {
	norm := contract.NormalizeTaskbarMonitorConfig(next)
	r.mu.Lock()
	r.taskbarCfg = norm
	_ = r.saveTaskbarConfigLocked(context.Background())
	host := r.taskbarHost
	r.mu.Unlock()

	st := r.TaskbarState()
	if host != nil {
		st = host.State()
	}
	r.emit("systools.taskbarState", st)
}

func (r *Runtime) handleOpenTaskbarSettings() {
	_ = r.OpenMainTool("taskbar-monitor")
}

func (r *Runtime) metricsLoop() {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.stopCh:
			return
		case <-ticker.C:
			r.mu.RLock()
			adapter := r.taskbarCfg.AdapterName
			host := r.taskbarHost
			r.mu.RUnlock()

			sample := r.collector.Sample(adapter)

			r.mu.Lock()
			if len(r.history) >= maxMetricsHistory {
				copy(r.history, r.history[1:])
				r.history[len(r.history)-1] = sample
			} else {
				r.history = append(r.history, sample)
			}
			r.mu.Unlock()

			if host != nil {
				host.PushSample(sample)
			}
			r.emit("systools.metrics", sample)
		}
	}
}

func (r *Runtime) latestSampleLocked() contract.SystemMetricsSample {
	if len(r.history) == 0 {
		return contract.SystemMetricsSample{}
	}
	return r.history[len(r.history)-1]
}

// TaskbarState 返回当前任务栏网速悬浮条运行状态。
func (r *Runtime) TaskbarState() contract.TaskbarMonitorState {
	r.mu.RLock()
	cfg := r.taskbarCfg
	host := r.taskbarHost
	r.mu.RUnlock()
	if host != nil {
		st := host.State()
		st.Config = cfg
		return st
	}
	return contract.TaskbarMonitorState{
		Config:    cfg,
		Visible:   false,
		Supported: false,
	}
}

// TaskbarSnapshot 返回完整状态、实时采样、历史序列、网卡清单与当前 AI 额度快照。
func (r *Runtime) TaskbarSnapshot() TaskbarMonitorSnapshot {
	st := r.TaskbarState()
	r.mu.RLock()
	hist := make([]contract.SystemMetricsSample, len(r.history))
	copy(hist, r.history)
	latest := r.latestSampleLocked()
	quotaFn := r.aiQuotaProvider
	r.mu.RUnlock()
	var aiQuota contract.TaskbarAIQuotaSnapshot
	if quotaFn != nil {
		aiQuota = quotaFn()
	}
	return TaskbarMonitorSnapshot{
		State:    st,
		Latest:   latest,
		History:  hist,
		Adapters: r.collector.ListAdapters(),
		AIQuota:  aiQuota,
	}
}

// SetTaskbarConfig 更新并持久化任务栏网速条配置，立即同步到 Win32 原生叠加窗。
func (r *Runtime) SetTaskbarConfig(ctx context.Context, next contract.TaskbarMonitorConfig) (contract.TaskbarMonitorState, error) {
	norm := contract.NormalizeTaskbarMonitorConfig(next)
	r.mu.Lock()
	r.taskbarCfg = norm
	err := r.saveTaskbarConfigLocked(ctx)
	host := r.taskbarHost
	latest := r.latestSampleLocked()
	r.mu.Unlock()
	if err != nil {
		return r.TaskbarState(), err
	}

	var st contract.TaskbarMonitorState
	if host != nil {
		host.PushSample(latest)
		st, err = host.ApplyConfig(norm)
		if err != nil {
			return st, err
		}
	} else {
		st = contract.TaskbarMonitorState{Config: norm}
	}
	r.emit("systools.taskbarState", st)
	return st, nil
}

// OpenUnlockerWindow 拉起独立精巧文件解锁窗并推送目标路径。
func (r *Runtime) OpenUnlockerWindow(targetPath string) error {
	clean := strings.TrimSpace(targetPath)
	r.mu.RLock()
	host := r.unlockerHost
	baseURLFn := r.baseURL
	hidePop := r.hidePopover
	r.mu.RUnlock()
	if hidePop != nil {
		hidePop()
	}
	if host == nil {
		if clean != "" {
			r.emit("systools.unlockerTarget", map[string]string{"targetPath": clean})
		}
		return nil
	}
	base := ""
	if baseURLFn != nil {
		base = baseURLFn()
	}
	return host.OpenUnlocker(base, clean)
}

// CloseUnlockerWindow 关闭独立文件解锁弹窗。
func (r *Runtime) CloseUnlockerWindow() {
	r.mu.RLock()
	host := r.unlockerHost
	r.mu.RUnlock()
	if host != nil {
		host.CloseUnlocker()
	}
}

// NotifyUnlockerTarget 广播目标路径变更至已开启的独立文件解锁弹窗。
func (r *Runtime) NotifyUnlockerTarget(targetPath string) {
	clean := strings.TrimSpace(targetPath)
	if clean != "" {
		r.emit("systools.unlockerTarget", map[string]string{"targetPath": clean})
	}
}

// TrayContribution 实现 contract.TrayContributor，向系统托盘贡献任务栏网速条快捷开关。
func (r *Runtime) TrayContribution() contract.TrayContribution {
	st := r.TaskbarState()
	if !st.Supported {
		return contract.TrayContribution{}
	}
	return contract.TrayContribution{
		Items: []contract.TrayMenuItemSpec{
			{
				ID:       trayToggleTaskbarID,
				Label:    i18n.T("systools.taskbarCapsuleTitle"),
				Checked:  st.Config.Enabled,
				ActionID: trayToggleTaskbarID,
			},
		},
	}
}

func (r *Runtime) HandleTrayAction(ctx context.Context, actionID string) (bool, error) {
	if actionID != trayToggleTaskbarID {
		return false, nil
	}
	r.mu.RLock()
	cfg := r.taskbarCfg
	r.mu.RUnlock()
	cfg.Enabled = !cfg.Enabled
	_, err := r.SetTaskbarConfig(ctx, cfg)
	return true, err
}

func (r *Runtime) loadTaskbarConfig() {
	if r.store == nil {
		return
	}
	raw, ok, err := r.store.GetDocument(context.Background(), systoolsNamespace, taskbarConfigKey)
	if err == nil && ok && strings.TrimSpace(raw) != "" {
		var cfg contract.TaskbarMonitorConfig
		if json.Unmarshal([]byte(raw), &cfg) == nil {
			r.taskbarCfg = contract.NormalizeTaskbarMonitorConfig(cfg)
		}
	}
}

func (r *Runtime) saveTaskbarConfigLocked(ctx context.Context) error {
	if r.store == nil {
		return nil
	}
	raw, err := json.Marshal(r.taskbarCfg)
	if err != nil {
		return err
	}
	return r.store.PutDocument(ctx, systoolsNamespace, taskbarConfigKey, string(raw), time.Now().UnixMilli())
}

// loadHostsProfilesWithMigration 加载 Hosts 方案库；若新命名空间为空则自动无损迁移旧 sysgeek 数据。
func (r *Runtime) loadHostsProfilesWithMigration() {
	if r.store == nil {
		return
	}
	ctx := context.Background()
	raw, ok, err := r.store.GetDocument(ctx, systoolsNamespace, hostsProfilesKey)
	if err == nil && ok && strings.TrimSpace(raw) != "" {
		var list []HostsProfile
		if json.Unmarshal([]byte(raw), &list) == nil {
			r.hostsProfiles = list
			return
		}
	}
	legacyRaw, legacyOK, legacyErr := r.store.GetDocument(ctx, legacySysGeekNamespace, hostsProfilesKey)
	if legacyErr == nil && legacyOK && strings.TrimSpace(legacyRaw) != "" {
		var list []HostsProfile
		if json.Unmarshal([]byte(legacyRaw), &list) == nil && len(list) > 0 {
			r.hostsProfiles = list
			_ = r.saveHostsProfilesLocked(ctx)
		}
	}
}

func (r *Runtime) saveHostsProfilesLocked(ctx context.Context) error {
	if r.store == nil {
		return nil
	}
	raw, err := json.Marshal(r.hostsProfiles)
	if err != nil {
		return err
	}
	return r.store.PutDocument(ctx, systoolsNamespace, hostsProfilesKey, string(raw), time.Now().UnixMilli())
}

func (r *Runtime) HostsSnapshot() HostsSnapshot {
	sysPath, content, _ := ReadSystemHosts()
	r.mu.RLock()
	profs := make([]HostsProfile, len(r.hostsProfiles))
	copy(profs, r.hostsProfiles)
	r.mu.RUnlock()
	return HostsSnapshot{
		SystemPath:    sysPath,
		SystemContent: content,
		Profiles:      profs,
	}
}

func (r *Runtime) UpsertHostsProfile(ctx context.Context, prof HostsProfile) (HostsSnapshot, error) {
	prof.Name = strings.TrimSpace(prof.Name)
	if prof.Name == "" {
		return r.HostsSnapshot(), fmt.Errorf("%s", i18n.T("systools.emptyHostsProfileName"))
	}
	prof.UpdatedAt = time.Now().UnixMilli()
	r.mu.Lock()
	idx := -1
	if prof.ID != "" {
		for i := range r.hostsProfiles {
			if r.hostsProfiles[i].ID == prof.ID {
				idx = i
				break
			}
		}
	}
	if idx >= 0 {
		r.hostsProfiles[idx] = prof
	} else {
		prof.ID = fmt.Sprintf("hosts_%d", time.Now().UnixNano())
		r.hostsProfiles = append(r.hostsProfiles, prof)
	}
	err := r.saveHostsProfilesLocked(ctx)
	r.mu.Unlock()
	return r.HostsSnapshot(), err
}

func (r *Runtime) DeleteHostsProfile(ctx context.Context, id string) (HostsSnapshot, error) {
	r.mu.Lock()
	next := make([]HostsProfile, 0, len(r.hostsProfiles))
	for _, p := range r.hostsProfiles {
		if p.ID != id {
			next = append(next, p)
		}
	}
	r.hostsProfiles = next
	err := r.saveHostsProfilesLocked(ctx)
	r.mu.Unlock()
	return r.HostsSnapshot(), err
}

func (r *Runtime) ComposeEnabledHosts() string {
	r.mu.RLock()
	profs := append([]HostsProfile(nil), r.hostsProfiles...)
	r.mu.RUnlock()
	var b strings.Builder
	b.WriteString("# Managed by MoteHalo Hosts Studio\n127.0.0.1 localhost\n::1 localhost\n")
	for _, p := range profs {
		if !p.Enabled {
			continue
		}
		b.WriteString("\n# >>> MOTEHALO PROFILE: " + p.Name + "\n")
		b.WriteString(strings.TrimSpace(p.Content))
		b.WriteString("\n# <<< MOTEHALO PROFILE: " + p.Name + "\n")
	}
	return b.String()
}

func (r *Runtime) Shutdown(_ context.Context) error {
	r.stopOnce.Do(func() {
		close(r.stopCh)
	})
	r.mu.RLock()
	tb := r.taskbarHost
	ul := r.unlockerHost
	r.mu.RUnlock()
	if tb != nil {
		tb.Close()
	}
	if ul != nil {
		ul.CloseUnlocker()
	}
	return nil
}
