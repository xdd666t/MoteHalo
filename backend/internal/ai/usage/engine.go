package usage

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/i18n"
)

const (
	scanCacheTTL   = 15 * time.Second
	scanCacheStale = 5 * time.Minute
)

// HostPort 隔离用量引擎与外层微内核运行时（完全零平台硬编码）。
type HostPort interface {
	Plugin(platformID string) (spi.PlatformPlugin, bool)
	AllPlugins() []spi.PlatformPlugin
	BroadcastUsageUpdated(platformID string)
	BroadcastUsagePrefsUpdated(pref spi.AccountUsagePref)
	BroadcastProgress(ev spi.ProgressEvent)
}

type platformScanCache struct {
	updatedAt         time.Time
	events            []spi.UsageEvent
	syncStatus        string
	syncHint          string
	byAccount         map[string][]spi.UsageEvent
	unattributed      []spi.UsageEvent
	oldestByAcc       map[string]int64
	oldestMs          int64
	unattributedCount int
	availAccounts     []string
	availModels       []string

	anomalyOnce sync.Once
	anomalies   map[string]spi.CacheAnomaly
}

func buildPlatformScanCache(events []spi.UsageEvent, syncStatus, syncHint string) *platformScanCache {
	desc := EnsureSortedDESC(events)
	c := &platformScanCache{
		updatedAt:   time.Now(),
		events:      desc,
		syncStatus:  syncStatus,
		syncHint:    syncHint,
		byAccount:   make(map[string][]spi.UsageEvent, 8),
		oldestByAcc: make(map[string]int64, 8),
	}
	accSet := make(map[string]struct{}, 8)
	modelSet := make(map[string]struct{}, 16)
	for _, ev := range desc {
		if ev.TimestampMs > 0 && (c.oldestMs == 0 || ev.TimestampMs < c.oldestMs) {
			c.oldestMs = ev.TimestampMs
		}
		ek := strings.ToLower(strings.TrimSpace(ev.AccountEmail))
		if ek == "" {
			c.unattributedCount++
			c.unattributed = append(c.unattributed, ev)
		} else {
			accSet[ek] = struct{}{}
			c.byAccount[ek] = append(c.byAccount[ek], ev)
			if ev.TimestampMs > 0 {
				if prev := c.oldestByAcc[ek]; prev == 0 || ev.TimestampMs < prev {
					c.oldestByAcc[ek] = ev.TimestampMs
				}
			}
		}
		if m := NormalizeModelID(ev.Model); m != "" {
			modelSet[m] = struct{}{}
		}
	}
	c.availAccounts = mapKeysSorted(accSet)
	c.availModels = mapKeysSorted(modelSet)
	return c
}

func (c *platformScanCache) getAnomalies() map[string]spi.CacheAnomaly {
	c.anomalyOnce.Do(func() {
		c.anomalies = AnnotateCacheAnomalies(c.events)
	})
	return c.anomalies
}

type usageScanFlight struct {
	done  chan struct{}
	entry *platformScanCache
	err   error
}

// Engine 是全平台统一的用量统计分析引擎：汇总、仪表盘、明细下钻、定价、汇率与时间线归因全部委托给 spi.UsageCapable。
type Engine struct {
	tasks      hostenv.TaskRegistry
	repo       *store.Repository
	env        *hostenv.Env
	host       HostPort
	FX         *FXStore
	Timeline   *TimelineStore
	Calibrator *QuotaCalibrator

	cacheMu     sync.Mutex
	caches      map[string]*platformScanCache
	flights     map[string]*usageScanFlight
	bgRefreshIn map[string]bool

	recoveryMu            sync.Mutex
	silentRecoveryRunning bool
	bootstrappedPlatforms map[string]bool
}

func NewEngine(repo *store.Repository, env *hostenv.Env, host HostPort) *Engine {
	cacheDir := ""
	if env != nil && env.AppPaths.DataDir != "" {
		cacheDir = filepath.Join(env.AppPaths.DataDir, "ai_usage")
	}
	return &Engine{
		repo:                  repo,
		env:                   env,
		host:                  host,
		FX:                    NewFXStore(cacheDir),
		Timeline:              NewTimelineStore(cacheDir),
		Calibrator:            NewQuotaCalibrator(cacheDir),
		caches:                make(map[string]*platformScanCache),
		flights:               make(map[string]*usageScanFlight),
		bgRefreshIn:           make(map[string]bool),
		bootstrappedPlatforms: make(map[string]bool),
	}
}

// Close 优雅刷盘待合并的校准记忆，避免进程退出丢写。
func (e *Engine) Close() {
	if e != nil && e.Calibrator != nil {
		e.Calibrator.Flush()
	}
}

func (e *Engine) resolvePlugin(platformID string) (spi.PlatformPlugin, spi.UsageCapable, error) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	if e == nil || e.host == nil {
		return nil, nil, errors.New(i18n.T("ai.usage.engineNotInit"))
	}
	plug, ok := e.host.Plugin(plat)
	if !ok {
		return nil, nil, errors.New(i18n.T("ai.usage.unknownPlatform", i18n.Vars{"platform": plat}))
	}
	uc := spi.ResolveCapabilities(plug).Usage.Core
	if uc == nil {
		return nil, nil, errors.New(i18n.T("ai.usage.platformNoUsage", i18n.Vars{"platform": plat}))
	}
	return plug, uc, nil
}

