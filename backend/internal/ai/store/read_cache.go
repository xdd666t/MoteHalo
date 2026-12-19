package store

import (
	"context"
	"encoding/json"
	"strings"

	"motehalo/backend/internal/ai/spi"
)

type repoReadCache struct {
	accountsByPlat     map[string][]spi.StoredAccount
	groupsByPlat       map[string][]spi.AccountGroup
	settingsByPlat     map[string]json.RawMessage
	activeIDsValid     bool
	activeIDs          map[string]string
	recycledCountValid bool
	recycledCount      int
}

func (c *repoReadCache) init() {
	c.accountsByPlat = make(map[string][]spi.StoredAccount, 16)
	c.groupsByPlat = make(map[string][]spi.AccountGroup, 16)
	c.settingsByPlat = make(map[string]json.RawMessage, 16)
}

// invalidateReadCacheLocked 必须在已持有 r.mu.Lock() 时调用，严格维持 r.mu -> r.cacheMu 锁序避免死锁。
func (r *Repository) invalidateReadCacheLocked(platform string) {
	r.cacheMu.Lock()
	if platform == "" {
		clear(r.readCache.accountsByPlat)
		clear(r.readCache.groupsByPlat)
		clear(r.readCache.settingsByPlat)
		r.readCache.activeIDsValid = false
		r.readCache.activeIDs = nil
		r.readCache.recycledCountValid = false
		r.globalSettingsCached = false
	} else {
		delete(r.readCache.accountsByPlat, platform)
		delete(r.readCache.groupsByPlat, platform)
		delete(r.readCache.settingsByPlat, platform)
		r.readCache.activeIDsValid = false
		r.readCache.recycledCountValid = false
		if platform == spi.GlobalSettingsPlatformKey {
			r.globalSettingsCached = false
		}
	}
	r.cacheMu.Unlock()
}

func cloneStoredAccounts(src []spi.StoredAccount) []spi.StoredAccount {
	if len(src) == 0 {
		return make([]spi.StoredAccount, 0)
	}
	out := make([]spi.StoredAccount, len(src))
	copy(out, src)
	return out
}

func cloneAccountGroups(src []spi.AccountGroup) []spi.AccountGroup {
	if len(src) == 0 {
		return make([]spi.AccountGroup, 0)
	}
	out := make([]spi.AccountGroup, len(src))
	copy(out, src)
	return out
}

func cloneStringMap(src map[string]string) map[string]string {
	out := make(map[string]string, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func (r *Repository) listAccountsCached(ctx context.Context, platform string) ([]spi.StoredAccount, error) {
	p := normPlatform(platform)
	r.cacheMu.RLock()
	if hit, ok := r.readCache.accountsByPlat[p]; ok {
		cp := cloneStoredAccounts(hit)
		r.cacheMu.RUnlock()
		return cp, nil
	}
	r.cacheMu.RUnlock()

	r.mu.RLock()
	revBefore := r.revisions[p]
	ovBefore := r.overviewRev
	rdb := r.reader()
	r.mu.RUnlock()

	rows, err := rdb.QueryContext(ctx, `SELECT `+accountSelectCols+` FROM ai_accounts WHERE platform = ? ORDER BY priority ASC, created_at ASC`, p)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]spi.StoredAccount, 0)
	for rows.Next() {
		acc, sErr := scanStoredAccount(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, acc)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}

	r.mu.RLock()
	if r.revisions[p] == revBefore && r.overviewRev == ovBefore {
		r.cacheMu.Lock()
		r.readCache.accountsByPlat[p] = cloneStoredAccounts(out)
		r.cacheMu.Unlock()
	}
	r.mu.RUnlock()
	return out, nil
}

func (r *Repository) getAccountCached(ctx context.Context, platform, id string) (spi.StoredAccount, bool, error) {
	accs, err := r.listAccountsCached(ctx, platform)
	if err != nil {
		return spi.StoredAccount{}, false, err
	}
	target := strings.TrimSpace(id)
	for _, a := range accs {
		if a.ID == target {
			return a, true, nil
		}
	}
	return spi.StoredAccount{}, false, nil
}

func (r *Repository) listActiveAccountIDsCached(ctx context.Context) map[string]string {
	r.cacheMu.RLock()
	if r.readCache.activeIDsValid {
		cp := cloneStringMap(r.readCache.activeIDs)
		r.cacheMu.RUnlock()
		return cp
	}
	r.cacheMu.RUnlock()

	r.mu.RLock()
	ovBefore := r.overviewRev
	rdb := r.reader()
	r.mu.RUnlock()

	out := make(map[string]string)
	rows, err := rdb.QueryContext(ctx, `SELECT platform, account_id FROM ai_active_accounts`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var p, id string
		if rows.Scan(&p, &id) == nil {
			out[p] = id
		}
	}

	r.mu.RLock()
	if r.overviewRev == ovBefore {
		r.cacheMu.Lock()
		r.readCache.activeIDs = cloneStringMap(out)
		r.readCache.activeIDsValid = true
		r.cacheMu.Unlock()
	}
	r.mu.RUnlock()
	return out
}

