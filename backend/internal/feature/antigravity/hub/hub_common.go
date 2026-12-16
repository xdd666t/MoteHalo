package hub

import (
	"path/filepath"
	"strings"
)

type Snapshot struct {
	PID        uint32
	Executable string
	Args       []string
	IDEOwned   bool
}

// IsAppDataHubArgs 校验 agy 进程参数是否严格对应 antigravity 共享 Hub 实例。
func IsAppDataHubArgs(args []string) bool {
	hubCount := 0
	var dataDirs []string
	for i := 0; i < len(args); i++ {
		arg := strings.TrimSpace(args[i])
		switch {
		case arg == "--hub":
			hubCount++
		case arg == "--app_data_dir":
			if i+1 < len(args) {
				dataDirs = append(dataDirs, strings.TrimSpace(args[i+1]))
				i++
			}
		case strings.HasPrefix(arg, "--app_data_dir="):
			dataDirs = append(dataDirs, strings.TrimSpace(strings.TrimPrefix(arg, "--app_data_dir=")))
		}
	}
	return hubCount == 1 && len(dataDirs) == 1 && dataDirs[0] == "antigravity"
}

// SplitHubCmdlineArgs 拆分命令行（支持单双引号），去除 argv[0] 后返回参数列表。
func SplitHubCmdlineArgs(cmdline string) []string {
	var tokens []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(cmdline); i++ {
		ch := cmdline[i]
		switch {
		case ch == '\'' && !inDouble:
			inSingle = !inSingle
		case ch == '"' && !inSingle:
			inDouble = !inDouble
		case (ch == ' ' || ch == '\t') && !inSingle && !inDouble:
			flush()
		default:
			cur.WriteByte(ch)
		}
	}
	flush()
	if len(tokens) <= 1 {
		return nil
	}
	return tokens[1:]
}

// HasAppDataDirArg 判断参数列表中是否包含指定的 --app_data_dir 值。
func HasAppDataDirArg(args []string, targets ...string) bool {
	for i := 0; i < len(args); i++ {
		arg := strings.TrimSpace(args[i])
		var val string
		switch {
		case arg == "--app_data_dir" && i+1 < len(args):
			val = strings.TrimSpace(args[i+1])
			i++
		case strings.HasPrefix(arg, "--app_data_dir="):
			val = strings.TrimSpace(strings.TrimPrefix(arg, "--app_data_dir="))
		default:
			continue
		}
		for _, t := range targets {
			if strings.EqualFold(val, t) {
				return true
			}
		}
	}
	return false
}

// IsACPSubcommandArgs 判断命令行参数是否对应 Antigravity ACP 常驻/worker 进程。
func IsACPSubcommandArgs(args []string) bool {
	for _, raw := range args {
		arg := strings.ToLower(strings.TrimSpace(raw))
		if arg == "acp" || arg == "--process-per-session" || arg == "--worker" {
			return true
		}
	}
	return false
}

// IsMainAppDataLanguageServerArgs 判断命令行是否属于主客户端（非多开/查额隔离）的 antigravity language_server。
func IsMainAppDataLanguageServerArgs(cmdline string) bool {
	norm := strings.ToLower(strings.ReplaceAll(cmdline, `\`, "/"))
	if strings.Contains(norm, "/ai_instances/") || strings.Contains(norm, "/agy_profiles/") {
		return false
	}
	args := SplitHubCmdlineArgs(cmdline)
	var dataDirs []string
	for i := 0; i < len(args); i++ {
		arg := strings.TrimSpace(args[i])
		switch {
		case arg == "--app_data_dir":
			if i+1 < len(args) {
				dataDirs = append(dataDirs, strings.TrimSpace(args[i+1]))
				i++
			}
		case strings.HasPrefix(arg, "--app_data_dir="):
			dataDirs = append(dataDirs, strings.TrimSpace(strings.TrimPrefix(arg, "--app_data_dir=")))
		}
	}
	return len(dataDirs) == 1 && (strings.EqualFold(dataDirs[0], "antigravity") || strings.EqualFold(dataDirs[0], "antigravity-cli"))
}

func AppBundleOwnerFromPath(rawPath string) string {
	norm := strings.ToLower(filepath.ToSlash(strings.TrimSpace(rawPath)))
	switch {
	case strings.Contains(norm, "antigravity ide.app"):
		return "ide"
	case strings.Contains(norm, "antigravity.app"):
		return "desktop"
	default:
		return ""
	}
}
