package updater

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"

	"mote/backend/internal/core/contract"
	netutil "mote/backend/internal/core/http"
)

const (
	publicFeedURLTemplate = "https://github.com/xdd666t/mote/releases/latest/download/update-%s-%s.json"
	updateFeedEnvKey      = "MOTE_UPDATE_FEED_URL"
	maxManifestReadBytes  = 1 << 20
)

type mygoUpdateProvider struct {
	checkMu       sync.Mutex
	installMu     sync.Mutex
	enabledOnce   sync.Once
	enabled       bool
	stagedMacOS   atomic.Bool
	goos          string
	cleanupFn     func() int
	mirrorPrefix  func() string
	beforeInstall func()
}

// InstallDesktopNetworkHooks 将 Windows 系统代理（WinHTTP/WinINET/PAC）与环境变量代理统一注入 core/http，
// 确保双击桌面图标启动时引擎下载与自动更新均能正确走系统代理。
func InstallDesktopNetworkHooks() {
	netutil.SetPlatformProxyProvider(netproxy.Proxy)
}

// NewMyGoUpdateProvider 提供公开仓库免 Token 的 Windows 桌面端 MyGo 原生自更新器桥接实现。
// 可选传入 beforeInstall 钩子，在原地热替换磁盘目录前冻结当前运行版本的前端静态快照。
func NewMyGoUpdateProvider(mirrorPrefixGetter func() string, beforeInstall ...func()) contract.DesktopUpdateProvider {
	var hook func()
	if len(beforeInstall) > 0 {
		hook = beforeInstall[0]
	}
	return &mygoUpdateProvider{
		goos:          runtime.GOOS,
		cleanupFn:     CleanupStaleUpdateDirs,
		mirrorPrefix:  mirrorPrefixGetter,
		beforeInstall: hook,
	}
}

func (p *mygoUpdateProvider) currentGOOS() string {
	if p.goos != "" {
		return p.goos
	}
	return runtime.GOOS
}

func (p *mygoUpdateProvider) runCleanup() {
	if p.cleanupFn != nil {
		p.cleanupFn()
		return
	}
	CleanupStaleUpdateDirs()
}

func (p *mygoUpdateProvider) handleInstallResult(installErr error) {
	if installErr == nil && p.currentGOOS() == "darwin" {
		// macOS 热更新采用 staged 目录（/Applications/.Mote.app.update-*），需保留至 Relaunch 退出后替换。
		p.stagedMacOS.Store(true)
		return
	}
	if !p.stagedMacOS.Load() {
		p.runCleanup()
	}
}

func isSelfUpdateBlockedByInstallPath(exePath string) bool {
	return isSelfUpdateBlockedForOS(runtime.GOOS, exePath, os.Getenv("APPIMAGE"))
}

func isSelfUpdateBlockedForOS(goos, exePath, appImagePath string) bool {
	return selfUpdateBlockReasonForOS(goos, exePath, appImagePath) != ""
}

func selfUpdateBlockReasonForOS(goos, exePath, appImagePath string) string {
	norm := filepath.ToSlash(strings.TrimSpace(exePath))
	if goos == "darwin" && strings.Contains(norm, "/AppTranslocation/") {
		// macOS Gatekeeper App Translocation 只读卷内禁止原地热更新
		return "当前应用运行于 macOS 临时隔离卷（AppTranslocation），请先将 Mote.app 拖入「应用程序」目录后再检查更新"
	}
	if goos == "linux" {
		// mygo v0.7.4 updater 明确禁用 AppImage 原地自更新（$APPIMAGE 非空时拒绝 install）
		if strings.TrimSpace(appImagePath) != "" {
			return "当前以 AppImage 格式运行，不支持应用内原地热更新，请前往 GitHub Release 下载新版 AppImage 替换"
		}
		for _, sysPrefix := range []string{"/usr/bin/", "/usr/lib/", "/opt/mote/", "/snap/", "/app/"} {
			if strings.HasPrefix(norm, sysPrefix) {
				return "当前通过系统安装包运行于只读目录，请使用对应的 .deb/.rpm 或软件包管理器升级"
			}
		}
	}
	return ""
}

func (p *mygoUpdateProvider) DisabledReason() string {
	if exe, err := os.Executable(); err == nil {
		if reason := selfUpdateBlockReasonForOS(runtime.GOOS, exe, os.Getenv("APPIMAGE")); reason != "" {
			return reason
		}
	}
	return "当前为开发/未打包模式或安装目录无写入权限，自更新仅在可写的生产版本中启用"
}

func (p *mygoUpdateProvider) Enabled() bool {
	// mygo.Updater.Enabled 每次调用都会在安装目录父级创建并删除 .mygo-update-* 探针目录；
	// 同一进程运行期安装目录不变，按单次探测缓存结果即可避免反复创建/删除目录。
	p.enabledOnce.Do(func() {
		if exe, err := os.Executable(); err == nil && isSelfUpdateBlockedByInstallPath(exe) {
			p.enabled = false
			return
		}
		p.enabled = mygo.Updater.Enabled()
	})
	return p.enabled
}

