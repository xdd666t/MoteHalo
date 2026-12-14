package automation

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/store"
	"mote/backend/internal/ai/usage"
	"mote/backend/internal/core/platform"
)

// RefreshTarget 描述一次刷新任务的目标平台、账号 ID 与展示名称。
type RefreshTarget struct {
	Platform  string `json:"platform"`
	AccountID string `json:"accountId"`
	Label     string `json:"label,omitempty"`
}

// HostPort 隔离 automation 调度器与外层微内核运行时（完全平台无关，0 个平台专用方法）。
type HostPort interface {
	AllPlugins() []spi.PlatformPlugin
	Plugin(platformID string) (spi.PlatformPlugin, bool)
	RefreshAccount(ctx context.Context, platformID, accountID string, force bool) error
	SwitchAccount(ctx context.Context, platformID, accountID string, opts spi.SwitchOptions) (spi.SwitchResult, error)
	NotifyPlatformChanged(platformID string)
	InvalidateReconcileCache()
	ReconcilePlatform(ctx context.Context, platformID string)
	BroadcastProgress(ev spi.ProgressEvent)
}

// guardEngineState 封装自动切号守卫、风暴冷却、预热缓存、Turn 边界延迟切号与中断任务续跑子域状态。
type guardEngineState struct {
	autoGuardMu      sync.Mutex
	autoSwitchLast   map[string]int64
	autoFailUntil    map[string]int64
	autoDepartUntil  map[string]int64
	autoRestartTimes map[string][]int64
	autoStormUntil   map[string]int64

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

func newGuardEngineState() guardEngineState {
	return guardEngineState{
		autoSwitchLast:   make(map[string]int64),
		autoFailUntil:    make(map[string]int64),
		autoDepartUntil:  make(map[string]int64),
		autoRestartTimes: make(map[string][]int64),
		autoStormUntil:   make(map[string]int64),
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

	watchMu         sync.Mutex
	watcher         *platform.FileWatcher
	watcherActive   map[string]bool
	watchSpecs      map[string][]spi.WatchDirSpec
	lastSignalAt    map[string]int64
	turnActiveUntil map[string]int64
}

func newLiveWatchState() liveWatchState {
	return liveWatchState{
		resetTriggered:  make(map[string]int64),
		preGuardLast:    make(map[string]int64),
		watcherActive:   make(map[string]bool),
		watchSpecs:      make(map[string][]spi.WatchDirSpec),
		lastSignalAt:    make(map[string]int64),
		turnActiveUntil: make(map[string]int64),
	}
}

// tokenKeeperState 封装后台静默 OAuth 令牌保活调度子域状态。
type tokenKeeperState struct {
	keepaliveMu          sync.Mutex
	keepaliveNextAttempt map[string]time.Time
	keepaliveNextScan    map[string]time.Time
	keepaliveStartupWait time.Duration
	keepaliveTick        time.Duration
}

func newTokenKeeperState() tokenKeeperState {
	return tokenKeeperState{
		keepaliveNextAttempt: make(map[string]time.Time),
		keepaliveNextScan:    make(map[string]time.Time),
		keepaliveStartupWait: tokenKeeperStartupDelay,
		keepaliveTick:        tokenKeeperTickInterval,
	}
}

// wakeupState 封装定时保活唤醒并发防重入子域状态。
type wakeupState struct {
	wakeMu      sync.Mutex
	wakeRunning map[string]bool
}

// coordinatorSignals 集中管理后台各调度循环的唤醒信号通道。
type coordinatorSignals struct {
	schedWake   chan struct{}
	activeWake  chan struct{}
	guardWake   chan struct{}
	checkinWk   chan struct{}
	wakeupWk    chan struct{}
	liveWk      chan struct{}
	watchWk     chan struct{}
	keepaliveWk chan struct{}
}

// Coordinator 统一编排后台定时刷新、活跃号策略、自动切号守卫、全平台定时签到、定时唤醒与实时配额推算。
type Coordinator struct {
	repo    *store.Repository
	env     *hostenv.Env
	host    HostPort
	Safety  *SwitchSafety
	liveLog *usage.LiveQuotaDebugLogger
	tasks   hostenv.TaskRegistry
	bgCtx   context.Context
	bgWG    *sync.WaitGroup

	guardEngineState
	liveWatchState
	tokenKeeperState
	wakeupState
	coordinatorSignals
}

func NewCoordinator(repo *store.Repository, env *hostenv.Env, host HostPort, bgCtx context.Context, bgWG *sync.WaitGroup) *Coordinator {
	var liveLog *usage.LiveQuotaDebugLogger
	if env != nil {
		liveLog = usage.NewLiveQuotaDebugLogger(env.AppPaths, env.Log)
	}
	return &Coordinator{
		repo:             repo,
		env:              env,
		host:             host,
		Safety:           NewSwitchSafety(repo, env),
		liveLog:          liveLog,
		bgCtx:            bgCtx,
		bgWG:             bgWG,
		guardEngineState: newGuardEngineState(),
		liveWatchState:   newLiveWatchState(),
		tokenKeeperState: newTokenKeeperState(),
		wakeupState:      wakeupState{wakeRunning: make(map[string]bool)},
		coordinatorSignals: coordinatorSignals{
			schedWake:   make(chan struct{}, 1),
			activeWake:  make(chan struct{}, 1),
			guardWake:   make(chan struct{}, 1),
			checkinWk:   make(chan struct{}, 1),
			wakeupWk:    make(chan struct{}, 1),
			liveWk:      make(chan struct{}, 1),
			watchWk:     make(chan struct{}, 1),
			keepaliveWk: make(chan struct{}, 1),
		},
	}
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
	c.spawn(c.runWakeupLoop)
	c.spawn(c.runLiveQuotaLoop)
	c.spawn(c.runLocalActivityWatcherLoop)
	c.spawn(c.runTokenKeepaliveLoop)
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
	wakeChan(c.wakeupWk)
	wakeChan(c.liveWk)
	wakeChan(c.watchWk)
	c.resetTokenKeepaliveScanSchedule()
	wakeChan(c.keepaliveWk)
}

func (c *Coordinator) WakeWakeupLoop()  { wakeChan(c.wakeupWk) }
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

func (c *Coordinator) runWakeupLoop() {
	// 同一任务最多排队一次，慢请求不阻塞其他任务的到期扫描。
	slots := make(chan struct{}, 4)
	var queued sync.Map
	dispatch := func(id string, run func()) {
		if _, ok := queued.LoadOrStore(id, struct{}{}); ok {
			return
		}
		c.spawn(func() {
			defer queued.Delete(id)
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
				run()
			case <-c.bgCtx.Done():
			}
		})
	}
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for {
		select {
		case <-c.bgCtx.Done():
			return
		case <-c.wakeupWk:
		case <-timer.C:
		}
		timer.Reset(c.tickWakeupTasks(c.bgCtx, dispatch))
	}
}

// LaunchAsyncRefreshTargets 异步启动一批刷新任务并返回 taskID，同时通过 ai.progress 实时汇报进度。
func (c *Coordinator) LaunchAsyncRefreshTargets(kind string, targets []RefreshTarget, force bool) string {
	taskID := "rf_" + spi.RandomHex(6)
	if len(targets) == 0 {
		c.host.BroadcastProgress(spi.ProgressEvent{
			TaskID:    taskID,
			Kind:      kind,
			Done:      0,
			Completed: 0,
			Total:     0,
			Status:    "completed",
			Message:   "当前无可刷新账号",
		})
		return taskID
	}
	runCtx := c.bgCtx
	if runCtx == nil {
		runCtx = context.Background()
	}
	cp := append([]RefreshTarget(nil), targets...)
	c.spawn(func() {
		runtimeCtx, done := c.registerRefreshTask(runCtx, taskID)
		defer done()
		if kind == "refresh_all" || kind == "batch_refresh" || kind == "background" {
			runtimeCtx = spi.WithQuotaOnlyRefresh(runtimeCtx)
		}
		c.runRefreshTargetsSync(runtimeCtx, taskID, kind, cp, force, false)
	})
	return taskID
}

func (c *Coordinator) runRefreshTargetsSync(ctx context.Context, taskID, kind string, targets []RefreshTarget, force, gentle bool) {
	total := len(targets)
	if total == 0 {
		return
	}
	var mu sync.Mutex
	touched := make(map[string]bool)
	completed, succeeded, failed := 0, 0, 0
	aborted := false

	emitRunningLocked := func(t RefreshTarget) {
		if taskID == "" {
			return
		}
		curLabel := spi.NonEmptyOr(t.Label, t.AccountID)
		c.host.BroadcastProgress(spi.ProgressEvent{
			TaskID: taskID, Kind: kind, Platform: t.Platform,
			CurrentKey: t.Key(), CurrentLabel: curLabel, Label: curLabel,
			Done: completed, Completed: completed, Total: total, Succeeded: succeeded, Failed: failed,
			Message: fmt.Sprintf("%s (%d/%d)", curLabel, completed, total), Status: "running",
		})
	}

	if kind == "batch_refresh" {
		aborted = c.runBatchRefreshTargets(ctx, targets, force, func(t RefreshTarget, err error) bool {
			mu.Lock()
			if err == nil {
				succeeded++
				touched[t.Platform] = true
			} else {
				failed++
			}
			completed++
			emitRunningLocked(t)
			mu.Unlock()
			return true
		})
	} else {
		// 全平台/后台刷新：不同平台并发执行，同平台内保序并遵循平台防风控抖动间隔。
		platOrder := make([]string, 0, 4)
		byPlat := make(map[string][]RefreshTarget, 4)
		for _, t := range targets {
			p := strings.ToLower(strings.TrimSpace(t.Platform))
			if _, ok := byPlat[p]; !ok {
				platOrder = append(platOrder, p)
			}
			byPlat[p] = append(byPlat[p], t)
		}
		runPlat := func(list []RefreshTarget) {
			platID := ""
			if len(list) > 0 {
				platID = list[0].Platform
			}
			_, minMs, maxMs := c.resolveRefreshPacing(platID, gentle)
			for i, t := range list {
				if ctx.Err() != nil {
					mu.Lock()
					aborted = true
					mu.Unlock()
					return
				}
				if i > 0 && c.env != nil && maxMs > 0 {
					if !c.env.SleepWithJitter(ctx, minMs, maxMs) {
						mu.Lock()
						aborted = true
						mu.Unlock()
						return
					}
				}
				err := c.host.RefreshAccount(ctx, t.Platform, t.AccountID, force)
				if err != nil && ctx.Err() != nil {
					mu.Lock()
					aborted = true
					mu.Unlock()
					return
				}
				mu.Lock()
				if err == nil {
					succeeded++
					touched[t.Platform] = true
				} else {
					failed++
				}
				completed++
				emitRunningLocked(t)
				mu.Unlock()
			}
		}
		if len(platOrder) <= 1 {
			runPlat(targets)
		} else {
			var wg sync.WaitGroup
			wg.Add(len(platOrder))
			for _, p := range platOrder {
				list := byPlat[p]
				go func(items []RefreshTarget) {
					defer wg.Done()
					runPlat(items)
				}(list)
			}
			wg.Wait()
		}
	}

	if aborted {
		c.broadcastRefreshCancelled(taskID, kind, completed, total, succeeded, failed)
		return
	}
	for p := range touched {
		c.EvaluateAutoGuard(ctx, p)
	}
	if taskID != "" {
		c.host.BroadcastProgress(spi.ProgressEvent{
			TaskID: taskID, Kind: kind, Label: "刷新完成",
			Done: total, Completed: total, Total: total, Succeeded: succeeded, Failed: failed,
			Message: fmt.Sprintf("已完成 %d 个账号配额刷新", total), Status: "completed",
		})
	}
}
