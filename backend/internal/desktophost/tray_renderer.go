package desktophost

import (
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
)

const trayCoalesceWindow = 150 * time.Millisecond

// TrayController 负责 150ms 合并防抖刷新系统托盘菜单与悬停摘要（纯契约渲染，零业务模块耦合）。
type TrayController struct {
	mu               sync.Mutex
	tray             *mygo.Tray
	cb               TrayCallbacks
	pending          *contract.TrayContribution
	lastContrib      *contract.TrayContribution
	cachedMenu       *mygo.Menu
	menuPrefixFn     func() []*mygo.MenuItem
	clickOverrideFn  func() bool
	poppingMenu      atomic.Bool
	timer            *time.Timer
	stopCh           chan struct{}
	retrying         bool
	closed           bool
}

func NewTrayController(tray *mygo.Tray, cb TrayCallbacks) *TrayController {
	return &TrayController{
		tray:   tray,
		cb:     cb,
		stopCh: make(chan struct{}),
	}
}

func (c *TrayController) AttachTray(tray *mygo.Tray) {
	if c == nil || tray == nil {
		return
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		tray.Destroy()
		return
	}
	old := c.tray
	c.tray = tray
	detachDarwinMenu := runtime.GOOS == "darwin" && c.clickOverrideFn != nil
	hasPending := c.pending != nil
	if hasPending && c.timer == nil {
		c.timer = time.AfterFunc(trayCoalesceWindow, c.flush)
	}
	c.mu.Unlock()
	if runtime.GOOS == "darwin" {
		tray.OnRightClick(func() {
			go c.HandleRightClick()
		})
		if detachDarwinMenu {
			// macOS AppKit 仅当 NSStatusItem.menu 为 nil 时左键才会触发 OnClick；右键按需弹窗展示菜单。
			tray.SetMenu(nil)
		}
	}
	if old != nil && old != tray {
		old.Destroy()
	}
}

// SetMenuPrefixProvider 注册顶部监控/浮窗菜单注入器（macOS/Linux 单托盘合一使用）。
func (c *TrayController) SetMenuPrefixProvider(fn func() []*mygo.MenuItem) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.menuPrefixFn = fn
	c.mu.Unlock()
}

// SetClickOverride 注册托盘左键点击拦截回调（返回 true 表示已消费点击）。
func (c *TrayController) SetClickOverride(fn func() bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.clickOverrideFn = fn
	tray := c.tray
	menu := c.cachedMenu
	closed := c.closed
	c.mu.Unlock()
	if runtime.GOOS == "darwin" && !closed && tray != nil {
		if fn != nil {
			tray.SetMenu(nil)
		} else if menu != nil {
			tray.SetMenu(menu)
		}
	}
}

// HandleRightClick 在 macOS 菜单栏左键被浮窗拦截时，于右键 / Control+点击按需弹出完整托盘菜单，
// 菜单收起后立即恢复 SetMenu(nil) 确保后续左键继续可达 OnClick。
func (c *TrayController) HandleRightClick() {
	if c == nil || runtime.GOOS != "darwin" {
		return
	}
	c.mu.Lock()
	tray := c.tray
	menu := c.cachedMenu
	hasOverride := c.clickOverrideFn != nil
	closed := c.closed
	cb := c.cb
	contrib := c.lastContrib
	prefixFn := c.menuPrefixFn
	c.mu.Unlock()
	if closed || tray == nil || !hasOverride {
		return
	}
	if menu == nil {
		menu = buildTrayMenuWithPrefix(contrib, cb, prefixFn)
	}
	if !c.poppingMenu.CompareAndSwap(false, true) {
		return
	}
	defer c.poppingMenu.Store(false)
	tray.SetMenu(menu)
	tray.PopUpMenu()
	c.mu.Lock()
	stillOverride := !c.closed && c.tray == tray && c.clickOverrideFn != nil
	c.mu.Unlock()
	if stillOverride {
		tray.SetMenu(nil)
	}
}

