package freebies

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
	_ "motehalo/backend/internal/feature/freebies/locales"
)

// RuntimeDeps 定义「羊毛雷达」无头运行时的外部倒置依赖（零 GUI 框架与零跨业务包耦合）。
type RuntimeDeps struct {
	Paths        foundation.AppPaths
	Store        *persistence.Store
	Vault        *persistence.SecretVault
	Logger       *logging.Logger
	AICheckins   contract.AICheckinSummaryProvider
	Broadcast    func(topic string, payload any)
	NavigateMain func(route string, subTab string) error
}

// Runtime 是「羊毛雷达」独立业务模块的纯 Go 无头运行时。
type Runtime struct {
	paths        foundation.AppPaths
	repo         *repository
	vault        *persistence.SecretVault
	logger       *logging.Logger
	aiCheckins   contract.AICheckinSummaryProvider
	broadcast    func(topic string, payload any)
	navigateMain func(route string, subTab string) error

	tasks hostenv.TaskRegistry

	bgMu      sync.Mutex
	bgStarted bool
	bgClosed  bool
	bgCancel  context.CancelFunc
	bgWG      sync.WaitGroup
}

// 可终止批量任务标识（freebies.cancelTask 传入）。
const (
	TaskRunAllDueCheckins = "run_all_due_checkins"
	TaskProbeAllVaultKeys = "probe_all_vault_keys"
	TaskRefreshFeeds      = "refresh_feeds"
)

// CancelTask 终止指定批量任务，返回此前是否有在跑的任务。
func (rt *Runtime) CancelTask(taskID string) bool {
	return rt.tasks.Cancel(strings.TrimSpace(taskID))
}

func NewRuntime(deps RuntimeDeps) (*Runtime, error) {
	repo, err := newRepository(deps.Store)
	if err != nil {
		return nil, err
	}
	return &Runtime{
		paths:        deps.Paths,
		repo:         repo,
		vault:        deps.Vault,
		logger:       deps.Logger,
		aiCheckins:   deps.AICheckins,
		broadcast:    deps.Broadcast,
		navigateMain: deps.NavigateMain,
	}, nil
}

