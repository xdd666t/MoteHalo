package locales

import (
	_ "embed"

	"motehalo/backend/internal/core/i18n"
)

//go:embed zh-CN.json
var zhCNJSON []byte

//go:embed en-US.json
var enUSJSON []byte

func init() {
	i18n.MustRegisterJSON("updater", i18n.LocaleZhCN, zhCNJSON)
	i18n.MustRegisterJSON("updater", i18n.LocaleEnUS, enUSJSON)
}
