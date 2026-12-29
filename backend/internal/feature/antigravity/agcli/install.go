package agcli

import (
	"context"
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

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	netutil "motehalo/backend/internal/core/http"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/antigravity/proto"
)

const (
	agyOfficialManifestBaseURL = "https://antigravity-cli-auto-updater-974169037036.us-central1.run.app/manifests"
	agyOfficialGuideURL        = "https://antigravity.google/download#antigravity-cli"
	agyManifestMaxBytes        = 64 * 1024
	agyInstallTotalTimeout     = 15 * time.Minute
	agyDownloadIdleTimeout     = 45 * time.Second
	agyDownloadMaxRetries      = 3
	agyColdProbeTimeout        = 15 * time.Second
	agyPostInstallTimeout      = 15 * time.Second
	agyProgressReportStepBytes = 64 * 1024
	agyPublishRenameAttempts   = 10
)

var agyAllowedInstallHosts = []string{
	"antigravity-cli-auto-updater-974169037036.us-central1.run.app",
	"storage.googleapis.com",
}

type releaseManifest struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	SHA512  string `json:"sha512"`
}

type installJob struct {
	status proto.AgyCLIInstallStatus
	cancel context.CancelFunc
}

func isInstallBusyPhase(phase string) bool {
	return phase == "checking" || phase == "downloading" || phase == "verifying" || phase == "installing"
}

func minimumVersionString() string {
	return fmt.Sprintf("%d.%d.%d", agCLIMinMajor, agCLIMinMinor, agCLIMinPatch)
}

func officialInstallCommand() string {
	if runtime.GOOS == "windows" {
		return "irm https://antigravity.google/cli/install.ps1 | iex"
	}
	return "curl -fsSL https://antigravity.google/cli/install.sh | bash"
}

func platformManifestSlug() string {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		return "windows_amd64"
	case "windows/arm64":
		return "windows_arm64"
	case "darwin/arm64":
		return "darwin_arm64"
	case "darwin/amd64":
		return "darwin_amd64"
	case "linux/amd64":
		return "linux_amd64"
	case "linux/arm64":
		return "linux_arm64"
	default:
		return ""
	}
}

func (m *Manager) GetCLIInstallStatus(ctx context.Context, force bool) proto.AgyCLIInstallStatus {
	m.installMu.Lock()
	if m.installJob != nil && isInstallBusyPhase(m.installJob.status.Phase) {
		cp := m.installJob.status
		m.installMu.Unlock()
		return cp
	}
	m.installMu.Unlock()

	local := m.InspectLocal(ctx, force)
	base := m.buildBaseInstallStatus(local)

	m.installMu.Lock()
	defer m.installMu.Unlock()
	if m.installJob == nil {
		return base
	}
	if isInstallBusyPhase(m.installJob.status.Phase) {
		return m.installJob.status
	}
	if !base.Ready && (m.installJob.status.Phase == "failed" || m.installJob.status.Phase == "cancelled") {
		base.Phase = m.installJob.status.Phase
		base.Error = m.installJob.status.Error
		base.ErrorDetail = m.installJob.status.ErrorDetail
		base.JobID = m.installJob.status.JobID
		base.TargetVersion = m.installJob.status.TargetVersion
	}
	return base
}

func (m *Manager) CancelCLIInstall(ctx context.Context) proto.AgyCLIInstallStatus {
	m.installMu.Lock()
	var cancelFn context.CancelFunc
	if m.installJob != nil && isInstallBusyPhase(m.installJob.status.Phase) {
		cancelFn = m.installJob.cancel
	}
	m.installMu.Unlock()
	if cancelFn != nil {
		cancelFn()
	}
	return m.GetCLIInstallStatus(ctx, false)
}

func (m *Manager) StartCLIInstall() (proto.AgyCLIInstallStatus, error) {
	return m.startInstallJob(false)
}

