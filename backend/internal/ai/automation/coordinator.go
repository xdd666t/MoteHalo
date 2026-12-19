package automation

import (
	"context"
	"sync"
	"time"

	"motehalo/backend/internal/ai/automation/safety"
	"motehalo/backend/internal/ai/automation/tasks"
	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/platform/fswatch"
)

// RefreshTarget 导出稳定公开契约类型别名，由 tasks 子包承载实现。
type RefreshTarget = tasks.RefreshTarget

// SwitchSafety 导出稳定公开契约类型别名，由 safety 子包承载实现。
type SwitchSafety = safety.SwitchSafety

// HostPort 隔离 automation 调度器与外层微内核运行时（完全平台无关，0 个平台专用方法）。
type HostPort interface {
	AllPlugins() []spi.PlatformPlugin
	Plugin(platformID string) (spi.PlatformPlugin, bool)
	RefreshAccount(ctx context.Context, platformID, accountID string, force bool) error
	SwitchAccountLocked(ctx context.Context, platformID, accountID string, opts spi.SwitchOptions) (spi.SwitchResult, error)
	NotifyPlatformChanged(platformID string)
	InvalidateReconcileCache()
	ReconcilePlatform(ctx context.Context, platformID string)
	BroadcastProgress(ev spi.ProgressEvent)
}

// guardEngineState 封装自动切号守卫、风暴冷却、预热缓存、Turn 边界延迟切号与中断任务续跑子域状态。
type guardEngineState struct {
	guard     *safety.GuardTracker
	switchLog *safety.AutoSwitchDebugLogger

	signalVerifyMu   sync.Mutex
	signalVerifyLast map[string]int64

	taskResumeMu     sync.Mutex
	lastTaskResume   map[string]spi.TaskResumeResult
	resumeRelayTrack map[string]resumeRelayCounter

	guardRefreshMu   sync.Mutex
	guardRefreshLast map[string]time.Time

	prewarmMu       sync.Mutex
	prewarmCache    map[string]prewarmEntry
	prewarmInFlight map[string]bool

	turnMu       sync.Mutex
	pendingTurns map[string]*pendingTurnSwitch
}

func newGuardEngineState(switchLog *safety.AutoSwitchDebugLogger) guardEngineState {
	return guardEngineState{
		guard:            safety.NewGuardTracker(),
		switchLog:        switchLog,
		signalVerifyLast: make(map[string]int64),
		lastTaskResume:   make(map[string]spi.TaskResumeResult),
		resumeRelayTrack: make(map[string]resumeRelayCounter),
		guardRefreshLast: make(map[string]time.Time),
		prewarmCache:     make(map[string]prewarmEntry),
		prewarmInFlight:  make(map[string]bool),
		pendingTurns:     make(map[string]*pendingTurnSwitch),
	}
}

// liveWatchState 封装 OS 文件活动监听与实时配额外推/归零核验子域状态。
type liveWatchState struct {
	liveMu         sync.Mutex
	resetTriggered map[string]int64
	preGuardLast   map[string]int64

	watchMu       sync.Mutex
	watcher       *fswatch.FileWatcher
	watcherActive map[string]bool
	watchSpecs    map[string][]spi.WatchDirSpec
	lastSignalAt  map[string]int64
	activeTurns   map[string]bool
}

func newLiveWatchState() liveWatchState {
	return liveWatchState{
		resetTriggered: make(map[string]int64),
		preGuardLast:   make(map[string]int64),
		watcherActive:  make(map[string]bool),
		watchSpecs:     make(map[string][]spi.WatchDirSpec),
		lastSignalAt:   make(map[string]int64),
		activeTurns:    make(map[string]bool),
	}
}

// coordinatorSignals 集中管理后台各调度循环的唤醒信号通道。
type coordinatorSignals struct {
	schedWake  chan struct{}
	activeWake chan struct{}
	guardWake  chan struct{}
	checkinWk  chan struct{}
	liveWk     chan struct{}
	watchWk    chan struct{}
}

