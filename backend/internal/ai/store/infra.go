package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const (
	maxSwitchHistoryRows = 60
)

// 进程创建标识仅存本机 SQLite，不进入 RPC 或便携备份。
type instanceRecord struct {
	Prepared bool `json:"_profilePrepared,omitempty"`
	spi.ManagedInstance
	Identity string `json:"_launchIdentity,omitempty"`
}

func decodeInstance(raw string) (spi.ManagedInstance, error) {
	var rec instanceRecord
	err := json.Unmarshal([]byte(raw), &rec)
	rec.ManagedInstance.LaunchIdentity = rec.Identity
	rec.ManagedInstance.ProfilePrepared = rec.Prepared
	return rec.ManagedInstance, err
}

func (r *Repository) ListInstances(ctx context.Context, platform string) ([]spi.ManagedInstance, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p := normPlatform(platform)
	var (
		rows *sql.Rows
		err  error
	)
	if p == "" || p == "all" {
		rows, err = r.db.QueryContext(ctx, `SELECT config_json FROM ai_instances ORDER BY platform ASC, created_at ASC`)
	} else {
		rows, err = r.db.QueryContext(ctx, `SELECT config_json FROM ai_instances WHERE platform = ? ORDER BY created_at ASC`, p)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]spi.ManagedInstance, 0)
	for rows.Next() {
		var raw string
		if rows.Scan(&raw) == nil {
			if inst, err := decodeInstance(raw); err == nil {
				out = append(out, inst)
			}
		}
	}
	return out, rows.Err()
}

func (r *Repository) GetInstance(ctx context.Context, id string) (spi.ManagedInstance, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var raw string
	err := r.db.QueryRowContext(ctx, `SELECT config_json FROM ai_instances WHERE id = ?`, strings.TrimSpace(id)).Scan(&raw)
	if err == sql.ErrNoRows {
		return spi.ManagedInstance{}, false, nil
	}
	if err != nil {
		return spi.ManagedInstance{}, false, err
	}
	inst, err := decodeInstance(raw)
	if err != nil {
		return spi.ManagedInstance{}, false, err
	}
	return inst, true, nil
}

func (r *Repository) SaveInstance(ctx context.Context, inst spi.ManagedInstance) error {
	inst.Platform = normPlatform(inst.Platform)
	raw, err := json.Marshal(instanceRecord{ManagedInstance: inst, Identity: inst.LaunchIdentity, Prepared: inst.ProfilePrepared})
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	if inst.CreatedAt == 0 {
		inst.CreatedAt = now
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO ai_instances(id, platform, name, bind_account_id, profile_dir, config_json, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name=excluded.name,
			bind_account_id=excluded.bind_account_id,
			profile_dir=excluded.profile_dir,
			config_json=excluded.config_json,
			updated_at=excluded.updated_at
	`, inst.ID, inst.Platform, inst.Name, inst.BindAccountID, inst.ProfileDir, string(raw), inst.CreatedAt, now)
	if err == nil {
		r.bumpRevisionLocked(inst.Platform)
	}
	return err
}

func (r *Repository) DeleteInstance(ctx context.Context, id string) (spi.ManagedInstance, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var raw string
	err := r.db.QueryRowContext(ctx, `SELECT config_json FROM ai_instances WHERE id = ?`, strings.TrimSpace(id)).Scan(&raw)
	if err == sql.ErrNoRows {
		return spi.ManagedInstance{}, fmt.Errorf("%s", i18n.T("ai.store.instanceNotFound", i18n.Vars{"id": id}))
	}
	if err != nil {
		return spi.ManagedInstance{}, err
	}
	var inst spi.ManagedInstance
	_ = json.Unmarshal([]byte(raw), &inst)
	if _, err = r.db.ExecContext(ctx, `DELETE FROM ai_instances WHERE id = ?`, strings.TrimSpace(id)); err != nil {
		return spi.ManagedInstance{}, err
	}
	r.bumpRevisionLocked(inst.Platform)
	return inst, nil
}

// --- Proxies & Bindings ---

func (r *Repository) ListProxyProfiles(ctx context.Context) ([]spi.StoredProxyProfile, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	rows, err := r.db.QueryContext(ctx, `SELECT profile_json FROM ai_proxies ORDER BY updated_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]spi.StoredProxyProfile, 0)
	for rows.Next() {
		var raw string
		if rows.Scan(&raw) == nil {
			var p spi.StoredProxyProfile
			if json.Unmarshal([]byte(raw), &p) == nil {
				out = append(out, p)
			}
		}
	}
	return out, rows.Err()
}

