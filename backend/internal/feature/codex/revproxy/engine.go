package revproxy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"mote/backend/internal/feature/codex/revproxy/gateway"
)

const (
	maxReleaseJSONBytes = 2 * 1024 * 1024
	maxChecksumBytes    = 256 * 1024
	maxDownloadBytes    = 128 * 1024 * 1024
)

type installedEngineMeta struct {
	Version     string `json:"version"`
	AssetName   string `json:"assetName"`
	SHA256      string `json:"sha256"`
	InstalledAt int64  `json:"installedAt"`
}

func managedEngineDir(rootDir string) string {
	if strings.TrimSpace(rootDir) == "" {
		return ""
	}
	return filepath.Join(rootDir, "engine")
}

func managedBinaryName(goos string) string {
	if goos == "windows" {
		return "cli-proxy-api.exe"
	}
	return "cli-proxy-api"
}

func (m *Manager) inspectEngineLocked(cfg Config) EngineInfo {
	info := m.engineState
	if custom := strings.TrimSpace(cfg.CustomBinaryPath); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			info.Installed = true
			info.BinaryPath = custom
			info.Source = "custom"
			info.UpdateAvailable = false
			return info
		}
		info.Installed = false
		info.BinaryPath = custom
		info.Source = "missing"
		info.DownloadError = "指定的本地 CLIProxyAPI 可执行文件不存在"
		return info
	}
	dir := managedEngineDir(m.store.RootDir())
	binPath := filepath.Join(dir, managedBinaryName(runtime.GOOS))
	if st, err := os.Stat(binPath); err == nil && !st.IsDir() {
		info.Installed = true
		info.BinaryPath = binPath
		info.Source = "managed"
		if raw, rErr := os.ReadFile(filepath.Join(dir, "meta.json")); rErr == nil {
			var meta installedEngineMeta
			if json.Unmarshal(raw, &meta) == nil {
				info.Version = meta.Version
				info.AssetName = meta.AssetName
			}
		}
	} else {
		info.Installed = false
		info.BinaryPath = binPath
		info.Source = "missing"
		info.Version = ""
	}
	info.UpdateAvailable = info.Installed && info.Source == "managed" && info.LatestVersion != "" && info.Version != "" && info.LatestVersion != info.Version
	return info
}

func (m *Manager) releaseLatestURL() string {
	if base := strings.TrimRight(strings.TrimSpace(m.deps.ReleaseAPIBaseURL), "/"); base != "" {
		return base + "/releases/latest"
	}
	return "https://api.github.com/repos/" + DefaultReleaseRepo + "/releases/latest"
}

func (m *Manager) httpClient(timeout time.Duration) *http.Client {
	if m.deps.Svc.Host != nil && m.deps.Svc.Host.HTTPClient() != nil {
		base := m.deps.Svc.Host.HTTPClient()
		return &http.Client{Transport: base.Transport, Timeout: timeout}
	}
	return &http.Client{Timeout: timeout}
}

func (m *Manager) fetchLatestRelease(ctx context.Context) (gateway.Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.releaseLatestURL(), nil)
	if err != nil {
		return gateway.Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "mote-codex-revproxy")
	resp, err := m.httpClient(25 * time.Second).Do(req)
	if err != nil {
		return gateway.Release{}, fmt.Errorf("检查 CLIProxyAPI 最新版本失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return gateway.Release{}, fmt.Errorf("GitHub Release 接口返回 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxReleaseJSONBytes))
	if err != nil {
		return gateway.Release{}, err
	}
	var rel gateway.Release
	if err := json.Unmarshal(raw, &rel); err != nil {
		return gateway.Release{}, fmt.Errorf("解析 CLIProxyAPI 发布信息失败: %w", err)
	}
	if strings.TrimSpace(rel.TagName) == "" {
		return gateway.Release{}, errors.New("CLIProxyAPI 发布信息缺少版本号")
	}
	return rel, nil
}

