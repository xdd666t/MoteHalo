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

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	netutil "motehalo/backend/internal/core/http"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

// updatePublicKey 由构建阶段通过 -ldflags -X 与 github.com/egoist/mygo.packageUpdateKey 同步注入，
// 供 Windows 退出后安全替换兜底通道严格复用同一套 Ed25519 验签。
var updatePublicKey string

const (
	publicFeedURLTemplate = "https://github.com/xdd666t/MoteHalo/releases/latest/download/update-%s-%s.json"
	updateFeedEnvKey      = "MOTEHALO_UPDATE_FEED_URL"
	legacyUpdateFeedEnv   = "MOTE_UPDATE_FEED_URL"
	maxManifestReadBytes  = 1 << 20
)

type mygoUpdateProvider struct {
	checkMu          sync.Mutex
	installMu        sync.Mutex
	stagedMu         sync.Mutex
	enabledOnce      sync.Once
	enabled          bool
	nativeEnabled    bool
	stagedMacOS      atomic.Bool
	stagedWindows    *windowsStagedSession
	goos             string
	cleanupFn        func() int
	cleanupExclFn    func(excludeDir string) int
	mirrorPrefix     func() string
	beforeInstall    func()
	launchHelperFn   func(helperExe, jobPath string, elevated bool) error
	quitAppFn        func()
	needsElevationFn func(targetDir, exePath string) bool
}

// InstallDesktopNetworkHooks 将 Windows 系统代理（WinHTTP/WinINET/PAC）与环境变量代理统一注入 core/http，
// 确保双击桌面图标启动时引擎下载与自动更新均能正确走系统代理。
func InstallDesktopNetworkHooks() {
	netutil.SetPlatformProxyProvider(netproxy.Proxy)
}

// NewMyGoUpdateProvider 提供公开仓库免 Token 的 Windows 桌面端 MyGo 原生自更新器桥接实现。
// 可选传入 beforeInstall 钩子，在原地热替换磁盘目录前冻结当前运行版本的前端静态快照。
func NewMyGoUpdateProvider(mirrorPrefixGetter func() string, beforeInstall ...func()) contract.DesktopUpdateProvider {
	return NewMyGoUpdateProviderWithQuit(mirrorPrefixGetter, nil, beforeInstall...)
}

// NewMyGoUpdateProviderWithQuit 与 NewMyGoUpdateProvider 相同，但允许桌面组合根注入优雅退出回调，
// 使 Windows 退出后替换助手启动后能立即按「卸载 UI/WebView -> 后台刷盘 -> 结束主循环」顺序退出。
func NewMyGoUpdateProviderWithQuit(mirrorPrefixGetter func() string, quitFn func(), beforeInstall ...func()) contract.DesktopUpdateProvider {
	var hook func()
	if len(beforeInstall) > 0 {
		hook = beforeInstall[0]
	}
	if quitFn == nil {
		quitFn = mygo.App.Quit
	}
	return &mygoUpdateProvider{
		goos:             runtime.GOOS,
		cleanupFn:        CleanupStaleUpdateDirs,
		cleanupExclFn:    cleanupStaleUpdateDirsExcluding,
		mirrorPrefix:     mirrorPrefixGetter,
		beforeInstall:    hook,
		launchHelperFn:   launchStagedHelper,
		quitAppFn:        quitFn,
		needsElevationFn: needsElevationForTarget,
	}
}

func (p *mygoUpdateProvider) currentGOOS() string {
	if p.goos != "" {
		return p.goos
	}
	return runtime.GOOS
}

func (p *mygoUpdateProvider) runCleanup() {
	excludeDir := p.activeWindowsStagedDir()
	if excludeDir != "" {
		if p.cleanupExclFn != nil {
			p.cleanupExclFn(excludeDir)
			return
		}
		if p.cleanupFn == nil {
			cleanupStaleUpdateDirsExcluding(excludeDir)
		}
		return
	}
	if p.cleanupFn != nil {
		p.cleanupFn()
		return
	}
	CleanupStaleUpdateDirs()
}

func (p *mygoUpdateProvider) activeWindowsStagedDir() string {
	p.stagedMu.Lock()
	defer p.stagedMu.Unlock()
	if p.stagedWindows == nil {
		return ""
	}
	return p.stagedWindows.workDir
}

func (p *mygoUpdateProvider) replaceWindowsStaged(next *windowsStagedSession) {
	p.stagedMu.Lock()
	prev := p.stagedWindows
	p.stagedWindows = next
	p.stagedMu.Unlock()
	if prev != nil && (next == nil || prev.workDir != next.workDir) {
		_ = removeAllWithRetry(prev.workDir, 3)
	}
}

