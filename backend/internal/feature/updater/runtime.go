package updater

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
)

const skippedVersionTraceKey = "updater.skipped_version"

// Runtime 是 MoteHalo 应用内自动更新的无头状态机运行时。
type Runtime struct {
	mu              sync.RWMutex
	checkMu         sync.Mutex
	lifeMu          sync.Mutex
	lifeCtx         context.Context
	lifeCancel      context.CancelFunc
	activeWg        sync.WaitGroup
	closing         atomic.Bool
	currentVersion  string
	store           *persistence.Store
	logger          *logging.Logger
	onBroadcast     func(topic string, payload any)
	desktopProvider contract.DesktopUpdateProvider
	status          Status
	pending         *contract.DesktopReleaseInfo
	relaunchDelay   time.Duration
	goos            string
}

// NewRuntime 创建无头自动更新运行时，自动恢复已持久化的跳过版本号。
func NewRuntime(
	currentVersion string,
	store *persistence.Store,
	logger *logging.Logger,
	onBroadcast func(topic string, payload any),
) *Runtime {
	if strings.TrimSpace(currentVersion) == "" {
		currentVersion = foundation.AppVersion()
	}
	normVer := NormalizeSemver(currentVersion)
	skipped := ""
	if store != nil {
		skipped = NormalizeSemver(store.ReadTrace(skippedVersionTraceKey))
	}
	lifeCtx, lifeCancel := context.WithCancel(context.Background())
	return &Runtime{
		lifeCtx:        lifeCtx,
		lifeCancel:     lifeCancel,
		currentVersion: normVer,
		store:          store,
		logger:         logger,
		onBroadcast:    onBroadcast,
		relaunchDelay:  180 * time.Millisecond,
		goos:           runtime.GOOS,
		status: Status{
			CurrentVersion:  normVer,
			LatestVersion:   normVer,
			SkippedVersion:  skipped,
			Phase:           "Idle",
			Message:         "当前已是最新版本",
			UnsignedDesktop: true,
		},
	}
}

// SetDesktopUpdateProvider 由桌面宿主在启动装配阶段注入基于 MyGo 的原生自更新提供器。
func (r *Runtime) SetDesktopUpdateProvider(provider contract.DesktopUpdateProvider) {
	enabled := provider != nil && provider.Enabled()
	r.mu.Lock()
	r.desktopProvider = provider
	r.status.UpdateEnabled = enabled
	r.mu.Unlock()
}

func (r *Runtime) activeProvider() contract.DesktopUpdateProvider {
	r.mu.RLock()
	p := r.desktopProvider
	r.mu.RUnlock()
	if p != nil && p.Enabled() {
		return p
	}
	return nil
}

func (r *Runtime) emit(st Status) {
	r.mu.RLock()
	fn := r.onBroadcast
	r.mu.RUnlock()
	if fn != nil {
		fn("updater.status", st)
		fn("updater.progress", st)
	}
}

// StatusSnapshot 返回线程安全的更新状态快照。
func (r *Runtime) StatusSnapshot() Status {
	enabled := r.activeProvider() != nil
	r.mu.Lock()
	r.status.UpdateEnabled = enabled
	st := r.status
	r.mu.Unlock()
	return st
}

// CheckAndPrepareUpdate 检查公开 GitHub Release 新版本并在命中时经 MyGo 原地静默热更新至就绪态。
func (r *Runtime) CheckAndPrepareUpdate(ctx context.Context, manual bool) (Status, error) {
	if !r.beginActiveTask() {
		return r.StatusSnapshot(), context.Canceled
	}
	defer r.endActiveTask()

	r.checkMu.Lock()
	defer r.checkMu.Unlock()

	taskCtx, cancel := r.deriveTaskContext(ctx)
	defer cancel()

	provider := r.activeProvider()
	if provider == nil {
		return r.handleDisabledProvider(manual), nil
	}

	skipped, prevStatus := r.beginCheckingStatus()
	up, err := provider.Check(taskCtx)
	if err != nil {
		return r.handleCheckError(manual, prevStatus, err)
	}
	if up == nil {
		return r.markUpToDate(), nil
	}

	latest := NormalizeSemver(up.Version)
	if st, done := r.prepareDownloadOrReuse(up, latest, skipped, manual, prevStatus); done {
		return st, nil
	}
	if up.Install != nil {
		if installErr := r.runUpdateInstall(taskCtx, provider, up); installErr != nil {
			if r.isClosing() {
				return r.StatusSnapshot(), installErr
			}
			if r.logger != nil {
				r.logger.Error("updater", "热更新安装失败 (v%s): %v", latest, installErr)
			}
			return r.failWith(fmt.Sprintf("热更新安装失败: %s", strings.TrimSpace(installErr.Error()))), installErr
		}
	}
	return r.markReadyToInstall(latest), nil
}

