package taskbar

import (
	"github.com/egoist/mygo"

	"motehalo/backend/internal/core/contract"
)

// SharedTrayHost 倒置抽象主托盘控制器端口，使 desktophost/taskbar 与桌面壳层零反向耦合。
type SharedTrayHost interface {
	SetMenuPrefixProvider(fn func() []*mygo.MenuItem)
	SetClickOverride(fn func() bool)
	SetTitle(title string)
	SetToolTip(tip string)
	RequestMenuRefresh()
	AnchorRect() (contract.TaskbarAnchorRect, bool)
}
