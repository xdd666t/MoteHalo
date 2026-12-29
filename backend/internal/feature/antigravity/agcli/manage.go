package agcli

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/antigravity/proto"
)

const (
	agyCLIItemID        = "antigravity.cli"
	agyCLIPkgName       = "agy"
	agyCLICustomPathKey = "antigravity_cli"
)

// ListCLIStatuses 向统一 CLI 管理中心返回 Antigravity agy CLI 状态、官方最新清单版本与升级进度。
func (m *Manager) ListCLIStatuses(ctx context.Context, checkRemote bool, forceRemote bool) []spi.CLIStatusItem {
	return []spi.CLIStatusItem{m.buildCLIStatusItem(ctx, checkRemote, forceRemote)}
}

// StartCLIUpgrade 启动官方 agy CLI 安装或升级至最新清单版本。
func (m *Manager) StartCLIUpgrade(ctx context.Context, cliID string, _ spi.CLIUpgradeOptions) (spi.CLIStatusItem, error) {
	if !strings.EqualFold(strings.TrimSpace(cliID), agyCLIItemID) {
		return spi.CLIStatusItem{}, fmt.Errorf("%s", i18n.T("ai.runtime.cliNotFound", i18n.Vars{"id": cliID}))
	}
	st, err := m.StartCLIUpgradeToLatest()
	if err != nil {
		return m.buildCLIStatusItem(ctx, false, false), err
	}
	return convertAgyCLIStatus(st, "", 0, ""), nil
}

// CancelCLIUpgrade 中止正在进行的官方 agy CLI 安装或升级任务。
func (m *Manager) CancelCLIUpgrade(ctx context.Context, cliID string) (spi.CLIStatusItem, error) {
	if !strings.EqualFold(strings.TrimSpace(cliID), agyCLIItemID) {
		return spi.CLIStatusItem{}, fmt.Errorf("%s", i18n.T("ai.runtime.cliNotFound", i18n.Vars{"id": cliID}))
	}
	st := m.CancelCLIInstall(ctx)
	latestVer, checkedAtMs := m.LatestInfo()
	return convertAgyCLIStatus(st, latestVer, checkedAtMs, ""), nil
}

// OnCLICustomPathChanged 在用户修改或清空自定义 agy 路径后立即失效探针缓存。
func (m *Manager) OnCLICustomPathChanged(_ context.Context, cliID string) {
	if strings.EqualFold(strings.TrimSpace(cliID), agyCLIItemID) {
		m.InvalidateProbeCache()
	}
}

func (m *Manager) buildCLIStatusItem(ctx context.Context, checkRemote, forceRemote bool) spi.CLIStatusItem {
	st := m.GetCLIInstallStatus(ctx, forceRemote)
	latestVer, checkedAtMs := m.LatestInfo()
	checkErr := ""
	if checkRemote {
		ver, ts, err := m.CheckLatestUpdate(ctx, forceRemote)
		if err == nil {
			latestVer, checkedAtMs = ver, ts
		} else {
			checkErr = err.Error()
		}
	}
	return convertAgyCLIStatus(st, latestVer, checkedAtMs, checkErr)
}

func convertAgyCLIStatus(st proto.AgyCLIInstallStatus, latestVer string, checkedAtMs int64, checkErr string) spi.CLIStatusItem {
	installing := st.Phase == "checking" || st.Phase == "downloading" || st.Phase == "verifying" || st.Phase == "installing"
	compatible := st.Ready && st.State != "outdated"
	updateAvail := latestVer != "" && (!st.Ready || IsVersionNewer(st.InstalledVersion, latestVer))
	source := ""
	if st.ResolvedPath != "" {
		source = resolveAgySource(st)
	}
	strategy := "managed_direct"
	if !st.Supported {
		strategy = "none"
	}
	installDir := ""
	if st.DefaultInstallPath != "" {
		installDir = filepath.Dir(st.DefaultInstallPath)
	}
	msg := spi.NonEmptyOr(st.ErrorDetail, checkErr)
	if msg == "" && st.Ready {
		msg = i18n.T("antigravity.cliReady")
	}

	return spi.CLIStatusItem{
		ID:                 agyCLIItemID,
		Platform:           proto.PlatformID,
		DisplayName:        "Antigravity CLI",
		PackageName:        agyCLIPkgName,
		Description:        i18n.T("antigravity.cliManagerDesc"),
		Available:          st.ResolvedPath != "" && st.State != "missing",
		Compatible:         compatible,
		State:              spi.NonEmptyOr(st.State, "missing"),
		Version:            st.InstalledVersion,
		LatestVersion:      latestVer,
		UpdateAvailable:    updateAvail,
		MinimumVersion:     st.MinimumVersion,
		BinaryPath:         st.ResolvedPath,
		ConfiguredPath:     st.ConfiguredPath,
		UsesConfiguredPath: st.UsesConfiguredPath,
		CustomPathKey:      agyCLICustomPathKey,
		Source:             source,
		UpgradeStrategy:    strategy,
		UpgradeCommand:     st.InstallCommand,
		InstallCommand:     st.InstallCommand,
		ReleaseURL:         st.GuideURL,
		InstallDir:         installDir,
		CanUpgrade:         st.Supported,
		Installing:         installing,
		InstallPhase:       st.Phase,
		InstallMethod:      "managed_direct",
		TargetVersion:      st.TargetVersion,
		ReceivedBytes:      st.ReceivedBytes,
		TotalBytes:         st.TotalBytes,
		InstallError:       spi.NonEmptyOr(st.ErrorDetail, st.Error),
		Message:            msg,
		CheckedAtMs:        checkedAtMs,
	}
}

func resolveAgySource(st proto.AgyCLIInstallStatus) string {
	if st.UsesConfiguredPath {
		return "override"
	}
	if st.DefaultInstallPath != "" && strings.EqualFold(filepath.Clean(st.ResolvedPath), filepath.Clean(st.DefaultInstallPath)) {
		return "official_managed"
	}
	return "path"
}
