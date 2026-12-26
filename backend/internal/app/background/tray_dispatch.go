package background

import (
	"context"
	"strings"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
)

func (g *RuntimeGraph) TrayContribution() contract.TrayContribution {
	var merged contract.TrayContribution
	for _, c := range g.trayContributors {
		if c == nil {
			continue
		}
		part := c.TrayContribution()
		merged.TooltipFragments = append(merged.TooltipFragments, part.TooltipFragments...)
		merged.Items = append(merged.Items, part.Items...)
	}
	return merged
}

func (g *RuntimeGraph) refreshTrayIfTraceAffected(updates map[string]string) {
	if len(updates) == 0 {
		return
	}
	var prefixes []string
	for _, c := range g.trayContributors {
		if aware, ok := c.(contract.TraceAwareTrayContributor); ok {
			prefixes = append(prefixes, aware.TrayRefreshTracePrefixes()...)
		}
	}
	if len(prefixes) == 0 {
		return
	}
	for k := range updates {
		for _, prefix := range prefixes {
			if prefix != "" && strings.HasPrefix(k, prefix) {
				if g.onTrayUpdated != nil {
					g.onTrayUpdated(g.TrayContribution())
				}
				if g.SysToolsRuntime != nil && g.AIRuntime != nil {
					g.SysToolsRuntime.NotifyAIQuotaUpdated(g.AIRuntime.BuildTaskbarQuotaSnapshot())
				}
				return
			}
		}
	}
}

func (g *RuntimeGraph) HandleTrayAction(ctx context.Context, actionID string) error {
	for _, c := range g.trayContributors {
		if c == nil {
			continue
		}
		if handled, err := c.HandleTrayAction(ctx, actionID); handled {
			return err
		}
	}
	return nil
}

// DispatchTrayAction 执行托盘/任务栏动作并记录日志与结果回执：窗口在线时走前端 Toast，隐藏在托盘时走系统通知（绝不强制弹出主窗）。
func (g *RuntimeGraph) DispatchTrayAction(ctx context.Context, actionID string) {
	if g == nil {
		return
	}
	err := g.HandleTrayAction(ctx, actionID)
	if err != nil {
		redacted := logging.RedactSecrets(err.Error())
		if g.Logger != nil {
			g.Logger.Error("tray", "%s", i18n.T("background.tray.actionFailedLog", actionID, redacted))
		}
		g.notifyTrayActionResult(
			i18n.T("background.tray.actionFailedTitle"),
			i18n.T("background.tray.actionFailedMsg", redacted),
			true,
		)
		return
	}
	if strings.HasPrefix(actionID, "ai:switch:") {
		if g.Logger != nil {
			g.Logger.Info("tray", "%s", i18n.T("background.tray.switchDoneLog", actionID))
		}
		g.notifyTrayActionResult(
			i18n.T("background.tray.switchDoneTitle"),
			i18n.T("background.tray.switchDoneMsg"),
			false,
		)
	}
}

func (g *RuntimeGraph) notifyTrayActionResult(title, msg string, isError bool) {
	attached := g.WindowHost != nil && g.WindowHost.IsWindowAttached()
	if attached && g.RPCServer != nil {
		tone := "success"
		if isError {
			tone = "error"
		}
		g.RPCServer.Broadcast("host.toast", map[string]any{
			"title":   title,
			"message": msg,
			"tone":    tone,
		})
		return
	}
	if g.onDesktopNotify != nil {
		g.onDesktopNotify(title, msg, isError)
	}
}