func (r *Repository) GetProxyProfile(ctx context.Context, id string) (spi.StoredProxyProfile, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var raw string
	err := r.db.QueryRowContext(ctx, `SELECT profile_json FROM ai_proxies WHERE id = ?`, strings.TrimSpace(id)).Scan(&raw)
	if err == sql.ErrNoRows {
		return spi.StoredProxyProfile{}, false, nil
	}
	if err != nil {
		return spi.StoredProxyProfile{}, false, err
	}
	var p spi.StoredProxyProfile
	return p, json.Unmarshal([]byte(raw), &p) == nil, nil
}

func (r *Repository) SaveProxyProfile(ctx context.Context, p spi.StoredProxyProfile) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO ai_proxies(id, name, profile_json, updated_at) VALUES(?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, profile_json=excluded.profile_json, updated_at=excluded.updated_at
	`, p.ID, p.Name, string(raw), p.UpdatedAt)
	if err == nil {
		r.bumpRevisionLocked("")
	}
	return err
}

func applyProxyBindingCascade(ctx context.Context, tx *sql.Tx, pid string) error {
	rows, err := tx.QueryContext(ctx, `SELECT scope_key, config_json FROM ai_proxy_bindings`)
	if err != nil {
		return err
	}
	type bindingUpdate struct {
		key string
		raw string
	}
	var dropKeys []string
	var updates []bindingUpdate
	for rows.Next() {
		var k, raw string
		if sErr := rows.Scan(&k, &raw); sErr != nil {
			rows.Close()
			return sErr
		}
		var cfg spi.ProxyBindingConfig
		if uErr := json.Unmarshal([]byte(raw), &cfg); uErr != nil {
			rows.Close()
			return uErr
		}
		if cfg.Mode != spi.ProxyModeProfile || cfg.ProfileID != pid {
			continue
		}
		if cfg.FailClosed {
			cfg.Mode = spi.ProxyModeProfile
			cfg.ProfileID = ""
			cfg.FailClosed = true
			encoded, mErr := json.Marshal(&cfg)
			if mErr != nil {
				rows.Close()
				return mErr
			}
			updates = append(updates, bindingUpdate{key: k, raw: string(encoded)})
			continue
		}
		dropKeys = append(dropKeys, k)
	}
	rErr := rows.Err()
	rows.Close()
	if rErr != nil {
		return rErr
	}
	for _, k := range dropKeys {
		if _, err := tx.ExecContext(ctx, `DELETE FROM ai_proxy_bindings WHERE scope_key = ?`, k); err != nil {
			return err
		}
	}
	now := time.Now().UnixMilli()
	for _, u := range updates {
		if _, err := tx.ExecContext(ctx, `UPDATE ai_proxy_bindings SET config_json = ?, updated_at = ? WHERE scope_key = ?`, u.raw, now, u.key); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) DeleteProxyProfile(ctx context.Context, id string) error {
	pid := strings.TrimSpace(id)
	r.mu.Lock()
	defer r.mu.Unlock()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM ai_proxies WHERE id = ?`, pid)
	if err != nil {
		return err
	}
	aff, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if aff == 0 {
		return fmt.Errorf("%s", i18n.T("ai.store.proxyNotFound", i18n.Vars{"id": pid}))
	}
	if err := applyProxyBindingCascade(ctx, tx, pid); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.bumpRevisionLocked("")
	return nil
}

func (r *Repository) GetProxyBinding(ctx context.Context, scopeKey string) (spi.ProxyBindingConfig, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var raw string
	if err := r.db.QueryRowContext(ctx, `SELECT config_json FROM ai_proxy_bindings WHERE scope_key = ?`, scopeKey).Scan(&raw); err != nil {
		return spi.ProxyBindingConfig{}, false
	}
	var cfg spi.ProxyBindingConfig
	if json.Unmarshal([]byte(raw), &cfg) != nil {
		return spi.ProxyBindingConfig{}, false
	}
	return cfg, true
}

