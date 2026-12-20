package freebies

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

const (
	kvNamespaceFreebies = "freebies"
	kvKeyPolicy         = "policy"
	kvKeySidebarSeeded  = "sidebar_pinned_seeded_v1"
)

type repository struct {
	store *persistence.Store
	db    *sql.DB
}

func newRepository(store *persistence.Store) (*repository, error) {
	if store == nil || store.DB() == nil {
		return nil, fmt.Errorf("%s", i18n.T("freebies.storeNotInit"))
	}
	r := &repository{store: store, db: store.DB()}
	if err := r.initSchema(); err != nil {
		return nil, err
	}
	if err := r.ensureDefaultFeed(context.Background()); err != nil {
		return nil, err
	}
	r.ensureSidebarPinnedOnce(context.Background())
	return r, nil
}

func (r *repository) initSchema() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS freebies_feeds (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			kind TEXT NOT NULL,
			url TEXT NOT NULL,
			enabled INTEGER NOT NULL DEFAULT 1,
			built_in INTEGER NOT NULL DEFAULT 0,
			etag TEXT NOT NULL DEFAULT '',
			last_modified TEXT NOT NULL DEFAULT '',
			last_fetched_at INTEGER NOT NULL DEFAULT 0,
			source_updated TEXT NOT NULL DEFAULT '',
			last_error TEXT NOT NULL DEFAULT '',
			cooldown_min INTEGER NOT NULL DEFAULT 60,
			attribution_url TEXT NOT NULL DEFAULT '',
			updated_at INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE TABLE IF NOT EXISTS freebies_offers (
			id TEXT PRIMARY KEY,
			feed_id TEXT NOT NULL,
			fingerprint TEXT NOT NULL,
			category TEXT NOT NULL,
			title TEXT NOT NULL,
			provider TEXT NOT NULL,
			value_text TEXT NOT NULL DEFAULT '',
			cny_value REAL NOT NULL DEFAULT 0,
			how_to_claim TEXT NOT NULL DEFAULT '',
			usable_models TEXT NOT NULL DEFAULT '',
			thresholds_json TEXT NOT NULL DEFAULT '[]',
			validity_text TEXT NOT NULL DEFAULT '',
			deadline_at INTEGER NOT NULL DEFAULT 0,
			deadline_text TEXT NOT NULL DEFAULT '',
			verified_at_text TEXT NOT NULL DEFAULT '',
			claim_url TEXT NOT NULL DEFAULT '',
			diff_status TEXT NOT NULL DEFAULT '',
			first_seen_at INTEGER NOT NULL DEFAULT 0,
			last_seen_at INTEGER NOT NULL DEFAULT 0,
			removed_at INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE INDEX IF NOT EXISTS idx_freebies_offers_feed ON freebies_offers(feed_id, category);`,
		`CREATE TABLE IF NOT EXISTS freebies_offer_states (
			offer_id TEXT PRIMARY KEY,
			track_status TEXT NOT NULL DEFAULT 'none',
			starred INTEGER NOT NULL DEFAULT 0,
			linked_task_id TEXT NOT NULL DEFAULT '',
			linked_key_id TEXT NOT NULL DEFAULT '',
			note TEXT NOT NULL DEFAULT '',
			updated_at INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE TABLE IF NOT EXISTS freebies_vault_keys (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			provider TEXT NOT NULL DEFAULT '',
			api_style TEXT NOT NULL DEFAULT 'openai',
			base_url TEXT NOT NULL DEFAULT '',
			key_sealed TEXT NOT NULL DEFAULT '',
			key_mask TEXT NOT NULL DEFAULT '',
			free_models_json TEXT NOT NULL DEFAULT '[]',
			daily_limit_text TEXT NOT NULL DEFAULT '',
			expires_at INTEGER NOT NULL DEFAULT 0,
			proxy_id TEXT NOT NULL DEFAULT '',
			linked_offer_id TEXT NOT NULL DEFAULT '',
			probe_url TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'unknown',
			last_probe_at INTEGER NOT NULL DEFAULT 0,
			last_latency_ms INTEGER NOT NULL DEFAULT 0,
			last_balance_text TEXT NOT NULL DEFAULT '',
			last_models_count INTEGER NOT NULL DEFAULT 0,
			last_error TEXT NOT NULL DEFAULT '',
			notes TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE TABLE IF NOT EXISTS freebies_proxies (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			scheme TEXT NOT NULL DEFAULT 'http',
			host TEXT NOT NULL,
			port INTEGER NOT NULL,
			username TEXT NOT NULL DEFAULT '',
			auth_sealed TEXT NOT NULL DEFAULT '',
			has_password INTEGER NOT NULL DEFAULT 0,
			enabled INTEGER NOT NULL DEFAULT 1,
			last_latency_ms INTEGER NOT NULL DEFAULT 0,
			last_test_at INTEGER NOT NULL DEFAULT 0,
			last_error TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL DEFAULT 0
		);`,
	}
	for _, s := range stmts {
		if _, err := r.db.Exec(s); err != nil {
			return fmt.Errorf("%s: %w", i18n.T("freebies.initSchemaFailed"), err)
		}
	}
	return nil
}

func (r *repository) ensureDefaultFeed(ctx context.Context) error {
	now := time.Now().UnixMilli()
	_, err := r.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO freebies_feeds
			(id, name, kind, url, enabled, built_in, cooldown_min, attribution_url, updated_at)
		VALUES (?, ?, 'aihot_md', ?, 1, 1, 60, ?, ?)`,
		DefaultAihotFeedID, DefaultAihotFeedName, DefaultAihotFeedURL, DefaultAihotPageURL, now,
	)
	return err
}

// ensureSidebarPinnedOnce 为存量升级用户执行一次幂等侧边栏固定引导；此后用户若手动移除则永不弹回。
func (r *repository) ensureSidebarPinnedOnce(ctx context.Context) {
	if _, ok, err := r.store.GetDocument(ctx, kvNamespaceFreebies, kvKeySidebarSeeded); err != nil || ok {
		return
	}
	now := time.Now().UnixMilli()
	cur := strings.TrimSpace(r.store.ReadTrace("shell.pinned_routes"))
	if cur != "" && cur != "__empty__" {
		parts := strings.Split(cur, ",")
		hasFreebies := false
		for _, p := range parts {
			if strings.TrimSpace(p) == "freebies" {
				hasFreebies = true
				break
			}
		}
		if !hasFreebies {
			next := cur + ",freebies"
			_, _ = r.store.WriteTraceBatch(ctx, map[string]string{"shell.pinned_routes": next}, now)
		}
	}
	_ = r.store.PutDocument(ctx, kvNamespaceFreebies, kvKeySidebarSeeded, "1", now)
}

func (r *repository) getPolicy(ctx context.Context) PolicyConfig {
	raw, ok, err := r.store.GetDocument(ctx, kvNamespaceFreebies, kvKeyPolicy)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return DefaultPolicyConfig()
	}
	var cfg PolicyConfig
	if json.Unmarshal([]byte(raw), &cfg) != nil {
		return DefaultPolicyConfig()
	}
	return NormalizePolicyConfig(cfg)
}

func (r *repository) savePolicy(ctx context.Context, cfg PolicyConfig) (PolicyConfig, error) {
	norm := NormalizePolicyConfig(cfg)
	raw, err := json.Marshal(norm)
	if err != nil {
		return norm, err
	}
	if err = r.store.PutDocument(ctx, kvNamespaceFreebies, kvKeyPolicy, string(raw), time.Now().UnixMilli()); err != nil {
		return norm, err
	}
	return norm, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (r *repository) listFeeds(ctx context.Context) ([]FeedSource, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT f.id, f.name, f.kind, f.url, f.enabled, f.built_in, f.etag, f.last_modified,
		       f.last_fetched_at, f.source_updated, f.last_error, f.cooldown_min, f.attribution_url, f.updated_at,
		       (SELECT COUNT(1) FROM freebies_offers o WHERE o.feed_id = f.id AND o.removed_at = 0) AS item_count
		FROM freebies_feeds f
		ORDER BY f.built_in DESC, f.updated_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]FeedSource, 0)
	for rows.Next() {
		var f FeedSource
		var en, bi int
		if err = rows.Scan(
			&f.ID, &f.Name, &f.Kind, &f.URL, &en, &bi, &f.ETag, &f.LastModified,
			&f.LastFetchedAt, &f.SourceUpdated, &f.LastError, &f.CooldownMin, &f.AttributionURL, &f.UpdatedAt, &f.ItemCount,
		); err != nil {
			return nil, err
		}
		f.Enabled = en != 0
		f.BuiltIn = bi != 0
		out = append(out, f)
	}
	return out, rows.Err()
}