func (m *Manager) startInstallJob(upgradeToLatest bool) (proto.AgyCLIInstallStatus, error) {
	slug := platformManifestSlug()
	if slug == "" {
		return proto.AgyCLIInstallStatus{}, errors.New("ANTIGRAVITY_CLI_UNSUPPORTED_PLATFORM")
	}
	targetPath := m.DefaultInstallPath()
	addToPath := true
	if upgradeToLatest {
		cur := m.InspectLocal(context.Background(), false)
		if cur.UsesConfiguredPath && cur.ConfiguredPath != "" {
			targetPath = cur.ConfiguredPath
			addToPath = false
		}
	}
	if targetPath == "" {
		return proto.AgyCLIInstallStatus{}, errors.New("ANTIGRAVITY_CLI_INSTALL_DIR_UNAVAILABLE")
	}
	m.installMu.Lock()
	if m.installJob != nil && isInstallBusyPhase(m.installJob.status.Phase) {
		cp := m.installJob.status
		m.installMu.Unlock()
		return cp, nil
	}
	jobID := "agy_inst_" + spi.RandomHex(5)
	jobCtx, cancel := context.WithTimeout(m.deps.Svc.Events.BackgroundContext(), agyInstallTotalTimeout)
	initial := proto.AgyCLIInstallStatus{
		Supported: true, MinimumVersion: minimumVersionString(), State: "missing",
		DefaultInstallPath: targetPath, InstallCommand: officialInstallCommand(),
		GuideURL: agyOfficialGuideURL, JobID: jobID, Phase: "checking",
	}
	m.installJob = &installJob{status: initial, cancel: cancel}
	m.installMu.Unlock()

	m.deps.Svc.Events.BackgroundWG().Add(1)
	go func() {
		defer m.deps.Svc.Events.BackgroundWG().Done()
		defer cancel()
		m.runCLIInstallJobWithMode(jobCtx, jobID, slug, targetPath, upgradeToLatest, addToPath)
	}()
	return initial, nil
}

func (m *Manager) buildBaseInstallStatus(local LocalInspectResult) proto.AgyCLIInstallStatus {
	defPath := m.DefaultInstallPath()
	phase := "idle"
	if local.Ready {
		phase = "installed"
	}
	return proto.AgyCLIInstallStatus{
		Supported: platformManifestSlug() != "" && defPath != "", MinimumVersion: minimumVersionString(),
		Ready: local.Ready, State: local.State, ResolvedPath: local.ResolvedPath,
		ConfiguredPath: local.ConfiguredPath, UsesConfiguredPath: local.UsesConfiguredPath,
		DefaultInstallPath: defPath, InstallCommand: officialInstallCommand(),
		GuideURL: agyOfficialGuideURL, InstalledVersion: local.InstalledVersion, Phase: phase,
	}
}

func (m *Manager) updateInstallJob(jobID string, mutate func(s *proto.AgyCLIInstallStatus)) {
	m.installMu.Lock()
	var snap *proto.AgyCLIInstallStatus
	if m.installJob != nil && m.installJob.status.JobID == jobID {
		mutate(&m.installJob.status)
		cp := m.installJob.status
		snap = &cp
	}
	m.installMu.Unlock()
	if snap != nil {
		m.emitInstallProgress(*snap)
	}
}

func (m *Manager) emitInstallProgress(s proto.AgyCLIInstallStatus) {
	status, completed := "running", 0
	switch s.Phase {
	case "checking":
		completed = 5
	case "downloading":
		if s.TotalBytes > 0 {
			completed = min(90, max(8, int(s.ReceivedBytes*85/s.TotalBytes)))
		} else {
			completed = 25
		}
	case "verifying":
		completed = 92
	case "installing":
		completed = 96
	case "installed":
		status, completed = "completed", 100
	case "failed", "cancelled":
		status = "failed"
	}
	m.deps.Svc.Events.BroadcastProgress(spi.ProgressEvent{
		TaskID: s.JobID, Kind: "install_agy_cli", Platform: proto.PlatformID, Status: status,
		Done: completed, Total: 100, Label: s.TargetVersion, Message: spi.NonEmptyOr(s.ErrorDetail, s.Phase),
	})
}