func (r *Runtime) handleDisabledProvider(manual bool) Status {
	reason := "当前为开发或未打包模式，自更新仅在已安装生产版本中启用"
	r.mu.Lock()
	if rp, ok := r.desktopProvider.(contract.DesktopUpdateReasonProvider); ok {
		if msg := strings.TrimSpace(rp.DisabledReason()); msg != "" {
			reason = msg
		}
	}
	r.status.UpdateEnabled = false
	if manual {
		r.status.Phase = "Unsupported"
		r.status.Message = reason
	}
	st := r.status
	r.mu.Unlock()
	if manual {
		r.emit(st)
	}
	return st
}

func (r *Runtime) beginCheckingStatus() (string, Status) {
	r.mu.Lock()
	r.status.UpdateEnabled = true
	skipped := r.status.SkippedVersion
	prevStatus := r.status
	if !prevStatus.ReadyToInstall {
		r.status.Phase = "Checking"
		r.status.Message = "正在检查更新..."
	}
	checkingSt := r.status
	r.mu.Unlock()
	if !prevStatus.ReadyToInstall {
		r.emit(checkingSt)
	}
	return skipped, prevStatus
}

func (r *Runtime) handleCheckError(manual bool, prevStatus Status, err error) (Status, error) {
	if !manual || r.isClosing() {
		r.mu.Lock()
		r.status = prevStatus
		r.status.UpdateEnabled = true
		st := r.status
		r.mu.Unlock()
		if r.isClosing() {
			return st, err
		}
		return st, nil
	}
	if r.logger != nil {
		r.logger.Warn("updater", "检查更新失败: %v", err)
	}
	return r.failWith("检查更新失败: " + strings.TrimSpace(err.Error())), err
}

func (r *Runtime) markUpToDate() Status {
	r.mu.Lock()
	r.pending = nil
	r.status.HasUpdate = false
	r.status.ReadyToInstall = false
	r.status.ForceUpdate = false
	r.status.LatestVersion = r.status.CurrentVersion
	r.status.Progress = 0
	r.status.ProgressPercent = 0
	r.status.DownloadedBytes = 0
	r.status.TotalBytes = 0
	r.status.ReleaseNotes = ""
	r.status.Phase = "Idle"
	r.status.Message = "当前已是最新版本"
	st := r.status
	r.mu.Unlock()
	r.emit(st)
	return st
}

func (r *Runtime) prepareDownloadOrReuse(up *contract.DesktopReleaseInfo, latest, skipped string, manual bool, prevStatus Status) (Status, bool) {
	r.mu.Lock()
	r.status.LatestVersion = latest
	r.status.ReleaseNotes = strings.TrimSpace(up.Notes)
	r.status.ForceUpdate = up.ForceUpdate

	// 非强制更新且用户已选择跳过该版本时，自动检查静默忽略；强制更新不可跳过。
	if !manual && !up.ForceUpdate && skipped != "" && skipped == latest {
		r.pending = nil
		r.status.HasUpdate = false
		r.status.ReadyToInstall = false
		r.status.Phase = "Idle"
		r.status.Message = "已跳过该版本更新"
		st := r.status
		r.mu.Unlock()
		return st, true
	}

	// 同版本已完成原地热更新就绪时直接复用，避免前台唤醒重复下载归档。
	if prevStatus.ReadyToInstall && prevStatus.LatestVersion == latest {
		r.pending = nil
		r.status.HasUpdate = true
		r.status.ReadyToInstall = true
		r.status.Phase = "Ready"
		r.status.Progress = 1.0
		r.status.ProgressPercent = 100
		r.status.Message = readyInstallMessage(up.ForceUpdate)
		st := r.status
		r.mu.Unlock()
		r.emit(st)
		return st, true
	}

	r.pending = up
	r.status.HasUpdate = true
	r.status.ReadyToInstall = false
	r.status.Phase = "Downloading"
	r.status.Progress = 0
	r.status.ProgressPercent = 0
	r.status.DownloadedBytes = 0
	r.status.TotalBytes = 0
	if up.ForceUpdate {
		r.status.Message = "发现重要更新，正在下载并校验更新包..."
	} else {
		r.status.Message = "发现新版本，正在后台静默下载并完成热更新..."
	}
	st := r.status
	r.mu.Unlock()
	r.emit(st)
	return st, false
}

