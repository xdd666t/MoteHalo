package locales

import (
	_ "embed"

	"motehalo/backend/internal/core/i18n"
)

//go:embed zh-CN.json
var desktophostZhCN []byte

//go:embed en-US.json
var desktophostEnUS []byte

func init() {
	i18n.MustRegisterJSON("desktophost", i18n.LocaleZhCN, desktophostZhCN)
	i18n.MustRegisterJSON("desktophost", i18n.LocaleEnUS, desktophostEnUS)
}