func (r *repository) upsertFeed(ctx context.Context, f FeedSource) (FeedSource, error) {
	now := time.Now().UnixMilli()
	if strings.TrimSpace(f.ID) == "" {
		f.ID = randomID("feed")
	}
	if f.CooldownMin < 30 {
		f.CooldownMin = 30
	}
	f.UpdatedAt = now
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO freebies_feeds
			(id, name, kind, url, enabled, built_in, etag, last_modified, last_fetched_at, source_updated, last_error, cooldown_min, attribution_url, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name=excluded.name, kind=excluded.kind, url=excluded.url, enabled=excluded.enabled,
			etag=excluded.etag, last_modified=excluded.last_modified, last_fetched_at=excluded.last_fetched_at,
			source_updated=excluded.source_updated, last_error=excluded.last_error,
			cooldown_min=excluded.cooldown_min, attribution_url=excluded.attribution_url, updated_at=excluded.updated_at`,
		f.ID, f.Name, f.Kind, f.URL, boolToInt(f.Enabled), boolToInt(f.BuiltIn),
		f.ETag, f.LastModified, f.LastFetchedAt, f.SourceUpdated, f.LastError,
		f.CooldownMin, f.AttributionURL, f.UpdatedAt,
	)
	return f, err
}

func (r *repository) deleteFeed(ctx context.Context, id string) error {
	if id == DefaultAihotFeedID {
		return fmt.Errorf("%s", i18n.T("freebies.builtinFeedProtected"))
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `DELETE FROM freebies_offers WHERE feed_id = ?`, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM freebies_feeds WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *repository) listOffers(ctx context.Context) ([]OfferItem, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT o.id, o.feed_id, o.fingerprint, o.category, o.title, o.provider, o.value_text, o.cny_value,
		       o.how_to_claim, o.usable_models, o.thresholds_json, o.validity_text, o.deadline_at, o.deadline_text,
		       o.verified_at_text, o.claim_url, o.diff_status, o.first_seen_at, o.last_seen_at, o.removed_at,
		       COALESCE(s.track_status, 'none'), COALESCE(s.starred, 0),
		       COALESCE(s.linked_key_id, ''), COALESCE(s.note, '')
		FROM freebies_offers o
		LEFT JOIN freebies_offer_states s ON o.id = s.offer_id
		ORDER BY o.removed_at ASC, COALESCE(s.starred, 0) DESC, o.cny_value DESC, o.title ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	nowMs := time.Now().UnixMilli()
	soonCutoff := nowMs + int64(7*24*time.Hour/time.Millisecond)
	out := make([]OfferItem, 0)
	for rows.Next() {
		var it OfferItem
		var thJSON string
		var star int
		if err = rows.Scan(
			&it.ID, &it.FeedID, &it.Fingerprint, &it.Category, &it.Title, &it.Provider, &it.ValueText, &it.CNYValue,
			&it.HowToClaim, &it.UsableModels, &thJSON, &it.ValidityText, &it.DeadlineAt, &it.DeadlineText,
			&it.VerifiedAtText, &it.ClaimURL, &it.DiffStatus, &it.FirstSeenAt, &it.LastSeenAt, &it.RemovedAt,
			&it.TrackStatus, &star, &it.LinkedKeyID, &it.Note,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(thJSON), &it.Thresholds)
		if it.Thresholds == nil {
			it.Thresholds = []string{}
		}
		it.Starred = star != 0
		it.ExpiringSoon = it.RemovedAt == 0 && it.DeadlineAt > 0 && it.DeadlineAt > nowMs && it.DeadlineAt <= soonCutoff
		out = append(out, it)
	}
	return out, rows.Err()
}

func (r *repository) replaceFeedOffers(ctx context.Context, feedID string, incoming []OfferItem) (added, changed, removed int, err error) {
	now := time.Now().UnixMilli()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, 0, err
	}
	defer func() { _ = tx.Rollback() }()

	type prevRow struct {
		ID          string
		Fingerprint string
		FirstSeenAt int64
		RemovedAt   int64
	}
	prevMap := make(map[string]prevRow)
	rows, err := tx.QueryContext(ctx, `SELECT id, fingerprint, first_seen_at, removed_at FROM freebies_offers WHERE feed_id = ?`, feedID)
	if err != nil {
		return 0, 0, 0, err
	}
	for rows.Next() {
		var pr prevRow
		if scanErr := rows.Scan(&pr.ID, &pr.Fingerprint, &pr.FirstSeenAt, &pr.RemovedAt); scanErr != nil {
			rows.Close()
			return 0, 0, 0, scanErr
		}
		prevMap[pr.ID] = pr
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return 0, 0, 0, err
	}

	isFirstFetch := len(prevMap) == 0
	seen := make(map[string]struct{}, len(incoming))
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO freebies_offers
			(id, feed_id, fingerprint, category, title, provider, value_text, cny_value, how_to_claim, usable_models,
			 thresholds_json, validity_text, deadline_at, deadline_text, verified_at_text, claim_url, diff_status,
			 first_seen_at, last_seen_at, removed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
		ON CONFLICT(id) DO UPDATE SET
			fingerprint=excluded.fingerprint, category=excluded.category, title=excluded.title, provider=excluded.provider,
			value_text=excluded.value_text, cny_value=excluded.cny_value, how_to_claim=excluded.how_to_claim,
			usable_models=excluded.usable_models, thresholds_json=excluded.thresholds_json, validity_text=excluded.validity_text,
			deadline_at=excluded.deadline_at, deadline_text=excluded.deadline_text, verified_at_text=excluded.verified_at_text,
			claim_url=excluded.claim_url, diff_status=excluded.diff_status, last_seen_at=excluded.last_seen_at, removed_at=0`)
	if err != nil {
		return 0, 0, 0, err
	}
	defer stmt.Close()

	for _, it := range incoming {
		seen[it.ID] = struct{}{}
		firstSeen := now
		diffStatus := ""
		if prev, exists := prevMap[it.ID]; exists {
			if prev.FirstSeenAt > 0 {
				firstSeen = prev.FirstSeenAt
			}
			if prev.RemovedAt > 0 {
				diffStatus = "new"
				added++
			} else if prev.Fingerprint != it.Fingerprint {
				diffStatus = "changed"
				changed++
			}
		} else {
			if !isFirstFetch {
				diffStatus = "new"
			}
			added++
		}
		thBytes, _ := json.Marshal(it.Thresholds)
		if _, err = stmt.ExecContext(ctx,
			it.ID, feedID, it.Fingerprint, normalizeCategory(it.Category), it.Title, it.Provider,
			it.ValueText, it.CNYValue, it.HowToClaim, it.UsableModels, string(thBytes),
			it.ValidityText, it.DeadlineAt, it.DeadlineText, it.VerifiedAtText, it.ClaimURL,
			diffStatus, firstSeen, now,
		); err != nil {
			return 0, 0, 0, err
		}
	}

	for id, pr := range prevMap {
		if _, ok := seen[id]; ok {
			continue
		}
		if pr.RemovedAt == 0 {
			if _, err = tx.ExecContext(ctx, `UPDATE freebies_offers SET diff_status='removed', removed_at=? WHERE id=?`, now, id); err != nil {
				return 0, 0, 0, err
			}
			removed++
		}
	}
	return added, changed, removed, tx.Commit()
}