func (r *Runtime) runUpdateInstall(taskCtx context.Context, provider contract.DesktopUpdateProvider, up *contract.DesktopReleaseInfo) error {
	lastEmittedPercent := -1
	err := up.Install(taskCtx, func(downloaded, total int64) {
		if total <= 0 {
			return
		}
		prog := min(float64(downloaded)/float64(total), 1)
		pct := min(int(prog*100), 100)
		r.mu.Lock()
		r.status.DownloadedBytes = downloaded
		r.status.TotalBytes = total
		r.status.Progress = prog
		r.status.ProgressPercent = pct
		progSt := r.status
		r.mu.Unlock()
		if pct >= lastEmittedPercent+2 || (pct == 100 && lastEmittedPercent < 100) {
			lastEmittedPercent = pct
			r.emit(progSt)
		}
	})
	// macOS staged 更新包在 Relaunch 后替换，成功后绝不可清理。
	if err != nil || r.runtimeOS() != "darwin" {
		provider.CleanupLeftovers()
	}
	return err
}

func (r *Runtime) markReadyToInstall(latest string) Status {
	r.mu.Lock()
	r.pending = nil
	r.status.HasUpdate = true
	r.status.ReadyToInstall = true
	r.status.Phase = "Ready"
	r.status.Progress = 1.0
	r.status.ProgressPercent = 100
	r.status.Message = readyInstallMessage(r.status.ForceUpdate)
	finalSt := r.status
	r.mu.Unlock()
	if r.logger != nil {
		r.logger.Info("updater", "新版本 v%s 已通过 Ed25519 验签并完成本地热替换，等待重启生效", latest)
	}
	r.emit(finalSt)
	return finalSt
}

func readyInstallMessage(force bool) string {
	if force {
		return "发现重要更新，已完成本地热更新准备，请立即重启应用以完成升级"
	}
	return "已完成本地热更新，重启应用即可生效"
}

// SkipVersion 记录用户跳过的新版本号，使自动检查不再重复弹出该非强制版本；强制更新不可跳过。
func (r *Runtime) SkipVersion(ctx context.Context, version string) Status {
	norm := NormalizeSemver(version)
	r.mu.Lock()
	if norm == "" {
		norm = r.status.LatestVersion
	}
	if r.status.ForceUpdate && (norm == "" || r.status.LatestVersion == norm) {
		st := r.status
		r.mu.Unlock()
		return st
	}
	r.status.SkippedVersion = norm
	if !r.status.ForceUpdate && r.status.LatestVersion == norm {
		r.status.HasUpdate = false
	}
	store := r.store
	st := r.status
	r.mu.Unlock()

	if store != nil && norm != "" {
		if ctx == nil {
			ctx = context.Background()
		}
		_, _ = store.WriteTraceBatch(ctx, map[string]string{
			skippedVersionTraceKey: norm,
		}, time.Now().UnixMilli())
	}
	r.emit(st)
	return st
}

// InstallAndRestart 触发就绪版本的重启生效，若尚有未安装的 pending 更新则先完成安装再重启。
func (r *Runtime) InstallAndRestart() Status {
	provider := r.activeProvider()
	if provider == nil {
		return r.failWith("当前运行环境不支持应用内热更新重启")
	}

	r.mu.Lock()
	if !r.status.ReadyToInstall && r.pending == nil {
		st := r.status
		r.mu.Unlock()
		return st
	}
	r.status.Phase = "Installing"
	r.status.Message = "正在重启应用以完成升级..."
	pending := r.pending
	delay := r.relaunchDelay
	st := r.status
	r.mu.Unlock()
	r.emit(st)

	go r.finishInstallAndRelaunch(provider, pending, delay)
	return st
}

