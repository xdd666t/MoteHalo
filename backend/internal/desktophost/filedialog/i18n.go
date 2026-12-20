package filedialog

import (
	_ "embed"

	"motehalo/backend/internal/core/i18n"
)

//go:embed locales/zh-CN.json
var filedialogZhCN []byte

//go:embed locales/en-US.json
var filedialogEnUS []byte

func init() {
	i18n.MustRegisterJSON("filedialog", i18n.LocaleZhCN, filedialogZhCN)
	i18n.MustRegisterJSON("filedialog", i18n.LocaleEnUS, filedialogEnUS)
}