func (r *repository) upsertOfferState(ctx context.Context, st OfferState) error {
	if st.UpdatedAt == 0 {
		st.UpdatedAt = time.Now().UnixMilli()
	}
	if strings.TrimSpace(st.TrackStatus) == "" {
		st.TrackStatus = TrackNone
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO freebies_offer_states(offer_id, track_status, starred, linked_key_id, note, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(offer_id) DO UPDATE SET
			track_status=excluded.track_status, starred=excluded.starred,
			linked_key_id=excluded.linked_key_id, note=excluded.note, updated_at=excluded.updated_at`,
		st.OfferID, st.TrackStatus, boolToInt(st.Starred), st.LinkedKeyID, st.Note, st.UpdatedAt,
	)
	return err
}

func (r *repository) listOfferStates(ctx context.Context) ([]OfferState, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT offer_id, track_status, starred, linked_key_id, note, updated_at FROM freebies_offer_states`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]OfferState, 0)
	for rows.Next() {
		var st OfferState
		var star int
		if err = rows.Scan(&st.OfferID, &st.TrackStatus, &star, &st.LinkedKeyID, &st.Note, &st.UpdatedAt); err != nil {
			return nil, err
		}
		st.Starred = star != 0
		out = append(out, st)
	}
	return out, rows.Err()
}
