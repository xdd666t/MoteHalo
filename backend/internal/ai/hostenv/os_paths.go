package hostenv

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"mote/backend/internal/core/platform"
)

var reDarwinBundleExecutable = regexp.MustCompile(`(?s)<key>\s*CFBundleExecutable\s*</key>\s*<string>\s*([^<\r\n]+)\s*</string>`)

// ResolveDarwinAppBundleBinary 解析 macOS `.app` bundle 的主可执行文件路径（Contents/MacOS/<CFBundleExecutable>），
// 纯文件系统只读解析（不调用 os/exec），兼容带空格路径及跨平台单测。
func ResolveDarwinAppBundleBinary(appBundle string) string {
	clean := strings.TrimSpace(appBundle)
	if clean == "" {
		return ""
	}
	macOSDir := filepath.Join(clean, "Contents", "MacOS")
	if raw, err := os.ReadFile(filepath.Join(clean, "Contents", "Info.plist")); err == nil {
		if m := reDarwinBundleExecutable.FindSubmatch(raw); len(m) == 2 {
			if name := strings.TrimSpace(string(m[1])); name != "" {
				cand := filepath.Join(macOSDir, name)
				if FileExistsRegular(cand) {
					return cand
				}
			}
		}
	}
	entries, err := os.ReadDir(macOSDir)
	if err != nil {
		return ""
	}
	var fallback string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		cand := filepath.Join(macOSDir, e.Name())
		if info, sErr := os.Stat(cand); sErr == nil && !info.IsDir() {
			if info.Mode()&0o111 != 0 {
				return cand
			}
			if fallback == "" {
				fallback = cand
			}
		}
	}
	return fallback
}

// ResolveUnixCLICandidateDirs 返回 macOS / Linux GUI 环境下常见的 CLI 二进制搜索目录
// （弥补 Finder / Dock 启动时丢失 Homebrew、npm、volta、bun、cargo 等用户 shell PATH 的问题）。
func ResolveUnixCLICandidateDirs(homeDir string, isolated bool) []string {
	var dirs []string
	seen := make(map[string]struct{})
	add := func(d string) {
		clean := strings.TrimSpace(d)
		if clean == "" {
			return
		}
		clean = filepath.Clean(clean)
		if _, dup := seen[clean]; dup {
			return
		}
		seen[clean] = struct{}{}
		dirs = append(dirs, clean)
	}
	if strings.TrimSpace(homeDir) != "" {
		add(filepath.Join(homeDir, ".local", "bin"))
		add(filepath.Join(homeDir, ".npm-global", "bin"))
		add(filepath.Join(homeDir, ".volta", "bin"))
		add(filepath.Join(homeDir, ".bun", "bin"))
		add(filepath.Join(homeDir, ".cargo", "bin"))
		add(filepath.Join(homeDir, "bin"))
	}
	if !isolated {
		add("/opt/homebrew/bin")
		add("/usr/local/bin")
		add("/usr/bin")
		for _, d := range filepath.SplitList(os.Getenv("PATH")) {
			add(d)
		}
	}
	return dirs
}

// AppTargetExists 检查桌面客户端可执行文件是否存在；macOS 下同时允许 .app 应用包目录。
func AppTargetExists(p string) bool {
	clean := strings.TrimSpace(p)
	if clean == "" {
		return false
	}
	info, err := os.Stat(clean)
	if err != nil {
		return false
	}
	if runtime.GOOS == "darwin" && strings.HasSuffix(strings.ToLower(clean), ".app") {
		return info.IsDir()
	}
	return !info.IsDir()
}