// InvalidateScanCache 清除指定平台的内存扫描缓存，确保本地落盘或配额刷新后下一次摘要查询立即可见最新事件。
func (e *Engine) InvalidateScanCache(platformID string) {
	if e == nil {
		return
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	if plat == "" {
		return
	}
	e.cacheMu.Lock()
	delete(e.caches, plat)
	e.cacheMu.Unlock()
}

func (e *Engine) currentScanCacheFP(platformID string) (scanEventsFP, bool) {
	if e == nil {
		return scanEventsFP{}, false
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	e.cacheMu.Lock()
	cached := e.caches[plat]
	e.cacheMu.Unlock()
	if cached == nil {
		return scanEventsFP{}, false
	}
	return scanEventsFingerprint(cached.events), true
}

func (e *Engine) scanEvents(ctx context.Context, platformID string, uc spi.UsageCapable, forceScan, forceReparse bool, pricingMode string) (*platformScanCache, error) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	e.cacheMu.Lock()
	cached := e.caches[plat]
	if !forceScan && !forceReparse && cached != nil {
		age := time.Since(cached.updatedAt)
		if age < scanCacheTTL {
			e.cacheMu.Unlock()
			return cached, nil
		}
		// 生产宿主机模式下启用 Stale-While-Revalidate：热缓存过期但在 5 分钟窗口内先瞬间返回旧快照，
		// 后台单飞异步增量刷新并在有变化时推送 ai.usageUpdated，彻底杜绝弹窗白骨架屏等待。
		if age < scanCacheStale && len(cached.events) > 0 && e.env != nil && !e.env.Isolated && !e.bgRefreshIn[plat] {
			e.bgRefreshIn[plat] = true
			prevFP := scanEventsFingerprint(cached.events)
			e.cacheMu.Unlock()
			go func() {
				defer func() {
					e.cacheMu.Lock()
					delete(e.bgRefreshIn, plat)
					e.cacheMu.Unlock()
				}()
				bgCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				next, err := e.scanEventsSingleFlight(bgCtx, plat, uc, false, false, pricingMode)
				if err == nil && next != nil && e.host != nil {
					if scanEventsFingerprint(next.events) != prevFP {
						e.host.BroadcastUsageUpdated(plat)
					}
				}
			}()
			return cached, nil
		}
	}
	e.cacheMu.Unlock()

	return e.scanEventsSingleFlight(ctx, plat, uc, forceScan, forceReparse, pricingMode)
}

func (e *Engine) scanEventsSingleFlight(ctx context.Context, plat string, uc spi.UsageCapable, forceScan, forceReparse bool, pricingMode string) (*platformScanCache, error) {
	flightKey := plat
	if forceReparse {
		flightKey += ":reparse"
	} else if forceScan {
		flightKey += ":force"
	}

	e.cacheMu.Lock()
	if f, ok := e.flights[flightKey]; ok {
		e.cacheMu.Unlock()
		select {
		case <-f.done:
			return f.entry, f.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	f := &usageScanFlight{done: make(chan struct{})}
	e.flights[flightKey] = f
	e.cacheMu.Unlock()

	entry, err := e.executeScanEvents(ctx, plat, uc, forceScan, forceReparse, pricingMode)
	f.entry = entry
	f.err = err
	close(f.done)

	e.cacheMu.Lock()
	if e.flights[flightKey] == f {
		delete(e.flights, flightKey)
	}
	if err == nil && entry != nil {
		e.caches[plat] = entry
	}
	e.cacheMu.Unlock()
	return entry, err
}

func (e *Engine) executeScanEvents(ctx context.Context, plat string, uc spi.UsageCapable, forceScan, forceReparse bool, pricingMode string) (*platformScanCache, error) {
	res, err := uc.ScanOrFetchEvents(ctx, spi.UsageScanReq{
		BypassThrottle:  forceScan,
		ForceReparseAll: forceReparse,
		PricingMode:     pricingMode,
	})
	if err != nil {
		return nil, err
	}
	events := res.Events
	if e.repo != nil {
		if overrides := e.repo.ListManualAttributions(ctx, plat); len(overrides) > 0 {
			events = append([]spi.UsageEvent(nil), res.Events...)
			for i := range events {
				if strings.TrimSpace(events[i].AccountEmail) != "" {
					continue
				}
				cid := strings.TrimSpace(events[i].ConversationID)
				if cid == "" {
					cid = strings.TrimSpace(events[i].ID)
				}
				if accKey, matched := overrides[cid]; matched && accKey != "" {
					events[i].AccountEmail = accKey
				}
			}
		}
	}
	return buildPlatformScanCache(events, res.SyncStatus, res.SyncHint), nil
}

func (e *Engine) effectiveRates(uc spi.UsageCapable) []spi.PricingRate {
	return MergePricingRates(uc.PricingRates(), DefaultStandardLLMRates())
}
