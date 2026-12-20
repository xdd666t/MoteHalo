package updater

import (
	_ "embed"

	"motehalo/backend/internal/core/i18n"
)

//go:embed locales/zh-CN.json
var updaterHostZhCN []byte

//go:embed locales/en-US.json
var updaterHostEnUS []byte

func init() {
	i18n.MustRegisterJSON("desktop_updater", i18n.LocaleZhCN, updaterHostZhCN)
	i18n.MustRegisterJSON("desktop_updater", i18n.LocaleEnUS, updaterHostEnUS)
}
