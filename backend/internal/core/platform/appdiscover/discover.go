package appdiscover

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Query 描述跨平台桌面客户端安装路径探测条件（零平台硬编码）。
type Query struct {
	ExeNames        []string
	FolderNames     []string
	URLSchemes      []string
	CLIBinNames     []string
	DisplayNames    []string
	MacAppNames     []string
	LinuxBins       []string
	LinuxExtraPaths []string
	Validate        func(candidate string) bool
}

// FindInstalled 在宿主机上按平台权威线索探测客户端可执行文件路径（支持任意自定义安装目录）。
// 当 isolated 为 true 时严格隔离宿主机全局状态（仅用于单测沙箱）。
func FindInstalled(homeDir string, isolated bool, q Query) string {
	return findInstalledPlatform(homeDir, isolated, q)
}

// InvalidateCache 主动清理桌面应用发现缓存（在用户保存设置或触发状态重算时调用）。
func InvalidateCache() {
	invalidateCachePlatform()
}

// matchesQuery 验证候选路径存在且通过业务自定义校验（如区分 CN / Global）。
func matchesQuery(cand string, q Query) bool {
	clean := strings.TrimSpace(cand)
	if clean == "" {
		return false
	}
	if !targetExists(clean) {
		return false
	}
	if q.Validate != nil && !q.Validate(clean) {
		return false
	}
	return true
}

func targetExists(p string) bool {
	info, err := os.Stat(p)
	if err != nil {
		return false
	}
	if runtime.GOOS == "darwin" && strings.HasSuffix(strings.ToLower(p), ".app") {
		return info.IsDir()
	}
	return !info.IsDir()
}

// ExtractCommandExecutable 从注册表命令串、DisplayIcon 或 .desktop Exec 行中提取首个可执行文件路径。
// 自动剥离首尾引号、icon 索引后缀（如 `,0`）与命令行参数。
func ExtractCommandExecutable(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if s[0] == '"' || s[0] == '\'' {
		quote := s[0]
		if end := strings.IndexByte(s[1:], quote); end >= 0 {
			return stripIconIndex(strings.TrimSpace(s[1 : 1+end]))
		}
		return stripIconIndex(strings.Trim(s, `"'`))
	}
	low := strings.ToLower(s)
	if idx := strings.Index(low, ".exe"); idx > 0 {
		end := idx + 4
		if end == len(s) || s[end] == ' ' || s[end] == '\t' || s[end] == ',' || s[end] == '"' {
			return strings.TrimSpace(s[:end])
		}
	}
	if sp := strings.IndexAny(s, " \t"); sp > 0 {
		return stripIconIndex(strings.TrimSpace(s[:sp]))
	}
	return stripIconIndex(s)
}

func stripIconIndex(p string) string {
	if idx := strings.LastIndexByte(p, ','); idx > 0 {
		suffix := strings.TrimSpace(p[idx+1:])
		if suffix != "" && isSignedDigits(suffix) {
			return strings.TrimSpace(p[:idx])
		}
	}
	return p
}

func isSignedDigits(s string) bool {
	if s[0] == '-' || s[0] == '+' {
		s = s[1:]
	}
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// FindInPathEntries 在 PATH 目录及常见 CLI 子目录（如 <InstallDir>\bin、<InstallDir>\resources\app\bin）
// 中查找或向上反推目标桌面客户端主可执行文件。
func FindInPathEntries(pathEntries, exeNames, cliBinNames []string, accept func(string) bool) string {
	if len(pathEntries) == 0 || len(exeNames) == 0 {
		return ""
	}
	seenDirs := make(map[string]struct{}, len(pathEntries)*2)
	tryDir := func(dir string) string {
		clean := filepath.Clean(strings.TrimSpace(dir))
		if clean == "" || clean == "." {
			return ""
		}
		key := strings.ToLower(clean)
		if _, dup := seenDirs[key]; dup {
			return ""
		}
		seenDirs[key] = struct{}{}
		for _, exe := range exeNames {
			name := strings.TrimSpace(exe)
			if name == "" {
				continue
			}
			cand := filepath.Join(clean, name)
			if accept(cand) {
				return cand
			}
		}
		return ""
	}

	for _, rawDir := range pathEntries {
		dir := strings.TrimSpace(strings.Trim(rawDir, `"`))
		if dir == "" {
			continue
		}
		if hit := tryDir(dir); hit != "" {
			return hit
		}
		if !shouldProbeParentDirs(dir, cliBinNames) {
			continue
		}
		parent := dir
		for depth := 0; depth < 3; depth++ {
			next := filepath.Dir(parent)
			if next == parent || next == "" {
				break
			}
			parent = next
			if hit := tryDir(parent); hit != "" {
				return hit
			}
		}
	}
	return ""
}

func shouldProbeParentDirs(dir string, cliBinNames []string) bool {
	if strings.EqualFold(filepath.Base(dir), "bin") {
		return true
	}
	for _, cli := range cliBinNames {
		trimmed := strings.TrimSpace(cli)
		if trimmed == "" {
			continue
		}
		if info, err := os.Stat(filepath.Join(dir, trimmed)); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}
