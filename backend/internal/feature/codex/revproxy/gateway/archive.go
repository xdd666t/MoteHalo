package gateway

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/core/i18n"
)

const maxExtractEntries = 64
const maxExtractFileBytes = 150 * 1024 * 1024

type Release struct {
	TagName string         `json:"tag_name"`
	Assets  []ReleaseAsset `json:"assets"`
}

type ReleaseAsset struct {
	Name        string `json:"name"`
	DownloadURL string `json:"browser_download_url"`
	Size        int64  `json:"size"`
}

func resolvePlatformAssetSuffix(goos, goarch string) (string, error) {
	var archToken string
	switch goarch {
	case "amd64":
		archToken = "amd64"
	case "arm64":
		archToken = "aarch64"
	default:
		return "", errors.New(i18n.T("codex.gwArchUnsupported", goos, goarch))
	}
	switch goos {
	case "windows":
		return fmt.Sprintf("_windows_%s.zip", archToken), nil
	case "darwin":
		return fmt.Sprintf("_darwin_%s.tar.gz", archToken), nil
	case "linux":
		return fmt.Sprintf("_linux_%s.tar.gz", archToken), nil
	default:
		return "", errors.New(i18n.T("codex.gwOSUnsupported", goos, goarch))
	}
}

func SelectReleaseAsset(rel Release, goos, goarch string) (ReleaseAsset, ReleaseAsset, error) {
	suffix, err := resolvePlatformAssetSuffix(goos, goarch)
	if err != nil {
		return ReleaseAsset{}, ReleaseAsset{}, err
	}
	var binAsset, checksumAsset ReleaseAsset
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
		return ReleaseAsset{}, ReleaseAsset{}, errors.New(i18n.T("codex.gwNoAssetForPlatform", rel.TagName, goos, goarch))
	}
	return binAsset, checksumAsset, nil
}

func ParseChecksumForAsset(raw []byte, assetName string) string {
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

func ExtractBinary(assetName string, archiveBytes []byte, goos string) ([]byte, error) {
	low := strings.ToLower(assetName)
	if strings.HasSuffix(low, ".zip") {
		return extractFromZip(archiveBytes, goos)
	}
	if strings.HasSuffix(low, ".tar.gz") || strings.HasSuffix(low, ".tgz") {
		return extractFromTarGz(archiveBytes, goos)
	}
	return nil, errors.New(i18n.T("codex.gwUnsupportedArchive", assetName))
}

func extractFromZip(data []byte, goos string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("codex.gwParseZipFailed"), err)
	}
	if len(zr.File) > maxExtractEntries {
		return nil, errors.New(i18n.T("codex.gwZipTooManyEntries"))
	}
	for _, f := range zr.File {
		if !isSafeArchivePath(f.Name) {
			return nil, errors.New(i18n.T("codex.gwUnsafeArchivePath", f.Name))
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
			return nil, errors.New(i18n.T("codex.gwExtractedTooLarge"))
		}
		return content, nil
	}
	return nil, errors.New(i18n.T("codex.gwBinaryMissingInZip"))
}

func extractFromTarGz(data []byte, goos string) ([]byte, error) {
	gzr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("codex.gwParseTarGzFailed"), err)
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
			return nil, errors.New(i18n.T("codex.gwTarGzTooManyEntries"))
		}
		if !isSafeArchivePath(hdr.Name) {
			return nil, errors.New(i18n.T("codex.gwUnsafeArchivePath", hdr.Name))
		}
		if hdr.Typeflag != tar.TypeReg || !isTargetBinaryEntry(hdr.Name, goos) {
			continue
		}
		content, rErr := io.ReadAll(io.LimitReader(tr, maxExtractFileBytes+1))
		if rErr != nil {
			return nil, rErr
		}
		if int64(len(content)) > maxExtractFileBytes {
			return nil, errors.New(i18n.T("codex.gwExtractedTooLarge"))
		}
		return content, nil
	}
	return nil, errors.New(i18n.T("codex.gwBinaryMissingInTarGz"))
}