func (p *mygoUpdateProvider) resolveFeedURL() string {
	if override := strings.TrimSpace(os.Getenv(updateFeedEnvKey)); override != "" {
		return override
	}
	return fmt.Sprintf(publicFeedURLTemplate, runtime.GOOS, runtime.GOARCH)
}

func (p *mygoUpdateProvider) resolveMirrorPrefix() string {
	if p.mirrorPrefix == nil {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(p.mirrorPrefix()), "/")
}

func (p *mygoUpdateProvider) Check(ctx context.Context) (*contract.DesktopReleaseInfo, error) {
	if !p.Enabled() {
		return nil, nil
	}
	p.checkMu.Lock()
	src := &publicUpdateSource{
		feedURL:      p.resolveFeedURL(),
		mirrorPrefix: p.resolveMirrorPrefix(),
		client:       &http.Client{Transport: netproxy.Transport(), Timeout: 30 * time.Second},
		dlClient:     &http.Client{Transport: netproxy.Transport()},
	}
	mygo.Updater.SetSource(src)
	up, err := mygo.Updater.Check(ctx)
	p.checkMu.Unlock()
	if err != nil {
		return nil, err
	}
	if up == nil {
		return nil, nil
	}
	notes := strings.TrimSpace(up.Notes)
	if notes == "" {
		notes = strings.TrimSpace(src.lastNotes())
	}
	origInstall := up.Install
	installFn := func(installCtx context.Context, onProgress func(downloaded, total int64)) error {
		p.installMu.Lock()
		defer p.installMu.Unlock()
		if p.beforeInstall != nil {
			p.beforeInstall()
		}
		installErr := origInstall(installCtx, onProgress)
		p.handleInstallResult(installErr)
		return installErr
	}
	return &contract.DesktopReleaseInfo{
		Version:     up.Version,
		Notes:       notes,
		ForceUpdate: src.lastForceUpdate(),
		Install:     installFn,
	}, nil
}

func (p *mygoUpdateProvider) Relaunch() {
	if p.Enabled() {
		mygo.App.Relaunch()
	}
}

func (p *mygoUpdateProvider) CleanupLeftovers() {
	if p.currentGOOS() == "darwin" && p.stagedMacOS.Load() {
		return
	}
	p.runCleanup()
}

// publicUpdateSource 实现 mygo.UpdateSource：零 Token 访问公开 GitHub Release 清单与签名归档，
// 支持复用用户配置的下载镜像前缀并在失败时自动回退至 GitHub 官方源，同时透传扩展字段 forceUpdate。
type publicUpdateSource struct {
	mu           sync.RWMutex
	feedURL      string
	mirrorPrefix string
	client       *http.Client
	dlClient     *http.Client
	forceUpdate  bool
	releaseNotes string
}

func (s *publicUpdateSource) lastForceUpdate() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.forceUpdate
}

func (s *publicUpdateSource) lastNotes() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.releaseNotes
}

func (s *publicUpdateSource) Manifest(ctx context.Context, _ bool) (io.ReadCloser, error) {
	body, err := s.fetchWithFallback(ctx, s.client, s.feedURL)
	if err != nil {
		return nil, err
	}
	defer body.Close()

	raw, err := io.ReadAll(io.LimitReader(body, maxManifestReadBytes))
	if err != nil {
		return nil, fmt.Errorf("读取更新清单失败: %w", err)
	}

	var meta struct {
		Notes       string `json:"notes"`
		ForceUpdate bool   `json:"forceUpdate"`
	}
	if json.Unmarshal(raw, &meta) == nil {
		s.mu.Lock()
		s.forceUpdate = meta.ForceUpdate
		s.releaseNotes = strings.TrimSpace(meta.Notes)
		s.mu.Unlock()
	}
	return io.NopCloser(bytes.NewReader(raw)), nil
}

func (s *publicUpdateSource) Open(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	return s.fetchWithFallback(ctx, s.dlClient, rawURL)
}

func (s *publicUpdateSource) candidateURLs(rawURL string) []string {
	clean := strings.TrimSpace(rawURL)
	if clean == "" {
		return nil
	}
	if s.mirrorPrefix != "" && strings.HasPrefix(clean, "https://github.com/") {
		return []string{s.mirrorPrefix + "/" + clean, clean}
	}
	return []string{clean}
}

func (s *publicUpdateSource) fetchWithFallback(ctx context.Context, client *http.Client, rawURL string) (io.ReadCloser, error) {
	candidates := s.candidateURLs(rawURL)
	if len(candidates) == 0 {
		return nil, fmt.Errorf("更新地址为空")
	}
	var lastErr error
	for _, target := range candidates {
		rc, err := fetchPublicURL(ctx, client, target)
		if err == nil {
			return rc, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, lastErr
}

func fetchPublicURL(ctx context.Context, client *http.Client, rawURL string) (io.ReadCloser, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && isLoopbackHost(parsed.Hostname())) {
		return nil, fmt.Errorf("拒绝非 HTTPS 更新源: %s", rawURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	// 保持纯 ASCII User-Agent，避免 GitHub CDN 对非 ASCII UA 返回 400
	req.Header.Set("User-Agent", "mote-mygo-updater")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("GET %s: HTTP %d", rawURL, resp.StatusCode)
	}
	return resp.Body, nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
