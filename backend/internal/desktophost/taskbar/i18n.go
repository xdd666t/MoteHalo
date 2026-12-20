package taskbar

import (
	_ "embed"

	"motehalo/backend/internal/core/i18n"
)

//go:embed locales/zh-CN.json
var taskbarZhCN []byte

//go:embed locales/en-US.json
var taskbarEnUS []byte

func init() {
	i18n.MustRegisterJSON("taskbar", i18n.LocaleZhCN, taskbarZhCN)
	i18n.MustRegisterJSON("taskbar", i18n.LocaleEnUS, taskbarEnUS)
}
