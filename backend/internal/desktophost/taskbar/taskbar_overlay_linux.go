//go:build linux

package taskbar

import (
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/desktophost/taskbar/overlay"
)

const linuxTrayMenuMinRefreshInterval = 5 * time.Second

// TaskbarOverlayManager 在 Linux 上复用单一主托盘：
// 1s 系统指标仅原地刷新 Tooltip（零菜单重建，绝不打断用户点击展开的托盘菜单）；
// 菜单项仅在 AI 配额摘要变更且满足节流间隔时按需更新。
type TaskbarOverlayManager struct {
	mu                 sync.Mutex
	headlessSim        bool
	nativeReady        bool
	cfg                contract.TaskbarMonitorConfig
	sample             contract.SystemMetricsSample
	quota              contract.TaskbarAIQuotaSnapshot
	selectedPlatform   string
	sharedTray         SharedTrayHost
	lastMenuHeader     string
	lastMenuRefreshAt  time.Time
	onPlatformSelected func(platform string)
	onConfigChanged    func(contract.TaskbarMonitorConfig)
	onOpenSettings     func()
	quotaMenuProvider  func() contract.TrayContribution
	trayActionHandler  func(actionID string)
	onOpenPopover      func(contract.TaskbarAnchorRect, contract.TaskbarPopoverTarget)
}

func NewTaskbarOverlayManager(headlessSim bool) *TaskbarOverlayManager {
	return &TaskbarOverlayManager{
		headlessSim: headlessSim,
		cfg:         contract.DefaultTaskbarMonitorConfig(),
	}
}

// AttachSharedTrayController 将 Linux 监控摘要与悬浮卡入口绑定至单一主托盘，消除双图标冲突。
func (m *TaskbarOverlayManager) AttachSharedTrayController(tc SharedTrayHost) {
	if m == nil || tc == nil {
		return
	}
	m.mu.Lock()
	m.sharedTray = tc
	ready := m.nativeReady
	headless := m.headlessSim
	m.mu.Unlock()

	tc.SetMenuPrefixProvider(m.buildMonitorMenuItems)
	if ready && !headless {
		m.reconcileIndicator(true)
	}
}

func (m *TaskbarOverlayManager) State() contract.TaskbarMonitorState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return contract.TaskbarMonitorState{
		Config:    m.cfg,
		Visible:   m.cfg.Enabled && (m.sharedTray != nil || m.headlessSim),
		Supported: true,
	}
}

func (m *TaskbarOverlayManager) ApplyConfig(cfg contract.TaskbarMonitorConfig) (contract.TaskbarMonitorState, error) {
	norm := contract.NormalizeTaskbarMonitorConfig(cfg)
	m.mu.Lock()
	m.cfg = norm
	ready := m.nativeReady
	headless := m.headlessSim
	m.mu.Unlock()
	if ready && !headless {
		m.reconcileIndicator(true)
	}
	return m.State(), nil
}

func (m *TaskbarOverlayManager) NotifyNativeReady() {
	m.mu.Lock()
	m.nativeReady = true
	headless := m.headlessSim
	m.mu.Unlock()
	if !headless {
		m.reconcileIndicator(true)
	}
}

func (m *TaskbarOverlayManager) PushSample(sample contract.SystemMetricsSample) {
	m.mu.Lock()
	m.sample = sample
	m.mu.Unlock()
	// 1s 实时网速与 CPU 采样仅更新 Tooltip，绝不重建 DBusMenu 打断用户点击
	m.refreshTooltipOnly()
}

func (m *TaskbarOverlayManager) PushAIQuota(snap contract.TaskbarAIQuotaSnapshot) {
	m.mu.Lock()
	m.quota = snap
	m.mu.Unlock()
	m.reconcileIndicator(false)
}

func (m *TaskbarOverlayManager) SelectPlatform(platform string) {
	clean := strings.ToLower(strings.TrimSpace(platform))
	m.mu.Lock()
	m.selectedPlatform = clean
	m.mu.Unlock()
	m.reconcileIndicator(true)
}

func (m *TaskbarOverlayManager) SetPlatformSelectedCallback(fn func(platform string)) {
	m.mu.Lock()
	m.onPlatformSelected = fn
	m.mu.Unlock()
}

func (m *TaskbarOverlayManager) SetConfigChangedCallback(fn func(contract.TaskbarMonitorConfig)) {
	m.mu.Lock()
	m.onConfigChanged = fn
	m.mu.Unlock()
}