func (m *Manager) runCLIInstallJobWithMode(ctx context.Context, jobID, slug, targetPath string, upgradeToLatest, addToPath bool) {
	ver, installedPath, errCode, errDetail := m.executeInstallPipelineWithMode(ctx, jobID, slug, targetPath, upgradeToLatest, addToPath)
	if errCode == "" {
		m.InvalidateProbeCache()
		m.deps.Svc.Events.InvalidateReconcileCache()
		m.recordLatestVersion(ver)
		local := m.InspectLocal(context.Background(), true)
		m.updateInstallJob(jobID, func(s *proto.AgyCLIInstallStatus) {
			s.Ready, s.State, s.Phase = true, "ready", "installed"
			s.InstalledVersion = spi.NonEmptyOr(local.InstalledVersion, ver)
			s.ResolvedPath = spi.NonEmptyOr(local.ResolvedPath, installedPath)
			s.ConfiguredPath, s.UsesConfiguredPath = local.ConfiguredPath, local.UsesConfiguredPath
			s.Error, s.ErrorDetail = "", ""
		})
		m.clearStaleCLIBlockedErrors(context.Background())
		m.deps.Svc.Events.NotifyPlatformChanged(proto.PlatformID)
		return
	}
	cancelled := errCode == "ANTIGRAVITY_CLI_INSTALL_CANCELLED"
	local := m.InspectLocal(context.Background(), false)
	m.updateInstallJob(jobID, func(s *proto.AgyCLIInstallStatus) {
		s.Ready, s.State, s.InstalledVersion = local.Ready, local.State, local.InstalledVersion
		s.ResolvedPath, s.ConfiguredPath, s.UsesConfiguredPath = local.ResolvedPath, local.ConfiguredPath, local.UsesConfiguredPath
		if cancelled {
			s.Phase, s.Error, s.ErrorDetail = "cancelled", "", ""
		} else {
			s.Phase, s.Error, s.ErrorDetail = "failed", errCode, errDetail
		}
	})
}

func (m *Manager) clearStaleCLIBlockedErrors(ctx context.Context) {
	if m.deps.Svc.Store == nil {
		return
	}
	accs, err := m.deps.Svc.Store.ListAccounts(ctx)
	if err != nil {
		return
	}
	for _, a := range accs {
		if a.RequiresReauth || a.Status == "disabled" {
			continue
		}
		pl := proto.DecodePayload(a)
		reason := strings.ToUpper(strings.TrimSpace(pl.ErrorReason))
		if reason == "ANTIGRAVITY_QUOTA_CLI_REQUIRED" || reason == "ANTIGRAVITY_QUOTA_CLI_OUTDATED" {
			pl.QuotaErrorCode, pl.ErrorReason = 0, ""
			_, _ = m.deps.Svc.Store.ApplyAccountMutation(ctx, a.ID, spi.AccountMutation{
				QuotaError: hostenv.StrPtr(""), Payload: hostenv.MustMarshalJSON(pl),
			})
		}
	}
}

func (m *Manager) executeInstallPipelineWithMode(ctx context.Context, jobID, slug, targetPath string, upgradeToLatest, addToPath bool) (version, installedPath, errCode, errDetail string) {
	cur := m.InspectLocal(ctx, true)
	if !upgradeToLatest && cur.Ready {
		return spi.NonEmptyOr(cur.InstalledVersion, minimumVersionString()), spi.NonEmptyOr(cur.ResolvedPath, targetPath), "", ""
	}
	if !upgradeToLatest && hostenv.FileExistsRegular(targetPath) {
		if v, parsed, ok := m.probeBinaryVersion(ctx, targetPath, agyColdProbeTimeout); ok && IsVersionCompatible(parsed) {
			m.InvalidateProbeCache()
			return v, targetPath, "", ""
		}
	}
	dlClient := m.buildInstallHTTPClient()
	manifest, mCode, mDetail := m.fetchReleaseManifest(ctx, dlClient, slug)
	if mCode != "" {
		return "", "", mCode, mDetail
	}
	m.recordLatestVersion(manifest.Version)
	if upgradeToLatest && cur.Ready && cur.InstalledVersion != "" && !IsVersionNewer(cur.InstalledVersion, manifest.Version) {
		return cur.InstalledVersion, spi.NonEmptyOr(cur.ResolvedPath, targetPath), "", ""
	}
	m.updateInstallJob(jobID, func(s *proto.AgyCLIInstallStatus) { s.TargetVersion, s.Phase = manifest.Version, "downloading" })

	tmpDir, err := os.MkdirTemp("", "motehalo-agy-inst-*")
	if err != nil {
		return "", "", "ANTIGRAVITY_CLI_INSTALL_IO", i18n.T("antigravity.createTempDirFailedPrefix") + err.Error()
	}
	defer os.RemoveAll(tmpDir)

	lowerPath := strings.ToLower(manifest.URL)
	payloadPath := filepath.Join(tmpDir, agyPayloadFileName(lowerPath))
	if dCode, dDetail := m.downloadAgyPayloadWithResume(ctx, dlClient, jobID, manifest.URL, payloadPath); dCode != "" {
		return "", "", dCode, dDetail
	}
	m.updateInstallJob(jobID, func(s *proto.AgyCLIInstallStatus) { s.Phase = "verifying" })
	if err := verifyFileSHA512(payloadPath, manifest.SHA512); err != nil {
		return "", "", "ANTIGRAVITY_CLI_CHECKSUM_MISMATCH", err.Error()
	}
	m.updateInstallJob(jobID, func(s *proto.AgyCLIInstallStatus) { s.Phase = "installing" })
	return m.stageAndPublishBinary(ctx, payloadPath, lowerPath, targetPath, addToPath)
}