func (r *Repository) getActiveAccountIDCached(ctx context.Context, platform string) string {
	p := normPlatform(platform)
	r.cacheMu.RLock()
	if r.readCache.activeIDsValid {
		id := r.readCache.activeIDs[p]
		r.cacheMu.RUnlock()
		return id
	}
	r.cacheMu.RUnlock()
	return r.listActiveAccountIDsCached(ctx)[p]
}

func (r *Repository) listGroupsCached(ctx context.Context, platform string) ([]spi.AccountGroup, error) {
	p := normPlatform(platform)
	if p == "" || p == "all" {
		r.mu.RLock()
		rdb := r.reader()
		r.mu.RUnlock()
		rows, err := rdb.QueryContext(ctx, `SELECT id, platform, name, sort_order, created_at FROM ai_groups ORDER BY platform ASC, sort_order ASC, created_at ASC`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := make([]spi.AccountGroup, 0)
		for rows.Next() {
			var g spi.AccountGroup
			if sErr := rows.Scan(&g.ID, &g.Platform, &g.Name, &g.Order, &g.CreatedAt); sErr != nil {
				return nil, sErr
			}
			out = append(out, g)
		}
		return out, rows.Err()
	}

	r.cacheMu.RLock()
	if hit, ok := r.readCache.groupsByPlat[p]; ok {
		cp := cloneAccountGroups(hit)
		r.cacheMu.RUnlock()
		return cp, nil
	}
	r.cacheMu.RUnlock()

	r.mu.RLock()
	revBefore := r.revisions[p]
	ovBefore := r.overviewRev
	rdb := r.reader()
	r.mu.RUnlock()

	rows, err := rdb.QueryContext(ctx, `SELECT id, platform, name, sort_order, created_at FROM ai_groups WHERE platform = ? ORDER BY sort_order ASC, created_at ASC`, p)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]spi.AccountGroup, 0)
	for rows.Next() {
		var g spi.AccountGroup
		if sErr := rows.Scan(&g.ID, &g.Platform, &g.Name, &g.Order, &g.CreatedAt); sErr != nil {
			return nil, sErr
		}
		out = append(out, g)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}

	r.mu.RLock()
	if r.revisions[p] == revBefore && r.overviewRev == ovBefore {
		r.cacheMu.Lock()
		r.readCache.groupsByPlat[p] = cloneAccountGroups(out)
		r.cacheMu.Unlock()
	}
	r.mu.RUnlock()
	return out, nil
}

func (r *Repository) countRecycledCached(ctx context.Context) int {
	r.cacheMu.RLock()
	if r.readCache.recycledCountValid {
		n := r.readCache.recycledCount
		r.cacheMu.RUnlock()
		return n
	}
	r.cacheMu.RUnlock()

	r.mu.RLock()
	ovBefore := r.overviewRev
	rdb := r.reader()
	r.mu.RUnlock()

	var n int
	if err := rdb.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_recycle_bin`).Scan(&n); err != nil {
		return 0
	}

	r.mu.RLock()
	if r.overviewRev == ovBefore {
		r.cacheMu.Lock()
		r.readCache.recycledCount = n
		r.readCache.recycledCountValid = true
		r.cacheMu.Unlock()
	}
	r.mu.RUnlock()
	return n
}

func (r *Repository) getPlatformSettingsCached(ctx context.Context, platform string) json.RawMessage {
	p := normPlatform(platform)
	r.cacheMu.RLock()
	if hit, ok := r.readCache.settingsByPlat[p]; ok {
		if len(hit) == 0 {
			r.cacheMu.RUnlock()
			return nil
		}
		cp := append(json.RawMessage(nil), hit...)
		r.cacheMu.RUnlock()
		return cp
	}
	r.cacheMu.RUnlock()

	r.mu.RLock()
	revBefore := r.revisions[p]
	ovBefore := r.overviewRev
	rdb := r.reader()
	r.mu.RUnlock()
	if rdb == nil {
		return nil
	}
	var raw string
	err := rdb.QueryRowContext(ctx, `SELECT settings_json FROM ai_platform_settings WHERE platform = ?`, p).Scan(&raw)
	var val json.RawMessage
	if err == nil && strings.TrimSpace(raw) != "" {
		val = json.RawMessage(raw)
	}

	r.mu.RLock()
	if r.revisions[p] == revBefore && r.overviewRev == ovBefore {
		r.cacheMu.Lock()
		if len(val) > 0 {
			r.readCache.settingsByPlat[p] = append(json.RawMessage(nil), val...)
		} else {
			r.readCache.settingsByPlat[p] = nil
		}
		r.cacheMu.Unlock()
	}
	r.mu.RUnlock()
	return val
}
