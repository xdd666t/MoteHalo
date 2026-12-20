package desktopipc

import (
	_ "embed"

	"motehalo/backend/internal/core/i18n"
)

//go:embed locales/zh-CN.json
var desktopipcZhCN []byte

//go:embed locales/en-US.json
var desktopipcEnUS []byte

func init() {
	i18n.MustRegisterJSON("desktopipc", i18n.LocaleZhCN, desktopipcZhCN)
	i18n.MustRegisterJSON("desktopipc", i18n.LocaleEnUS, desktopipcEnUS)
}
