package appserver

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	netutil "motehalo/backend/internal/core/http"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/proto"
)

const (
	codexNpmRegistryBaseURL    = "https://registry.npmjs.org"
	codexGitHubLatestAPIURL    = "https://api.github.com/repos/openai/codex/releases/latest"
	codexInstallTotalTimeout   = 15 * time.Minute
	codexDownloadIdleTimeout   = 45 * time.Second
	codexDownloadMaxRetries    = 3
	codexMetaMaxBytes          = 512 * 1024
	codexProgressReportStep    = 128 * 1024
	codexPublishRenameAttempts = 10
)

var codexAllowedInstallHosts = []string{
	"registry.npmjs.org",
	"api.github.com",
	"github.com",
	"objects.githubusercontent.com",
	"release-assets.githubusercontent.com",
}

type codexCLIReleaseAsset struct {
	Version    string
	URL        string
	SHA512Hex  string
	SHA1Hex    string
	SourceName string
}

func isCodexInstallBusyPhase(phase string) bool {
	return phase == "checking" || phase == "downloading" || phase == "verifying" || phase == "installing"
}

func (m *Manager) managedCodexCLIPath() string {
	if m.deps.Svc.Host == nil || strings.TrimSpace(m.deps.Svc.Host.Paths().DataDir) == "" {
		return ""
	}
	name := "codex"
	if runtime.GOOS == "windows" {
		name = "codex.exe"
	}
	return filepath.Join(m.deps.Svc.Host.Paths().DataDir, "tools", "codex", name)
}

func NpmPlatformSuffix() string { return codexNpmPlatformSuffix() }

func codexNpmPlatformSuffix() string {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		return "win32-x64"
	case "windows/arm64":
		return "win32-arm64"
	case "darwin/arm64":
		return "darwin-arm64"
	case "darwin/amd64":
		return "darwin-x64"
	case "linux/amd64":
		return "linux-x64"
	case "linux/arm64":
		return "linux-arm64"
	default:
		return ""
	}
}

func codexGitHubAssetName() string {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		return "codex-x86_64-pc-windows-msvc.exe.tar.gz"
	case "windows/arm64":
		return "codex-aarch64-pc-windows-msvc.exe.tar.gz"
	case "darwin/arm64":
		return "codex-aarch64-apple-darwin.tar.gz"
	case "darwin/amd64":
		return "codex-x86_64-apple-darwin.tar.gz"
	case "linux/amd64":
		return "codex-x86_64-unknown-linux-musl.tar.gz"
	case "linux/arm64":
		return "codex-aarch64-unknown-linux-musl.tar.gz"
	default:
		return ""
	}
}

// GetCLIStatus 返回当前官方 Codex CLI 可用状态、协议兼容性及后台安装/升级进度快照。
func (m *Manager) GetCLIStatus(ctx context.Context) proto.CodexCLIStatus {
	m.cliInstallMu.Lock()
	if m.cliInstallJob != nil && isCodexInstallBusyPhase(m.cliInstallJob.status.InstallPhase) {
		cp := m.cliInstallJob.status
		m.cliInstallMu.Unlock()
		return cp
	}
	m.cliInstallMu.Unlock()

	base := m.DetectCLI(ctx)
	if mp := m.managedCodexCLIPath(); mp != "" {
		base.InstallDir = filepath.Dir(mp)
	}
	if base.Available {
		base.InstallPhase = "installed"
	} else {
		base.InstallPhase = "idle"
	}

	m.cliInstallMu.Lock()
	defer m.cliInstallMu.Unlock()
	if m.cliInstallJob == nil {
		return base
	}
	if isCodexInstallBusyPhase(m.cliInstallJob.status.InstallPhase) {
		return m.cliInstallJob.status
	}
	if m.cliInstallJob.status.InstallPhase == "failed" || m.cliInstallJob.status.InstallPhase == "cancelled" {
		base.InstallPhase = m.cliInstallJob.status.InstallPhase
		base.InstallError = m.cliInstallJob.status.InstallError
		base.TargetVersion = m.cliInstallJob.status.TargetVersion
	}
	return base
}

