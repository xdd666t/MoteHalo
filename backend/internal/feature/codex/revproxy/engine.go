package revproxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/revproxy/gateway"
)

func (m *Manager) inspectEngineLocked(cfg Config) EngineInfo {
	return gateway.InspectInstalledEngine(m.engineState, m.store.RootDir(), cfg.CustomBinaryPath)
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

// CheckEngine 检查 GitHub 上 CLIProxyAPI 最新版本并更新本地引擎状态。
func (m *Manager) CheckEngine(ctx context.Context) (EngineInfo, error) {
	rel, err := gateway.FetchLatestRelease(ctx, m.httpClient(25*time.Second), m.releaseLatestURL())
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
		return EngineInfo{}, errors.New(i18n.T("codex.engineDownloadingUninstall"))
	}
	m.mu.Unlock()

	cfg := m.store.GetConfig(m.deps.Svc.Host)
	if m.IsRunning() || cfg.ActiveMode {
		if _, err := m.Stop(ctx, true); err != nil {
			return EngineInfo{}, err
		}
		cfg = m.store.GetConfig(m.deps.Svc.Host)
	}
	if dir := gateway.ManagedEngineDir(m.store.RootDir()); dir != "" {
		if err := gateway.RemoveManagedEngineDir(dir); err != nil {
			return EngineInfo{}, fmt.Errorf("%s: %w", i18n.T("codex.engineRemoveManagedFailed"), err)
		}
	}
	if strings.TrimSpace(cfg.CustomBinaryPath) != "" {
		var err error
		cfg, err = m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
			c.CustomBinaryPath = ""
			return nil
		})
		if err != nil {
			return EngineInfo{}, fmt.Errorf("%s: %w", i18n.T("codex.engineClearCustomPathFailed"), err)
		}
	}

	m.mu.Lock()
	m.engineState.Downloading, m.engineState.DownloadPercent = false, 0
	m.engineState.DownloadStage, m.engineState.DownloadError = "", ""
	m.engineState.Version, m.engineState.AssetName, m.engineState.UpdateAvailable = "", "", false
	info := m.inspectEngineLocked(cfg)
	m.mu.Unlock()
	m.emitUpdated()
	return info, nil
}

// DownloadEngine 下载、SHA-256 验签并安全解压 CLIProxyAPI 官方预编译二进制。
func (m *Manager) DownloadEngine(ctx context.Context) (EngineInfo, error) {
	m.mu.Lock()
	if m.engineState.Downloading {
		m.mu.Unlock()
		return EngineInfo{}, errors.New(i18n.T("codex.engineDownloadingWait"))
	}
	m.engineState.Downloading, m.engineState.DownloadPercent = true, 5
	m.engineState.DownloadStage, m.engineState.DownloadError = i18n.T("codex.engineFetchingLatest"), ""
	m.mu.Unlock()
	m.emitUpdated()

	fail := func(err error) (EngineInfo, error) {
		m.mu.Lock()
		m.engineState.Downloading, m.engineState.DownloadError, m.engineState.DownloadStage = false, err.Error(), ""
		info := m.inspectEngineLocked(m.store.GetConfig(m.deps.Svc.Host))
		m.mu.Unlock()
		m.emitUpdated()
		return info, err
	}

	vb, err := gateway.FetchAndVerifyBinary(ctx, m.httpClient(25*time.Second), m.httpClient(5*time.Minute), m.releaseLatestURL(), m.setDownloadProgress)
	if err != nil {
		return fail(err)
	}
	return m.installExtractedBinary(vb, fail)
}

func (m *Manager) installExtractedBinary(vb gateway.VerifiedBinary, fail func(error) (EngineInfo, error)) (EngineInfo, error) {
	dir := gateway.ManagedEngineDir(m.store.RootDir())
	if dir == "" {
		return fail(errors.New(i18n.T("codex.engineCannotResolveDataDir")))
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
		m.setDownloadProgress(92, i18n.T("codex.engineStoppingForUpdate"))
		_ = m.stopProcessesOnly()
	}
	binPath := filepath.Join(dir, gateway.ManagedBinaryName(runtime.GOOS))
	meta := gateway.InstalledEngineMeta{
		Version:     strings.TrimSpace(vb.TagName),
		AssetName:   vb.AssetName,
		SHA256:      vb.SHA256,
		InstalledAt: time.Now().UnixMilli(),
	}
	metaRaw, _ := json.MarshalIndent(meta, "", "  ")
	err := gateway.Install(binPath, vb.Bytes, metaRaw, func() error {
		if running {
			return m.startRuntimeLockedWrap(context.Background())
		}
		return nil
	})
	if err != nil {
		return fail(err)
	}
	m.mu.Lock()
	m.engineState.Downloading, m.engineState.DownloadPercent = false, 100
	m.engineState.DownloadStage, m.engineState.DownloadError = "", ""
	m.engineState.LatestVersion, m.engineState.Version, m.engineState.AssetName = meta.Version, meta.Version, vb.AssetName
	m.engineState.CheckedAt = time.Now().UnixMilli()
	info := m.inspectEngineLocked(m.store.GetConfig(m.deps.Svc.Host))
	m.mu.Unlock()
	m.emitUpdated()
	return info, nil
}

func (m *Manager) setDownloadProgress(pct int, stage string) {
	m.mu.Lock()
	changed := m.engineState.DownloadPercent != pct || m.engineState.DownloadStage != stage
	m.engineState.DownloadPercent, m.engineState.DownloadStage = pct, stage
	m.mu.Unlock()
	if changed {
		m.emitUpdated()
	}
}