func (m *TaskbarOverlayManager) SetOpenSettingsCallback(fn func()) {
	m.mu.Lock()
	m.onOpenSettings = fn
	m.mu.Unlock()
}

func (m *TaskbarOverlayManager) SetQuotaMenuProvider(fn func() contract.TrayContribution) {
	m.mu.Lock()
	m.quotaMenuProvider = fn
	m.mu.Unlock()
}

func (m *TaskbarOverlayManager) SetTrayActionHandler(fn func(actionID string)) {
	m.mu.Lock()
	m.trayActionHandler = fn
	m.mu.Unlock()
}

func (m *TaskbarOverlayManager) SetOpenPopoverCallback(fn func(contract.TaskbarAnchorRect, contract.TaskbarPopoverTarget)) {
	m.mu.Lock()
	m.onOpenPopover = fn
	m.mu.Unlock()
}

func (m *TaskbarOverlayManager) openFloatingCard(kind string) {
	m.mu.Lock()
	cb := m.onOpenPopover
	plat := m.selectedPlatform
	m.mu.Unlock()
	if cb != nil {
		cb(contract.TaskbarAnchorRect{}, contract.TaskbarPopoverTarget{Kind: kind, Platform: plat})
	}
}

func (m *TaskbarOverlayManager) refreshTooltipOnly() {
	m.mu.Lock()
	tc := m.sharedTray
	cfg := m.cfg
	sample := m.sample
	snap := m.quota
	plat := m.selectedPlatform
	m.mu.Unlock()
	if tc == nil || !cfg.Enabled {
		return
	}
	tc.SetToolTip(overlay.FormatLinuxStatusTooltip(cfg, sample, snap, plat))
}

func (m *TaskbarOverlayManager) reconcileIndicator(forceMenu bool) {
	m.mu.Lock()
	tc := m.sharedTray
	cfg := m.cfg
	sample := m.sample
	snap := m.quota
	plat := m.selectedPlatform
	prevHeader := m.lastMenuHeader
	lastAt := m.lastMenuRefreshAt
	m.mu.Unlock()
	if tc == nil {
		return
	}
	if !cfg.Enabled {
		if forceMenu {
			tc.RequestMenuRefresh()
		}
		return
	}
	tc.SetToolTip(overlay.FormatLinuxStatusTooltip(cfg, sample, snap, plat))
	header := overlay.FormatCompactMenuBarTitle(cfg, contract.SystemMetricsSample{}, snap, plat)
	now := time.Now()
	if forceMenu || (header != prevHeader && now.Sub(lastAt) >= linuxTrayMenuMinRefreshInterval) {
		m.mu.Lock()
		m.lastMenuHeader = header
		m.lastMenuRefreshAt = now
		m.mu.Unlock()
		tc.RequestMenuRefresh()
	}
}

func (m *TaskbarOverlayManager) buildMonitorMenuItems() []*mygo.MenuItem {
	m.mu.Lock()
	enabled := m.cfg.Enabled
	cfg := m.cfg
	snap := m.quota
	plat := m.selectedPlatform
	onSettings := m.onOpenSettings
	m.mu.Unlock()
	if !enabled {
		return nil
	}
	items := []*mygo.MenuItem{
		{Label: overlay.FormatCompactMenuBarTitle(cfg, contract.SystemMetricsSample{}, snap, plat), Disabled: true},
		{Label: i18n.T("taskbar.linux.openAI"), Click: func(_ *mygo.MenuItem, _ *mygo.Window) { go m.openFloatingCard("ai") }},
		{Label: i18n.T("taskbar.linux.openNet"), Click: func(_ *mygo.MenuItem, _ *mygo.Window) { go m.openFloatingCard("net") }},
		{Label: i18n.T("taskbar.linux.openPerf"), Click: func(_ *mygo.MenuItem, _ *mygo.Window) { go m.openFloatingCard("perf") }},
	}
	if onSettings != nil {
		items = append(items, &mygo.MenuItem{
			Label: i18n.T("taskbar.linux.settings"),
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) { go onSettings() },
		})
	}
	return items
}

func (m *TaskbarOverlayManager) Close() {
	m.mu.Lock()
	tc := m.sharedTray
	m.sharedTray = nil
	m.cfg.Enabled = false
	m.mu.Unlock()
	if tc != nil {
		tc.SetMenuPrefixProvider(nil)
	}
}