// CheckEngine 检查 GitHub 上 CLIProxyAPI 最新版本并更新本地引擎状态。
func (m *Manager) CheckEngine(ctx context.Context) (EngineInfo, error) {
	rel, err := m.fetchLatestRelease(ctx)
	if err != nil {
		return EngineInfo{}, err
	}
	asset, _, assetErr := gateway.SelectReleaseAsset(rel, runtime.GOOS, runtime.GOARCH)
	m.mu.Lock()
	m.engineState.LatestVersion = strings.TrimSpace(rel.TagName)
	m.engineState.CheckedAt = time.Now().UnixMilli()
	if assetErr == nil {
		m.engineState.AssetName = asset.Name
	}
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	info := m.inspectEngineLocked(cfg)
	m.mu.Unlock()
	m.emitUpdated()
	return info, nil
}

// UninstallEngine 停止运行中的反代并恢复官方直连后，移除托管的 CLIProxyAPI 引擎或解除自定义路径绑定。
func (m *Manager) UninstallEngine(ctx context.Context) (EngineInfo, error) {
	m.mu.Lock()
	if m.engineState.Downloading {
		m.mu.Unlock()
		return EngineInfo{}, errors.New("CLIProxyAPI 正在下载中，请稍候再卸载")
	}
	m.mu.Unlock()

	cfg := m.store.GetConfig(m.deps.Svc.Host)
	if m.IsRunning() || cfg.ActiveMode {
		if _, err := m.Stop(ctx, true); err != nil {
			return EngineInfo{}, err
		}
		cfg = m.store.GetConfig(m.deps.Svc.Host)
	}

	if dir := managedEngineDir(m.store.RootDir()); dir != "" {
		if err := removeManagedEngineDir(dir); err != nil {
			return EngineInfo{}, fmt.Errorf("移除托管 CLIProxyAPI 引擎目录失败: %w", err)
		}
	}

	if strings.TrimSpace(cfg.CustomBinaryPath) != "" {
		var err error
		cfg, err = m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
			c.CustomBinaryPath = ""
			return nil
		})
		if err != nil {
			return EngineInfo{}, fmt.Errorf("清除自定义二进制路径失败: %w", err)
		}
	}

	m.mu.Lock()
	m.engineState.Downloading = false
	m.engineState.DownloadPercent = 0
	m.engineState.DownloadStage = ""
	m.engineState.DownloadError = ""
	m.engineState.Version = ""
	m.engineState.AssetName = ""
	m.engineState.UpdateAvailable = false
	info := m.inspectEngineLocked(cfg)
	m.mu.Unlock()
	m.emitUpdated()
	return info, nil
}

func removeManagedEngineDir(dir string) error {
	var lastErr error
	for i := 0; i < 6; i++ {
		lastErr = os.RemoveAll(dir)
		if lastErr == nil {
			return nil
		}
		if _, statErr := os.Stat(dir); os.IsNotExist(statErr) {
			return nil
		}
		time.Sleep(time.Duration(i+1) * 40 * time.Millisecond)
	}
	return lastErr
}

