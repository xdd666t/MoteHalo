package agcli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
)

type binaryFingerprint struct {
	path    string
	size    int64
	modUnix int64
}

type probeCache struct {
	checkedAt        time.Time
	configuredPath   string
	fingerprint      *binaryFingerprint
	ready            bool
	state            string
	installedVersion string
}

type LocalInspectResult struct {
	ConfiguredPath     string
	UsesConfiguredPath bool
	ResolvedPath       string
	Ready              bool
	State              string
	InstalledVersion   string
}

func (m *Manager) DefaultInstallPath() string {
	if m.deps.Svc.Host == nil {
		return ""
	}
	if runtime.GOOS == "windows" {
		if strings.TrimSpace(m.deps.Svc.Host.LocalAppDir()) == "" {
			return ""
		}
		return filepath.Join(m.deps.Svc.Host.LocalAppDir(), "agy", "bin", "agy.exe")
	}
	if strings.TrimSpace(m.deps.Svc.Host.HomeDir()) == "" {
		return ""
	}
	return filepath.Join(m.deps.Svc.Host.HomeDir(), ".local", "bin", "agy")
}

func (m *Manager) configuredCLIPath(ctx context.Context) string {
	if m.deps.Svc.Store == nil {
		return ""
	}
	gs := m.deps.Svc.Store.GetGlobalSettings(ctx)
	if gs.CustomClientPaths == nil {
		return ""
	}
	return strings.TrimSpace(gs.CustomClientPaths["antigravity_cli"])
}

func (m *Manager) DetectBinary() string {
	if configured := m.configuredCLIPath(context.Background()); configured != "" && hostenv.FileExistsRegular(configured) {
		return configured
	}
	if defPath := m.DefaultInstallPath(); defPath != "" && hostenv.FileExistsRegular(defPath) {
		return defPath
	}
	if m.deps.Svc.Host != nil && runtime.GOOS != "windows" {
		if home := strings.TrimSpace(m.deps.Svc.Host.HomeDir()); home != "" {
			if hubBin := filepath.Join(home, ".gemini", "bin", "agy"); hostenv.FileExistsRegular(hubBin) {
				return hubBin
			}
		}
	}
	if m.deps.Svc.Host != nil && m.deps.Svc.Host.IsolatedHost() {
		return ""
	}
	names := agyBinaryNames()
	if found := scanPATHForAgy(names); found != "" {
		return found
	}
	if runtime.GOOS == "darwin" {
		for _, cand := range []string{"/opt/homebrew/bin/agy", "/usr/local/bin/agy"} {
			if hostenv.FileExistsRegular(cand) {
				return cand
			}
		}
	}
	return scanInstallRootsForAgy(m.installRoots(context.Background()), names)
}

func agyBinaryNames() []string {
	if runtime.GOOS == "windows" {
		return []string{"agy.exe", "agy.cmd", "agy.bat"}
	}
	return []string{"agy"}
}

func scanPATHForAgy(names []string) string {
	envPath := os.Getenv("PATH")
	if envPath == "" {
		return ""
	}
	for _, dir := range filepath.SplitList(envPath) {
		trimmed := strings.TrimSpace(dir)
		if trimmed == "" {
			continue
		}
		for _, name := range names {
			if cand := filepath.Join(trimmed, name); hostenv.FileExistsRegular(cand) {
				return cand
			}
		}
	}
	return ""
}

func scanInstallRootsForAgy(roots, names []string) string {
	subs := []string{filepath.Join("Contents", "Resources", "bin"), "bin", filepath.Join("resources", "bin"), ""}
	for _, root := range roots {
		for _, sub := range subs {
			for _, name := range names {
				if cand := filepath.Join(root, sub, name); hostenv.FileExistsRegular(cand) {
					return cand
				}
			}
		}
	}
	return ""
}

func (m *Manager) InvalidateProbeCache() {
	m.probeMu.Lock()
	m.probeCache = nil
	m.probeMu.Unlock()
}

func statBinaryFingerprint(path string) *binaryFingerprint {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return nil
	}
	return &binaryFingerprint{path: path, size: st.Size(), modUnix: st.ModTime().UnixNano()}
}

func (m *Manager) probeBinaryVersion(ctx context.Context, binary string, timeout time.Duration) (string, [3]int, bool) {
	tmpHome, err := os.MkdirTemp("", "motehalo-agy-probe-*")
	if err != nil {
		return "", [3]int{}, false
	}
	defer os.RemoveAll(tmpHome)
	if timeout <= 0 {
		timeout = agCLIVersionTimeout
	}
	pCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	extraEnv := []string{
		"HOME=" + tmpHome, "USERPROFILE=" + tmpHome, "TMPDIR=" + tmpHome, "TMP=" + tmpHome, "TEMP=" + tmpHome,
		"AGY_CLI_NONINTERACTIVE_HEADLESS=1", "AGY_CLI_DISABLE_AUTO_UPDATE=true",
	}
	res, runErr := m.getCLIRunner()(pCtx, binary, []string{"--version"}, tmpHome, extraEnv, nil)
	if runErr != nil || res.ExitCode != 0 {
		return "", [3]int{}, false
	}
	if v, parsed, ok := ParseVersion(res.Stdout); ok {
		return v, parsed, true
	}
	return ParseVersion(res.Stderr)
}

func (m *Manager) InspectLocal(ctx context.Context, force bool) LocalInspectResult {
	configured := m.configuredCLIPath(ctx)
	resolved := strings.TrimSpace(m.AgyBinaryOverride)
	if resolved == "" {
		resolved = m.DetectBinary()
	}
	fp := statBinaryFingerprint(resolved)
	usesCfg := configured != "" && resolved != "" && strings.EqualFold(filepath.Clean(configured), filepath.Clean(resolved))

	if !force {
		if hit, ok := m.lookupProbeCache(configured, fp); ok {
			return LocalInspectResult{
				ConfiguredPath: configured, UsesConfiguredPath: usesCfg, ResolvedPath: resolved,
				Ready: hit.ready, State: hit.state, InstalledVersion: hit.installedVersion,
			}
		}
	}

	ready, state, installedVer := false, "missing", ""
	if resolved != "" {
		if v, parsed, ok := m.probeBinaryVersion(ctx, resolved, agCLIVersionTimeout); ok {
			installedVer = v
			if IsVersionCompatible(parsed) {
				ready, state = true, "ready"
			} else {
				state = "outdated"
			}
		} else {
			state = "probe_failed"
		}
	}
	m.probeMu.Lock()
	m.probeCache = &probeCache{
		checkedAt: time.Now(), configuredPath: configured, fingerprint: fp,
		ready: ready, state: state, installedVersion: installedVer,
	}
	m.probeMu.Unlock()
	return LocalInspectResult{
		ConfiguredPath: configured, UsesConfiguredPath: usesCfg, ResolvedPath: resolved,
		Ready: ready, State: state, InstalledVersion: installedVer,
	}
}

func (m *Manager) lookupProbeCache(configured string, fp *binaryFingerprint) (*probeCache, bool) {
	m.probeMu.Lock()
	cached := m.probeCache
	m.probeMu.Unlock()
	if cached == nil || cached.configuredPath != configured {
		return nil, false
	}
	freshMissing := fp == nil && cached.fingerprint == nil && time.Since(cached.checkedAt) < 2*time.Second
	sameBin := fp != nil && cached.fingerprint != nil && *fp == *cached.fingerprint
	if freshMissing || sameBin {
		return cached, true
	}
	return nil, false
}
