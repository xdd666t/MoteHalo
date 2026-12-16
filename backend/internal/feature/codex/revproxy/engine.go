package revproxy

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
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

	"mote/backend/internal/core/persistence"
)

const (
	maxReleaseJSONBytes = 2 * 1024 * 1024
	maxChecksumBytes    = 256 * 1024
	maxDownloadBytes    = 128 * 1024 * 1024
	maxExtractFileBytes = 150 * 1024 * 1024
	maxExtractEntries   = 64
)

type githubRelease struct {
	TagName string               `json:"tag_name"`
	Assets  []githubReleaseAsset `json:"assets"`
}

type githubReleaseAsset struct {
	Name        string `json:"name"`
	DownloadURL string `json:"browser_download_url"`
	Size        int64  `json:"size"`
}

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

func resolvePlatformAssetSuffix(goos, goarch string) (string, error) {
	var archToken string
	switch goarch {
	case "amd64":
		archToken = "amd64"
	case "arm64":
		archToken = "aarch64"
	default:
		return "", fmt.Errorf("暂不支持当前 CPU 架构自动下载: %s/%s", goos, goarch)
	}
	switch goos {
	case "windows":
		return fmt.Sprintf("_windows_%s.zip", archToken), nil
	case "darwin":
		return fmt.Sprintf("_darwin_%s.tar.gz", archToken), nil
	case "linux":
		return fmt.Sprintf("_linux_%s.tar.gz", archToken), nil
	default:
		return "", fmt.Errorf("暂不支持当前操作系统自动下载: %s/%s", goos, goarch)
	}
}

func selectReleaseAsset(rel githubRelease, goos, goarch string) (githubReleaseAsset, githubReleaseAsset, error) {
	suffix, err := resolvePlatformAssetSuffix(goos, goarch)
	if err != nil {
		return githubReleaseAsset{}, githubReleaseAsset{}, err
	}
	var binAsset, checksumAsset githubReleaseAsset
	for _, a := range rel.Assets {
		low := strings.ToLower(strings.TrimSpace(a.Name))
		if low == "checksums.txt" {
			checksumAsset = a
			continue
		}
		if strings.HasSuffix(low, suffix) && !strings.Contains(low, "no-plugin") {
			binAsset = a
		}
	}
	if binAsset.DownloadURL == "" {
		return githubReleaseAsset{}, githubReleaseAsset{}, fmt.Errorf("未在 %s 找到适配 %s/%s 的预编译包", rel.TagName, goos, goarch)
	}
	return binAsset, checksumAsset, nil
}

func parseChecksumForAsset(raw []byte, assetName string) string {
	target := strings.TrimSpace(assetName)
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if strings.EqualFold(name, target) && len(fields[0]) == 64 {
			return strings.ToLower(fields[0])
		}
	}
	return ""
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

func (m *Manager) fetchLatestRelease(ctx context.Context) (githubRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.releaseLatestURL(), nil)
	if err != nil {
		return githubRelease{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "mote-codex-revproxy")
	resp, err := m.httpClient(25 * time.Second).Do(req)
	if err != nil {
		return githubRelease{}, fmt.Errorf("检查 CLIProxyAPI 最新版本失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return githubRelease{}, fmt.Errorf("GitHub Release 接口返回 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxReleaseJSONBytes))
	if err != nil {
		return githubRelease{}, err
	}
	var rel githubRelease
	if err := json.Unmarshal(raw, &rel); err != nil {
		return githubRelease{}, fmt.Errorf("解析 CLIProxyAPI 发布信息失败: %w", err)
	}
	if strings.TrimSpace(rel.TagName) == "" {
		return githubRelease{}, errors.New("CLIProxyAPI 发布信息缺少版本号")
	}
	return rel, nil
}

