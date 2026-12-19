package netutil

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	platformProxyMu sync.RWMutex
	platformProxyFn func(*http.Request) (*url.URL, error)
)

// SetPlatformProxyProvider 允许桌面宿主（如 desktophost/mygo）注入系统级代理探测函数（WinHTTP/WinINET/PAC），
// 同时保持 core/http 零 GUI 宿主依赖。
func SetPlatformProxyProvider(fn func(*http.Request) (*url.URL, error)) {
	platformProxyMu.Lock()
	platformProxyFn = fn
	platformProxyMu.Unlock()
}

func resolvePlatformProxy(req *http.Request) (*url.URL, error) {
	platformProxyMu.RLock()
	fn := platformProxyFn
	platformProxyMu.RUnlock()
	if fn != nil {
		return fn(req)
	}
	return http.ProxyFromEnvironment(req)
}

// ResolveProxy 解析当前平台生效的系统代理或环境变量代理（供核心与特性 HTTP 客户端复用）。
func ResolveProxy(req *http.Request) (*url.URL, error) {
	return resolvePlatformProxy(req)
}

const (
	DefaultMaxDownloadBytes int64 = 2 * 1024 * 1024 * 1024 // 2 GB safety cap
	MaxExtractFiles         int   = 10_000
	MaxExtractSingleFile    int64 = 1024 * 1024 * 1024     // 1 GB per file
	MaxExtractTotalBytes    int64 = 3 * 1024 * 1024 * 1024 // 3 GB total cap
)

// Client 持有受控连接池与超时策略，退出时必须关闭闲置连接。
type Client struct {
	httpClient *http.Client
}

func NewClient(timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	transport := &http.Transport{
		Proxy:                 resolvePlatformProxy,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       60 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	}
	return &Client{
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   timeout,
		},
	}
}

func (c *Client) HTTPClient() *http.Client {
	return c.httpClient
}

func (c *Client) CloseIdleConnections() {
	if c != nil && c.httpClient != nil {
		c.httpClient.CloseIdleConnections()
	}
}

// DownloadOptions 描述受控文件下载与强校验参数。
type DownloadOptions struct {
	URLs           []string
	DestPath       string
	ExpectedSHA256 string
	MaxBytes       int64
	OnProgress     func(downloaded, total int64)
}

// DownloadFile 按序尝试下载源列表，自动关闭响应体、限制字节上限并校验 64 位 SHA-256。
func (c *Client) DownloadFile(ctx context.Context, opts DownloadOptions) (string, error) {
	if len(opts.URLs) == 0 {
		return "", errors.New("下载地址列表为空")
	}
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxDownloadBytes
	}
	if err := os.MkdirAll(filepath.Dir(opts.DestPath), 0o755); err != nil {
		return "", err
	}

	var lastErr error
	for _, rawURL := range opts.URLs {
		trimmed := strings.TrimSpace(rawURL)
		if trimmed == "" {
			continue
		}
		sum, err := c.downloadSingle(ctx, trimmed, opts.DestPath, maxBytes, opts.ExpectedSHA256, opts.OnProgress)
		if err == nil {
			return sum, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	if lastErr == nil {
		lastErr = errors.New("所有下载地址均无效")
	}
	return "", lastErr
}

func (c *Client) downloadSingle(
	ctx context.Context,
	rawURL string,
	destPath string,
	maxBytes int64,
	expectedSHA256 string,
	onProgress func(downloaded, total int64),
) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "MoteHalo-Desktop-EngineHub/0.1")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("下载失败 HTTP %d (%s)", resp.StatusCode, rawURL)
	}
	lowerDest := strings.ToLower(destPath)
	contentType := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if strings.Contains(contentType, "text/html") &&
		!strings.HasSuffix(lowerDest, ".html") &&
		!strings.HasSuffix(lowerDest, ".htm") {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("下载源返回了 HTML 页面而非二进制文件 (%s)", rawURL)
	}

	tmpFile, err := os.CreateTemp(filepath.Dir(destPath), ".motehalo-dl-*.part")
	if err != nil {
		return "", err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	limited := io.LimitReader(resp.Body, maxBytes+1)
	buf := make([]byte, 32*1024)
	var written int64
	total := resp.ContentLength

	for {
		n, readErr := limited.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > maxBytes {
				_ = tmpFile.Close()
				return "", fmt.Errorf("下载文件超出最大字节上限 (%d bytes)", maxBytes)
			}
			if _, wErr := tmpFile.Write(buf[:n]); wErr != nil {
				_ = tmpFile.Close()
				return "", wErr
			}
			_, _ = hasher.Write(buf[:n])
			if onProgress != nil {
				onProgress(written, total)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = tmpFile.Close()
			return "", readErr
		}
	}

	if err = tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return "", err
	}
	if err = tmpFile.Close(); err != nil {
		return "", err
	}

	actualHash := hex.EncodeToString(hasher.Sum(nil))
	wantHash := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if wantHash != "" && actualHash != wantHash {
		return "", fmt.Errorf("SHA-256 校验失败: 期望 %s, 实际 %s", wantHash, actualHash)
	}

	if err = os.Rename(tmpPath, destPath); err != nil {
		return "", fmt.Errorf("落盘下载文件失败: %w", err)
	}
	cleanup = false
	return actualHash, nil
}