// StartCLIInstall 启动官方 Codex CLI 一键安装或优雅升级（免 Node.js，SHA-512 校验，先排空在途子进程再原子替换）。
func (m *Manager) StartCLIInstall() (proto.CodexCLIStatus, error) {
	if codexNpmPlatformSuffix() == "" {
		return proto.CodexCLIStatus{}, errors.New(i18n.T("codex.cliAutoInstallUnsupported"))
	}
	targetPath := m.managedCodexCLIPath()
	if targetPath == "" {
		return proto.CodexCLIStatus{}, errors.New(i18n.T("codex.cliDataDirUnavailable"))
	}

	m.cliInstallMu.Lock()
	if m.cliInstallJob != nil && isCodexInstallBusyPhase(m.cliInstallJob.status.InstallPhase) {
		cp := m.cliInstallJob.status
		m.cliInstallMu.Unlock()
		return cp, nil
	}
	bgCtx := context.Background()
	if m.deps.Svc.Events != nil && m.deps.Svc.Events.BackgroundContext() != nil {
		bgCtx = m.deps.Svc.Events.BackgroundContext()
	}
	jobCtx, cancel := context.WithTimeout(bgCtx, codexInstallTotalTimeout)
	initial := proto.CodexCLIStatus{
		Available: false, Compatible: false, CanUpgrade: true,
		InstallDir: filepath.Dir(targetPath), Installing: true,
		InstallPhase: "checking", Message: i18n.T("codex.cliCheckingLatest"),
	}
	job := &cliInstallJob{status: initial, cancel: cancel}
	m.cliInstallJob = job
	m.cliInstallMu.Unlock()

	if m.deps.Svc.Events != nil && m.deps.Svc.Events.BackgroundWG() != nil {
		m.deps.Svc.Events.BackgroundWG().Add(1)
	}
	go func() {
		if m.deps.Svc.Events != nil && m.deps.Svc.Events.BackgroundWG() != nil {
			defer m.deps.Svc.Events.BackgroundWG().Done()
		}
		defer cancel()
		m.runCodexCLIInstallJob(jobCtx, job, targetPath)
	}()
	return initial, nil
}

// CancelCLIInstall 中止正在进行的官方 Codex CLI 下载安装/升级任务。
func (m *Manager) CancelCLIInstall(ctx context.Context) proto.CodexCLIStatus {
	m.cliInstallMu.Lock()
	var cancelFn context.CancelFunc
	if m.cliInstallJob != nil && isCodexInstallBusyPhase(m.cliInstallJob.status.InstallPhase) {
		cancelFn = m.cliInstallJob.cancel
	}
	m.cliInstallMu.Unlock()
	if cancelFn != nil {
		cancelFn()
	}
	return m.GetCLIStatus(ctx)
}

func (m *Manager) updateCLIInstallJob(job *cliInstallJob, mutate func(s *proto.CodexCLIStatus)) {
	m.cliInstallMu.Lock()
	var snap *proto.CodexCLIStatus
	if m.cliInstallJob == job {
		mutate(&m.cliInstallJob.status)
		cp := m.cliInstallJob.status
		snap = &cp
	}
	m.cliInstallMu.Unlock()
	if snap != nil && m.deps.Svc.Events != nil {
		status, done := "running", 10
		switch snap.InstallPhase {
		case "downloading":
			if snap.TotalBytes > 0 {
				done = min(90, max(10, int(snap.ReceivedBytes*80/snap.TotalBytes)))
			} else {
				done = 30
			}
		case "verifying":
			done = 92
		case "installing":
			done = 96
		case "installed":
			status, done = "completed", 100
		case "failed", "cancelled":
			status = "failed"
		}
		m.deps.Svc.Events.BroadcastProgress(spi.ProgressEvent{
			TaskID: "codex_cli_install", Kind: "install_codex_cli", Platform: proto.PlatformID,
			Status: status, Done: done, Total: 100, Label: snap.TargetVersion,
			Message: spi.NonEmptyOr(snap.InstallError, snap.Message),
		})
	}
}