// Coordinator 统一编排后台定时刷新、活跃号策略、自动切号守卫、全平台定时签到、定时唤醒与实时配额推算。
type Coordinator struct {
	repo    *store.Repository
	env     *hostenv.Env
	host    HostPort
	Safety  *safety.SwitchSafety
	liveLog *usage.LiveQuotaDebugLogger
	bgCtx   context.Context
	bgWG    *sync.WaitGroup

	*tasks.TokenKeeper
	*tasks.WakeupRunner
	*tasks.RefreshRunner

	guardEngineState
	liveWatchState
	coordinatorSignals
}

func NewCoordinator(repo *store.Repository, env *hostenv.Env, host HostPort, bgCtx context.Context, bgWG *sync.WaitGroup) *Coordinator {
	var liveLog *usage.LiveQuotaDebugLogger
	var switchLog *safety.AutoSwitchDebugLogger
	if env != nil {
		liveLog = usage.NewLiveQuotaDebugLogger(env.AppPaths, env.Log)
		switchLog = safety.NewAutoSwitchDebugLogger(env.AppPaths)
	}
	c := &Coordinator{
		repo:             repo,
		env:              env,
		host:             host,
		Safety:           safety.NewSwitchSafety(repo, env),
		liveLog:          liveLog,
		bgCtx:            bgCtx,
		bgWG:             bgWG,
		guardEngineState: newGuardEngineState(switchLog),
		liveWatchState:   newLiveWatchState(),
		coordinatorSignals: coordinatorSignals{
			schedWake:  make(chan struct{}, 1),
			activeWake: make(chan struct{}, 1),
			guardWake:  make(chan struct{}, 1),
			checkinWk:  make(chan struct{}, 1),
			liveWk:     make(chan struct{}, 1),
			watchWk:    make(chan struct{}, 1),
		},
	}
	if repo != nil {
		c.guard.Restore(repo)
	}
	taskHost := func() tasks.HostPort { return c.host }
	c.TokenKeeper = tasks.NewTokenKeeper(repo, env, taskHost, bgCtx)
	c.WakeupRunner = tasks.NewWakeupRunner(repo, env, taskHost, c.spawn, bgCtx)
	c.RefreshRunner = tasks.NewRefreshRunner(env, taskHost, c.spawn, c.EvaluateAutoGuard, bgCtx)
	return c
}

func wakeChan(ch chan struct{}) {
	if ch == nil {
		return
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (c *Coordinator) StartAll() {
	if c == nil || c.bgCtx == nil {
		return
	}
	c.spawn(c.runFullRefreshLoop)
	c.spawn(c.runActiveRefreshLoop)
	c.spawn(c.runAdaptiveGuardLoop)
	c.spawn(c.runCheckinLoop)
	c.spawn(c.RunWakeupLoop)
	c.spawn(c.runLiveQuotaLoop)
	c.spawn(c.runLocalActivityWatcherLoop)
	c.spawn(c.RunTokenKeepaliveLoop)
}

func (c *Coordinator) spawn(fn func()) {
	if c.bgWG != nil {
		c.bgWG.Add(1)
	}
	go func() {
		if c.bgWG != nil {
			defer c.bgWG.Done()
		}
		fn()
	}()
}

func (c *Coordinator) WakeAll() {
	wakeChan(c.schedWake)
	wakeChan(c.activeWake)
	wakeChan(c.guardWake)
	wakeChan(c.checkinWk)
	c.WakeWakeupLoop()
	wakeChan(c.liveWk)
	wakeChan(c.watchWk)
	c.WakeTokenKeepalive()
}

func (c *Coordinator) WakeLiveLoop()    { wakeChan(c.liveWk) }
func (c *Coordinator) WakeCheckinLoop() { wakeChan(c.checkinWk) }

func (c *Coordinator) runCheckinLoop() {
	timer := time.NewTimer(25 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-c.bgCtx.Done():
			return
		case <-c.checkinWk:
		case <-timer.C:
		}
		var checkinWG sync.WaitGroup
		for _, plug := range c.host.AllPlugins() {
			if cc := spi.ResolveCapabilities(plug).Checkin.Checkin; cc != nil {
				checkinWG.Add(1)
				go func(capPlug spi.CheckinCapable) {
					defer checkinWG.Done()
					capPlug.RunDueAutoCheckins(c.bgCtx)
				}(cc)
			}
		}
		checkinWG.Wait()
		timer.Reset(1 * time.Minute)
	}
}
