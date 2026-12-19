package foundation

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const defaultVersion = "0.1.0"

// BuildVersion 可在编译期通过 -ldflags "-X motehalo/backend/internal/core/foundation.BuildVersion=x.y.z" 注入。
var BuildVersion = ""

var (
	versionMu      sync.RWMutex
	overrideVer    string
	cachedVersion  string
	versionResolve sync.Once
)

// SetBuildVersion 允许编译期 ldflags 或入口注入版本号。
func SetBuildVersion(v string) {
	versionMu.Lock()
	overrideVer = strings.TrimSpace(v)
	versionMu.Unlock()
}

// AppVersion 返回 MoteHalo 当前语义化版本（编译注入优先，其次读取仓根 version.properties）。
func AppVersion() string {
	versionMu.RLock()
	if overrideVer != "" {
		v := overrideVer
		versionMu.RUnlock()
		return v
	}
	versionMu.RUnlock()

	if injected := strings.TrimSpace(BuildVersion); injected != "" {
		return strings.TrimPrefix(injected, "v")
	}

	versionResolve.Do(func() {
		cachedVersion = readVersionProperties()
	})
	if cachedVersion != "" {
		return cachedVersion
	}
	return defaultVersion
}

func readVersionProperties() string {
	candidates := []string{
		"version.properties",
		filepath.Join("..", "version.properties"),
		filepath.Join("..", "..", "version.properties"),
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "version.properties"),
			filepath.Join(exeDir, "..", "version.properties"),
		)
	}
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "version=") {
				if val := strings.TrimSpace(strings.TrimPrefix(trimmed, "version=")); val != "" {
					return strings.TrimPrefix(val, "v")
				}
			}
			if strings.HasPrefix(trimmed, "versionName=") {
				if val := strings.TrimSpace(strings.TrimPrefix(trimmed, "versionName=")); val != "" {
					return strings.TrimPrefix(val, "v")
				}
			}
		}
	}
	return defaultVersion
}

// AppPaths 描述 MoteHalo 本机全部持久化与运行期目录布局。
type AppPaths struct {
	DataDir    string `json:"dataDir"`
	RuntimeDir string `json:"runtimeDir"`
	EnginesDir string `json:"enginesDir"`
	LogsDir    string `json:"logsDir"`
	BackupsDir string `json:"backupsDir"`
	TempDir    string `json:"tempDir"`
	DBPath     string `json:"dbPath"`
}

// ResolveAppPaths 解析并确保 MoteHalo 的本地数据根目录与各子目录就绪。
func ResolveAppPaths(customRoot string) (AppPaths, error) {
	root := strings.TrimSpace(customRoot)
	if root == "" {
		cfgDir, err := os.UserConfigDir()
		if err != nil || strings.TrimSpace(cfgDir) == "" {
			home, homeErr := os.UserHomeDir()
			if homeErr != nil {
				return AppPaths{}, homeErr
			}
			cfgDir = filepath.Join(home, ".config")
		}
		if runtime.GOOS == "windows" {
			if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
				cfgDir = localAppData
			}
		}
		root = filepath.Join(cfgDir, "MoteHalo")
		migrateLegacyDataDir(cfgDir, root)
	}

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return AppPaths{}, err
	}
	migrateLegacyDBFiles(absRoot)

	paths := AppPaths{
		DataDir:    absRoot,
		RuntimeDir: filepath.Join(absRoot, "runtime"),
		EnginesDir: filepath.Join(absRoot, "engines"),
		LogsDir:    filepath.Join(absRoot, "logs"),
		BackupsDir: filepath.Join(absRoot, "backups"),
		TempDir:    filepath.Join(absRoot, "tmp"),
		DBPath:     filepath.Join(absRoot, "motehalo.db"),
	}

	for _, dir := range []string{
		paths.DataDir,
		paths.RuntimeDir,
		paths.EnginesDir,
		paths.LogsDir,
		paths.BackupsDir,
		paths.TempDir,
	} {
		if mkErr := os.MkdirAll(dir, 0o755); mkErr != nil {
			return AppPaths{}, mkErr
		}
	}
	return paths, nil
}

func migrateLegacyDataDir(cfgDir, newRoot string) {
	legacyRoot := filepath.Join(cfgDir, "Mote")
	if legacyRoot == newRoot {
		return
	}
	if _, err := os.Stat(legacyRoot); err != nil {
		return
	}
	if pathExists(filepath.Join(newRoot, "motehalo.db")) || pathExists(filepath.Join(newRoot, "vault.key")) {
		return
	}
	if _, err := os.Stat(newRoot); err == nil {
		entries, readErr := os.ReadDir(newRoot)
		if readErr != nil || len(entries) > 0 {
			return
		}
		_ = os.Remove(newRoot)
	}
	_ = os.Rename(legacyRoot, newRoot)
}

func migrateLegacyDBFiles(absRoot string) {
	newDB := filepath.Join(absRoot, "motehalo.db")
	legacyDB := filepath.Join(absRoot, "mote.db")
	if pathExists(newDB) || !pathExists(legacyDB) {
		return
	}
	if err := os.Rename(legacyDB, newDB); err != nil {
		return
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		oldSide := legacyDB + suffix
		if pathExists(oldSide) {
			_ = os.Rename(oldSide, newDB+suffix)
		}
	}
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
