package codex

import (
	"context"

	"motehalo/backend/internal/feature/codex/proto"
	"motehalo/backend/internal/feature/codex/sessionfix"
)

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
