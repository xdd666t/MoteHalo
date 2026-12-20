package background

import (
	_ "embed"

	"motehalo/backend/internal/core/i18n"
)

//go:embed locales/zh-CN.json
var backgroundZhCN []byte

//go:embed locales/en-US.json
var backgroundEnUS []byte

func init() {
	i18n.MustRegisterJSON("background", i18n.LocaleZhCN, backgroundZhCN)
	i18n.MustRegisterJSON("background", i18n.LocaleEnUS, backgroundEnUS)
}
