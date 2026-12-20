package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store/schema"
	"motehalo/backend/internal/ai/store/usageprefs"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
)

const rawDocNamespace = "ai_core"

// Repository 是 AI 微内核的规范化 SQLite 仓储，彻底消除平台硬编码与巨石 JSON 锁竞争。
type Repository struct {
	*usageprefs.Store
	mu              sync.RWMutex
	db              *sql.DB
	readDB          *sql.DB
	ownsDB          bool
	coreStore       *persistence.Store
	logger          *logging.Logger
	revisions       map[string]int64
	overviewRev     int64
	strategyCatalog []spi.PlatformDescriptor

	cacheMu              sync.RWMutex
	globalSettingsCached bool
	globalSettingsVal    spi.GlobalAISettings
	readCache            repoReadCache
}

// NewRepository 基于共享 persistence.Store 初始化规范化表；当 coreStore 为 nil（单测）时自动启用隔离内存 SQLite。
func NewRepository(coreStore *persistence.Store, logger *logging.Logger, catalog ...spi.PlatformDescriptor) (*Repository, error) {
	var (
		db     *sql.DB
		readDB *sql.DB
		ownsDB bool
		err    error
	)
	if coreStore != nil && coreStore.DB() != nil {
		db = coreStore.DB()
		readDB = coreStore.ReadDB()
	} else {
		db, err = sql.Open("sqlite", "file:ai_mem_"+spi.RandomHex(6)+"?mode=memory&cache=shared&_pragma=busy_timeout(5000)")
		if err != nil {
			return nil, fmt.Errorf("%s", i18n.T("ai.store.openMemSQLiteErr", i18n.Vars{"err": err}))
		}
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1)
		readDB = db
		ownsDB = true
	}
	if readDB == nil {
		readDB = db
	}
	if err = schema.InitSchema(db); err != nil {
		if ownsDB {
			_ = db.Close()
		}
		return nil, err
	}
	repo := &Repository{
		db:              db,
		readDB:          readDB,
		ownsDB:          ownsDB,
		coreStore:       coreStore,
		logger:          logger,
		revisions:       make(map[string]int64),
		strategyCatalog: append([]spi.PlatformDescriptor(nil), catalog...),
	}
	repo.Store = usageprefs.New(db, readDB, &repo.mu)
	repo.readCache.init()
	repo.migrateLegacyGlobalTraces()
	return repo, nil
}

func (r *Repository) migrateLegacyGlobalTraces() {
	if r == nil || r.coreStore == nil || len(r.strategyCatalog) == 0 {
		return
	}
	legacyMap := []struct{ oldKey, newPrefix string }{
		{"ai.view_mode", "ai.view_mode_"},
		{"ai.current_first", "ai.current_first_"},
		{"ai.launch_dialog_mode", "ai.launch_dialog_mode_"},
		{"ai.launch_dialog_workdir", "ai.launch_dialog_workdir_"},
		{"ai.automation_show_history", "ai.automation_show_history_"},
		{"ai.automation_advanced_open", "ai.automation_advanced_open_"},
	}
	_ = r.coreStore.MigrateLegacyTraceKeys(context.Background(), func(raw map[string]string) (map[string]string, []string) {
		writes := make(map[string]string)
		var deletes []string
		for _, item := range legacyMap {
			val, exists := raw[item.oldKey]
			if !exists {
				continue
			}
			deletes = append(deletes, item.oldKey)
			if strings.TrimSpace(val) == "" {
				continue
			}
			for _, desc := range r.strategyCatalog {
				pid := normPlatform(desc.ID)
				if pid == "" {
					continue
				}
				target := item.newPrefix + pid
				if _, already := raw[target]; !already {
					writes[target] = val
				}
			}
		}
		return writes, deletes
	}, time.Now().UnixMilli())
}

func (r *Repository) reader() *sql.DB {
	if r != nil && r.readDB != nil {
		return r.readDB
	}
	if r != nil {
		return r.db
	}
	return nil
}

func (r *Repository) Close() error {
	if r == nil || !r.ownsDB || r.db == nil {
		return nil
	}
	return r.db.Close()
}

func (r *Repository) DB() *sql.DB { return r.db }

func (r *Repository) PlatformRevision(platform string) int64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.revisions[normPlatform(platform)]
}

func (r *Repository) OverviewRevision() int64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.overviewRev
}

func (r *Repository) bumpRevisionLocked(platform string) int64 {
	p := normPlatform(platform)
	r.overviewRev++
	r.invalidateReadCacheLocked(p)
	if p != "" {
		r.revisions[p]++
		return r.revisions[p]
	}
	return r.overviewRev
}