func (m *Manager) runCodexCLIInstallJob(ctx context.Context, job *cliInstallJob, targetPath string) {
	ver, errMsg, cancelled := m.executeCodexCLIInstall(ctx, job, targetPath)
	if errMsg == "" && !cancelled {
		m.clearCompatCache()
		m.mu.Lock()
		m.latestVerCache = ver
		m.latestCheckedAt = time.Now()
		m.mu.Unlock()
		m.updateCLIInstallJob(job, func(s *proto.CodexCLIStatus) {
			s.Available, s.Compatible, s.CompatReason = true, true, ""
			s.BinaryPath, s.Version, s.LatestVersion, s.UpdateAvailable, s.Source = targetPath, ver, ver, false, "motehalo_managed"
			s.Installing, s.InstallPhase, s.InstallError, s.Message = false, "installed", "", i18n.T("codex.cliReady")
		})
		if m.deps.Svc.Events != nil {
			m.deps.Svc.Events.NotifyPlatformChanged(proto.PlatformID)
		}
		return
	}
	m.updateCLIInstallJob(job, func(s *proto.CodexCLIStatus) {
		s.Available, s.Installing = false, false
		if cancelled {
			s.InstallPhase, s.InstallError, s.Message = "cancelled", "", i18n.T("codex.cliInstallCancelled")
		} else {
			s.InstallPhase, s.InstallError, s.Message = "failed", errMsg, errMsg
		}
	})
}

func (m *Manager) executeCodexCLIInstall(ctx context.Context, job *cliInstallJob, targetPath string) (version, errMsg string, cancelled bool) {
	client := m.buildCodexInstallHTTPClient()
	asset, err := m.resolveCodexCLIReleaseAsset(ctx, client)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return "", "", true
		}
		return "", err.Error(), false
	}
	m.updateCLIInstallJob(job, func(s *proto.CodexCLIStatus) {
		s.TargetVersion, s.LatestVersion, s.InstallPhase = asset.Version, asset.Version, "downloading"
		s.Message = i18n.T("codex.cliDownloadingFrom", asset.SourceName, asset.Version)
	})

	tmpDir, err := os.MkdirTemp("", "motehalo-codex-cli-*")
	if err != nil {
		return "", i18n.T("codex.cliCreateTempDirFailed", err.Error()), false
	}
	defer os.RemoveAll(tmpDir)

	archivePath := filepath.Join(tmpDir, "codex.tar.gz")
	if dlErr, isCancelled := m.downloadCodexArchiveWithResume(ctx, client, job, asset.URL, archivePath); dlErr != "" || isCancelled {
		return "", dlErr, isCancelled
	}
	m.updateCLIInstallJob(job, func(s *proto.CodexCLIStatus) {
		s.InstallPhase, s.Message = "verifying", i18n.T("codex.cliVerifyingArchive")
	})
	if err := verifyCodexArchiveIntegrity(archivePath, asset.SHA512Hex, asset.SHA1Hex); err != nil {
		return "", err.Error(), false
	}
	m.updateCLIInstallJob(job, func(s *proto.CodexCLIStatus) {
		s.InstallPhase, s.Message = "installing", i18n.T("codex.cliReplacingBinary")
	})
	return m.stageAndPublishCodexBinary(ctx, archivePath, asset.Version, targetPath)
}

