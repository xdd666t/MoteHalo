package t3code

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

const (
	usageCacheFileName = "t3code_usage_cache.json"
	maxCachedEntries   = 32
)

var usageCacheMu sync.Mutex

type UsageQuery struct {
	InstanceID string `json:"instanceId"`
	RangeDays  int    `json:"rangeDays"`
	CacheOnly  bool   `json:"cacheOnly"`
}

type cachedUsageEntry struct {
	StateDir  string         `json:"stateDir"`
	FetchedAt int64          `json:"fetchedAt"`
	Summary   map[string]any `json:"summary"`
}

type persistedUsageCache struct {
	Entries map[string]cachedUsageEntry `json:"entries"`
}

func normalizeRangeDays(days int) int {
	switch {
	case days <= 1:
		return 1
	case days <= 7:
		return 7
	case days <= 30:
		return 30
	default:
		return 90
	}
}

func usageCacheKey(instanceID string, rangeDays int) string {
	return instanceID + ":" + strconv.Itoa(normalizeRangeDays(rangeDays))
}

func (p *Plugin) usageCachePath() string {
	if p.svc.Host != nil && strings.TrimSpace(p.svc.Host.Paths().DataDir) != "" {
		return filepath.Join(p.svc.Host.Paths().DataDir, usageCacheFileName)
	}
	return filepath.Join(p.defaultStateDir(), usageCacheFileName)
}

func readCachedUsageEntry(path, key string) (cachedUsageEntry, bool) {
	usageCacheMu.Lock()
	defer usageCacheMu.Unlock()
	raw, err := os.ReadFile(path)
	if err != nil {
		return cachedUsageEntry{}, false
	}
	var cache persistedUsageCache
	if json.Unmarshal(raw, &cache) != nil || cache.Entries == nil {
		return cachedUsageEntry{}, false
	}
	entry, ok := cache.Entries[key]
	return entry, ok
}

func saveCachedUsageEntry(path, key string, entry cachedUsageEntry) error {
	usageCacheMu.Lock()
	defer usageCacheMu.Unlock()
	cache := persistedUsageCache{Entries: map[string]cachedUsageEntry{}}
	if raw, err := os.ReadFile(path); err == nil {
		var existing persistedUsageCache
		if json.Unmarshal(raw, &existing) == nil && existing.Entries != nil {
			cache.Entries = existing.Entries
		}
	}
	cache.Entries[key] = entry
	if len(cache.Entries) > maxCachedEntries {
		type item struct {
			k  string
			ts int64
		}
		var ordered []item
		for k, v := range cache.Entries {
			ordered = append(ordered, item{k: k, ts: v.FetchedAt})
		}
		sort.Slice(ordered, func(i, j int) bool { return ordered[i].ts < ordered[j].ts })
		for i := 0; i < len(cache.Entries)-maxCachedEntries; i++ {
			delete(cache.Entries, ordered[i].k)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return err
	}
	return persistence.AtomicWriteFile(path, append(raw, '\n'), 0o600)
}

// collectReadOnlyProviderCacheSummary 只读汇总 T3 Code 本地 provider 缓存目录中的状态与模型统计，严禁修改 T3 SQLite/配置。
func collectReadOnlyProviderCacheSummary(stateDir string) (map[string]any, bool) {
	cachesDir := filepath.Join(filepath.Dir(stateDir), "caches")
	entries, err := os.ReadDir(cachesDir)
	if err != nil {
		return nil, false
	}
	providers := make([]map[string]any, 0, len(entries))
	totalModels := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, rErr := os.ReadFile(filepath.Join(cachesDir, e.Name()))
		if rErr != nil {
			continue
		}
		var doc map[string]any
		if json.Unmarshal(raw, &doc) != nil {
			continue
		}
		driver, _ := doc["driver"].(string)
		if driver == "" {
			continue
		}
		modelCount := 0
		if models, ok := doc["models"].([]any); ok {
			modelCount = len(models)
			totalModels += modelCount
		}
		providers = append(providers, map[string]any{
			"instanceId":  strings.TrimSuffix(e.Name(), ".json"),
			"driver":      driver,
			"displayName": doc["displayName"],
			"status":      doc["status"],
			"modelCount":  modelCount,
			"checkedAt":   doc["checkedAt"],
			"usageLimits": doc["usageLimits"],
		})
	}
	if len(providers) == 0 {
		return nil, false
	}
	return map[string]any{
		"source":        "local_cache_readonly",
		"providerCount": len(providers),
		"totalModels":   totalModels,
		"providers":     providers,
	}, true
}

func (p *Plugin) GetUsageSummary(ctx context.Context, q UsageQuery) (UsageSummaryResponse, error) {
	rangeDays := normalizeRangeDays(q.RangeDays)
	resolvedID, stateDir, err := p.resolveStateDirForInstance(ctx, q.InstanceID)
	if err != nil {
		return UsageSummaryResponse{}, err
	}
	running := false
	if p.svc.Host != nil && p.svc.Host.Launcher() != nil {
		running = p.svc.Host.Launcher().IsAnyImageRunning(p.ProcessImageNames(""))
	}
	cachePath := p.usageCachePath()
	key := usageCacheKey(resolvedID, rangeDays)
	cached, hasCached := readCachedUsageEntry(cachePath, key)

	if q.CacheOnly {
		if hasCached {
			return UsageSummaryResponse{
				InstanceID: resolvedID,
				StateDir:   stateDir,
				T3Running:  running,
				FromCache:  true,
				RangeDays:  rangeDays,
				FetchedAt:  cached.FetchedAt,
				Summary:    cached.Summary,
			}, nil
		}
		return UsageSummaryResponse{
			InstanceID: resolvedID,
			StateDir:   stateDir,
			T3Running:  running,
			RangeDays:  rangeDays,
		}, nil
	}

	// Read-only probe of local T3 Code caches (never writes to T3 SQLite or settings).
	if liveSummary, ok := collectReadOnlyProviderCacheSummary(stateDir); ok {
		nowSec := time.Now().Unix()
		_ = saveCachedUsageEntry(cachePath, key, cachedUsageEntry{
			StateDir:  stateDir,
			FetchedAt: nowSec,
			Summary:   liveSummary,
		})
		return UsageSummaryResponse{
			InstanceID:    resolvedID,
			StateDir:      stateDir,
			T3Running:     running,
			LiveConnected: running,
			FromCache:     false,
			RangeDays:     rangeDays,
			FetchedAt:     nowSec,
			Summary:       liveSummary,
		}, nil
	}

	if hasCached {
		return UsageSummaryResponse{
			InstanceID: resolvedID,
			StateDir:   stateDir,
			T3Running:  running,
			FromCache:  true,
			RangeDays:  rangeDays,
			FetchedAt:  cached.FetchedAt,
			Summary:    cached.Summary,
		}, nil
	}
	return UsageSummaryResponse{
		InstanceID: resolvedID,
		StateDir:   stateDir,
		T3Running:  running,
		RangeDays:  rangeDays,
		Error:      i18n.T("t3code.noLocalUsageSnapshot"),
		ErrorCode:  "no_local_usage_snapshot",
	}, nil
}
