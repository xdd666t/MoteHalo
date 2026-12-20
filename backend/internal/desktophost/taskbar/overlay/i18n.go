package overlay

import (
	_ "embed"

	"motehalo/backend/internal/core/i18n"
)

//go:embed locales/zh-CN.json
var overlayZhCN []byte

//go:embed locales/en-US.json
var overlayEnUS []byte

func init() {
	i18n.MustRegisterJSON("taskbar_overlay", i18n.LocaleZhCN, overlayZhCN)
	i18n.MustRegisterJSON("taskbar_overlay", i18n.LocaleEnUS, overlayEnUS)
}