func (p *mygoUpdateProvider) handleInstallResult(installErr error) {
	if installErr == nil && p.currentGOOS() == "darwin" {
		// macOS 热更新采用 staged 目录（/Applications/.MoteHalo.app.update-*），需保留至 Relaunch 退出后替换。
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
		return i18n.T("desktop_updater.bridge.macTranslocation")
	}
	if goos == "linux" {
		// mygo v0.7.4 updater 明确禁用 AppImage 原地自更新（$APPIMAGE 非空时拒绝 install）
		if strings.TrimSpace(appImagePath) != "" {
			return i18n.T("desktop_updater.bridge.linuxAppImage")
		}
		for _, sysPrefix := range []string{"/usr/bin/", "/usr/lib/", "/opt/motehalo/", "/snap/", "/app/"} {
			if strings.HasPrefix(norm, sysPrefix) {
				return i18n.T("desktop_updater.bridge.linuxReadOnly")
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
	return i18n.T("desktop_updater.bridge.disabledGeneric")
}

func (p *mygoUpdateProvider) Enabled() bool {
	// mygo.Updater.Enabled 每次调用都会在安装目录父级创建并删除 .mygo-update-* 探针目录；
	// 同一进程运行期安装目录不变，按单次探测缓存结果即可避免反复创建/删除目录。
	p.enabledOnce.Do(func() {
		if exe, err := os.Executable(); err == nil && isSelfUpdateBlockedByInstallPath(exe) {
			p.enabled = false
			return
		}
		p.nativeEnabled = mygo.Updater.Enabled()
		if p.nativeEnabled {
			p.enabled = true
			return
		}
		// Windows 生产版本安装在受保护目录（如 Program Files）导致父目录不可写时，
		// 只要具备编译期 Ed25519 公钥且当前用户缓存目录可写，仍启用退出后暂存 + 按需 UAC 更新。
		if p.currentGOOS() == "windows" && !mygo.IsDev() && strings.TrimSpace(updatePublicKey) != "" {
			if _, err := stagedUpdateRootDir(); err == nil {
				p.enabled = true
			}
		}
	})
	return p.enabled
}

func (p *mygoUpdateProvider) resolveFeedURL() string {
	if override := strings.TrimSpace(os.Getenv(updateFeedEnvKey)); override != "" {
		return override
	}
	if legacy := strings.TrimSpace(os.Getenv(legacyUpdateFeedEnv)); legacy != "" {
		return legacy
	}
	return fmt.Sprintf(publicFeedURLTemplate, runtime.GOOS, runtime.GOARCH)
}

func (p *mygoUpdateProvider) resolveMirrorPrefix() string {
	if p.mirrorPrefix == nil {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(p.mirrorPrefix()), "/")
}

func (p *mygoUpdateProvider) newPublicSource() *publicUpdateSource {
	cacheDir := ""
	if p.currentGOOS() == "windows" && strings.TrimSpace(updatePublicKey) != "" {
		if root, err := stagedUpdateRootDir(); err == nil {
			cacheDir = root
		}
	}
	return &publicUpdateSource{
		feedURL:      p.resolveFeedURL(),
		mirrorPrefix: p.resolveMirrorPrefix(),
		client:       &http.Client{Transport: netproxy.Transport(), Timeout: 30 * time.Second},
		dlClient:     &http.Client{Transport: netproxy.Transport()},
		cacheDir:     cacheDir,
	}
}

func (p *mygoUpdateProvider) Check(ctx context.Context) (*contract.DesktopReleaseInfo, error) {
	if !p.Enabled() {
		return nil, nil
	}
	src := p.newPublicSource()
	if !p.nativeEnabled {
		return p.checkWindowsStagedOnly(ctx, src)
	}
	p.checkMu.Lock()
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
		defer src.discardCachedArchive()
		if p.beforeInstall != nil {
			p.beforeInstall()
		}
		installErr := origInstall(installCtx, onProgress)
		if installErr == nil {
			p.replaceWindowsStaged(nil)
			p.handleInstallResult(nil)
			return nil
		}
		if p.currentGOOS() == "windows" && isReplaceLockOrPermissionError(installErr) {
			stageErr := p.stageWindowsUpdateFallback(installCtx, src, onProgress)
			if stageErr == nil {
				p.handleInstallResult(nil)
				return nil
			}
			p.handleInstallResult(installErr)
			return fmt.Errorf(i18n.T("desktop_updater.bridge.stagedFallbackFailed"), installErr, stageErr)
		}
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

func (p *mygoUpdateProvider) checkWindowsStagedOnly(ctx context.Context, src *publicUpdateSource) (*contract.DesktopReleaseInfo, error) {
	rc, err := src.Manifest(ctx, false)
	if err != nil {
		return nil, err
	}
	_ = rc.Close()

	m := src.lastManifestSnapshot()
	if strings.TrimSpace(m.Version) == "" || strings.TrimSpace(m.URL) == "" || strings.TrimSpace(m.Signature) == "" {
		return nil, fmt.Errorf("%s", i18n.T("desktop_updater.bridge.manifestIncomplete"))
	}
	if compareUpdateSemver(m.Version, foundation.AppVersion()) <= 0 {
		return nil, nil
	}
	installFn := func(installCtx context.Context, onProgress func(downloaded, total int64)) error {
		p.installMu.Lock()
		defer p.installMu.Unlock()
		defer src.discardCachedArchive()
		if p.beforeInstall != nil {
			p.beforeInstall()
		}
		err := p.stageWindowsUpdateFallback(installCtx, src, onProgress)
		p.handleInstallResult(err)
		return err
	}
	return &contract.DesktopReleaseInfo{
		Version:     m.Version,
		Notes:       strings.TrimSpace(m.Notes),
		ForceUpdate: m.ForceUpdate,
		Install:     installFn,
	}, nil
}

func (p *mygoUpdateProvider) Relaunch() {
	_ = p.RelaunchWithError()
}

func (p *mygoUpdateProvider) RelaunchWithError() error {
	if !p.Enabled() {
		return nil
	}
	p.stagedMu.Lock()
	sess := p.stagedWindows
	p.stagedMu.Unlock()
	if sess == nil {
		mygo.App.Relaunch()
		return nil
	}
	elevated := false
	if p.needsElevationFn != nil {
		elevated = p.needsElevationFn(sess.job.TargetDir, sess.job.RelaunchExe)
	}
	job := sess.job
	job.ParentPID = os.Getpid()
	job.Elevated = elevated
	rawJob, err := json.Marshal(job)
	if err != nil {
		return err
	}
	if err := persistence.AtomicWriteFile(sess.jobPath, rawJob, 0o600); err != nil {
		return err
	}
	launchFn := p.launchHelperFn
	if launchFn == nil {
		launchFn = launchStagedHelper
	}
	if err := launchFn(sess.helperExe, sess.jobPath, elevated); err != nil {
		return err
	}
	quitFn := p.quitAppFn
	if quitFn == nil {
		quitFn = mygo.App.Quit
	}
	quitFn()
	return nil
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
	mu                sync.RWMutex
	feedURL           string
	mirrorPrefix      string
	client            *http.Client
	dlClient          *http.Client
	cacheDir          string
	cachedArchivePath string
	manifest          updateManifest
}

func (s *publicUpdateSource) lastForceUpdate() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.manifest.ForceUpdate
}

func (s *publicUpdateSource) lastNotes() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return strings.TrimSpace(s.manifest.Notes)
}

func (s *publicUpdateSource) lastManifestSnapshot() updateManifest {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.manifest
}

func (s *publicUpdateSource) setCachedArchive(path string) {
	s.mu.Lock()
	old := s.cachedArchivePath
	s.cachedArchivePath = path
	s.mu.Unlock()
	if old != "" && old != path {
		_ = os.Remove(old)
	}
}

func (s *publicUpdateSource) takeCachedArchive() string {
	s.mu.Lock()
	path := s.cachedArchivePath
	s.cachedArchivePath = ""
	s.mu.Unlock()
	return path
}

func (s *publicUpdateSource) discardCachedArchive() {
	if path := s.takeCachedArchive(); path != "" {
		_ = os.Remove(path)
	}
}

func (s *publicUpdateSource) Manifest(ctx context.Context, _ bool) (io.ReadCloser, error) {
	body, err := s.fetchWithFallback(ctx, s.client, s.feedURL)
	if err != nil {
		return nil, err
	}
	defer body.Close()

	raw, err := io.ReadAll(io.LimitReader(body, maxManifestReadBytes))
	if err != nil {
		return nil, fmt.Errorf(i18n.T("desktop_updater.bridge.readManifestFailed"), err)
	}

	var meta updateManifest
	if json.Unmarshal(raw, &meta) == nil {
		meta.Notes = strings.TrimSpace(meta.Notes)
		s.mu.Lock()
		s.manifest = meta
		s.mu.Unlock()
	}
	return io.NopCloser(bytes.NewReader(raw)), nil
}

func (s *publicUpdateSource) openDirect(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	return s.fetchWithFallback(ctx, s.dlClient, rawURL)
}

func (s *publicUpdateSource) Open(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	rc, err := s.openDirect(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	m := s.lastManifestSnapshot()
	if s.cacheDir != "" && strings.TrimSpace(rawURL) == strings.TrimSpace(m.URL) && m.Size > 0 {
		return newCachingArchiveReadCloser(rc, s.cacheDir, m.Size, func(cachePath string, ok bool) {
			if ok && cachePath != "" {
				s.setCachedArchive(cachePath)
			}
		}), nil
	}
	return rc, nil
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
		return nil, fmt.Errorf("%s", i18n.T("desktop_updater.bridge.emptyUpdateUrl"))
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
		return nil, fmt.Errorf(i18n.T("desktop_updater.bridge.nonHttpsRefused"), rawURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	// 保持纯 ASCII User-Agent，避免 GitHub CDN 对非 ASCII UA 返回 400
	req.Header.Set("User-Agent", "motehalo-mygo-updater")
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
