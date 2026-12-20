//go:build darwin

package taskbar

import (
	"strings"
	"sync"

	"github.com/egoist/mygo"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/desktophost/taskbar/overlay"
)

// TaskbarOverlayManager 在 macOS 上复用单一主托盘状态项实时展示精简 AI 额度与网速，
// 避免在顶部菜单栏出现双 MoteHalo 图标；点击状态项直接弹出复用前端的快捷切号浮窗。
type TaskbarOverlayManager struct {
	mu                 sync.Mutex
	headlessSim        bool
	nativeReady        bool
	cfg                contract.TaskbarMonitorConfig
	sample             contract.SystemMetricsSample
	quota              contract.TaskbarAIQuotaSnapshot
	selectedPlatform   string
	sharedTray         SharedTrayHost
	lastTitle          string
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

// AttachSharedTrayController 将 macOS 顶部监控条绑定至主托盘（单图标合一，不创建重复状态项）。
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
	tc.SetClickOverride(func() bool {
		m.mu.Lock()
		enabled := m.cfg.Enabled
		cb := m.onOpenPopover
		m.mu.Unlock()
		if !enabled || cb == nil {
			return false
		}
		go m.openPopoverFromTray("ai")
		return true
	})
	if ready && !headless {
		m.reconcileMenuBar()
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
		m.reconcileMenuBar()
	}
	return m.State(), nil
}

func (m *TaskbarOverlayManager) NotifyNativeReady() {
	m.mu.Lock()
	m.nativeReady = true
	headless := m.headlessSim
	m.mu.Unlock()
	if !headless {
		m.reconcileMenuBar()
	}
}

func (m *TaskbarOverlayManager) PushSample(sample contract.SystemMetricsSample) {
	m.mu.Lock()
	m.sample = sample
	m.mu.Unlock()
	m.refreshMenuBarTitle()
}

func (m *TaskbarOverlayManager) PushAIQuota(snap contract.TaskbarAIQuotaSnapshot) {
	m.mu.Lock()
	m.quota = snap
	m.mu.Unlock()
	m.refreshMenuBarTitle()
}

func (m *TaskbarOverlayManager) SelectPlatform(platform string) {
	clean := strings.ToLower(strings.TrimSpace(platform))
	m.mu.Lock()
	m.selectedPlatform = clean
	tc := m.sharedTray
	m.mu.Unlock()
	m.refreshMenuBarTitle()
	if tc != nil {
		tc.RequestMenuRefresh()
	}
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

func (m *TaskbarOverlayManager) reconcileMenuBar() {
	m.mu.Lock()
	enabled := m.cfg.Enabled
	tc := m.sharedTray
	m.mu.Unlock()
	if tc == nil {
		return
	}
	if !enabled {
		m.mu.Lock()
		m.lastTitle = ""
		m.mu.Unlock()
		tc.SetTitle("MoteHalo")
		tc.RequestMenuRefresh()
		return
	}
	m.refreshMenuBarTitle()
	tc.RequestMenuRefresh()
}

func (m *TaskbarOverlayManager) openPopoverFromTray(kind string) {
	m.mu.Lock()
	cb := m.onOpenPopover
	tc := m.sharedTray
	plat := m.selectedPlatform
	m.mu.Unlock()
	if cb == nil {
		return
	}
	var anchor contract.TaskbarAnchorRect
	if tc != nil {
		if rect, ok := tc.AnchorRect(); ok {
			anchor = rect
		}
	}
	cb(anchor, contract.TaskbarPopoverTarget{Kind: kind, Platform: plat})
}

func (m *TaskbarOverlayManager) buildMonitorMenuItems() []*mygo.MenuItem {
	m.mu.Lock()
	enabled := m.cfg.Enabled
	snap := m.quota
	selected := m.selectedPlatform
	onSelect := m.onPlatformSelected
	onSettings := m.onOpenSettings
	m.mu.Unlock()

	if !enabled {
		return nil
	}
	items := []*mygo.MenuItem{
		{Label: i18n.T("taskbar.mac.openAI"), Click: func(_ *mygo.MenuItem, _ *mygo.Window) { go m.openPopoverFromTray("ai") }},
		{Label: i18n.T("taskbar.mac.openNet"), Click: func(_ *mygo.MenuItem, _ *mygo.Window) { go m.openPopoverFromTray("net") }},
		{Label: i18n.T("taskbar.mac.openPerf"), Click: func(_ *mygo.MenuItem, _ *mygo.Window) { go m.openPopoverFromTray("perf") }},
	}
	if len(snap.Platforms) > 0 {
		sub := make([]*mygo.MenuItem, 0, len(snap.Platforms))
		for _, p := range snap.Platforms {
			platID := p.Platform
			label := strings.TrimSpace(p.ShortName)
			if label == "" {
				label = platID
			}
			if p.PrimaryText != "" {
				label += " (" + p.PrimaryText + ")"
			}
			sub = append(sub, &mygo.MenuItem{
				Label:   label,
				Checked: strings.EqualFold(platID, selected),
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					m.SelectPlatform(platID)
					if onSelect != nil {
						go onSelect(platID)
					}
				},
			})
		}
		items = append(items, &mygo.MenuItem{Label: i18n.T("taskbar.mac.platformSubmenu"), Submenu: sub})
	}
	if onSettings != nil {
		items = append(items, &mygo.MenuItem{
			Label: i18n.T("taskbar.mac.settings"),
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) { go onSettings() },
		})
	}
	return items
}

func (m *TaskbarOverlayManager) refreshMenuBarTitle() {
	m.mu.Lock()
	tc := m.sharedTray
	cfg := m.cfg
	sample := m.sample
	snap := m.quota
	plat := m.selectedPlatform
	prev := m.lastTitle
	m.mu.Unlock()
	if tc == nil || !cfg.Enabled {
		return
	}
	title := overlay.FormatCompactMenuBarTitle(cfg, sample, snap, plat)
	if title == prev {
		return
	}
	m.mu.Lock()
	m.lastTitle = title
	m.mu.Unlock()
	tc.SetTitle(title)
}

func (m *TaskbarOverlayManager) Close() {
	m.mu.Lock()
	tc := m.sharedTray
	m.sharedTray = nil
	m.cfg.Enabled = false
	m.mu.Unlock()
	if tc != nil {
		tc.SetMenuPrefixProvider(nil)
		tc.SetClickOverride(nil)
	}
}
