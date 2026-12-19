package gateway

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
)

const (
	MaxReleaseJSONBytes = 2 * 1024 * 1024
	MaxChecksumBytes    = 256 * 1024
	MaxDownloadBytes    = 128 * 1024 * 1024
)

type InstalledEngineMeta struct {
	Version     string `json:"version"`
	AssetName   string `json:"assetName"`
	SHA256      string `json:"sha256"`
	InstalledAt int64  `json:"installedAt"`
}

func ManagedEngineDir(rootDir string) string {
	if strings.TrimSpace(rootDir) == "" {
		return ""
	}
	return filepath.Join(rootDir, "engine")
}

func ManagedBinaryName(goos string) string {
	if goos == "windows" {
		return "cli-proxy-api.exe"
	}
	return "cli-proxy-api"
}

func RemoveManagedEngineDir(dir string) error {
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

func InspectInstalledEngine(base EngineInfo, rootDir, customPath string) EngineInfo {
	info := base
	if custom := strings.TrimSpace(customPath); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			info.Installed, info.BinaryPath, info.Source, info.UpdateAvailable = true, custom, "custom", false
			return info
		}
		info.Installed, info.BinaryPath, info.Source = false, custom, "missing"
		info.DownloadError = "指定的本地 CLIProxyAPI 可执行文件不存在"
		return info
	}
	dir := ManagedEngineDir(rootDir)
	binPath := filepath.Join(dir, ManagedBinaryName(runtime.GOOS))
	if st, err := os.Stat(binPath); err == nil && !st.IsDir() {
		info.Installed, info.BinaryPath, info.Source = true, binPath, "managed"
		if raw, rErr := os.ReadFile(filepath.Join(dir, "meta.json")); rErr == nil {
			var meta InstalledEngineMeta
			if json.Unmarshal(raw, &meta) == nil {
				info.Version, info.AssetName = meta.Version, meta.AssetName
			}
		}
	} else {
		info.Installed, info.BinaryPath, info.Source, info.Version = false, binPath, "missing", ""
	}
	info.UpdateAvailable = info.Installed && info.Source == "managed" && info.LatestVersion != "" && info.Version != "" && info.LatestVersion != info.Version
	return info
}

func FetchLatestRelease(ctx context.Context, client *http.Client, url string) (Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "motehalo-codex-revproxy")
	resp, err := client.Do(req)
	if err != nil {
		return Release{}, fmt.Errorf("检查 CLIProxyAPI 最新版本失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Release{}, fmt.Errorf("GitHub Release 接口返回 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxReleaseJSONBytes))
	if err != nil {
		return Release{}, err
	}
	var rel Release
	if err := json.Unmarshal(raw, &rel); err != nil {
		return Release{}, fmt.Errorf("解析 CLIProxyAPI 发布信息失败: %w", err)
	}
	if strings.TrimSpace(rel.TagName) == "" {
		return Release{}, errors.New("CLIProxyAPI 发布信息缺少版本号")
	}
	return rel, nil
}

type VerifiedBinary struct {
	TagName   string
	AssetName string
	SHA256    string
	Bytes     []byte
}

func FetchAndVerifyBinary(
	ctx context.Context,
	metaClient, dlClient *http.Client,
	releaseURL string,
	onProgress func(pct int, stage string),
) (VerifiedBinary, error) {
	rel, err := FetchLatestRelease(ctx, metaClient, releaseURL)
	if err != nil {
		return VerifiedBinary{}, err
	}
	asset, checksumAsset, err := SelectReleaseAsset(rel, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return VerifiedBinary{}, err
	}
	expectedSHA := ""
	if checksumAsset.DownloadURL != "" {
		onProgress(12, "正在拉取 SHA-256 校验清单")
		if rawSum, sumErr := Download(dlClient, ctx, checksumAsset.DownloadURL, MaxChecksumBytes, nil); sumErr == nil {
			expectedSHA = ParseChecksumForAsset(rawSum, asset.Name)
		}
	}
	onProgress(18, "正在下载 "+asset.Name)
	archiveData, err := Download(dlClient, ctx, asset.DownloadURL, MaxDownloadBytes, func(done, total int64) {
		if total > 0 {
			pct := min(83, 18+int(done*65/total))
			onProgress(pct, fmt.Sprintf("正在下载 %s (%.1f/%.1f MB)", asset.Name, float64(done)/(1024*1024), float64(total)/(1024*1024)))
		}
	})
	if err != nil {
		return VerifiedBinary{}, fmt.Errorf("下载 CLIProxyAPI 失败: %w", err)
	}
	sum := sha256.Sum256(archiveData)
	actualSHA := hex.EncodeToString(sum[:])
	if expectedSHA == "" {
		return VerifiedBinary{}, errors.New("未取得发布校验和，已取消安装")
	}
	if !strings.EqualFold(expectedSHA, actualSHA) {
		return VerifiedBinary{}, fmt.Errorf("CLIProxyAPI 校验和不一致（期望 %s，实际 %s）", expectedSHA[:12], actualSHA[:12])
	}
	onProgress(88, "正在安全解压并校验可执行文件")
	binBytes, err := ExtractBinary(asset.Name, archiveData, runtime.GOOS)
	if err != nil {
		return VerifiedBinary{}, err
	}
	return VerifiedBinary{TagName: rel.TagName, AssetName: asset.Name, SHA256: actualSHA, Bytes: binBytes}, nil
}