// FindDesktopApp 按当前 OS 探测 macOS .app 应用包或 Linux 可执行文件（遵循 isolated 单测宿主机隔离）。
func FindDesktopApp(homeDir string, isolated bool, macAppNames []string, linuxBins []string, linuxExtraPaths []string) string {
	switch runtime.GOOS {
	case "darwin":
		var dirs []string
		if !isolated {
			dirs = append(dirs, "/Applications")
		}
		if strings.TrimSpace(homeDir) != "" {
			dirs = append(dirs, filepath.Join(homeDir, "Applications"))
		}
		for _, dir := range dirs {
			for _, app := range macAppNames {
				name := strings.TrimSpace(app)
				if name == "" {
					continue
				}
				if !strings.HasSuffix(strings.ToLower(name), ".app") {
					name += ".app"
				}
				cand := filepath.Join(dir, name)
				if AppTargetExists(cand) {
					return cand
				}
			}
		}
		return ""
	case "linux":
		var hints []string
		if strings.TrimSpace(homeDir) != "" {
			for _, bin := range linuxBins {
				b := strings.TrimSpace(bin)
				if b != "" {
					hints = append(hints, filepath.Join(homeDir, ".local", "bin", b))
				}
			}
		}
		if !isolated {
			hints = append(hints, linuxExtraPaths...)
			return platform.FindExecutable(linuxBins, hints)
		}
		for _, h := range hints {
			if AppTargetExists(h) {
				return h
			}
		}
		return ""
	default:
		return ""
	}
}

// IsElectronSafeStorageReady 判断目标 Electron 用户数据目录是否具备安全存储写回前提。
// Windows 依赖目录内 Local State DPAPI 密钥文件；macOS/Linux 使用系统 Keychain / Secret Service，目录存在即可。
func IsElectronSafeStorageReady(dataRoot string) bool {
	clean := strings.TrimSpace(dataRoot)
	if clean == "" {
		return false
	}
	if runtime.GOOS == "windows" {
		return FileExistsRegular(filepath.Join(clean, "Local State"))
	}
	info, err := os.Stat(clean)
	return err == nil && info.IsDir()
}

// OSImageNames 在非 Windows 平台自动剥离 .exe 后缀并去重，保障进程探测与停止兼容三端。
func OSImageNames(names ...string) []string {
	if runtime.GOOS == "windows" {
		return names
	}
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, n := range names {
		clean := strings.TrimSpace(n)
		low := strings.ToLower(clean)
		if strings.HasSuffix(low, ".exe") {
			clean = clean[:len(clean)-4]
		}
		if clean == "" {
			continue
		}
		key := strings.ToLower(clean)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, clean)
	}
	return out
}

// ResolveOSUserDataDirs 解析当前操作系统标准应用配置目录（AppData）与本地数据目录（LocalApp）。
func ResolveOSUserDataDirs(home string, isolated bool) (appData string, localApp string) {
	switch runtime.GOOS {
	case "darwin":
		if home != "" {
			appData = filepath.Join(home, "Library", "Application Support")
			localApp = filepath.Join(home, "Library", "Application Support")
		}
	case "linux":
		if !isolated {
			appData = strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
			localApp = strings.TrimSpace(os.Getenv("XDG_DATA_HOME"))
		}
		if appData == "" && home != "" {
			appData = filepath.Join(home, ".config")
		}
		if localApp == "" && home != "" {
			localApp = filepath.Join(home, ".local", "share")
		}
	default:
		if !isolated {
			appData = strings.TrimSpace(os.Getenv("APPDATA"))
			localApp = strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
		}
		if appData == "" && home != "" {
			appData = filepath.Join(home, "AppData", "Roaming")
		}
		if localApp == "" && home != "" {
			localApp = filepath.Join(home, "AppData", "Local")
		}
	}
	return appData, localApp
}

// OSCredentialStoreLabel 返回当前操作系统凭据库的人类可读展示名称。
func OSCredentialStoreLabel() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS Keychain"
	case "linux":
		return "Linux Secret Service"
	default:
		return "Windows 凭据管理器"
	}
}

// ProjectNameFromCwd 从跨平台日志中的工作目录路径提取末级项目目录名，
// 统一兼容 Windows 反斜杠与 POSIX 正斜杠（避免 Linux 运行时误将整段 Windows 路径当作项目名）。
func ProjectNameFromCwd(cwd string) string {
	norm := strings.ReplaceAll(strings.TrimSpace(cwd), "\\", "/")
	norm = strings.TrimRight(norm, "/")
	if norm == "" || (len(norm) == 2 && norm[1] == ':') {
		return ""
	}
	base := path.Base(norm)
	if base == "" || base == "." || base == "/" {
		return ""
	}
	return base
}