// SafeExtractZip 防 Zip-Slip 与 Zip-Bomb 安全解压 ZIP 归档。
func SafeExtractZip(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(absDest, 0o755); err != nil {
		return err
	}

	var totalBytes int64
	fileCount := 0
	for _, f := range zr.File {
		fileCount++
		if fileCount > MaxExtractFiles {
			return fmt.Errorf("归档文件数超出安全上限 (%d)", MaxExtractFiles)
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("拒绝解压符号链接条目: %s", f.Name)
		}
		target, pathErr := safeJoinDest(absDest, f.Name)
		if pathErr != nil {
			return pathErr
		}
		if f.FileInfo().IsDir() {
			if err = os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err = os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		n, copyErr := extractZipEntry(f, target, MaxExtractSingleFile)
		if copyErr != nil {
			return copyErr
		}
		totalBytes += n
		if totalBytes > MaxExtractTotalBytes {
			return fmt.Errorf("归档总解压体积超出安全上限 (%d bytes)", MaxExtractTotalBytes)
		}
	}
	return nil
}

func extractZipEntry(f *zip.File, target string, maxSingle int64) (int64, error) {
	rc, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer rc.Close()

	mode := f.Mode().Perm()
	if mode == 0 {
		mode = 0o644
	}
	mode |= 0o200 // 确保 owner 可写，避免 Windows 卸载只读文件失败
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return 0, err
	}
	n, copyErr := io.Copy(out, io.LimitReader(rc, maxSingle+1))
	closeErr := out.Close()
	if copyErr != nil {
		return 0, copyErr
	}
	if closeErr != nil {
		return 0, closeErr
	}
	if n > maxSingle {
		_ = os.Remove(target)
		return 0, fmt.Errorf("单文件解压体积超出安全上限: %s", f.Name)
	}
	return n, nil
}

// SafeExtractTarGz 防 Zip-Slip 与 Zip-Bomb 安全解压 .tar.gz 归档。
func SafeExtractTarGz(tarGzPath, destDir string) error {
	f, err := os.Open(tarGzPath)
	if err != nil {
		return err
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gzr.Close()

	return safeExtractTarReader(gzr, destDir)
}

// SafeExtractTarBz2 防 Zip-Slip 与 Zip-Bomb 安全解压 .tar.bz2 归档（如 Sherpa-ONNX 模型包）。
func SafeExtractTarBz2(tarBz2Path, destDir string) error {
	f, err := os.Open(tarBz2Path)
	if err != nil {
		return err
	}
	defer f.Close()

	bzr := bzip2.NewReader(f)
	return safeExtractTarReader(bzr, destDir)
}

func safeExtractTarReader(r io.Reader, destDir string) error {
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(absDest, 0o755); err != nil {
		return err
	}

	tr := tar.NewReader(r)
	var totalBytes int64
	fileCount := 0
	for {
		hdr, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return nextErr
		}
		fileCount++
		if fileCount > MaxExtractFiles {
			return fmt.Errorf("归档文件数超出安全上限 (%d)", MaxExtractFiles)
		}
		if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
			return fmt.Errorf("拒绝解压链接条目: %s", hdr.Name)
		}
		target, pathErr := safeJoinDest(absDest, hdr.Name)
		if pathErr != nil {
			return pathErr
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err = os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err = os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & os.ModePerm
			if mode == 0 {
				mode = 0o644
			}
			mode |= 0o200 // 确保 owner 可写，避免 Windows 卸载只读文件失败
			out, createErr := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if createErr != nil {
				return createErr
			}
			n, copyErr := io.Copy(out, io.LimitReader(tr, MaxExtractSingleFile+1))
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			if n > MaxExtractSingleFile {
				_ = os.Remove(target)
				return fmt.Errorf("单文件解压体积超出安全上限: %s", hdr.Name)
			}
			totalBytes += n
			if totalBytes > MaxExtractTotalBytes {
				return fmt.Errorf("归档总解压体积超出安全上限 (%d bytes)", MaxExtractTotalBytes)
			}
		}
	}
	return nil
}

func safeJoinDest(absDest, entryName string) (string, error) {
	// 统一斜杠后再检查，防止跨平台归档中的反斜杠或 Windows 盘符相对路径穿越（如 C:evil.txt / ..\evil）
	normalized := strings.ReplaceAll(strings.TrimSpace(entryName), "\\", "/")
	if normalized == "" {
		return "", fmt.Errorf("拦截空归档路径: %q", entryName)
	}
	if strings.HasPrefix(normalized, "/") || strings.Contains(normalized, "\x00") {
		return "", fmt.Errorf("拦截非法归档绝对路径: %s", entryName)
	}
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return "", fmt.Errorf("拦截非法归档路径穿越: %s", entryName)
		}
	}
	cleaned := filepath.Clean(filepath.FromSlash(normalized))
	if filepath.IsAbs(cleaned) || filepath.VolumeName(cleaned) != "" {
		return "", fmt.Errorf("拦截非法归档盘符或绝对路径: %s", entryName)
	}
	target := filepath.Join(absDest, cleaned)
	rel, err := filepath.Rel(absDest, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("拦截非法归档逃逸路径: %s", entryName)
	}
	return target, nil
}
