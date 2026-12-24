package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

func (r *Repository) ListGroups(ctx context.Context, platform string) ([]spi.AccountGroup, error) {
	return r.listGroupsCached(ctx, platform)
}

func (r *Repository) UpsertGroup(ctx context.Context, platform, id, name string) (spi.AccountGroup, error) {
	plat := normPlatform(platform)
	cleanName := strings.TrimSpace(name)
	if plat == "" || cleanName == "" {
		return spi.AccountGroup{}, errors.New(i18n.T("ai.store.groupRequired"))
	}
	now := time.Now().UnixMilli()
	r.mu.Lock()
	defer r.mu.Unlock()

	cleanID := strings.TrimSpace(id)
	if cleanID != "" {
		existing, found := r.findGroupByIDLocked(ctx, cleanID)
		if found && existing.Platform == plat {
			var dupID string
			if err := r.db.QueryRowContext(ctx, `SELECT id FROM ai_groups WHERE platform = ? AND lower(name) = lower(?) AND id != ?`, plat, cleanName, existing.ID).Scan(&dupID); err == nil {
				return spi.AccountGroup{}, fmt.Errorf("%s", i18n.T("ai.store.groupDuplicate", i18n.Vars{"name": cleanName}))
			}
			if existing.Name == cleanName {
				return existing, nil
			}
			existing.Name = cleanName
			if _, err := r.db.ExecContext(ctx, `UPDATE ai_groups SET name = ? WHERE id = ?`, cleanName, existing.ID); err != nil {
				return spi.AccountGroup{}, err
			}
			r.bumpRevisionLocked(existing.Platform)
			return existing, nil
		}
		if found {
			cleanID = ""
		}
	}
	// 同平台同名去重返回
	var dup spi.AccountGroup
	if err := r.db.QueryRowContext(ctx, `SELECT id, platform, name, sort_order, created_at FROM ai_groups WHERE platform = ? AND lower(name) = lower(?)`, plat, cleanName).Scan(
		&dup.ID, &dup.Platform, &dup.Name, &dup.Order, &dup.CreatedAt,
	); err == nil {
		return dup, nil
	}

	var maxOrder int
	_ = r.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(sort_order), -1) FROM ai_groups WHERE platform = ?`, plat).Scan(&maxOrder)
	groupID := cleanID
	if groupID == "" {
		groupID = "grp_" + spi.RandomHex(5)
	}
	g := spi.AccountGroup{
		ID:        groupID,
		Platform:  plat,
		Name:      cleanName,
		Order:     maxOrder + 1,
		CreatedAt: now,
	}
	if _, err := r.db.ExecContext(ctx, `INSERT INTO ai_groups(id, platform, name, sort_order, created_at) VALUES(?, ?, ?, ?, ?)`, g.ID, g.Platform, g.Name, g.Order, g.CreatedAt); err != nil {
		return spi.AccountGroup{}, err
	}
	r.bumpRevisionLocked(plat)
	return g, nil
}

func (r *Repository) findGroupByIDLocked(ctx context.Context, id string) (spi.AccountGroup, bool) {
	var g spi.AccountGroup
	err := r.db.QueryRowContext(ctx, `SELECT id, platform, name, sort_order, created_at FROM ai_groups WHERE id = ?`, id).Scan(
		&g.ID, &g.Platform, &g.Name, &g.Order, &g.CreatedAt,
	)
	return g, err == nil
}

// RebindOrphanGroupID 将已指向失效分组 ID 的本机账号重绑到目标分组 ID（仅在 oldGroupID 不存在于 ai_groups 时生效）。
func (r *Repository) RebindOrphanGroupID(ctx context.Context, platform, oldGroupID, newGroupID string) (int64, error) {
	plat := normPlatform(platform)
	oldID := strings.TrimSpace(oldGroupID)
	newID := strings.TrimSpace(newGroupID)
	if plat == "" || oldID == "" || newID == "" || oldID == newID {
		return 0, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	res, err := r.db.ExecContext(ctx, `
		UPDATE ai_accounts
		SET group_id = ?
		WHERE platform = ? AND group_id = ?
		  AND NOT EXISTS (SELECT 1 FROM ai_groups WHERE id = ?)
	`, newID, plat, oldID, oldID)
	if err != nil {
		return 0, err
	}
	aff, _ := res.RowsAffected()
	if aff > 0 {
		r.bumpRevisionLocked(plat)
	}
	return aff, nil
}

func (r *Repository) DeleteGroup(ctx context.Context, id string) error {
	gid := strings.TrimSpace(id)
	r.mu.Lock()
	defer r.mu.Unlock()
	var plat string
	if err := r.db.QueryRowContext(ctx, `SELECT platform FROM ai_groups WHERE id = ?`, gid).Scan(&plat); err == sql.ErrNoRows {
		return fmt.Errorf("%s", i18n.T("ai.store.groupNotFound", i18n.Vars{"id": gid}))
	} else if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UnixMilli()
	if _, err = tx.ExecContext(ctx, `DELETE FROM ai_groups WHERE id = ?`, gid); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE ai_accounts SET group_id = '', metadata_updated_at = `+nextAccountMetadataTime+` WHERE group_id = ?`, now, gid); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	r.bumpRevisionLocked(plat)
	return nil
}

