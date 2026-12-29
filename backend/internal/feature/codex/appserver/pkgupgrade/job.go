package pkgupgrade

import (
	"context"
	"errors"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/proto"
)

// JobHooks 抽象包管理器升级期间回调 appserver.Manager 的状态与生命周期端口。
type JobHooks struct {
	Plan        Plan
	BGContext   context.Context
	OnBGStart   func()
	OnBGDone    func()
	Runner      Runner
	Detect      func(ctx context.Context) proto.CodexCLIStatus
	Drain       func()
	ClearCache  func()
	SetLatest   func(ver string)
	OnFinishMut func(status proto.CodexCLIStatus, cancel context.CancelFunc)
	Update      func(mutate func(s *proto.CodexCLIStatus))
	OnChanged   func()
}

// LaunchJob 启动异步包管理器升级任务并返回初始进度快照。
func LaunchJob(h JobHooks) (proto.CodexCLIStatus, context.CancelFunc) {
	bgCtx := h.BGContext
	if bgCtx == nil {
		bgCtx = context.Background()
	}
	jobCtx, cancel := context.WithTimeout(bgCtx, UpgradeLimit)
	cur := h.Detect(context.Background())
	initSt := proto.CodexCLIStatus{
		Available: cur.Available, Compatible: cur.Compatible, BinaryPath: cur.BinaryPath,
		Version: cur.Version, LatestVersion: cur.LatestVersion, Source: cur.Source,
		CanUpgrade: true, Installing: true, InstallPhase: "installing",
		Message: i18n.T("codex.cliUpgradingViaPkg", h.Plan.Display),
	}
	h.OnFinishMut(initSt, cancel)
	if h.OnBGStart != nil {
		h.OnBGStart()
	}
	go func() {
		if h.OnBGDone != nil {
			defer h.OnBGDone()
		}
		defer cancel()
		if h.Drain != nil {
			h.Drain()
		}
		res, err := Execute(jobCtx, h.Plan, h.Runner)
		if errors.Is(jobCtx.Err(), context.Canceled) {
			h.Update(func(s *proto.CodexCLIStatus) {
				s.Installing, s.InstallPhase, s.InstallError = false, "cancelled", ""
				s.Message = i18n.T("codex.cliInstallCancelled")
			})
			return
		}
		if err != nil || res.ExitCode != 0 {
			msg := i18n.T("codex.cliPkgUpgradeFailed", h.Plan.Display, ConciseError(res, err))
			h.Update(func(s *proto.CodexCLIStatus) {
				s.Installing, s.InstallPhase, s.InstallError, s.Message = false, "failed", msg, msg
			})
			return
		}
		if h.ClearCache != nil {
			h.ClearCache()
		}
		after := h.Detect(context.Background())
		if after.Available && after.Version != "" && h.SetLatest != nil {
			h.SetLatest(after.Version)
		}
		h.Update(func(s *proto.CodexCLIStatus) {
			s.Available, s.Compatible, s.CompatReason = after.Available, after.Compatible, after.CompatReason
			s.BinaryPath, s.Version, s.LatestVersion, s.UpdateAvailable, s.Source = after.BinaryPath, after.Version, after.Version, false, after.Source
			s.Installing, s.InstallPhase, s.InstallError, s.Message = false, "installed", "", i18n.T("codex.cliReady")
		})
		if h.OnChanged != nil {
			h.OnChanged()
		}
	}()
	return initSt, cancel
}

// WaitFresh 判断远端版本缓存是否在 TTL 内有效。
func WaitFresh(ver string, checkedAt time.Time, force bool) bool {
	return !force && ver != "" && !checkedAt.IsZero() && time.Since(checkedAt) < LatestCacheTTL
}
