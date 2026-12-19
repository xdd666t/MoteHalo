package usageprefs

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/spi"
)

// Store 封装账号用量偏好、恢复引导状态与手动会话归并的持久化与读缓存。
type Store struct {
	mu              *sync.RWMutex
	db              *sql.DB
	readDB          *sql.DB
	cacheMu         sync.RWMutex
	manualAttrCache map[string]map[string]string
}

func New(db, readDB *sql.DB, writeMu *sync.RWMutex) *Store {
	if readDB == nil {
		readDB = db
	}
	if writeMu == nil {
		writeMu = &sync.RWMutex{}
	}
	return &Store{
		mu:              writeMu,
		db:              db,
		readDB:          readDB,
		manualAttrCache: make(map[string]map[string]string),
	}
}

func (r *Store) reader() *sql.DB {
	if r != nil && r.readDB != nil {
		return r.readDB
	}
	if r != nil {
		return r.db
	}
	return nil
}

func normPlatform(p string) string {
	return strings.ToLower(strings.TrimSpace(p))
}

func DefaultAccountUsagePref(platform, accountKey string) spi.AccountUsagePref {
	return spi.AccountUsagePref{
		Platform:      normPlatform(platform),
		AccountKey:    normAccountKey(accountKey),
		Preset:        "weeklyQuota",
		ActiveTab:     "overview",
		HeatmapMetric: "tokens",
		EventModel:    "all",
		EventStatus:   "all",
	}
}

func normAccountKey(raw string) string {
	k := strings.ToLower(strings.TrimSpace(raw))
	if k == "" {
		return "all"
	}
	return k
}

func normalizeAccountUsagePref(in spi.AccountUsagePref) spi.AccountUsagePref {
	out := DefaultAccountUsagePref(in.Platform, in.AccountKey)
	switch strings.TrimSpace(in.Preset) {
	case "weeklyQuota", "today", "24h", "yesterday", "week", "30d", "all":
		out.Preset = strings.TrimSpace(in.Preset)
	}
	if tab := strings.ToLower(strings.TrimSpace(in.ActiveTab)); tab != "" {
		if tab == "pricing" {
			tab = "quota"
		}
		out.ActiveTab = tab
	}
	switch strings.ToLower(strings.TrimSpace(in.HeatmapMetric)) {
	case "tokens", "requests", "cost":
		out.HeatmapMetric = strings.ToLower(strings.TrimSpace(in.HeatmapMetric))
	}
	out.ModelFilter = strings.TrimSpace(in.ModelFilter)
	out.EventModel = spi.NonEmptyOr(strings.TrimSpace(in.EventModel), "all")
	out.EventModelGroup = strings.TrimSpace(in.EventModelGroup)
	out.EventStatus = spi.NonEmptyOr(strings.TrimSpace(in.EventStatus), "all")
	out.UpdatedAt = in.UpdatedAt
	return out
}

// GetAccountUsagePref 读取单个账号的独立用量展示偏好，不存在时返回标准默认值。
func (r *Store) GetAccountUsagePref(ctx context.Context, platform, accountKey string) (spi.AccountUsagePref, bool) {
	p := normPlatform(platform)
	k := normAccountKey(accountKey)
	def := DefaultAccountUsagePref(p, k)
	if r == nil || p == "" {
		return def, false
	}
	r.mu.RLock()
	rdb := r.reader()
	r.mu.RUnlock()
	if rdb == nil {
		return def, false
	}
	var raw string
	err := rdb.QueryRowContext(
		ctx,
		`SELECT pref_json FROM ai_account_usage_prefs WHERE platform = ? AND account_key = ?`,
		p, k,
	).Scan(&raw)
	if err != nil {
		return def, false
	}
	var parsed spi.AccountUsagePref
	if json.Unmarshal([]byte(raw), &parsed) != nil {
		return def, false
	}
	parsed.Platform = p
	parsed.AccountKey = k
	return normalizeAccountUsagePref(parsed), true
}

// ListAccountUsagePrefs 返回单平台所有已保存的账号独立用量配置（key 为小写 accountKey）。
func (r *Store) ListAccountUsagePrefs(ctx context.Context, platform string) map[string]spi.AccountUsagePref {
	out := make(map[string]spi.AccountUsagePref)
	if r == nil {
		return out
	}
	p := normPlatform(platform)
	r.mu.RLock()
	rdb := r.reader()
	r.mu.RUnlock()
	if rdb == nil {
		return out
	}
	rows, err := rdb.QueryContext(
		ctx,
		`SELECT account_key, pref_json FROM ai_account_usage_prefs WHERE platform = ?`,
		p,
	)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, raw string
		if rows.Scan(&k, &raw) != nil {
			continue
		}
		var parsed spi.AccountUsagePref
		if json.Unmarshal([]byte(raw), &parsed) != nil {
			continue
		}
		parsed.Platform = p
		parsed.AccountKey = normAccountKey(k)
		out[parsed.AccountKey] = normalizeAccountUsagePref(parsed)
	}
	return out
}

