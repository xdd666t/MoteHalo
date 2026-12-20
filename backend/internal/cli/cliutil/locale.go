package cliutil

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
)

// ResolveAndApplyCLILocale 按优先级解析并应用 CLI 输出语言：
// --lang zh-CN|en-US > MOTEHALO_LANG > 本机 SQLite operation_trace['settings.locale']（只读）> 默认 zh-CN。
// 返回已剥离全局 --lang 参数后的命令行切片。
func ResolveAndApplyCLILocale(args []string) []string {
	filtered := make([]string, 0, len(args))
	var flagLang, dataDir string
	afterDashDash := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if afterDashDash {
			filtered = append(filtered, arg)
			continue
		}
		if arg == "--" {
			afterDashDash = true
			filtered = append(filtered, arg)
			continue
		}
		if arg == "--lang" && i+1 < len(args) {
			flagLang = args[i+1]
			i++
			continue
		}
		if strings.HasPrefix(arg, "--lang=") {
			flagLang = strings.TrimPrefix(arg, "--lang=")
			continue
		}
		if arg == "--data-dir" && i+1 < len(args) {
			dataDir = args[i+1]
		} else if strings.HasPrefix(arg, "--data-dir=") {
			dataDir = strings.TrimPrefix(arg, "--data-dir=")
		}
		filtered = append(filtered, arg)
	}

	loc := resolveCLILocaleValue(flagLang, os.Getenv("MOTEHALO_LANG"), dataDir)
	i18n.SetLocale(loc)
	return filtered
}

func resolveCLILocaleValue(flagLang, envLang, dataDir string) i18n.Locale {
	if loc, ok := i18n.ParseLocale(flagLang); ok {
		return loc
	}
	if loc, ok := i18n.ParseLocale(envLang); ok {
		return loc
	}
	if dbLoc, ok := readSQLiteTraceLocaleReadOnly(dataDir); ok {
		return dbLoc
	}
	return i18n.DefaultLocale
}

func readSQLiteTraceLocaleReadOnly(dataDir string) (i18n.Locale, bool) {
	paths, err := foundation.ResolveAppPaths(strings.TrimSpace(dataDir))
	if err != nil || strings.TrimSpace(paths.DBPath) == "" {
		return i18n.DefaultLocale, false
	}
	if !FileExists(paths.DBPath) {
		return i18n.DefaultLocale, false
	}
	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(1000)", filepath.ToSlash(paths.DBPath))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return i18n.DefaultLocale, false
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var raw string
	if err := db.QueryRow(`SELECT value FROM operation_trace WHERE key = 'settings.locale'`).Scan(&raw); err != nil {
		return i18n.DefaultLocale, false
	}
	return i18n.ParseLocale(raw)
}
