package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"mote/backend/internal/ai/spi"
)

const accountSelectCols = `id, platform, identity, display_name, partition_key, group_id, tags_json, notes, priority, status, requires_reauth, reauth_reason, quota_error, credentials_sealed, payload_json, quota_json, created_at, last_used_at, last_switched_at, last_refreshed_at, metadata_updated_at`
const setActiveAccountSQL = `INSERT INTO ai_active_accounts(platform, account_id, updated_at) VALUES(?, ?, ?) ON CONFLICT(platform) DO UPDATE SET account_id=excluded.account_id, updated_at=excluded.updated_at`
const nextAccountMetadataTime = `MAX(?, 1 + MAX(metadata_updated_at, created_at, last_used_at, last_switched_at, last_refreshed_at))`

func scanStoredAccount(scanner interface{ Scan(dest ...any) error }) (spi.StoredAccount, error) {
	var (
		a          spi.StoredAccount
		tagsRaw    string
		reqReauth  int
		payloadRaw string
		quotaRaw   string
	)
	err := scanner.Scan(
		&a.ID, &a.Platform, &a.Identity, &a.DisplayName, &a.PartitionKey, &a.GroupID,
		&tagsRaw, &a.Notes, &a.Priority, &a.Status, &reqReauth, &a.ReauthReason,
		&a.QuotaError, &a.CredentialsSealed, &payloadRaw, &quotaRaw,
		&a.CreatedAt, &a.LastUsedAt, &a.LastSwitchedAt, &a.LastRefreshedAt, &a.MetadataUpdatedAt,
	)
	if err != nil {
		return spi.StoredAccount{}, err
	}
	a.RequiresReauth = reqReauth != 0
	if strings.TrimSpace(tagsRaw) != "" {
		_ = json.Unmarshal([]byte(tagsRaw), &a.Tags)
	}
	if strings.TrimSpace(payloadRaw) != "" && payloadRaw != "null" {
		a.Payload = json.RawMessage(payloadRaw)
	}
	if strings.TrimSpace(quotaRaw) != "" && quotaRaw != "null" {
		a.Quota = json.RawMessage(quotaRaw)
	}
	return a, nil
}

func (r *Repository) ListAccounts(ctx context.Context, platform string) ([]spi.StoredAccount, error) {
	return r.listAccountsCached(ctx, platform)
}

func (r *Repository) ListAllAccounts(ctx context.Context) ([]spi.StoredAccount, error) {
	r.mu.RLock()
	rdb := r.reader()
	r.mu.RUnlock()
	rows, err := rdb.QueryContext(ctx, `SELECT `+accountSelectCols+` FROM ai_accounts ORDER BY platform ASC, priority ASC, created_at ASC`)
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
	return out, rows.Err()
}

func (r *Repository) GetAccount(ctx context.Context, platform, id string) (spi.StoredAccount, bool, error) {
	return r.getAccountCached(ctx, platform, id)
}

func (r *Repository) UpsertAccount(ctx context.Context, cmd spi.UpsertAccountCmd) (spi.StoredAccount, bool, error) {
	return r.upsertAccount(ctx, cmd, false)
}

func buildNewStoredAccount(id, plat string, maxPrio int, cmd spi.UpsertAccountCmd, now int64) spi.StoredAccount {
	next := spi.StoredAccount{
		ID: id, Platform: plat, Identity: strings.TrimSpace(cmd.Identity), DisplayName: strings.TrimSpace(cmd.DisplayName),
		PartitionKey: strings.TrimSpace(cmd.PartitionKey), GroupID: strings.TrimSpace(cmd.GroupID),
		Tags: NormalizeTags(cmd.Tags), Notes: strings.TrimSpace(cmd.Notes), Priority: maxPrio + 1,
		Status: spi.NonEmptyOr(cmd.Status, "active"), RequiresReauth: cmd.RequiresReauth,
		ReauthReason: strings.TrimSpace(cmd.ReauthReason), QuotaError: strings.TrimSpace(cmd.QuotaError),
		CredentialsSealed: cmd.CredentialsSealed, Payload: cmd.Payload, Quota: cmd.Quota, CreatedAt: now, LastUsedAt: now,
	}
	if cmd.Priority != nil {
		next.Priority = *cmd.Priority
	}
	if cmd.CreatedAt > 0 {
		next.CreatedAt = cmd.CreatedAt
	}
	if cmd.LastUsedAt > 0 {
		next.LastUsedAt = cmd.LastUsedAt
	}
	if cmd.LastSwitchedAt > 0 {
		next.LastSwitchedAt = cmd.LastSwitchedAt
	}
	if cmd.LastRefreshedAt > 0 {
		next.LastRefreshedAt = cmd.LastRefreshedAt
	}
	if cmd.MarkRefreshed {
		next.LastRefreshedAt = now
	}
	return next
}