func agyPayloadFileName(lowerURL string) string {
	switch {
	case strings.HasSuffix(lowerURL, ".tar.gz"):
		return "agy.tar.gz"
	case strings.HasSuffix(lowerURL, ".zip"):
		return "agy.zip"
	case strings.HasSuffix(lowerURL, ".exe"):
		return "agy.exe"
	default:
		return "agy.bin"
	}
}

func (m *Manager) stageAndPublishBinary(ctx context.Context, payloadPath, lowerURL, targetPath string, addToPath bool) (string, string, string, string) {
	targetDir := filepath.Dir(targetPath)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", "", "ANTIGRAVITY_CLI_PERMISSION_DENIED", i18n.T("antigravity.createTargetDirFailedPrefix") + err.Error()
	}
	stagedExt := ""
	if runtime.GOOS == "windows" {
		stagedExt = ".exe"
	}
	stagedPath := filepath.Join(targetDir, ".agy.motehalo-"+spi.RandomHex(6)+stagedExt)
	cleanupStaged := true
	defer func() {
		if cleanupStaged {
			_ = os.Remove(stagedPath)
		}
	}()

	if eCode, eDetail := stageAgyBinaryFromPayload(payloadPath, lowerURL, stagedPath); eCode != "" {
		return "", "", eCode, eDetail
	}
	if err := prepareExecutableBinaryFile(stagedPath); err != nil {
		return "", "", "ANTIGRAVITY_CLI_PERMISSION_DENIED", err.Error()
	}
	verifiedVer, parsedVer, okVer := m.probeBinaryVersion(ctx, stagedPath, agyColdProbeTimeout)
	if !okVer {
		return "", "", "ANTIGRAVITY_CLI_PROBE_FAILED", i18n.T("antigravity.probeVersionFailed")
	}
	if !IsVersionCompatible(parsedVer) {
		return "", "", "ANTIGRAVITY_CLI_VERIFY_OUTDATED", i18n.T("antigravity.downloadedVersionOutdated", verifiedVer, minimumVersionString())
	}
	if ctx.Err() != nil {
		return "", "", "ANTIGRAVITY_CLI_INSTALL_CANCELLED", i18n.T("antigravity.installCancelled")
	}
	if err := atomicPublishAgyBinary(stagedPath, targetPath); err != nil {
		code := "ANTIGRAVITY_CLI_INSTALL_IO"
		if os.IsPermission(err) {
			code = "ANTIGRAVITY_CLI_PERMISSION_DENIED"
		}
		return "", "", code, i18n.T("antigravity.writeTargetFailedPrefix") + err.Error()
	}
	cleanupStaged = false
	if m.deps.Svc.Host != nil && !m.deps.Svc.Host.IsolatedHost() {
		m.runAgyPostInstallHandoff(targetPath)
		if addToPath {
			_ = ensureUserPathContains(targetDir)
		}
	}
	m.InvalidateProbeCache()
	return verifiedVer, targetPath, "", ""
}