func (m *Manager) stageAndPublishCodexBinary(ctx context.Context, archivePath, assetVersion, targetPath string) (string, string, bool) {
	targetDir := filepath.Dir(targetPath)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", i18n.T("codex.cliCreateInstallDirFailed", err.Error()), false
	}
	stagedExt := ""
	if runtime.GOOS == "windows" {
		stagedExt = ".exe"
	}
	stagedPath := filepath.Join(targetDir, ".codex.motehalo-"+spi.RandomHex(6)+stagedExt)
	cleanupStaged := true
	defer func() {
		if cleanupStaged {
			_ = os.Remove(stagedPath)
		}
	}()
	if err := extractCodexFromTarGz(archivePath, stagedPath); err != nil {
		return "", err.Error(), false
	}
	_ = os.Chmod(stagedPath, 0o755)

	verCtx, verCancel := context.WithTimeout(ctx, 15*time.Second)
	verRes, verErr := m.commandRunner()(verCtx, stagedPath, []string{"--version"}, "", []string{"NO_COLOR=1"}, nil)
	verCancel()
	if errors.Is(ctx.Err(), context.Canceled) {
		return "", "", true
	}
	if verErr != nil || verRes.ExitCode != 0 {
		return "", i18n.T("codex.cliPrecheckVersionFailed"), false
	}
	verifiedVer := assetVersion
	combined := strings.TrimSpace(string(verRes.Stdout) + "\n" + string(verRes.Stderr))
	if match := reCLIVersion.FindStringSubmatch(combined); len(match) >= 2 {
		verifiedVer = match[1]
	}

	// 优雅排空在途 MoteHalo app-server 子进程，避免 Windows 替换二进制时触发文件占用锁。
	m.DrainActiveSessions(4 * time.Second)
	if err := atomicPublishCodexBinary(stagedPath, targetPath); err != nil {
		return "", i18n.T("codex.cliWriteTargetFailed", err.Error()), false
	}
	cleanupStaged = false
	return verifiedVer, "", false
}

func (m *Manager) buildCodexInstallHTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy: netutil.ResolveProxy, MaxIdleConns: 4, IdleConnTimeout: 60 * time.Second, ResponseHeaderTimeout: 30 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 6 {
				return errors.New(i18n.T("codex.cliTooManyRedirects"))
			}
			return m.validateCodexInstallURL(req.URL.String())
		},
	}
}

func (m *Manager) validateCodexInstallURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil {
		return errors.New(i18n.T("codex.cliInvalidDownloadURL"))
	}
	host := u.Hostname()
	if m.CodexInstallAllowLoopback && (host == "127.0.0.1" || host == "localhost") && (u.Scheme == "http" || u.Scheme == "https") {
		return nil
	}
	if u.Scheme != "https" {
		return errors.New(i18n.T("codex.cliHTTPSOnly"))
	}
	for _, allowed := range codexAllowedInstallHosts {
		if strings.EqualFold(host, allowed) {
			return nil
		}
	}
	return errors.New(i18n.T("codex.cliUnofficialDomain", host))
}

func (m *Manager) resolveCodexCLIReleaseAsset(ctx context.Context, client *http.Client) (codexCLIReleaseAsset, error) {
	npmBase := strings.TrimRight(spi.NonEmptyOr(m.CodexNpmRegistryBaseURL, codexNpmRegistryBaseURL), "/")
	asset, err := m.fetchCodexAssetFromNpm(ctx, client, npmBase)
	if err == nil {
		return asset, nil
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return codexCLIReleaseAsset{}, ctx.Err()
	}
	ghURL := spi.NonEmptyOr(m.CodexGitHubLatestURL, codexGitHubLatestAPIURL)
	if ghAsset, ghErr := m.fetchCodexAssetFromGitHub(ctx, client, ghURL); ghErr == nil {
		return ghAsset, nil
	} else {
		return codexCLIReleaseAsset{}, errors.New(i18n.T("codex.cliFetchVersionFailed", err.Error(), ghErr.Error()))
	}
}