func mergeExistingStoredAccount(existing spi.StoredAccount, cmd spi.UpsertAccountCmd, now int64) spi.StoredAccount {
	next := existing
	if v := strings.TrimSpace(cmd.Identity); v != "" {
		next.Identity = v
	}
	if v := strings.TrimSpace(cmd.DisplayName); v != "" {
		next.DisplayName = v
	}
	if v := strings.TrimSpace(cmd.PartitionKey); v != "" {
		next.PartitionKey = v
	}
	if v := strings.TrimSpace(cmd.GroupID); v != "" {
		next.GroupID = v
	}
	if len(cmd.Tags) > 0 {
		next.Tags = NormalizeTags(append(append([]string(nil), existing.Tags...), cmd.Tags...))
	}
	if v := strings.TrimSpace(cmd.Notes); v != "" {
		next.Notes = v
	}
	if v := strings.TrimSpace(cmd.Status); v != "" {
		next.Status = v
	}
	if cmd.Priority != nil {
		next.Priority = *cmd.Priority
	}
	if cmd.CreatedAt > 0 && (next.CreatedAt == 0 || cmd.CreatedAt < next.CreatedAt) {
		next.CreatedAt = cmd.CreatedAt
	}
	next.LastUsedAt = max(next.LastUsedAt, cmd.LastUsedAt)
	next.LastSwitchedAt = max(next.LastSwitchedAt, cmd.LastSwitchedAt)
	next.LastRefreshedAt = max(next.LastRefreshedAt, cmd.LastRefreshedAt)
	next.RequiresReauth = cmd.RequiresReauth
	next.ReauthReason = strings.TrimSpace(cmd.ReauthReason)
	next.QuotaError = strings.TrimSpace(cmd.QuotaError)
	if cmd.CredentialsSealed != "" {
		next.CredentialsSealed = cmd.CredentialsSealed
	}
	if len(cmd.Payload) > 0 {
		next.Payload = cmd.Payload
	}
	if len(cmd.Quota) > 0 {
		next.Quota = cmd.Quota
	}
	if cmd.MarkUsed {
		next.LastUsedAt = now
	}
	if cmd.MarkRefreshed {
		next.LastRefreshedAt = now
	}
	return next
}

// KeepLocalSyncAccount is shared by the restore preview and the transactional write.
func KeepLocalSyncAccount(local spi.StoredAccount, incoming spi.UpsertAccountCmd) bool {
	localAt := max(local.CreatedAt, local.LastUsedAt, local.LastSwitchedAt, local.LastRefreshedAt, local.MetadataUpdatedAt)
	incomingAt := max(incoming.CreatedAt, incoming.LastUsedAt, incoming.LastSwitchedAt, incoming.LastRefreshedAt, incoming.MetadataUpdatedAt)
	return localAt > incomingAt && (incomingAt > 0 || local.MetadataUpdatedAt > 0)
}

func (r *Repository) MergeSyncedAccount(ctx context.Context, cmd spi.UpsertAccountCmd) error {
	_, _, err := r.upsertAccount(ctx, cmd, true)
	return err
}