func buildTrayMenuWithPrefix(contrib *contract.TrayContribution, cb TrayCallbacks, prefixFn func() []*mygo.MenuItem) *mygo.Menu {
	var items []*mygo.MenuItem
	if prefixFn != nil {
		if pref := prefixFn(); len(pref) > 0 {
			items = append(items, pref...)
			items = append(items, mygo.Separator())
		}
	}
	items = append(items, BuildTrayMenuItems(contrib, cb)...)
	return mygo.NewMenu(items)
}

// HandleLeftClick 由托盘左键回调触发：优先走自定义拦截器，否则唤起主窗。
func (c *TrayController) HandleLeftClick() {
	if c == nil {
		return
	}
	c.mu.Lock()
	override := c.clickOverrideFn
	onShow := c.cb.OnShowWindow
	c.mu.Unlock()
	if override != nil && override() {
		return
	}
	if onShow != nil {
		go onShow()
	}
}

// SetTitle 原地更新单托盘菜单栏标题（不重建菜单）。
func (c *TrayController) SetTitle(title string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	tray := c.tray
	closed := c.closed
	c.mu.Unlock()
	if !closed && tray != nil {
		tray.SetTitle(title)
	}
}

// SetToolTip 原地更新单托盘悬停文案（不重建菜单，避免打断 Linux 菜单展开）。
func (c *TrayController) SetToolTip(tip string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	tray := c.tray
	closed := c.closed
	c.mu.Unlock()
	if !closed && tray != nil {
		tray.SetToolTip(tip)
	}
}

// AnchorRect 返回当前托盘图标屏幕矩形（用于 macOS 浮窗锚定）。
func (c *TrayController) AnchorRect() (contract.TaskbarAnchorRect, bool) {
	if c == nil {
		return contract.TaskbarAnchorRect{}, false
	}
	c.mu.Lock()
	tray := c.tray
	closed := c.closed
	c.mu.Unlock()
	if closed || tray == nil {
		return contract.TaskbarAnchorRect{}, false
	}
	b := tray.Bounds()
	return contract.TaskbarAnchorRect{
		Left:   b.X,
		Top:    b.Y,
		Right:  b.X + b.Width,
		Bottom: b.Y + b.Height,
	}, true
}

// RequestMenuRefresh 按防抖节奏重建单托盘菜单（复用最近一次业务贡献）。
func (c *TrayController) RequestMenuRefresh() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.tray == nil {
		return
	}
	if c.pending == nil {
		if c.lastContrib != nil {
			cp := *c.lastContrib
			c.pending = &cp
		} else {
			c.pending = &contract.TrayContribution{}
		}
	}
	if c.timer == nil {
		c.timer = time.AfterFunc(trayCoalesceWindow, c.flush)
	}
}

func (c *TrayController) StartAttachRetry(tryCreate func() (*mygo.Tray, error), delays []time.Duration) {
	if c == nil || tryCreate == nil {
		return
	}
	c.mu.Lock()
	if c.closed || c.tray != nil || c.retrying {
		c.mu.Unlock()
		return
	}
	c.retrying = true
	stopCh := c.stopCh
	c.mu.Unlock()

	go func() {
		defer func() {
			c.mu.Lock()
			c.retrying = false
			c.mu.Unlock()
		}()
		for _, wait := range delays {
			timer := time.NewTimer(wait)
			select {
			case <-stopCh:
				timer.Stop()
				return
			case <-timer.C:
			}
			tray, err := tryCreate()
			if err == nil && tray != nil {
				c.AttachTray(tray)
				return
			}
		}
		// 最后一轮兜底：即使未探测到通知区子窗，也尝试创建一次交由 TaskbarCreated 消息自动恢复。
		if tray, err := SetupSystemTray(c.cb); err == nil && tray != nil {
			c.AttachTray(tray)
		}
	}()
}

func (c *TrayController) ScheduleUpdate(contrib contract.TrayContribution) {
	if c == nil {
		return
	}
	cp := contrib
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.pending = &cp
	if c.tray == nil {
		return
	}
	if c.timer == nil {
		c.timer = time.AfterFunc(trayCoalesceWindow, c.flush)
	}
}