// CheckEngine 检查 GitHub 上 CLIProxyAPI 最新版本并更新本地引擎状态。
func (m *Manager) CheckEngine(ctx context.Context) (EngineInfo, error) {
	rel, err := m.fetchLatestRelease(ctx)
	if err != nil {
		return EngineInfo{}, err
	}
	asset, _, assetErr := selectReleaseAsset(rel, runtime.GOOS, runtime.GOARCH)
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
	asset, checksumAsset, err := selectReleaseAsset(rel, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return fail(err)
	}
	expectedSHA := ""
	if checksumAsset.DownloadURL != "" {
		m.setDownloadProgress(12, "正在拉取 SHA-256 校验清单")
		if rawSum, sumErr := m.downloadBytes(ctx, checksumAsset.DownloadURL, maxChecksumBytes, nil); sumErr == nil {
			expectedSHA = parseChecksumForAsset(rawSum, asset.Name)
		}
	}

	m.setDownloadProgress(18, "正在下载 "+asset.Name)
	archiveData, err := m.downloadBytes(ctx, asset.DownloadURL, maxDownloadBytes, func(done, total int64) {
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
	if expectedSHA != "" && !strings.EqualFold(expectedSHA, actualSHA) {
		return fail(fmt.Errorf("CLIProxyAPI 校验和不一致（期望 %s，实际 %s）", expectedSHA[:12], actualSHA[:12]))
	}

	m.setDownloadProgress(88, "正在安全解压并校验可执行文件")
	binBytes, err := extractCLIProxyBinary(asset.Name, archiveData, runtime.GOOS)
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
	if m.IsRunning() {
		m.setDownloadProgress(92, "正在暂停旧引擎以原子更新")
		_ = m.stopProcessesOnly()
	}
	binPath := filepath.Join(dir, managedBinaryName(runtime.GOOS))
	if err := persistence.AtomicWriteFile(binPath, binBytes, 0o755); err != nil {
		return fail(fmt.Errorf("写入 CLIProxyAPI 可执行文件失败: %w", err))
	}
	meta := installedEngineMeta{
		Version:     strings.TrimSpace(tagName),
		AssetName:   assetName,
		SHA256:      actualSHA,
		InstalledAt: time.Now().UnixMilli(),
	}
	if metaRaw, mErr := json.MarshalIndent(meta, "", "  "); mErr == nil {
		_ = persistence.AtomicWriteFile(filepath.Join(dir, "meta.json"), metaRaw, 0o600)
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

func (m *Manager) downloadBytes(ctx context.Context, url string, maxBytes int64, onProgress func(done, total int64)) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "mote-codex-revproxy")
	resp, err := m.httpClient(5 * time.Minute).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("下载返回 HTTP %d", resp.StatusCode)
	}
	var out bytes.Buffer
	buf := make([]byte, 32*1024)
	limited := io.LimitReader(resp.Body, maxBytes+1)
	var readTotal int64
	lastTick := time.Now()
	for {
		n, rErr := limited.Read(buf)
		if n > 0 {
			readTotal += int64(n)
			if readTotal > maxBytes {
				return nil, errors.New("下载产物超出安全大小上限")
			}
			out.Write(buf[:n])
			if onProgress != nil && time.Since(lastTick) >= 180*time.Millisecond {
				lastTick = time.Now()
				onProgress(readTotal, resp.ContentLength)
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return nil, rErr
		}
	}
	if onProgress != nil {
		onProgress(readTotal, resp.ContentLength)
	}
	return out.Bytes(), nil
}

func isSafeArchivePath(name string) bool {
	if strings.TrimSpace(name) == "" {
		return false
	}
	clean := filepath.Clean(strings.ReplaceAll(name, "\\", "/"))
	if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") || strings.Contains(clean, "../") {
		return false
	}
	return true
}

func isTargetBinaryEntry(entryName, goos string) bool {
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(entryName, "\\", "/")))
	if goos == "windows" {
		return base == "cli-proxy-api.exe" || base == "cliproxyapi.exe"
	}
	return base == "cli-proxy-api" || base == "cliproxyapi"
}

func extractCLIProxyBinary(assetName string, archiveBytes []byte, goos string) ([]byte, error) {
	low := strings.ToLower(assetName)
	if strings.HasSuffix(low, ".zip") {
		return extractFromZip(archiveBytes, goos)
	}
	if strings.HasSuffix(low, ".tar.gz") || strings.HasSuffix(low, ".tgz") {
		return extractFromTarGz(archiveBytes, goos)
	}
	return nil, fmt.Errorf("不支持的归档格式: %s", assetName)
}

func extractFromZip(data []byte, goos string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("解析 ZIP 归档失败: %w", err)
	}
	if len(zr.File) > maxExtractEntries {
		return nil, errors.New("ZIP 归档条目数量超出安全上限")
	}
	for _, f := range zr.File {
		if !isSafeArchivePath(f.Name) {
			return nil, fmt.Errorf("拦截到不安全的归档路径: %s", f.Name)
		}
		if f.FileInfo().IsDir() || f.Mode()&os.ModeSymlink != 0 || !isTargetBinaryEntry(f.Name, goos) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		content, rErr := io.ReadAll(io.LimitReader(rc, maxExtractFileBytes+1))
		_ = rc.Close()
		if rErr != nil {
			return nil, rErr
		}
		if int64(len(content)) > maxExtractFileBytes {
			return nil, errors.New("解压产物超出单文件大小上限")
		}
		return content, nil
	}
	return nil, errors.New("归档内未找到 CLIProxyAPI 可执行文件")
}

func extractFromTarGz(data []byte, goos string) ([]byte, error) {
	gzr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("解析 tar.gz 归档失败: %w", err)
	}
	defer gzr.Close()
	tr := tar.NewReader(gzr)
	count := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		count++
		if count > maxExtractEntries {
			return nil, errors.New("tar.gz 归档条目数量超出安全上限")
		}
		if !isSafeArchivePath(hdr.Name) {
			return nil, fmt.Errorf("拦截到不安全的归档路径: %s", hdr.Name)
		}
		if hdr.Typeflag != tar.TypeReg || !isTargetBinaryEntry(hdr.Name, goos) {
			continue
		}
		content, rErr := io.ReadAll(io.LimitReader(tr, maxExtractFileBytes+1))
		if rErr != nil {
			return nil, rErr
		}
		if int64(len(content)) > maxExtractFileBytes {
			return nil, errors.New("解压产物超出单文件大小上限")
		}
		return content, nil
	}
	return nil, errors.New("tar.gz 归档内未找到 CLIProxyAPI 可执行文件")
}