func (r *Repository) upsertAccount(ctx context.Context, cmd spi.UpsertAccountCmd, preserveNewer bool) (spi.StoredAccount, bool, error) {
	plat := normPlatform(cmd.Platform)
	if plat == "" {
		return spi.StoredAccount{}, false, errors.New("缺少平台 ID")
	}
	id := strings.TrimSpace(cmd.ID)
	if id == "" {
		id = plat + "_" + spi.RandomHex(6)
	}
	now := time.Now().UnixMilli()

	r.mu.Lock()
	defer r.mu.Unlock()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return spi.StoredAccount{}, false, err
	}
	defer func() { _ = tx.Rollback() }()

	existing, err := scanStoredAccount(tx.QueryRowContext(ctx, `SELECT `+accountSelectCols+` FROM ai_accounts WHERE id = ?`, id))
	isNew := err == sql.ErrNoRows
	if err != nil && !isNew {
		return spi.StoredAccount{}, false, err
	}
	if preserveNewer && !isNew && KeepLocalSyncAccount(existing, cmd) {
		return existing, false, nil
	}

	var next spi.StoredAccount
	if isNew {
		var maxPrio int
		_ = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(priority), -1) FROM ai_accounts WHERE platform = ?`, plat).Scan(&maxPrio)
		next = buildNewStoredAccount(id, plat, maxPrio, cmd, now)
	} else {
		next = mergeExistingStoredAccount(existing, cmd, now)
	}

	next.MetadataUpdatedAt = max(next.MetadataUpdatedAt, cmd.MetadataUpdatedAt)
	if err = saveAccountTx(ctx, tx, next); err != nil {
		return spi.StoredAccount{}, false, err
	}
	if err = ensureTagsTx(ctx, tx, plat, next.Tags, now); err != nil {
		return spi.StoredAccount{}, false, err
	}
	if cmd.SetActive {
		if _, err = tx.ExecContext(ctx, setActiveAccountSQL, plat, next.ID, now); err != nil {
			return spi.StoredAccount{}, false, err
		}
	}
	if err = tx.Commit(); err != nil {
		return spi.StoredAccount{}, false, err
	}
	r.bumpRevisionLocked(plat)
	return next, isNew, nil
}

func saveAccountTx(ctx context.Context, tx *sql.Tx, a spi.StoredAccount) error {
	tagsRaw, _ := json.Marshal(NormalizeTags(a.Tags))
	payloadStr := "{}"
	if len(a.Payload) > 0 {
		payloadStr = string(a.Payload)
	}
	quotaStr := "null"
	if len(a.Quota) > 0 {
		quotaStr = string(a.Quota)
	}
	reqReauth := 0
	if a.RequiresReauth {
		reqReauth = 1
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO ai_accounts (`+accountSelectCols+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			identity=excluded.identity,
			display_name=excluded.display_name,
			partition_key=excluded.partition_key,
			group_id=excluded.group_id,
			tags_json=excluded.tags_json,
			notes=excluded.notes,
			priority=excluded.priority,
			status=excluded.status,
			requires_reauth=excluded.requires_reauth,
			reauth_reason=excluded.reauth_reason,
			quota_error=excluded.quota_error,
			credentials_sealed=excluded.credentials_sealed,
			payload_json=excluded.payload_json,
			quota_json=excluded.quota_json,
			last_used_at=excluded.last_used_at,
			last_switched_at=excluded.last_switched_at,
			last_refreshed_at=excluded.last_refreshed_at,
			metadata_updated_at=excluded.metadata_updated_at
	`, a.ID, a.Platform, a.Identity, a.DisplayName, a.PartitionKey, a.GroupID, string(tagsRaw), a.Notes,
		a.Priority, spi.NonEmptyOr(a.Status, "active"), reqReauth, a.ReauthReason, a.QuotaError,
		a.CredentialsSealed, payloadStr, quotaStr, a.CreatedAt, a.LastUsedAt, a.LastSwitchedAt, a.LastRefreshedAt, a.MetadataUpdatedAt)
	return err
}

func (r *Repository) ApplyAccountMutation(ctx context.Context, platform, id string, m spi.AccountMutation) (spi.StoredAccount, error) {
	plat := normPlatform(platform)
	accID := strings.TrimSpace(id)
	r.mu.Lock()
	defer r.mu.Unlock()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return spi.StoredAccount{}, err
	}
	defer func() { _ = tx.Rollback() }()

	acc, err := scanStoredAccount(tx.QueryRowContext(ctx, `SELECT `+accountSelectCols+` FROM ai_accounts WHERE platform = ? AND id = ?`, plat, accID))
	if err == sql.ErrNoRows {
		return spi.StoredAccount{}, fmt.Errorf("未找到目标账号: %s/%s", plat, accID)
	}
	if err != nil {
		return spi.StoredAccount{}, err
	}
	if m.Identity != nil {
		acc.Identity = strings.TrimSpace(*m.Identity)
	}
	if m.DisplayName != nil {
		acc.DisplayName = strings.TrimSpace(*m.DisplayName)
	}
	if m.PartitionKey != nil {
		acc.PartitionKey = strings.TrimSpace(*m.PartitionKey)
	}
	if m.Status != nil {
		acc.Status = strings.TrimSpace(*m.Status)
	}
	if m.RequiresReauth != nil {
		acc.RequiresReauth = *m.RequiresReauth
	}
	if m.ReauthReason != nil {
		acc.ReauthReason = strings.TrimSpace(*m.ReauthReason)
	}
	if m.QuotaError != nil {
		acc.QuotaError = strings.TrimSpace(*m.QuotaError)
	}
	if m.CredentialsSealed != nil {
		acc.CredentialsSealed = *m.CredentialsSealed
	}
	if len(m.Payload) > 0 {
		acc.Payload = m.Payload
	}
	if len(m.Quota) > 0 {
		acc.Quota = m.Quota
	}
	if m.TouchedRefreshed {
		acc.LastRefreshedAt = time.Now().UnixMilli()
	}
	if err = saveAccountTx(ctx, tx, acc); err != nil {
		return spi.StoredAccount{}, err
	}
	if err = tx.Commit(); err != nil {
		return spi.StoredAccount{}, err
	}
	r.bumpRevisionLocked(plat)
	return acc, nil
}

func (r *Repository) ReorderAccounts(ctx context.Context, platform string, orderedIDs []string) error {
	plat := normPlatform(platform)
	r.mu.Lock()
	defer r.mu.Unlock()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, `SELECT id FROM ai_accounts WHERE platform = ? ORDER BY priority ASC, created_at ASC`, plat)
	if err != nil {
		return err
	}
	var existing []string
	existSet := make(map[string]struct{})
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			existing = append(existing, id)
			existSet[id] = struct{}{}
		}
	}
	rows.Close()

	rebuilt := make([]string, 0, len(existing))
	seen := make(map[string]struct{}, len(existing))
	for _, id := range orderedIDs {
		if _, ok := existSet[id]; ok {
			if _, dup := seen[id]; !dup {
				rebuilt = append(rebuilt, id)
				seen[id] = struct{}{}
			}
		}
	}
	for _, id := range existing {
		if _, dup := seen[id]; !dup {
			rebuilt = append(rebuilt, id)
		}
	}
	for prio, id := range rebuilt {
		if _, err = tx.ExecContext(ctx, `UPDATE ai_accounts SET priority = ? WHERE id = ?`, prio, id); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	r.bumpRevisionLocked(plat)
	return nil
}

func (r *Repository) UpdateAccountMeta(ctx context.Context, platform, id, notes string, tags []string, groupID *string) error {
	plat := normPlatform(platform)
	cleanTags := NormalizeTags(tags)
	tagsRaw, _ := json.Marshal(cleanTags)
	now := time.Now().UnixMilli()

	r.mu.Lock()
	defer r.mu.Unlock()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var res sql.Result
	if groupID != nil {
		res, err = tx.ExecContext(ctx, `UPDATE ai_accounts SET notes = ?, tags_json = ?, group_id = ?, metadata_updated_at = `+nextAccountMetadataTime+` WHERE platform = ? AND id = ?`,
			strings.TrimSpace(notes), string(tagsRaw), strings.TrimSpace(*groupID), now, plat, strings.TrimSpace(id))
	} else {
		res, err = tx.ExecContext(ctx, `UPDATE ai_accounts SET notes = ?, tags_json = ?, metadata_updated_at = `+nextAccountMetadataTime+` WHERE platform = ? AND id = ?`,
			strings.TrimSpace(notes), string(tagsRaw), now, plat, strings.TrimSpace(id))
	}
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return fmt.Errorf("未找到目标账号: %s/%s", plat, id)
	}
	if err = ensureTagsTx(ctx, tx, plat, cleanTags, now); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	r.bumpRevisionLocked(plat)
	return nil
}

func (r *Repository) BatchUpdateTags(ctx context.Context, platform string, ids []string, mode string, tags []string) error {
	plat := normPlatform(platform)
	idSet := makeIDSet(ids)
	cleanTags := NormalizeTags(tags)
	if len(idSet) == 0 {
		return nil
	}
	now := time.Now().UnixMilli()
	r.mu.Lock()
	defer r.mu.Unlock()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for id := range idSet {
		var curRaw string
		if qErr := tx.QueryRowContext(ctx, `SELECT tags_json FROM ai_accounts WHERE platform = ? AND id = ?`, plat, id).Scan(&curRaw); qErr != nil {
			continue
		}
		var cur []string
		_ = json.Unmarshal([]byte(curRaw), &cur)
		next := applyTagMode(cur, cleanTags, mode)
		raw, _ := json.Marshal(next)
		if _, err = tx.ExecContext(ctx, `UPDATE ai_accounts SET tags_json = ?, metadata_updated_at = `+nextAccountMetadataTime+` WHERE id = ?`, string(raw), now, id); err != nil {
			return err
		}
	}
	if mode != "remove" {
		if err = ensureTagsTx(ctx, tx, plat, cleanTags, now); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	r.bumpRevisionLocked(plat)
	return nil
}

func (r *Repository) BatchAssignGroup(ctx context.Context, platform string, ids []string, groupID string) error {
	plat := normPlatform(platform)
	idSet := makeIDSet(ids)
	if len(idSet) == 0 {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	gid := strings.TrimSpace(groupID)
	now := time.Now().UnixMilli()
	for id := range idSet {
		if _, err = tx.ExecContext(ctx, `UPDATE ai_accounts SET group_id = ?, metadata_updated_at = `+nextAccountMetadataTime+` WHERE platform = ? AND id = ?`, gid, now, plat, id); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	r.bumpRevisionLocked(plat)
	return nil
}

func (r *Repository) RecordAccountSwitch(ctx context.Context, platform, accountID string) error {
	plat := normPlatform(platform)
	id := strings.TrimSpace(accountID)
	now := time.Now().UnixMilli()
	r.mu.Lock()
	defer r.mu.Unlock()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE ai_accounts SET last_switched_at = ?, last_used_at = ? WHERE platform = ? AND id = ?`, now, now, plat, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return errors.New("切换目标账号已不存在")
	}
	if _, err := tx.ExecContext(ctx, setActiveAccountSQL, plat, id, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.bumpRevisionLocked(plat)
	return nil
}

