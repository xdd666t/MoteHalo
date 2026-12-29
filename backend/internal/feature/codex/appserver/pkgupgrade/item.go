package pkgupgrade

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/proto"
)

const (
	ItemID     = "codex.cli"
	PkgName    = "@openai/codex"
	Releases   = "https://github.com/openai/codex/releases"
	InstallCmd = "npm install -g @openai/codex@latest"
)

// Provider 聚合 Codex appserver.Manager 对 CLI 管理中心所需的方法端口。
type Provider interface {
	GetCLIStatus(ctx context.Context) proto.CodexCLIStatus
	CheckCLIUpdateCached(ctx context.Context, force bool) (proto.CodexCLIStatus, error)
	StartCLIInstallWithOptions(ctx context.Context, opts spi.CLIUpgradeOptions) (proto.CodexCLIStatus, error)
	CancelCLIInstall(ctx context.Context) proto.CodexCLIStatus
	ConfiguredCLIPath(ctx context.Context) string
	ClearCLICache()
	ResolveSystemUpgradePlan(ctx context.Context) *Plan
	InstallMeta() JobMeta
	LatestCheckInfo() (string, int64)
}

// CompareFn 抽象语义化版本号比较（避免子包回引父包 appserver）。
type CompareFn func(a, b string) int

// ListStatuses 返回 Codex CLI 状态条目列表。
func ListStatuses(ctx context.Context, p Provider, minVer string, cmp CompareFn, checkRemote, forceRemote bool) []spi.CLIStatusItem {
	var st proto.CodexCLIStatus
	if checkRemote {
		checked, err := p.CheckCLIUpdateCached(ctx, forceRemote)
		if err == nil {
			st = checked
		} else {
			st = p.GetCLIStatus(ctx)
			if st.Message == "" || st.InstallPhase == "installed" || st.InstallPhase == "idle" {
				st.Message = err.Error()
			}
		}
	} else {
		st = p.GetCLIStatus(ctx)
	}
	return []spi.CLIStatusItem{ConvertStatus(ctx, p, st, minVer, cmp)}
}

// StartUpgrade 启动 Codex CLI 升级或安装。
func StartUpgrade(ctx context.Context, p Provider, cliID string, opts spi.CLIUpgradeOptions, minVer string, cmp CompareFn) (spi.CLIStatusItem, error) {
	if !strings.EqualFold(strings.TrimSpace(cliID), ItemID) {
		return spi.CLIStatusItem{}, fmt.Errorf("%s", i18n.T("ai.runtime.cliNotFound", i18n.Vars{"id": cliID}))
	}
	st, err := p.StartCLIInstallWithOptions(ctx, opts)
	if err != nil {
		return ConvertStatus(ctx, p, p.GetCLIStatus(ctx), minVer, cmp), err
	}
	return ConvertStatus(ctx, p, st, minVer, cmp), nil
}

// CancelUpgrade 中止进行中的 Codex CLI 安装或升级任务。
func CancelUpgrade(ctx context.Context, p Provider, cliID, minVer string, cmp CompareFn) (spi.CLIStatusItem, error) {
	if !strings.EqualFold(strings.TrimSpace(cliID), ItemID) {
		return spi.CLIStatusItem{}, fmt.Errorf("%s", i18n.T("ai.runtime.cliNotFound", i18n.Vars{"id": cliID}))
	}
	return ConvertStatus(ctx, p, p.CancelCLIInstall(ctx), minVer, cmp), nil
}

// ConvertStatus 将 CodexCLIStatus 转换为平台无关的 CLIStatusItem。
func ConvertStatus(ctx context.Context, p Provider, st proto.CodexCLIStatus, minVer string, cmp CompareFn) spi.CLIStatusItem {
	cfgPath := p.ConfiguredCLIPath(ctx)
	usesCfg := cfgPath != "" && st.BinaryPath != "" && strings.EqualFold(filepath.Clean(cfgPath), filepath.Clean(st.BinaryPath))
	plan := p.ResolveSystemUpgradePlan(ctx)
	meta := p.InstallMeta()
	latestVer, checkedAtMs := p.LatestCheckInfo()
	if st.LatestVersion == "" && latestVer != "" {
		st.LatestVersion = latestVer
		st.UpdateAvailable = st.Version != "" && cmp(latestVer, st.Version) > 0
	}
	state := "missing"
	if st.Available {
		if st.Compatible {
			state = "ready"
		} else {
			state = "outdated"
		}
	}
	strategy, upgradeCmd := "managed_direct", ""
	if plan != nil {
		strategy, upgradeCmd = "package_manager", plan.Display
	} else if !st.CanUpgrade {
		strategy = "none"
	}
	canFallback := st.InstallPhase == "failed" && meta.Method == "package_manager" && st.CanUpgrade
	return spi.CLIStatusItem{
		ID: ItemID, Platform: proto.PlatformID, DisplayName: "Codex CLI", PackageName: PkgName,
		Description: i18n.T("codex.cliManagerDesc"), Available: st.Available, Compatible: st.Compatible,
		CompatReason: st.CompatReason, State: state, Version: st.Version, LatestVersion: st.LatestVersion,
		UpdateAvailable: st.UpdateAvailable, MinimumVersion: minVer, BinaryPath: st.BinaryPath,
		ConfiguredPath: cfgPath, UsesConfiguredPath: usesCfg, CustomPathKey: CodexCLICustomPathKey,
		Source: st.Source, UpgradeStrategy: strategy, UpgradeCommand: upgradeCmd, InstallCommand: InstallCmd,
		ReleaseURL: Releases, InstallDir: st.InstallDir, CanUpgrade: st.CanUpgrade || plan != nil,
		CanFallbackManaged: canFallback, Installing: st.Installing, InstallPhase: st.InstallPhase,
		InstallMethod: meta.Method, TargetVersion: st.TargetVersion, ReceivedBytes: st.ReceivedBytes,
		TotalBytes: st.TotalBytes, InstallError: st.InstallError, Message: st.Message, CheckedAtMs: checkedAtMs,
	}
}