func (m *Manager) fetchCodexAssetFromNpm(ctx context.Context, client *http.Client, baseURL string) (codexCLIReleaseAsset, error) {
	suffix := codexNpmPlatformSuffix()
	latestURL := baseURL + "/@openai/codex/latest"
	if err := m.validateCodexInstallURL(latestURL); err != nil {
		return codexCLIReleaseAsset{}, err
	}
	body, err := fetchSmallJSON(ctx, client, latestURL)
	if err != nil {
		return codexCLIReleaseAsset{}, err
	}
	var root struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(body, &root) != nil || strings.TrimSpace(root.Version) == "" {
		return codexCLIReleaseAsset{}, errors.New(i18n.T("codex.cliNpmMissingVersion"))
	}
	ver := strings.TrimSpace(root.Version)
	platURL := fmt.Sprintf("%s/@openai/codex/%s-%s", baseURL, url.PathEscape(ver), suffix)
	if err := m.validateCodexInstallURL(platURL); err != nil {
		return codexCLIReleaseAsset{}, err
	}
	platBody, err := fetchSmallJSON(ctx, client, platURL)
	if err != nil {
		return codexCLIReleaseAsset{}, err
	}
	var plat struct {
		Dist struct {
			Tarball   string `json:"tarball"`
			Shasum    string `json:"shasum"`
			Integrity string `json:"integrity"`
		} `json:"dist"`
	}
	if json.Unmarshal(platBody, &plat) != nil || strings.TrimSpace(plat.Dist.Tarball) == "" {
		return codexCLIReleaseAsset{}, errors.New(i18n.T("codex.cliNpmMissingTarball"))
	}
	if err := m.validateCodexInstallURL(plat.Dist.Tarball); err != nil {
		return codexCLIReleaseAsset{}, err
	}
	var sha512Hex string
	if b64, ok := strings.CutPrefix(strings.TrimSpace(plat.Dist.Integrity), "sha512-"); ok {
		if raw, dErr := base64.StdEncoding.DecodeString(b64); dErr == nil && len(raw) == 64 {
			sha512Hex = hex.EncodeToString(raw)
		}
	}
	return codexCLIReleaseAsset{
		Version: ver, URL: strings.TrimSpace(plat.Dist.Tarball), SHA512Hex: sha512Hex,
		SHA1Hex: strings.ToLower(strings.TrimSpace(plat.Dist.Shasum)), SourceName: i18n.T("codex.cliNpmSourceName"),
	}, nil
}

func (m *Manager) fetchCodexAssetFromGitHub(ctx context.Context, client *http.Client, apiURL string) (codexCLIReleaseAsset, error) {
	if err := m.validateCodexInstallURL(apiURL); err != nil {
		return codexCLIReleaseAsset{}, err
	}
	wantName := codexGitHubAssetName()
	body, err := fetchSmallJSON(ctx, client, apiURL)
	if err != nil {
		return codexCLIReleaseAsset{}, err
	}
	var rel struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if json.Unmarshal(body, &rel) != nil {
		return codexCLIReleaseAsset{}, errors.New(i18n.T("codex.cliGitHubManifestParseFailed"))
	}
	ver := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(rel.TagName), "rust-v"), "v")
	for _, a := range rel.Assets {
		if strings.EqualFold(a.Name, wantName) && strings.TrimSpace(a.BrowserDownloadURL) != "" {
			if err := m.validateCodexInstallURL(a.BrowserDownloadURL); err != nil {
				return codexCLIReleaseAsset{}, err
			}
			return codexCLIReleaseAsset{Version: ver, URL: strings.TrimSpace(a.BrowserDownloadURL), SourceName: "GitHub Releases"}, nil
		}
	}
	return codexCLIReleaseAsset{}, errors.New(i18n.T("codex.cliNoAssetForPlatform", wantName))
}

func fetchSmallJSON(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MoteHalo-Codex-Installer/1.0")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, codexMetaMaxBytes+1))
	if err != nil || len(raw) > codexMetaMaxBytes {
		return nil, errors.New(i18n.T("codex.cliMetadataReadFailed"))
	}
	return raw, nil
}