func (r *Repository) ReadTrace(key string) string {
	if r == nil || r.coreStore == nil {
		return ""
	}
	return r.coreStore.ReadTrace(key)
}

func (r *Repository) GetRawDocument(ctx context.Context, key string) (string, bool, error) {
	if r == nil {
		return "", false, nil
	}
	if r.coreStore != nil {
		return r.coreStore.GetDocument(ctx, rawDocNamespace, key)
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var payload string
	err := r.db.QueryRowContext(ctx, `SELECT settings_json FROM ai_platform_settings WHERE platform = ?`, "_doc:"+key).Scan(&payload)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	return payload, err == nil, err
}

func (r *Repository) PutRawDocument(ctx context.Context, key, val string) error {
	if r == nil {
		return nil
	}
	if r.coreStore != nil {
		return r.coreStore.PutDocument(ctx, rawDocNamespace, key, val, time.Now().UnixMilli())
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := r.db.ExecContext(
		ctx,
		`INSERT INTO ai_platform_settings(platform, settings_json, updated_at) VALUES(?, ?, ?) ON CONFLICT(platform) DO UPDATE SET settings_json=excluded.settings_json, updated_at=excluded.updated_at`,
		"_doc:"+key, val, time.Now().UnixMilli(),
	)
	return err
}

func cloneRefreshStrategyMaps(rs spi.QuotaRefreshStrategySettings) spi.QuotaRefreshStrategySettings {
	if rs.PlatformAutoRefresh != nil {
		cp := make(map[string]bool, len(rs.PlatformAutoRefresh))
		for k, v := range rs.PlatformAutoRefresh {
			cp[k] = v
		}
		rs.PlatformAutoRefresh = cp
	}
	if rs.PlatformLiveProjection != nil {
		cp := make(map[string]bool, len(rs.PlatformLiveProjection))
		for k, v := range rs.PlatformLiveProjection {
			cp[k] = v
		}
		rs.PlatformLiveProjection = cp
	}
	return rs
}

func cloneGlobalAISettings(in spi.GlobalAISettings) spi.GlobalAISettings {
	out := in
	if in.CustomClientPaths != nil {
		out.CustomClientPaths = make(map[string]string, len(in.CustomClientPaths))
		for k, v := range in.CustomClientPaths {
			out.CustomClientPaths[k] = v
		}
	}
	out.RefreshStrategy = cloneRefreshStrategyMaps(in.RefreshStrategy)
	if in.QuotaRefreshCustomProfile != nil {
		prof := cloneRefreshStrategyMaps(*in.QuotaRefreshCustomProfile)
		out.QuotaRefreshCustomProfile = &prof
	}
	if in.PlatformStrategies != nil {
		out.PlatformStrategies = make(map[string]spi.PlatformQuotaStrategyEntry, len(in.PlatformStrategies))
		for id, entry := range in.PlatformStrategies {
			entry.Strategy = cloneRefreshStrategyMaps(entry.Strategy)
			if entry.CustomProfile != nil {
				custom := cloneRefreshStrategyMaps(*entry.CustomProfile)
				entry.CustomProfile = &custom
			}
			entry.PluginSettings = append(json.RawMessage(nil), entry.PluginSettings...)
			entry.CustomPluginSettings = append(json.RawMessage(nil), entry.CustomPluginSettings...)
			out.PlatformStrategies[id] = entry
		}
	}
	return out
}

func (r *Repository) GetGlobalSettings(ctx context.Context) spi.GlobalAISettings {
	if r == nil {
		return spi.DefaultGlobalAISettings()
	}
	r.cacheMu.RLock()
	if r.globalSettingsCached {
		val := cloneGlobalAISettings(r.globalSettingsVal)
		r.cacheMu.RUnlock()
		return val
	}
	r.cacheMu.RUnlock()

	r.mu.Lock()
	defer r.mu.Unlock()
	val, err := r.readGlobalSettingsLocked(ctx)
	if err != nil && r.logger != nil {
		r.logger.Warn("ai.store", "%s", i18n.T("ai.store.readStrategyWarn", i18n.Vars{"err": err}))
	}
	return val
}

func (r *Repository) readGlobalSettingsLocked(ctx context.Context) (spi.GlobalAISettings, error) {
	r.cacheMu.RLock()
	if r.globalSettingsCached {
		val := cloneGlobalAISettings(r.globalSettingsVal)
		r.cacheMu.RUnlock()
		return val, nil
	}
	r.cacheMu.RUnlock()

	def := spi.DefaultGlobalAISettings()
	raw, err := r.readSettingsRowLocked(ctx, spi.GlobalSettingsPlatformKey)
	if err != nil {
		return def, err
	}
	if len(raw) == 0 {
		def.PlatformStrategiesMigratedV1 = len(r.strategyCatalog) > 0
		def.PlatformDefaultModeMigratedV1 = len(r.strategyCatalog) > 0
		def.LocalFirstZeroAutoMigratedV1 = len(r.strategyCatalog) > 0
	} else {
		def.ScheduledPollingResetV1 = false
		def.PlatformDefaultModeMigratedV1 = false
		def.LocalFirstZeroAutoMigratedV1 = false
		if err := json.Unmarshal(raw, &def); err != nil {
			return spi.DefaultGlobalAISettings(), err
		}
		migrated := spi.EnforceScheduledPollingResetV1(&def)
		if changed, err := r.migratePlatformStrategiesLocked(ctx, &def); err != nil {
			return def, err
		} else if changed || migrated {
			return def, r.saveGlobalSettingsLocked(ctx, def)
		}
	}
	spi.NormalizeGlobalAISettings(&def)
	r.cacheGlobalSettingsLocked(def)
	return def, nil
}

func (r *Repository) readSettingsRowLocked(ctx context.Context, platform string) (json.RawMessage, error) {
	var raw string
	err := r.db.QueryRowContext(ctx, `SELECT settings_json FROM ai_platform_settings WHERE platform = ?`, platform).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return json.RawMessage(raw), err
}

func (r *Repository) migratePlatformStrategiesLocked(ctx context.Context, settings *spi.GlobalAISettings) (bool, error) {
	var readErr error
	changed := spi.MigratePlatformQuotaStrategies(settings, r.strategyCatalog, func(desc spi.PlatformDescriptor) bool {
		raw, err := r.readSettingsRowLocked(ctx, normPlatform(desc.ID))
		if err != nil {
			readErr = err
		}
		return spi.LegacyQuotaPollingOptedIn(desc, raw)
	})
	return changed, readErr
}

func (r *Repository) cacheGlobalSettingsLocked(settings spi.GlobalAISettings) {
	r.cacheMu.Lock()
	r.globalSettingsVal = cloneGlobalAISettings(settings)
	r.globalSettingsCached = true
	r.cacheMu.Unlock()
}

func (r *Repository) SaveGlobalSettings(ctx context.Context, settings spi.GlobalAISettings) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.saveGlobalSettingsLocked(ctx, settings)
}

// UpdateGlobalSettings serializes read-modify-write operations on the settings row.
func (r *Repository) UpdateGlobalSettings(ctx context.Context, update func(*spi.GlobalAISettings)) (spi.GlobalAISettings, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	settings, err := r.readGlobalSettingsLocked(ctx)
	if err != nil {
		return settings, err
	}
	update(&settings)
	err = r.saveGlobalSettingsLocked(ctx, settings)
	return settings, err
}

func (r *Repository) saveGlobalSettingsLocked(ctx context.Context, settings spi.GlobalAISettings) error {
	settings = cloneGlobalAISettings(settings)
	spi.EnforceScheduledPollingResetV1(&settings)
	if _, err := r.migratePlatformStrategiesLocked(ctx, &settings); err != nil {
		return err
	}
	spi.NormalizeGlobalAISettings(&settings)
	raw, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	if err = r.savePlatformSettingsLocked(ctx, spi.GlobalSettingsPlatformKey, raw); err != nil {
		return err
	}
	r.cacheGlobalSettingsLocked(settings)
	return nil
}

func (r *Repository) GetPlatformSettings(ctx context.Context, platform string) json.RawMessage {
	return r.getPlatformSettingsCached(ctx, platform)
}

func (r *Repository) SavePlatformSettings(ctx context.Context, platform string, raw json.RawMessage) error {
	r.mu.Lock()
	defer r.mu.Unlock()
		p := normPlatform(platform)
	err := r.savePlatformSettingsLocked(ctx, p, raw)
	if err == nil && p == spi.GlobalSettingsPlatformKey {
		r.cacheMu.Lock()
		r.globalSettingsCached = false
		r.cacheMu.Unlock()
	}
	return err
}

func (r *Repository) savePlatformSettingsLocked(ctx context.Context, p string, raw json.RawMessage) error {
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	_, err := r.db.ExecContext(
		ctx,
		`INSERT INTO ai_platform_settings(platform, settings_json, updated_at) VALUES(?, ?, ?) ON CONFLICT(platform) DO UPDATE SET settings_json=excluded.settings_json, updated_at=excluded.updated_at`,
		p, string(raw), time.Now().UnixMilli(),
	)
	if err == nil {
		if p == spi.GlobalSettingsPlatformKey {
			r.overviewRev++
			for k := range r.revisions {
				r.revisions[k]++
			}
			r.invalidateReadCacheLocked("")
		} else {
			r.bumpRevisionLocked(p)
		}
	}
	return err
}

func (r *Repository) ListAllPlatformSettings(ctx context.Context) map[string]json.RawMessage {
	r.mu.RLock()
	rdb := r.reader()
	r.mu.RUnlock()
	out := make(map[string]json.RawMessage)
	if rdb == nil {
		return out
	}
	rows, err := rdb.QueryContext(ctx, `SELECT platform, settings_json FROM ai_platform_settings`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var p, raw string
		if rows.Scan(&p, &raw) == nil {
			if p == spi.GlobalSettingsPlatformKey || strings.HasPrefix(p, "_doc:") {
				continue
			}
			out[p] = json.RawMessage(raw)
		}
	}
	return out
}

// ForPlatform 返回严格限定在单个平台分区内的 spi.PlatformStore 视图，防止插件越权读写他平台数据。
func (r *Repository) ForPlatform(platform string) spi.PlatformStore {
	return &scopedPlatformStore{
		repo:     r,
		platform: normPlatform(platform),
	}
}

type scopedPlatformStore struct {
	repo     *Repository
	platform string
}

func (s *scopedPlatformStore) ListAccounts(ctx context.Context) ([]spi.StoredAccount, error) {
	return s.repo.ListAccounts(ctx, s.platform)
}
func (s *scopedPlatformStore) GetAccount(ctx context.Context, id string) (spi.StoredAccount, bool, error) {
	return s.repo.GetAccount(ctx, s.platform, id)
}
func (s *scopedPlatformStore) UpsertAccount(ctx context.Context, cmd spi.UpsertAccountCmd) (spi.StoredAccount, bool, error) {
	cmd.Platform = s.platform
	return s.repo.UpsertAccount(ctx, cmd)
}
func (s *scopedPlatformStore) ApplyAccountMutation(ctx context.Context, id string, m spi.AccountMutation) (spi.StoredAccount, error) {
	return s.repo.ApplyAccountMutation(ctx, s.platform, id, m)
}
func (s *scopedPlatformStore) GetActiveAccountID(ctx context.Context) string {
	return s.repo.GetActiveAccountID(ctx, s.platform)
}
func (s *scopedPlatformStore) SetActiveAccountID(ctx context.Context, accountID string) error {
	return s.repo.SetActiveAccountID(ctx, s.platform, accountID)
}
func (s *scopedPlatformStore) GetPlatformSettings(ctx context.Context) json.RawMessage {
	return s.repo.GetPlatformSettings(ctx, s.platform)
}
func (s *scopedPlatformStore) SavePlatformSettings(ctx context.Context, raw json.RawMessage) error {
	return s.repo.SavePlatformSettings(ctx, s.platform, raw)
}
func (s *scopedPlatformStore) GetGlobalSettings(ctx context.Context) spi.GlobalAISettings {
	return s.repo.GetGlobalSettings(ctx)
}
func (s *scopedPlatformStore) ListCheckinLogs(ctx context.Context) ([]spi.CheckinLogRecord, error) {
	return s.repo.ListCheckinLogs(ctx, s.platform)
}
func (s *scopedPlatformStore) AppendCheckinLog(ctx context.Context, rec spi.CheckinLogRecord) error {
	rec.Platform = s.platform
	return s.repo.AppendCheckinLog(ctx, rec)
}
func (s *scopedPlatformStore) ClearCheckinLogs(ctx context.Context) error {
	return s.repo.ClearCheckinLogs(ctx, s.platform)
}
func (s *scopedPlatformStore) GetCheckinSchedule(ctx context.Context) (json.RawMessage, error) {
	return s.repo.GetCheckinSchedule(ctx, s.platform)
}
func (s *scopedPlatformStore) SaveCheckinSchedule(ctx context.Context, raw json.RawMessage) error {
	return s.repo.SaveCheckinSchedule(ctx, s.platform, raw)
}
func (s *scopedPlatformStore) ListInstances(ctx context.Context) ([]spi.ManagedInstance, error) {
	return s.repo.ListInstances(ctx, s.platform)
}
func (s *scopedPlatformStore) GetRawDocument(ctx context.Context, key string) (string, bool, error) {
	return s.repo.GetRawDocument(ctx, s.platform+":"+key)
}
func (s *scopedPlatformStore) PutRawDocument(ctx context.Context, key, val string) error {
	return s.repo.PutRawDocument(ctx, s.platform+":"+key, val)
}

func normPlatform(p string) string {
	return strings.ToLower(strings.TrimSpace(p))
}

func NormalizeTags(raw []string) []string {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		t := strings.TrimSpace(item)
		if t == "" {
			continue
		}
		k := strings.ToLower(t)
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, t)
	}
	return out
}