func (r *Runtime) finishInstallAndRelaunch(provider contract.DesktopUpdateProvider, pending *contract.DesktopReleaseInfo, delay time.Duration) {
	if !r.beginActiveTask() {
		return
	}
	defer r.endActiveTask()

	r.checkMu.Lock()
	defer r.checkMu.Unlock()

	if pending != nil && pending.Install != nil {
		taskCtx, cancel := r.deriveTaskContext(context.Background())
		defer cancel()
		lastEmittedPercent := -1
		err := pending.Install(taskCtx, func(downloaded, total int64) {
			if total <= 0 {
				return
			}
			prog := float64(downloaded) / float64(total)
			pct := min(int(prog*100), 100)
			r.mu.Lock()
			r.status.DownloadedBytes = downloaded
			r.status.TotalBytes = total
			r.status.Progress = prog
			r.status.ProgressPercent = pct
			progSt := r.status
			r.mu.Unlock()
			if pct >= lastEmittedPercent+2 || (pct == 100 && lastEmittedPercent < 100) {
				lastEmittedPercent = pct
				r.emit(progSt)
			}
		})
		if err != nil || r.runtimeOS() != "darwin" {
			provider.CleanupLeftovers()
		}
		if err != nil {
			if !r.isClosing() {
				r.failWith(fmt.Sprintf("安装更新失败: %s", strings.TrimSpace(err.Error())))
			}
			return
		}
	}

	if delay > 0 {
		time.Sleep(delay)
	}
	if !r.isClosing() && provider.Enabled() {
		if rl, ok := provider.(contract.DesktopUpdateRelauncher); ok {
			if err := rl.RelaunchWithError(); err != nil && !r.isClosing() {
				if r.logger != nil {
					r.logger.Error("updater", "启动更新重启替换失败: %v", err)
				}
				r.failWith(fmt.Sprintf("启动更新替换失败: %s", strings.TrimSpace(err.Error())))
			}
			return
		}
		provider.Relaunch()
	}
}

func (r *Runtime) failWith(msg string) Status {
	r.mu.Lock()
	r.status.Phase = "Failed"
	r.status.ReadyToInstall = false
	r.status.Message = msg
	st := r.status
	r.mu.Unlock()
	r.emit(st)
	return st
}

func (r *Runtime) beginActiveTask() bool {
	r.lifeMu.Lock()
	defer r.lifeMu.Unlock()
	if r.closing.Load() {
		return false
	}
	if r.lifeCtx == nil {
		r.lifeCtx, r.lifeCancel = context.WithCancel(context.Background())
	}
	r.activeWg.Add(1)
	return true
}

func (r *Runtime) endActiveTask() {
	r.activeWg.Done()
}

func (r *Runtime) isClosing() bool {
	return r.closing.Load()
}

func (r *Runtime) deriveTaskContext(parent context.Context) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	r.lifeMu.Lock()
	if r.lifeCtx == nil {
		r.lifeCtx, r.lifeCancel = context.WithCancel(context.Background())
	}
	lifeCtx := r.lifeCtx
	r.lifeMu.Unlock()

	taskCtx, cancel := context.WithCancel(parent)
	stopAfter := context.AfterFunc(lifeCtx, cancel)
	return taskCtx, func() {
		stopAfter()
		cancel()
	}
}

// Shutdown 取消全部在途检查与下载，等待退出并清理残余更新目录。
func (r *Runtime) Shutdown(ctx context.Context) error {
	r.lifeMu.Lock()
	r.closing.Store(true)
	cancel := r.lifeCancel
	r.lifeMu.Unlock()

	if cancel != nil {
		cancel()
	}

	done := make(chan struct{})
	go func() {
		r.activeWg.Wait()
		close(done)
	}()

	var waitErr error
	if ctx == nil {
		<-done
	} else {
		select {
		case <-done:
		default:
			select {
			case <-done:
			case <-ctx.Done():
				waitErr = ctx.Err()
			}
		}
	}

	r.mu.RLock()
	dp := r.desktopProvider
	readyToInstall := r.status.ReadyToInstall
	r.mu.RUnlock()
	// macOS 热更新采用 staged 目录在进程退出后由 helper 替换，就绪状态下停机/重启前绝不可清理。
	if dp != nil && !(r.runtimeOS() == "darwin" && readyToInstall) {
		dp.CleanupLeftovers()
	}
	return waitErr
}

func (r *Runtime) runtimeOS() string {
	if r.goos != "" {
		return r.goos
	}
	return runtime.GOOS
}
