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

// StoredRecycledEntry 包含回收站完整快照（仅后端内部与加密导出使用，严禁直接返回前端）。
type StoredRecycledEntry struct {
	View    spi.RecycledAccountView
	Account spi.StoredAccount
}

func (r *Repository) DeleteAccountsToRecycle(ctx context.Context, platform string, ids []string, labelFn func(spi.StoredAccount) (label, plan string)) (int, error) {
	plat := normPlatform(platform)
	idSet := makeIDSet(ids)
	if len(idSet) == 0 {
		return 0, nil
	}
	now := time.Now().UnixMilli()

	r.mu.Lock()
	defer r.mu.Unlock()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, `SELECT `+accountSelectCols+` FROM ai_accounts WHERE platform = ? ORDER BY priority ASC, created_at ASC`, plat)
	if err != nil {
		return 0, err
	}
	var all []spi.StoredAccount
	for rows.Next() {
		a, sErr := scanStoredAccount(rows)
		if sErr != nil {
			rows.Close()
			return 0, sErr
		}
		all = append(all, a)
	}
	rows.Close()

	moved := 0
	nextPrio := 0
	for _, a := range all {
		if _, drop := idSet[a.ID]; drop {
			lbl := spi.NonEmptyOr(a.DisplayName, spi.NonEmptyOr(a.Identity, a.ID))
			plan := ""
			if labelFn != nil {
				l, p := labelFn(a)
				if l != "" {
					lbl = l
				}
				plan = p
			}
			snapBytes, _ := json.Marshal(a)
			_, err = tx.ExecContext(
				ctx,
				`INSERT INTO ai_recycle_bin(recycle_id, platform, account_id, label, plan_label, account_snapshot_json, deleted_at) VALUES(?, ?, ?, ?, ?, ?, ?)`,
				"rc_"+spi.RandomHex(8), plat, a.ID, lbl, plan, string(snapBytes), now,
			)
			if err != nil {
				return 0, err
			}
			if _, err = tx.ExecContext(ctx, `DELETE FROM ai_accounts WHERE id = ?`, a.ID); err != nil {
				return 0, err
			}
			moved++
		} else {
			if a.Priority != nextPrio {
				if _, err = tx.ExecContext(ctx, `UPDATE ai_accounts SET priority = ? WHERE id = ?`, nextPrio, a.ID); err != nil {
					return 0, err
				}
			}
			nextPrio++
		}
	}
	var curActive string
	if tx.QueryRowContext(ctx, `SELECT account_id FROM ai_active_accounts WHERE platform = ?`, plat).Scan(&curActive) == nil {
		if _, dropped := idSet[curActive]; dropped {
			_, _ = tx.ExecContext(ctx, `DELETE FROM ai_active_accounts WHERE platform = ?`, plat)
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	if moved > 0 {
		r.bumpRevisionLocked(plat)
	}
	return moved, nil
}

func (r *Repository) ListRecycled(ctx context.Context, platform string) ([]spi.RecycledAccountView, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p := normPlatform(platform)
	var (
		rows *sql.Rows
		err  error
	)
	if p == "" || p == "all" {
		rows, err = r.db.QueryContext(ctx, `SELECT recycle_id, platform, account_id, label, plan_label, deleted_at FROM ai_recycle_bin ORDER BY deleted_at DESC`)
	} else {
		rows, err = r.db.QueryContext(ctx, `SELECT recycle_id, platform, account_id, label, plan_label, deleted_at FROM ai_recycle_bin WHERE platform = ? ORDER BY deleted_at DESC`, p)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]spi.RecycledAccountView, 0)
	for rows.Next() {
		var v spi.RecycledAccountView
		if sErr := rows.Scan(&v.RecycleID, &v.Platform, &v.AccountID, &v.Label, &v.PlanLabel, &v.DeletedAt); sErr != nil {
			return nil, sErr
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *Repository) CountRecycled(ctx context.Context) int {
	return r.countRecycledCached(ctx)
}

func (r *Repository) ListRecycledEntries(ctx context.Context, ids []string) ([]StoredRecycledEntry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	idSet := makeIDSet(ids)
	rows, err := r.db.QueryContext(ctx, `SELECT recycle_id, platform, account_id, label, plan_label, account_snapshot_json, deleted_at FROM ai_recycle_bin ORDER BY deleted_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]StoredRecycledEntry, 0)
	for rows.Next() {
		var (
			v       spi.RecycledAccountView
			snapRaw string
		)
		if sErr := rows.Scan(&v.RecycleID, &v.Platform, &v.AccountID, &v.Label, &v.PlanLabel, &snapRaw, &v.DeletedAt); sErr != nil {
			return nil, sErr
		}
		if len(idSet) > 0 {
			if _, ok := idSet[v.RecycleID]; !ok {
				continue
			}
		}
		var acc spi.StoredAccount
		_ = json.Unmarshal([]byte(snapRaw), &acc)
		out = append(out, StoredRecycledEntry{View: v, Account: acc})
	}
	return out, rows.Err()
}

func (r *Repository) RestoreRecycled(ctx context.Context, recycleID string) (spi.StoredAccount, error) {
	rid := strings.TrimSpace(recycleID)
	r.mu.Lock()
	defer r.mu.Unlock()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return spi.StoredAccount{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var snapRaw, plat string
	err = tx.QueryRowContext(ctx, `SELECT platform, account_snapshot_json FROM ai_recycle_bin WHERE recycle_id = ?`, rid).Scan(&plat, &snapRaw)
	if err == sql.ErrNoRows {
		return spi.StoredAccount{}, fmt.Errorf("%s", i18n.T("ai.store.recycleNotFound", i18n.Vars{"id": rid}))
	}
	if err != nil {
		return spi.StoredAccount{}, err
	}
	var acc spi.StoredAccount
	if err = json.Unmarshal([]byte(snapRaw), &acc); err != nil {
		return spi.StoredAccount{}, err
	}
	var existing int
	if qErr := tx.QueryRowContext(ctx, `SELECT 1 FROM ai_accounts WHERE id = ? LIMIT 1`, acc.ID).Scan(&existing); qErr == nil {
		return spi.StoredAccount{}, fmt.Errorf("%s", i18n.T("ai.store.restoreConflict", i18n.Vars{"id": acc.ID}))
	} else if qErr != sql.ErrNoRows {
		return spi.StoredAccount{}, qErr
	}
	var maxPrio int
	_ = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(priority), -1) FROM ai_accounts WHERE platform = ?`, acc.Platform).Scan(&maxPrio)
	acc.Priority = maxPrio + 1
	if err = saveAccountTx(ctx, tx, acc); err != nil {
		return spi.StoredAccount{}, err
	}
	if err = ensureTagsTx(ctx, tx, acc.Platform, acc.Tags, time.Now().UnixMilli()); err != nil {
		return spi.StoredAccount{}, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM ai_recycle_bin WHERE recycle_id = ?`, rid); err != nil {
		return spi.StoredAccount{}, err
	}
	if err = tx.Commit(); err != nil {
		return spi.StoredAccount{}, err
	}
	r.bumpRevisionLocked(plat)
	return acc, nil
}

func (r *Repository) PurgeRecycled(ctx context.Context, recycleIDs []string) error {
	idSet := makeIDSet(recycleIDs)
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
	for rid := range idSet {
		if _, err = tx.ExecContext(ctx, `DELETE FROM ai_recycle_bin WHERE recycle_id = ?`, rid); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	r.bumpRevisionLocked("")
	return nil
}

func (r *Repository) EmptyRecycleBin(ctx context.Context, platform string) error {
	p := normPlatform(platform)
	r.mu.Lock()
	defer r.mu.Unlock()
	var err error
	if p == "" || p == "all" {
		_, err = r.db.ExecContext(ctx, `DELETE FROM ai_recycle_bin`)
	} else {
		_, err = r.db.ExecContext(ctx, `DELETE FROM ai_recycle_bin WHERE platform = ?`, p)
	}
	if err == nil {
		r.bumpRevisionLocked(p)
	}
	return err
}