func (r *Repository) ListTags(ctx context.Context, platform string) ([]spi.AccountTag, error) {
	r.mu.RLock()
	rdb := r.reader()
	r.mu.RUnlock()
	p := normPlatform(platform)
	var (
		rows *sql.Rows
		err  error
	)
	if p == "" || p == "all" {
		rows, err = rdb.QueryContext(ctx, `SELECT id, platform, name, sort_order, created_at FROM ai_tags ORDER BY platform ASC, sort_order ASC, created_at ASC`)
	} else {
		rows, err = rdb.QueryContext(ctx, `SELECT id, platform, name, sort_order, created_at FROM ai_tags WHERE platform = ? ORDER BY sort_order ASC, created_at ASC`, p)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]spi.AccountTag, 0)
	for rows.Next() {
		var t spi.AccountTag
		if sErr := rows.Scan(&t.ID, &t.Platform, &t.Name, &t.Order, &t.CreatedAt); sErr != nil {
			return nil, sErr
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *Repository) UpsertTag(ctx context.Context, platform, id, name string) (spi.AccountTag, error) {
	plat := normPlatform(platform)
	cleanName := strings.TrimSpace(name)
	if plat == "" || cleanName == "" {
		return spi.AccountTag{}, errors.New(i18n.T("ai.store.tagRequired"))
	}
	now := time.Now().UnixMilli()
	r.mu.Lock()
	defer r.mu.Unlock()

	cleanID := strings.TrimSpace(id)
	if cleanID != "" {
		existing, found := r.findTagByIDLocked(ctx, cleanID)
		if found && existing.Platform == plat {
			return r.renameTagLocked(ctx, existing, cleanName)
		}
		if found {
			cleanID = ""
		}
	}

	var dup spi.AccountTag
	if err := r.db.QueryRowContext(ctx, `SELECT id, platform, name, sort_order, created_at FROM ai_tags WHERE platform = ? AND lower(name) = lower(?)`, plat, cleanName).Scan(
		&dup.ID, &dup.Platform, &dup.Name, &dup.Order, &dup.CreatedAt,
	); err == nil {
		return dup, nil
	}

	var maxOrder int
	_ = r.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(sort_order), -1) FROM ai_tags WHERE platform = ?`, plat).Scan(&maxOrder)
	tagID := cleanID
	if tagID == "" {
		tagID = "tag_" + spi.RandomHex(5)
	}
	t := spi.AccountTag{
		ID:        tagID,
		Platform:  plat,
		Name:      cleanName,
		Order:     maxOrder + 1,
		CreatedAt: now,
	}
	if _, err := r.db.ExecContext(ctx, `INSERT INTO ai_tags(id, platform, name, sort_order, created_at) VALUES(?, ?, ?, ?, ?)`, t.ID, t.Platform, t.Name, t.Order, t.CreatedAt); err != nil {
		return spi.AccountTag{}, err
	}
	r.bumpRevisionLocked(plat)
	return t, nil
}

func (r *Repository) findTagByIDLocked(ctx context.Context, id string) (spi.AccountTag, bool) {
	var t spi.AccountTag
	err := r.db.QueryRowContext(ctx, `SELECT id, platform, name, sort_order, created_at FROM ai_tags WHERE id = ?`, id).Scan(
		&t.ID, &t.Platform, &t.Name, &t.Order, &t.CreatedAt,
	)
	return t, err == nil
}

func (r *Repository) renameTagLocked(ctx context.Context, existing spi.AccountTag, cleanName string) (spi.AccountTag, error) {
	oldName := existing.Name
	existing.Name = cleanName
	tx, txErr := r.db.BeginTx(ctx, nil)
	if txErr != nil {
		return spi.AccountTag{}, txErr
	}
	defer func() { _ = tx.Rollback() }()
	if _, txErr = tx.ExecContext(ctx, `UPDATE ai_tags SET name = ? WHERE id = ?`, cleanName, existing.ID); txErr != nil {
		return spi.AccountTag{}, txErr
	}
	if !strings.EqualFold(oldName, cleanName) {
		_ = renameAccountTagTx(ctx, tx, existing.Platform, oldName, cleanName)
	}
	if txErr = tx.Commit(); txErr != nil {
		return spi.AccountTag{}, txErr
	}
	r.bumpRevisionLocked(existing.Platform)
	return existing, nil
}

func (r *Repository) DeleteTag(ctx context.Context, id string) error {
	tid := strings.TrimSpace(id)
	r.mu.Lock()
	defer r.mu.Unlock()
	var plat, name string
	if err := r.db.QueryRowContext(ctx, `SELECT platform, name FROM ai_tags WHERE id = ?`, tid).Scan(&plat, &name); err == sql.ErrNoRows {
		return fmt.Errorf("%s", i18n.T("ai.store.tagNotFound", i18n.Vars{"id": tid}))
	} else if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `DELETE FROM ai_tags WHERE id = ?`, tid); err != nil {
		return err
	}
	_ = renameAccountTagTx(ctx, tx, plat, name, "")
	if err = tx.Commit(); err != nil {
		return err
	}
	r.bumpRevisionLocked(plat)
	return nil
}

func ensureTagsTx(ctx context.Context, tx *sql.Tx, platform string, tags []string, now int64) error {
	if len(tags) == 0 {
		return nil
	}
	var maxOrder int
	_ = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sort_order), -1) FROM ai_tags WHERE platform = ?`, platform).Scan(&maxOrder)
	for _, raw := range tags {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		var exists string
		if tx.QueryRowContext(ctx, `SELECT id FROM ai_tags WHERE platform = ? AND lower(name) = lower(?)`, platform, name).Scan(&exists) == nil {
			continue
		}
		maxOrder++
		if _, err := tx.ExecContext(ctx, `INSERT INTO ai_tags(id, platform, name, sort_order, created_at) VALUES(?, ?, ?, ?, ?)`,
			"tag_"+spi.RandomHex(5), platform, name, maxOrder, now); err != nil {
			return err
		}
	}
	return nil
}

func renameAccountTagTx(ctx context.Context, tx *sql.Tx, platform, oldName, newName string) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, tags_json FROM ai_accounts WHERE platform = ?`, platform)
	if err != nil {
		return err
	}
	type pair struct {
		id   string
		tags []string
	}
	var updates []pair
	for rows.Next() {
		var id, raw string
		if rows.Scan(&id, &raw) != nil {
			continue
		}
		var cur []string
		_ = json.Unmarshal([]byte(raw), &cur)
		changed := false
		next := make([]string, 0, len(cur))
		for _, t := range cur {
			if strings.EqualFold(t, oldName) {
				changed = true
				if newName != "" {
					next = append(next, newName)
				}
			} else {
				next = append(next, t)
			}
		}
		if changed {
			updates = append(updates, pair{id: id, tags: NormalizeTags(next)})
		}
	}
	rows.Close()
	now := time.Now().UnixMilli()
	for _, u := range updates {
		raw, _ := json.Marshal(u.tags)
		if _, err = tx.ExecContext(ctx, `UPDATE ai_accounts SET tags_json = ?, metadata_updated_at = `+nextAccountMetadataTime+` WHERE id = ?`, string(raw), now, u.id); err != nil {
			return err
		}
	}
	return nil
}