func (r *Repository) SetProxyBinding(ctx context.Context, scopeKey string, cfg *spi.ProxyBindingConfig) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var err error
	if cfg == nil {
		_, err = r.db.ExecContext(ctx, `DELETE FROM ai_proxy_bindings WHERE scope_key = ?`, scopeKey)
	} else {
		raw, mErr := json.Marshal(cfg)
		if mErr != nil {
			return mErr
		}
		_, err = r.db.ExecContext(ctx, `
			INSERT INTO ai_proxy_bindings(scope_key, config_json, updated_at) VALUES(?, ?, ?)
			ON CONFLICT(scope_key) DO UPDATE SET config_json=excluded.config_json, updated_at=excluded.updated_at
		`, scopeKey, string(raw), time.Now().UnixMilli())
	}
	if err == nil {
		r.bumpRevisionLocked("")
	}
	return err
}

func (r *Repository) ListAllProxyBindings(ctx context.Context) map[string]spi.ProxyBindingConfig {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]spi.ProxyBindingConfig)
	rows, err := r.db.QueryContext(ctx, `SELECT scope_key, config_json FROM ai_proxy_bindings ORDER BY scope_key ASC`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, raw string
		if rows.Scan(&k, &raw) == nil {
			var cfg spi.ProxyBindingConfig
			if json.Unmarshal([]byte(raw), &cfg) == nil {
				out[k] = cfg
			}
		}
	}
	return out
}

func (r *Repository) ListProxyBindingsByPrefix(ctx context.Context, prefix string) map[string]spi.ProxyBindingConfig {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]spi.ProxyBindingConfig)
	rows, err := r.db.QueryContext(ctx, `SELECT scope_key, config_json FROM ai_proxy_bindings WHERE scope_key LIKE ?`, prefix+"%")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, raw string
		if rows.Scan(&k, &raw) == nil {
			var cfg spi.ProxyBindingConfig
			if json.Unmarshal([]byte(raw), &cfg) == nil {
				out[strings.TrimPrefix(k, prefix)] = cfg
			}
		}
	}
	return out
}

// --- Fingerprints & Bindings ---

func (r *Repository) ListFingerprintProfiles(ctx context.Context) ([]spi.DeviceFingerprintProfile, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	rows, err := r.db.QueryContext(ctx, `SELECT profile_json FROM ai_fingerprints ORDER BY updated_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]spi.DeviceFingerprintProfile, 0)
	for rows.Next() {
		var raw string
		if rows.Scan(&raw) == nil {
			var fp spi.DeviceFingerprintProfile
			if json.Unmarshal([]byte(raw), &fp) == nil {
				out = append(out, fp)
			}
		}
	}
	return out, rows.Err()
}

func (r *Repository) SaveFingerprintProfile(ctx context.Context, fp spi.DeviceFingerprintProfile) error {
	raw, err := json.Marshal(fp)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO ai_fingerprints(id, name, profile_json, updated_at) VALUES(?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, profile_json=excluded.profile_json, updated_at=excluded.updated_at
	`, fp.ID, fp.Name, string(raw), fp.UpdatedAt)
	if err == nil {
		r.bumpRevisionLocked("")
	}
	return err
}

func (r *Repository) DeleteFingerprintProfile(ctx context.Context, id string) error {
	fid := strings.TrimSpace(id)
	r.mu.Lock()
	defer r.mu.Unlock()
	res, err := r.db.ExecContext(ctx, `DELETE FROM ai_fingerprints WHERE id = ?`, fid)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return fmt.Errorf("%s", i18n.T("ai.store.fingerprintNotFound", i18n.Vars{"id": fid}))
	}
	_, _ = r.db.ExecContext(ctx, `DELETE FROM ai_fingerprint_bindings WHERE fingerprint_id = ?`, fid)
	r.bumpRevisionLocked("")
	return nil
}

func (r *Repository) GetAccountFingerprintBinding(ctx context.Context, accountKey string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var fid string
	_ = r.db.QueryRowContext(ctx, `SELECT fingerprint_id FROM ai_fingerprint_bindings WHERE account_key = ?`, accountKey).Scan(&fid)
	return fid
}

func (r *Repository) SetAccountFingerprintBinding(ctx context.Context, accountKey, fpID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var err error
	if strings.TrimSpace(fpID) == "" {
		_, err = r.db.ExecContext(ctx, `DELETE FROM ai_fingerprint_bindings WHERE account_key = ?`, accountKey)
	} else {
		_, err = r.db.ExecContext(ctx, `
			INSERT INTO ai_fingerprint_bindings(account_key, fingerprint_id, updated_at) VALUES(?, ?, ?)
			ON CONFLICT(account_key) DO UPDATE SET fingerprint_id=excluded.fingerprint_id, updated_at=excluded.updated_at
		`, accountKey, strings.TrimSpace(fpID), time.Now().UnixMilli())
	}
	if err == nil {
		r.bumpRevisionLocked("")
	}
	return err
}