// ListAllAccountUsagePrefs 导出全平台所有账号独立用量偏好（供加密备份与云同步使用）。
func (r *Store) ListAllAccountUsagePrefs(ctx context.Context) []spi.AccountUsagePref {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT platform, account_key, pref_json FROM ai_account_usage_prefs ORDER BY platform ASC, account_key ASC`,
	)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []spi.AccountUsagePref
	for rows.Next() {
		var p, k, raw string
		if rows.Scan(&p, &k, &raw) != nil {
			continue
		}
		var parsed spi.AccountUsagePref
		if json.Unmarshal([]byte(raw), &parsed) != nil {
			continue
		}
		parsed.Platform = normPlatform(p)
		parsed.AccountKey = normAccountKey(k)
		out = append(out, normalizeAccountUsagePref(parsed))
	}
	return out
}

// PatchAccountUsagePref 原子增量更新单个账号的独立用量偏好并返回归一化结果。
func (r *Store) PatchAccountUsagePref(ctx context.Context, patch spi.AccountUsagePrefPatch) (spi.AccountUsagePref, error) {
	cur, _ := r.GetAccountUsagePref(ctx, patch.Platform, patch.AccountKey)
	if patch.Preset != nil {
		cur.Preset = *patch.Preset
	}
	if patch.ActiveTab != nil {
		cur.ActiveTab = *patch.ActiveTab
	}
	if patch.HeatmapMetric != nil {
		cur.HeatmapMetric = *patch.HeatmapMetric
	}
	if patch.ModelFilter != nil {
		cur.ModelFilter = *patch.ModelFilter
	}
	if patch.EventModel != nil {
		cur.EventModel = *patch.EventModel
	}
	if patch.EventModelGroup != nil {
		cur.EventModelGroup = *patch.EventModelGroup
	}
	if patch.EventStatus != nil {
		cur.EventStatus = *patch.EventStatus
	}
	cur.UpdatedAt = time.Now().UnixMilli()
	return r.SaveAccountUsagePref(ctx, cur)
}

// SaveAccountUsagePref 持久化写入单个账号独立用量偏好。
func (r *Store) SaveAccountUsagePref(ctx context.Context, in spi.AccountUsagePref) (spi.AccountUsagePref, error) {
	norm := normalizeAccountUsagePref(in)
	if norm.UpdatedAt <= 0 {
		norm.UpdatedAt = time.Now().UnixMilli()
	}
	if r == nil || norm.Platform == "" {
		return norm, nil
	}
	raw, err := json.Marshal(norm)
	if err != nil {
		return norm, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err = r.db.ExecContext(
		ctx,
		`INSERT INTO ai_account_usage_prefs(platform, account_key, pref_json, updated_at)
		 VALUES(?, ?, ?, ?)
		 ON CONFLICT(platform, account_key) DO UPDATE SET pref_json=excluded.pref_json, updated_at=excluded.updated_at`,
		norm.Platform, norm.AccountKey, string(raw), norm.UpdatedAt,
	)
	return norm, err
}

// MergeAccountUsagePrefs 在备份恢复/云同步时按模式合并或覆盖全部账号独立用量偏好。
func (r *Store) MergeAccountUsagePrefs(ctx context.Context, incoming []spi.AccountUsagePref, mode string) error {
	if r == nil {
		return nil
	}
	if mode == "replace" {
		r.mu.Lock()
		_, _ = r.db.ExecContext(ctx, `DELETE FROM ai_account_usage_prefs`)
		r.mu.Unlock()
	}
	for _, item := range incoming {
		norm := normalizeAccountUsagePref(item)
		if norm.Platform == "" {
			continue
		}
		if mode != "replace" {
			if existing, ok := r.GetAccountUsagePref(ctx, norm.Platform, norm.AccountKey); ok && existing.UpdatedAt > norm.UpdatedAt {
				continue
			}
		}
		if _, err := r.SaveAccountUsagePref(ctx, norm); err != nil {
			return err
		}
	}
	return nil
}

// --- 冷启动恢复引导状态 ---

func (r *Store) GetUsageRecoveryState(ctx context.Context, platform string) (spi.UsageRecoveryState, bool) {
	p := normPlatform(platform)
	if p == "" {
		p = "_global"
	}
	if r == nil {
		return spi.UsageRecoveryState{Platform: p}, false
	}
	r.mu.RLock()
	rdb := r.reader()
	r.mu.RUnlock()
	if rdb == nil {
		return spi.UsageRecoveryState{Platform: p}, false
	}
	var raw string
	err := rdb.QueryRowContext(ctx, `SELECT state_json FROM ai_usage_recovery_state WHERE platform = ?`, p).Scan(&raw)
	if err == sql.ErrNoRows || err != nil {
		return spi.UsageRecoveryState{Platform: p}, false
	}
	var st spi.UsageRecoveryState
	if json.Unmarshal([]byte(raw), &st) != nil {
		return spi.UsageRecoveryState{Platform: p}, false
	}
	st.Platform = p
	return st, true
}

func (r *Store) SaveUsageRecoveryState(ctx context.Context, st spi.UsageRecoveryState) error {
	if r == nil {
		return nil
	}
	p := normPlatform(st.Platform)
	if p == "" {
		p = "_global"
	}
	st.Platform = p
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err = r.db.ExecContext(
		ctx,
		`INSERT INTO ai_usage_recovery_state(platform, state_json, updated_at)
		 VALUES(?, ?, ?)
		 ON CONFLICT(platform) DO UPDATE SET state_json=excluded.state_json, updated_at=excluded.updated_at`,
		p, string(raw), time.Now().UnixMilli(),
	)
	return err
}

// --- 未归属历史会话手动归并表（内置按平台读缓存，彻底消除逐条事件 N+1 SQLite 查询）---

func (r *Store) ensureManualAttributionsCached(ctx context.Context, plat string) map[string]string {
	r.cacheMu.RLock()
	if cached, ok := r.manualAttrCache[plat]; ok {
		r.cacheMu.RUnlock()
		return cached
	}
	r.cacheMu.RUnlock()

	loaded := make(map[string]string)
	r.mu.RLock()
	rdb := r.reader()
	r.mu.RUnlock()
	if rdb != nil {
		rows, err := rdb.QueryContext(
			ctx,
			`SELECT conversation_id, account_key FROM ai_usage_manual_attributions WHERE platform = ?`,
			plat,
		)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var cid, accKey string
				if rows.Scan(&cid, &accKey) == nil && cid != "" && accKey != "" {
					loaded[cid] = strings.ToLower(strings.TrimSpace(accKey))
				}
			}
		}
	}
	r.cacheMu.Lock()
	if existing, ok := r.manualAttrCache[plat]; ok {
		r.cacheMu.Unlock()
		return existing
	}
	r.manualAttrCache[plat] = loaded
	r.cacheMu.Unlock()
	return loaded
}

func (r *Store) LookupManualAttribution(ctx context.Context, platform, conversationID string) string {
	p := normPlatform(platform)
	cid := strings.TrimSpace(conversationID)
	if r == nil || p == "" || cid == "" {
		return ""
	}
	cached := r.ensureManualAttributionsCached(ctx, p)
	r.cacheMu.RLock()
	val := cached[cid]
	r.cacheMu.RUnlock()
	return val
}

func (r *Store) ListManualAttributions(ctx context.Context, platform string) map[string]string {
	out := make(map[string]string)
	if r == nil {
		return out
	}
	p := normPlatform(platform)
	if p == "" {
		return out
	}
	cached := r.ensureManualAttributionsCached(ctx, p)
	r.cacheMu.RLock()
	out = make(map[string]string, len(cached))
	for k, v := range cached {
		out[k] = v
	}
	r.cacheMu.RUnlock()
	return out
}

func (r *Store) UpsertManualAttributions(ctx context.Context, platform string, conversationIDs []string, accountKey string) (int, error) {
	p := normPlatform(platform)
	k := strings.ToLower(strings.TrimSpace(accountKey))
	if r == nil || p == "" || k == "" || len(conversationIDs) == 0 {
		return 0, nil
	}
	now := time.Now().UnixMilli()
	r.mu.Lock()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		r.mu.Unlock()
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(
		ctx,
		`INSERT INTO ai_usage_manual_attributions(platform, conversation_id, account_key, updated_at)
		 VALUES(?, ?, ?, ?)
		 ON CONFLICT(platform, conversation_id) DO UPDATE SET account_key=excluded.account_key, updated_at=excluded.updated_at`,
	)
	if err != nil {
		r.mu.Unlock()
		return 0, err
	}
	defer stmt.Close()
	count := 0
	seen := make(map[string]struct{}, len(conversationIDs))
	for _, rawCID := range conversationIDs {
		cid := strings.TrimSpace(rawCID)
		if cid == "" {
			continue
		}
		if _, dup := seen[cid]; dup {
			continue
		}
		seen[cid] = struct{}{}
		if _, execErr := stmt.ExecContext(ctx, p, cid, k, now); execErr != nil {
			r.mu.Unlock()
			return 0, execErr
		}
		count++
	}
	if err = tx.Commit(); err != nil {
		r.mu.Unlock()
		return 0, err
	}
	r.mu.Unlock()

	r.cacheMu.Lock()
	if cur, ok := r.manualAttrCache[p]; ok {
		for cid := range seen {
			cur[cid] = k
		}
	}
	r.cacheMu.Unlock()
	return count, nil
}