func (c *TrayController) flush() {
	c.mu.Lock()
	if c.closed || c.tray == nil || c.pending == nil {
		c.timer = nil
		c.mu.Unlock()
		return
	}
	contrib := c.pending
	c.lastContrib = contrib
	c.pending = nil
	c.timer = nil
	tray := c.tray
	cb := c.cb
	prefixFn := c.menuPrefixFn
	detachDarwinMenu := runtime.GOOS == "darwin" && c.clickOverrideFn != nil
	c.mu.Unlock()

	menu := buildTrayMenuWithPrefix(contrib, cb, prefixFn)
	c.mu.Lock()
	c.cachedMenu = menu
	c.mu.Unlock()
	if detachDarwinMenu {
		tray.SetMenu(nil)
	} else {
		tray.SetMenu(menu)
	}
	tray.SetToolTip(BuildTrayTooltip(contrib))
}

func (c *TrayController) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if !c.closed {
		c.closed = true
		close(c.stopCh)
	}
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	tray := c.tray
	c.tray = nil
	c.mu.Unlock()
	if tray != nil {
		tray.Destroy()
	}
}

// BuildTrayTooltip 将业务模块贡献的悬停摘要片段拼接为系统托盘提示文案。
func BuildTrayTooltip(contrib *contract.TrayContribution) string {
	if contrib == nil || len(contrib.TooltipFragments) == 0 {
		return i18n.T("desktophost.tray.defaultTooltip")
	}
	parts := make([]string, 0, len(contrib.TooltipFragments))
	for _, frag := range contrib.TooltipFragments {
		if trimmed := strings.TrimSpace(frag); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	if len(parts) == 0 {
		return i18n.T("desktophost.tray.defaultTooltip")
	}
	return "MoteHalo · " + strings.Join(parts, " | ")
}

// BuildTrayMenuItems 将通用宿主入口与业务模块贡献的菜单节点合成为 MyGo 原生托盘菜单。
func BuildTrayMenuItems(contrib *contract.TrayContribution, cb TrayCallbacks) []*mygo.MenuItem {
	items := []*mygo.MenuItem{
		{
			ID:    "motehalo_show_window",
			Label: i18n.T("desktophost.tray.showWindow"),
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnShowWindow != nil {
					go cb.OnShowWindow()
				}
			},
		},
	}

	if contrib != nil && len(contrib.Items) > 0 {
		featureItems := renderTrayMenuSpecs(contrib.Items, cb)
		if len(featureItems) > 0 {
			items = append(items, mygo.Separator())
			items = append(items, featureItems...)
		}
	}

	items = append(items,
		mygo.Separator(),
		&mygo.MenuItem{
			ID:    "motehalo_check_update",
			Label: i18n.T("desktophost.tray.checkUpdate"),
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnCheckUpdate != nil {
					go cb.OnCheckUpdate()
				}
			},
		},
		&mygo.MenuItem{
			ID:    "motehalo_exit_app",
			Label: i18n.T("desktophost.tray.exitApp"),
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnExitApp != nil {
					go cb.OnExitApp()
				}
			},
		},
	)
	return items
}

func renderTrayMenuSpecs(specs []contract.TrayMenuItemSpec, cb TrayCallbacks) []*mygo.MenuItem {
	out := make([]*mygo.MenuItem, 0, len(specs))
	for _, sp := range specs {
		if sp.Separator {
			out = append(out, mygo.Separator())
			continue
		}
		item := &mygo.MenuItem{
			ID:      sp.ID,
			Label:   sp.Label,
			Checked: sp.Checked,
		}
		if len(sp.Submenu) > 0 {
			item.Submenu = renderTrayMenuSpecs(sp.Submenu, cb)
		}
		if sp.ActionID != "" {
			actionID := sp.ActionID
			item.Click = func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnFeatureAction != nil {
					go cb.OnFeatureAction(actionID)
				}
			}
		}
		out = append(out, item)
	}
	return out
}