func (m *Manager) buildInstallHTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy: netutil.ResolveProxy, MaxIdleConns: 4, IdleConnTimeout: 60 * time.Second, ResponseHeaderTimeout: 30 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return m.validateDownloadURL(req.URL.String())
		},
	}
}

func (m *Manager) validateDownloadURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil {
		return errors.New("ANTIGRAVITY_CLI_MANIFEST_INVALID")
	}
	host := u.Hostname()
	if m.AgyAllowLoopbackTest && (host == "127.0.0.1" || host == "localhost") && (u.Scheme == "http" || u.Scheme == "https") {
		return nil
	}
	if u.Scheme != "https" {
		return errors.New("ANTIGRAVITY_CLI_MANIFEST_INVALID")
	}
	for _, allowed := range agyAllowedInstallHosts {
		if strings.EqualFold(host, allowed) {
			return nil
		}
	}
	return errors.New("ANTIGRAVITY_CLI_UNTRUSTED_DOWNLOAD_HOST")
}

func (m *Manager) validateManifest(rm releaseManifest) (releaseManifest, string, string) {
	normVer, parsed, ok := ParseVersion([]byte(rm.Version))
	if !ok {
		return releaseManifest{}, "ANTIGRAVITY_CLI_MANIFEST_INVALID", i18n.T("antigravity.manifestVersionInvalid")
	}
	if !IsVersionCompatible(parsed) {
		return releaseManifest{}, "ANTIGRAVITY_CLI_MANIFEST_OUTDATED", i18n.T("antigravity.manifestVersionOutdated", normVer, minimumVersionString())
	}
	sha := strings.ToLower(strings.TrimSpace(rm.SHA512))
	if len(sha) != 128 {
		return releaseManifest{}, "ANTIGRAVITY_CLI_MANIFEST_INVALID", i18n.T("antigravity.manifestSHA512Missing")
	}
	if _, err := hex.DecodeString(sha); err != nil {
		return releaseManifest{}, "ANTIGRAVITY_CLI_MANIFEST_INVALID", i18n.T("antigravity.manifestSHA512Invalid")
	}
	if err := m.validateDownloadURL(rm.URL); err != nil {
		return releaseManifest{}, err.Error(), i18n.T("antigravity.manifestURLUntrusted")
	}
	return releaseManifest{Version: normVer, URL: strings.TrimSpace(rm.URL), SHA512: sha}, "", ""
}

func (m *Manager) fetchReleaseManifest(ctx context.Context, client *http.Client, slug string) (releaseManifest, string, string) {
	base := strings.TrimRight(spi.NonEmptyOr(m.AgyManifestBaseURL, agyOfficialManifestBaseURL), "/")
	manifestURL := base + "/" + slug + ".json"
	if err := m.validateDownloadURL(manifestURL); err != nil {
		return releaseManifest{}, err.Error(), i18n.T("antigravity.manifestURLInvalid")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return releaseManifest{}, "ANTIGRAVITY_CLI_MANIFEST_DOWNLOAD_FAILED", err.Error()
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return releaseManifest{}, "ANTIGRAVITY_CLI_INSTALL_CANCELLED", i18n.T("antigravity.installCancelled")
		}
		return releaseManifest{}, "ANTIGRAVITY_CLI_MANIFEST_DOWNLOAD_FAILED", i18n.T("antigravity.fetchManifestFailedPrefix") + err.Error()
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return releaseManifest{}, "ANTIGRAVITY_CLI_MANIFEST_DOWNLOAD_FAILED", i18n.T("antigravity.fetchManifestHTTP", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, agyManifestMaxBytes+1))
	if err != nil || len(raw) > agyManifestMaxBytes {
		return releaseManifest{}, "ANTIGRAVITY_CLI_MANIFEST_INVALID", i18n.T("antigravity.manifestContentInvalid")
	}
	var parsed releaseManifest
	if json.Unmarshal(raw, &parsed) != nil {
		return releaseManifest{}, "ANTIGRAVITY_CLI_MANIFEST_INVALID", i18n.T("antigravity.parseManifestJSONFailed")
	}
	return m.validateManifest(parsed)
}
