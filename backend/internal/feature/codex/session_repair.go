package codex

import (
	"context"
	"errors"
	"strings"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/proto"
	"motehalo/backend/internal/feature/codex/sessionfix"
)

// RepairSessionProvidersInput 控制手动扫描或修复 Codex 本地历史会话 model_provider。
type RepairSessionProvidersInput struct {
	TargetProvider string `json:"targetProvider,omitempty"`
	DryRun         bool   `json:"dryRun,omitempty"`
	CloseClient    bool   `json:"closeClient,omitempty"`
}

// RepairSessionProvidersOutput 返回会话提供商扫描/修复结果及客户端运行态。
type RepairSessionProvidersOutput struct {
	sessionfix.Result
	ClientRunning   bool   `json:"clientRunning"`
	ClientRestarted bool   `json:"clientRestarted,omitempty"`
	Warning         string `json:"warning,omitempty"`
}

func (p *Plugin) sessionBackupRoot() string {
	if p.svc.Host == nil {
		return ""
	}
	return sessionfix.BackupDir(p.svc.Host.Paths().DataDir)
}

func (p *Plugin) syncSessionProvidersAfterSwitch(ctx context.Context, cfg Settings, codexHome, wslDir string, clientStopped bool) []string {
	target := p.desktopTarget(ctx, cfg)
	return sessionfix.SyncAfterSwitch(ctx, sessionfix.SyncAfterSwitchParams{
		CodexHome:     codexHome,
		WSLDir:        wslDir,
		BackupRoot:    p.sessionBackupRoot(),
		ClientStopped: clientStopped,
		IsClientRunning: func() bool {
			running, _ := proto.DesktopRunning(p.svc.Host, target)
			return running
		},
	})
}

// RepairSessionProviders 预览或执行本机 Codex SQLite 与 rollout 历史会话提供商对齐。
func (p *Plugin) RepairSessionProviders(ctx context.Context, in RepairSessionProvidersInput) (RepairSessionProvidersOutput, error) {
	cfg := p.loadSettings(ctx)
	home := p.codexHomeDir()
	target := p.desktopTarget(ctx, cfg)
	running, _ := proto.DesktopRunning(p.svc.Host, target)

	if in.DryRun {
		res, err := sessionfix.Repair(ctx, home, sessionfix.Options{
			TargetProvider: in.TargetProvider,
			DryRun:         true,
		})
		if err != nil {
			return RepairSessionProvidersOutput{}, err
		}
		return RepairSessionProvidersOutput{
			Result:        res,
			ClientRunning: running,
		}, nil
	}

	stoppedClient := false
	if running {
		if !in.CloseClient {
			return RepairSessionProvidersOutput{}, errors.New(i18n.T("codex.repairClientRunning"))
		}
		if err := p.StopClient(ctx, ""); err != nil {
			return RepairSessionProvidersOutput{}, errors.New(i18n.T("codex.repairCloseFailed", err.Error()))
		}
		stoppedClient = true
	}

	backupRoot := p.sessionBackupRoot()
	guard := func() error {
		if still, _ := proto.DesktopRunning(p.svc.Host, target); still {
			return errors.New(i18n.T("codex.repairClientRestartedDuringBackup"))
		}
		return nil
	}
	res, err := sessionfix.Repair(ctx, home, sessionfix.Options{
		TargetProvider:   in.TargetProvider,
		DryRun:           false,
		BackupRoot:       backupRoot,
		BeforeWriteGuard: guard,
	})
	if err != nil {
		return RepairSessionProvidersOutput{Result: res, ClientRunning: running && !stoppedClient}, err
	}

	var warns []string
	if cfg.SyncWSL && strings.TrimSpace(cfg.WSLConfigDir) != "" {
		if _, wErr := sessionfix.Repair(ctx, cfg.WSLConfigDir, sessionfix.Options{
			TargetProvider: res.TargetProvider,
			DryRun:         false,
			BackupRoot:     backupRoot,
		}); wErr != nil {
			warns = append(warns, i18n.T("codex.repairWSLFailed", wErr.Error()))
		}
	}

	restarted := false
	stillRunning := running && !stoppedClient
	if stoppedClient {
		if lErr := p.LaunchClient(ctx, ""); lErr != nil {
			warns = append(warns, i18n.T("codex.repairRestartFailed", lErr.Error()))
		} else {
			restarted = true
			stillRunning = true
		}
	}
	return RepairSessionProvidersOutput{
		Result:          res,
		ClientRunning:   stillRunning,
		ClientRestarted: restarted,
		Warning:         strings.Join(warns, "；"),
	}, nil
}
