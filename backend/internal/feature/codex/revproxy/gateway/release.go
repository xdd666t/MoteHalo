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

	"motehalo/backend/internal/core/i18n"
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
		info.DownloadError = i18n.T("codex.gwCustomBinMissing")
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
		return Release{}, fmt.Errorf("%s: %w", i18n.T("codex.gwCheckLatestFailed"), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Release{}, errors.New(i18n.T("codex.gwGitHubHTTP", resp.StatusCode))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxReleaseJSONBytes))
	if err != nil {
		return Release{}, err
	}
	var rel Release
	if err := json.Unmarshal(raw, &rel); err != nil {
		return Release{}, fmt.Errorf("%s: %w", i18n.T("codex.gwParseReleaseFailed"), err)
	}
	if strings.TrimSpace(rel.TagName) == "" {
		return Release{}, errors.New(i18n.T("codex.gwReleaseMissingVersion"))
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
		onProgress(12, i18n.T("codex.gwFetchingChecksums"))
		if rawSum, sumErr := Download(dlClient, ctx, checksumAsset.DownloadURL, MaxChecksumBytes, nil); sumErr == nil {
			expectedSHA = ParseChecksumForAsset(rawSum, asset.Name)
		}
	}
	onProgress(18, i18n.T("codex.gwDownloadingAsset", asset.Name))
	archiveData, err := Download(dlClient, ctx, asset.DownloadURL, MaxDownloadBytes, func(done, total int64) {
		if total > 0 {
			pct := min(83, 18+int(done*65/total))
			onProgress(pct, i18n.T("codex.gwDownloadingAssetProgress", asset.Name, float64(done)/(1024*1024), float64(total)/(1024*1024)))
		}
	})
	if err != nil {
		return VerifiedBinary{}, fmt.Errorf("%s: %w", i18n.T("codex.gwDownloadFailed"), err)
	}
	sum := sha256.Sum256(archiveData)
	actualSHA := hex.EncodeToString(sum[:])
	if expectedSHA == "" {
		return VerifiedBinary{}, errors.New(i18n.T("codex.gwChecksumMissing"))
	}
	if !strings.EqualFold(expectedSHA, actualSHA) {
		return VerifiedBinary{}, errors.New(i18n.T("codex.gwChecksumMismatch", expectedSHA[:12], actualSHA[:12]))
	}
	onProgress(88, i18n.T("codex.gwExtractingBinary"))
	binBytes, err := ExtractBinary(asset.Name, archiveData, runtime.GOOS)
	if err != nil {
		return VerifiedBinary{}, err
	}
	return VerifiedBinary{TagName: rel.TagName, AssetName: asset.Name, SHA256: actualSHA, Bytes: binBytes}, nil
}