// DownloadEngine 下载、SHA-256 验签并安全解压 CLIProxyAPI 官方预编译二进制。
func (m *Manager) DownloadEngine(ctx context.Context) (EngineInfo, error) {
	m.mu.Lock()
	if m.engineState.Downloading {
		m.mu.Unlock()
		return EngineInfo{}, errors.New("CLIProxyAPI 正在下载中，请稍候")
	}
	m.engineState.Downloading = true
	m.engineState.DownloadPercent = 5
	m.engineState.DownloadStage = "正在获取 CLIProxyAPI 最新发布信息"
	m.engineState.DownloadError = ""
	m.mu.Unlock()
	m.emitUpdated()

	fail := func(err error) (EngineInfo, error) {
		m.mu.Lock()
		m.engineState.Downloading = false
		m.engineState.DownloadError = err.Error()
		m.engineState.DownloadStage = ""
		info := m.inspectEngineLocked(m.store.GetConfig(m.deps.Svc.Host))
		m.mu.Unlock()
		m.emitUpdated()
		return info, err
	}

	rel, err := m.fetchLatestRelease(ctx)
	if err != nil {
		return fail(err)
	}
	asset, checksumAsset, err := gateway.SelectReleaseAsset(rel, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return fail(err)
	}
	expectedSHA := ""
	if checksumAsset.DownloadURL != "" {
		m.setDownloadProgress(12, "正在拉取 SHA-256 校验清单")
		if rawSum, sumErr := gateway.Download(m.httpClient(5*time.Minute), ctx, checksumAsset.DownloadURL, maxChecksumBytes, nil); sumErr == nil {
			expectedSHA = gateway.ParseChecksumForAsset(rawSum, asset.Name)
		}
	}

	m.setDownloadProgress(18, "正在下载 "+asset.Name)
	archiveData, err := gateway.Download(m.httpClient(5*time.Minute), ctx, asset.DownloadURL, maxDownloadBytes, func(done, total int64) {
		if total > 0 {
			pct := 18 + int(done*65/total)
			if pct > 83 {
				pct = 83
			}
			m.setDownloadProgress(pct, fmt.Sprintf("正在下载 %s (%.1f/%.1f MB)", asset.Name, float64(done)/(1024*1024), float64(total)/(1024*1024)))
		}
	})
	if err != nil {
		return fail(fmt.Errorf("下载 CLIProxyAPI 失败: %w", err))
	}

	sum := sha256.Sum256(archiveData)
	actualSHA := hex.EncodeToString(sum[:])
	if expectedSHA == "" {
		return fail(errors.New("未取得发布校验和，已取消安装"))
	}
	if !strings.EqualFold(expectedSHA, actualSHA) {
		return fail(fmt.Errorf("CLIProxyAPI 校验和不一致（期望 %s，实际 %s）", expectedSHA[:12], actualSHA[:12]))
	}

	m.setDownloadProgress(88, "正在安全解压并校验可执行文件")
	binBytes, err := gateway.ExtractBinary(asset.Name, archiveData, runtime.GOOS)
	if err != nil {
		return fail(err)
	}
	return m.installExtractedBinary(rel.TagName, asset.Name, actualSHA, binBytes, fail)
}

func (m *Manager) installExtractedBinary(
	tagName, assetName, actualSHA string,
	binBytes []byte,
	fail func(error) (EngineInfo, error),
) (EngineInfo, error) {
	dir := managedEngineDir(m.store.RootDir())
	if dir == "" {
		return fail(errors.New("无法解析本地数据目录"))
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fail(err)
	}
	m.op.Lock()
	defer m.op.Unlock()
	running := m.IsRunning()
	if running {
		if err := m.waitForIdle(context.Background()); err != nil {
			return fail(err)
		}
		m.setDownloadProgress(92, "正在暂停旧引擎以原子更新")
		_ = m.stopProcessesOnly()
	}
	binPath := filepath.Join(dir, managedBinaryName(runtime.GOOS))
	meta := installedEngineMeta{
		Version:     strings.TrimSpace(tagName),
		AssetName:   assetName,
		SHA256:      actualSHA,
		InstalledAt: time.Now().UnixMilli(),
	}
	metaRaw, _ := json.MarshalIndent(meta, "", "  ")
	err := gateway.Install(binPath, binBytes, metaRaw, func() error {
		if running {
			return m.startRuntimeLockedWrap(context.Background())
		}
		return nil
	})
	if err != nil {
		return fail(err)
	}
	m.mu.Lock()
	m.engineState.Downloading = false
	m.engineState.DownloadPercent = 100
	m.engineState.DownloadStage = ""
	m.engineState.DownloadError = ""
	m.engineState.LatestVersion = meta.Version
	m.engineState.Version = meta.Version
	m.engineState.AssetName = assetName
	m.engineState.CheckedAt = time.Now().UnixMilli()
	info := m.inspectEngineLocked(m.store.GetConfig(m.deps.Svc.Host))
	m.mu.Unlock()
	m.emitUpdated()
	return info, nil
}

func (m *Manager) setDownloadProgress(pct int, stage string) {
	m.mu.Lock()
	changed := m.engineState.DownloadPercent != pct || m.engineState.DownloadStage != stage
	m.engineState.DownloadPercent = pct
	m.engineState.DownloadStage = stage
	m.mu.Unlock()
	if changed {
		m.emitUpdated()
	}
}