func (r *Repository) ListAllFingerprintBindings(ctx context.Context) map[string]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]string)
	rows, err := r.db.QueryContext(ctx, `SELECT account_key, fingerprint_id FROM ai_fingerprint_bindings ORDER BY account_key ASC`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			out[k] = v
		}
	}
	return out
}

func (r *Repository) ListFingerprintBindingsByPlatform(ctx context.Context, platform string) map[string]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	prefix := normPlatform(platform) + ":"
	out := make(map[string]string)
	rows, err := r.db.QueryContext(ctx, `SELECT account_key, fingerprint_id FROM ai_fingerprint_bindings WHERE account_key LIKE ?`, prefix+"%")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			out[strings.TrimPrefix(k, prefix)] = v
		}
	}
	return out
}

// --- Switch History & Rollback Snapshots ---

func (r *Repository) AppendSwitchHistory(ctx context.Context, entry spi.SwitchHistoryEntry, snapshotSealed string) error {
	entry.Platform = normPlatform(entry.Platform)
	if entry.ID == "" {
		entry.ID = "sw_" + spi.RandomHex(6)
	}
	if entry.CreatedAt == 0 {
		entry.CreatedAt = time.Now().UnixMilli()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO ai_switch_history(id, platform, account_id, account_label, trigger_kind, reason, written_target, snapshot_id, snapshot_sealed, created_at, outcome)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, entry.ID, entry.Platform, entry.AccountID, entry.AccountLabel, entry.Trigger, strings.TrimSpace(entry.Reason), entry.WrittenTarget, entry.SnapshotID, snapshotSealed, entry.CreatedAt, entry.Outcome)
	if err == nil {
		_, _ = r.db.ExecContext(ctx, `DELETE FROM ai_switch_history WHERE id NOT IN (SELECT id FROM ai_switch_history ORDER BY created_at DESC LIMIT ?)`, maxSwitchHistoryRows)
		r.bumpRevisionLocked(entry.Platform)
	}
	return err
}

func (r *Repository) ListSwitchHistory(ctx context.Context, platform string) ([]spi.SwitchHistoryEntry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p := normPlatform(platform)
	var (
		rows *sql.Rows
		err  error
	)
	if p == "" || p == "all" {
		rows, err = r.db.QueryContext(ctx, `SELECT id, platform, account_id, account_label, trigger_kind, reason, written_target, snapshot_id, snapshot_sealed, created_at, outcome FROM ai_switch_history ORDER BY created_at DESC LIMIT ?`, maxSwitchHistoryRows)
	} else {
		rows, err = r.db.QueryContext(ctx, `SELECT id, platform, account_id, account_label, trigger_kind, reason, written_target, snapshot_id, snapshot_sealed, created_at, outcome FROM ai_switch_history WHERE platform = ? ORDER BY created_at DESC LIMIT ?`, p, maxSwitchHistoryRows)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]spi.SwitchHistoryEntry, 0)
	for rows.Next() {
		var (
			e      spi.SwitchHistoryEntry
			sealed string
		)
		if sErr := rows.Scan(&e.ID, &e.Platform, &e.AccountID, &e.AccountLabel, &e.Trigger, &e.Reason, &e.WrittenTarget, &e.SnapshotID, &sealed, &e.CreatedAt, &e.Outcome); sErr != nil {
			return nil, sErr
		}
		e.CanRollback = strings.TrimSpace(e.SnapshotID) != "" && strings.TrimSpace(sealed) != ""
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r *Repository) GetSwitchSnapshotSealed(ctx context.Context, snapshotID string) (platform string, sealed string, ok bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	err := r.db.QueryRowContext(ctx, `SELECT platform, snapshot_sealed FROM ai_switch_history WHERE snapshot_id = ? LIMIT 1`, strings.TrimSpace(snapshotID)).Scan(&platform, &sealed)
	if err != nil || strings.TrimSpace(sealed) == "" {
		return "", "", false
	}
	return platform, sealed, true
}