func (rt *Runtime) StartBackground() {
	rt.bgMu.Lock()
	if rt.bgStarted || rt.bgClosed {
		rt.bgMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	rt.bgStarted = true
	rt.bgCancel = cancel
	rt.bgWG.Add(1)
	rt.bgMu.Unlock()
	go rt.backgroundLoop(ctx)
}

func (rt *Runtime) Shutdown(ctx context.Context) error {
	rt.bgMu.Lock()
	rt.bgClosed = true
	cancel := rt.bgCancel
	rt.bgMu.Unlock()
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() {
		rt.bgWG.Wait()
		close(done)
	}()
	if ctx == nil {
		<-done
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (rt *Runtime) broadcastEvent(topic string, payload any) {
	if rt.broadcast != nil {
		rt.broadcast(topic, payload)
	}
}

func (rt *Runtime) notifyUpdated() {
	rt.broadcastEvent("freebies.updated", map[string]any{"updatedAtMs": time.Now().UnixMilli()})
}

func (rt *Runtime) backgroundLoop(ctx context.Context) {
	defer rt.bgWG.Done()
	// 启动 20s 后先温和检查一次情报源是否为空（避免抢占冷启动 CPU/网络）
	if !sleepContext(ctx, 20*time.Second) {
		return
	}
	rt.checkScheduledFeeds(ctx)

	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rt.checkScheduledFeeds(ctx)
		}
	}
}

func (rt *Runtime) checkScheduledFeeds(ctx context.Context) {
	policy := rt.repo.getPolicy(ctx)
	now := time.Now()
	feeds, err := rt.repo.listFeeds(ctx)
	if err != nil {
		return
	}
	refreshIntervalMs := int64(policy.AutoRefreshFeedHours) * int64(time.Hour/time.Millisecond)
	for _, f := range feeds {
		if !f.Enabled || f.Kind == "manual" {
			continue
		}
		if f.LastFetchedAt == 0 || now.UnixMilli()-f.LastFetchedAt >= refreshIntervalMs {
			rt.syncSingleFeed(ctx, f, false)
			rt.notifyUpdated()
		}
	}
}

// RunAllDueCheckins 仅触发 MoteHalo 已内置且协议明确的 AI 平台（如 WorkBuddy / Trae CN / Qoder CN）今日待签账号。
func (rt *Runtime) RunAllDueCheckins(ctx context.Context, trigger string) (BatchRunSummary, error) {
	var sum BatchRunSummary
	if rt.aiCheckins == nil {
		return sum, nil
	}
	trig := firstNonEmpty(trigger, "freebies_batch")
	runCtx, done := rt.tasks.Register(ctx, TaskRunAllDueCheckins)
	defer done()
	platforms := rt.aiCheckins.SummarizeCheckins(ctx)
	var wg sync.WaitGroup
	for _, p := range platforms {
		if p.PendingCount <= 0 {
			continue
		}
		sum.TriggeredPlatforms++
		wg.Add(1)
		go func(platID string) {
			defer wg.Done()
			_, _ = rt.aiCheckins.TriggerPlatformCheckinAll(runCtx, platID, trig)
		}(p.PlatformID)
	}
	wg.Wait()

	for _, p := range rt.aiCheckins.SummarizeCheckins(ctx) {
		sum.TotalAccounts += p.TotalAccounts
		sum.DoneToday += p.CheckedInTodayCount
		sum.PendingToday += p.PendingCount
	}
	rt.notifyUpdated()
	return sum, nil
}

// Snapshot 返回前端所需的全量脱敏只读快照。
func (rt *Runtime) Snapshot(ctx context.Context) (Snapshot, error) {
	policy := rt.repo.getPolicy(ctx)
	feeds, err := rt.repo.listFeeds(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	offers, err := rt.repo.listOffers(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	keys, err := rt.repo.listVaultKeys(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	proxies, err := rt.repo.listProxies(ctx)
	if err != nil {
		return Snapshot{}, err
	}

	keyViews := make([]VaultKeyView, 0, len(keys))
	for _, k := range keys {
		keyViews = append(keyViews, toVaultKeyView(k))
	}
	proxyViews := make([]ProxyView, 0, len(proxies))
	for _, p := range proxies {
		proxyViews = append(proxyViews, toProxyView(p))
	}

	ov := rt.buildOverview(ctx, offers, keys)
	return Snapshot{
		Overview:    ov,
		Policy:      policy,
		Feeds:       feeds,
		Offers:      offers,
		VaultKeys:   keyViews,
		Proxies:     proxyViews,
		UpdatedAtMs: time.Now().UnixMilli(),
	}, nil
}

func (rt *Runtime) RefreshFeeds(ctx context.Context, feedID string, force bool) ([]FeedSyncResult, error) {
	feeds, err := rt.repo.listFeeds(ctx)
	if err != nil {
		return nil, err
	}
	targetID := strings.TrimSpace(feedID)
	runCtx, done := rt.tasks.Register(ctx, TaskRefreshFeeds)
	defer done()
	var todo []FeedSource
	for _, f := range feeds {
		if targetID != "" && f.ID != targetID {
			continue
		}
		if f.Kind == "manual" {
			continue
		}
		todo = append(todo, f)
	}
	results := make([]FeedSyncResult, len(todo))
	if len(todo) == 1 {
		results[0] = rt.syncSingleFeed(runCtx, todo[0], force)
	} else if len(todo) > 1 {
		workers := 4
		if len(todo) < workers {
			workers = len(todo)
		}
		type feedJob struct {
			idx  int
			feed FeedSource
		}
		jobs := make(chan feedJob, len(todo))
		for i, f := range todo {
			jobs <- feedJob{idx: i, feed: f}
		}
		close(jobs)
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for j := range jobs {
					if runCtx.Err() != nil {
						results[j.idx] = FeedSyncResult{FeedID: j.feed.ID, FeedName: j.feed.Name, Status: "cancelled", Message: i18n.T("freebies.aborted")}
						continue
					}
					results[j.idx] = rt.syncSingleFeed(runCtx, j.feed, force)
				}
			}()
		}
		wg.Wait()
	}
	rt.notifyUpdated()
	return results, nil
}

func (rt *Runtime) UpsertFeed(ctx context.Context, f FeedSource) (FeedSource, error) {
	if strings.TrimSpace(f.Name) == "" || strings.TrimSpace(f.URL) == "" {
		return FeedSource{}, errors.New(i18n.T("freebies.emptyFeedNameOrURL"))
	}
	if f.ID == DefaultAihotFeedID {
		f.BuiltIn = true
		f.Kind = "aihot_md"
	} else if f.Kind == "" {
		f.Kind = "custom_md"
	}
	saved, err := rt.repo.upsertFeed(ctx, f)
	if err != nil {
		return FeedSource{}, err
	}
	rt.notifyUpdated()
	return saved, nil
}

func (rt *Runtime) DeleteFeed(ctx context.Context, id string) error {
	if err := rt.repo.deleteFeed(ctx, strings.TrimSpace(id)); err != nil {
		return err
	}
	rt.notifyUpdated()
	return nil
}

func (rt *Runtime) SetOfferState(ctx context.Context, st OfferState) error {
	if strings.TrimSpace(st.OfferID) == "" {
		return errors.New(i18n.T("freebies.missingFeedItemID"))
	}
	if err := rt.repo.upsertOfferState(ctx, st); err != nil {
		return err
	}
	rt.notifyUpdated()
	return nil
}

func (rt *Runtime) UpsertCustomOffer(ctx context.Context, it OfferItem) (OfferItem, error) {
	if strings.TrimSpace(it.Title) == "" {
		return OfferItem{}, errors.New(i18n.T("freebies.emptyFreebieTitle"))
	}
	saved, err := rt.repo.upsertCustomOffer(ctx, it)
	if err != nil {
		return OfferItem{}, err
	}
	rt.notifyUpdated()
	return saved, nil
}

func (rt *Runtime) DeleteCustomOffer(ctx context.Context, id string) error {
	if err := rt.repo.deleteCustomOffer(ctx, strings.TrimSpace(id)); err != nil {
		return err
	}
	rt.notifyUpdated()
	return nil
}

func (rt *Runtime) UpdatePolicy(ctx context.Context, cfg PolicyConfig) (PolicyConfig, error) {
	saved, err := rt.repo.savePolicy(ctx, cfg)
	if err != nil {
		return saved, err
	}
	rt.notifyUpdated()
	return saved, nil
}