func (r *Repository) GetActiveAccountID(ctx context.Context, platform string) string {
	return r.getActiveAccountIDCached(ctx, platform)
}

func (r *Repository) SetActiveAccountID(ctx context.Context, platform, accountID string) error {
	plat := normPlatform(platform)
	r.mu.Lock()
	defer r.mu.Unlock()
	var err error
	if strings.TrimSpace(accountID) == "" {
		_, err = r.db.ExecContext(ctx, `DELETE FROM ai_active_accounts WHERE platform = ?`, plat)
	} else {
		_, err = r.db.ExecContext(ctx, setActiveAccountSQL, plat, strings.TrimSpace(accountID), time.Now().UnixMilli())
	}
	if err == nil {
		r.bumpRevisionLocked(plat)
	}
	return err
}

func (r *Repository) ListActiveAccountIDs(ctx context.Context) map[string]string {
	return r.listActiveAccountIDsCached(ctx)
}

func applyTagMode(existing, incoming []string, mode string) []string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "replace":
		return NormalizeTags(incoming)
	case "remove":
		drop := make(map[string]struct{}, len(incoming))
		for _, t := range incoming {
			drop[strings.ToLower(t)] = struct{}{}
		}
		out := make([]string, 0, len(existing))
		for _, t := range existing {
			if _, ok := drop[strings.ToLower(t)]; !ok {
				out = append(out, t)
			}
		}
		return out
	default:
		return NormalizeTags(append(append([]string(nil), existing...), incoming...))
	}
}

func makeIDSet(ids []string) map[string]struct{} {
	s := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if t := strings.TrimSpace(id); t != "" {
			s[t] = struct{}{}
		}
	}
	return s
}
