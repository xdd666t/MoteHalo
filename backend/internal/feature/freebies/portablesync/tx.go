package portablesync

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

type FeedRow struct {
	ID, Name, Kind, URL, SourceUpdated, AttributionURL string
	Enabled                                            bool
	CooldownMin                                        int
	UpdatedAt                                          int64
}

type OfferRow struct {
	ID, Fingerprint, Category, Title, Provider, ValueText, HowToClaim, UsableModels string
	ValidityText, DeadlineText, VerifiedAtText, ClaimURL                            string
	CNYValue                                                                        float64
	Thresholds                                                                      []string
	DeadlineAt, FirstSeenAt, LastSeenAt                                             int64
}

type StateRow struct {
	OfferID, TrackStatus, LinkedKeyID, Note string
	Starred                                 bool
	UpdatedAt                               int64
}

type ProxyRow struct {
	ID, Name, Scheme, Host, Username, AuthSealed string
	Port                                         int
	HasPassword, Enabled                         bool
	CreatedAt, UpdatedAt                         int64
}

type VaultKeyRow struct {
	ID, Name, Provider, APIStyle, BaseURL, KeySealed, KeyMask string
	DailyLimitText, ProxyID, LinkedOfferID, ProbeURL, Status  string
	Notes                                                     string
	FreeModels                                                []string
	ExpiresAt, CreatedAt, UpdatedAt                           int64
}

type LocalIndex struct {
	Feeds, Offers, States, Proxies, Keys map[string]int64
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func DiffTSMap(localMap, inMap map[string]int64, isReplace bool) (added, updated, kept, removed int) {
	for id, inTS := range inMap {
		locTS, ok := localMap[id]
		if !ok {
			added++
		} else if isReplace || inTS > locTS {
			updated++
		} else {
			kept++
		}
	}
	for id := range localMap {
		if _, ok := inMap[id]; !ok {
			if isReplace {
				removed++
			} else {
				kept++
			}
		}
	}
	return added, updated, kept, removed
}

func ClearReplaceTx(ctx context.Context, tx *sql.Tx) error {
	stmts := []string{
		`DELETE FROM freebies_vault_keys`,
		`DELETE FROM freebies_proxies`,
		`DELETE FROM freebies_offers WHERE feed_id = 'manual' OR feed_id IN (SELECT id FROM freebies_feeds WHERE built_in = 0)`,
		`DELETE FROM freebies_feeds WHERE built_in = 0`,
		`DELETE FROM freebies_offer_states`,
	}
	for _, stmt := range stmts {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func UpsertFeedsAndOffersTx(ctx context.Context, tx *sql.Tx, isReplace bool, feeds []FeedRow, offers []OfferRow, states []StateRow, idx LocalIndex, now int64) error {
	for _, f := range feeds {
		if locTS, ok := idx.Feeds[f.ID]; !isReplace && ok && locTS >= f.UpdatedAt {
			continue
		}
		updTS := f.UpdatedAt
		if updTS <= 0 {
			updTS = now
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO freebies_feeds (id, name, kind, url, enabled, built_in, etag, last_modified, last_fetched_at, source_updated, last_error, cooldown_min, attribution_url, updated_at)
			VALUES (?, ?, ?, ?, ?, 0, '', '', 0, ?, '', ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET name=excluded.name, kind=excluded.kind, url=excluded.url, enabled=excluded.enabled, source_updated=excluded.source_updated, cooldown_min=excluded.cooldown_min, attribution_url=excluded.attribution_url, updated_at=excluded.updated_at`,
			f.ID, f.Name, f.Kind, f.URL, boolToInt(f.Enabled), f.SourceUpdated, f.CooldownMin, f.AttributionURL, updTS,
		); err != nil {
			return err
		}
	}
	for _, o := range offers {
		if locTS, ok := idx.Offers[o.ID]; !isReplace && ok && locTS >= o.LastSeenAt {
			continue
		}
		firstTS, lastTS := o.FirstSeenAt, o.LastSeenAt
		if firstTS <= 0 {
			firstTS = now
		}
		if lastTS <= 0 {
			lastTS = now
		}
		thBytes, _ := json.Marshal(o.Thresholds)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO freebies_offers (id, feed_id, fingerprint, category, title, provider, value_text, cny_value, how_to_claim, usable_models, thresholds_json, validity_text, deadline_at, deadline_text, verified_at_text, claim_url, diff_status, first_seen_at, last_seen_at, removed_at)
			VALUES (?, 'manual', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, 0)
			ON CONFLICT(id) DO UPDATE SET fingerprint=excluded.fingerprint, category=excluded.category, title=excluded.title, provider=excluded.provider, value_text=excluded.value_text, cny_value=excluded.cny_value, how_to_claim=excluded.how_to_claim, usable_models=excluded.usable_models, thresholds_json=excluded.thresholds_json, validity_text=excluded.validity_text, deadline_at=excluded.deadline_at, deadline_text=excluded.deadline_text, verified_at_text=excluded.verified_at_text, claim_url=excluded.claim_url, last_seen_at=excluded.last_seen_at, removed_at=0`,
			o.ID, o.Fingerprint, o.Category, o.Title, o.Provider, o.ValueText, o.CNYValue, o.HowToClaim, o.UsableModels, string(thBytes), o.ValidityText, o.DeadlineAt, o.DeadlineText, o.VerifiedAtText, o.ClaimURL, firstTS, lastTS,
		); err != nil {
			return err
		}
	}
	for _, st := range states {
		if locTS, ok := idx.States[st.OfferID]; !isReplace && ok && locTS >= st.UpdatedAt {
			continue
		}
		updTS := st.UpdatedAt
		if updTS <= 0 {
			updTS = now
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO freebies_offer_states(offer_id, track_status, starred, linked_key_id, note, updated_at) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(offer_id) DO UPDATE SET track_status=excluded.track_status, starred=excluded.starred, linked_key_id=excluded.linked_key_id, note=excluded.note, updated_at=excluded.updated_at`,
			st.OfferID, st.TrackStatus, boolToInt(st.Starred), st.LinkedKeyID, st.Note, updTS,
		); err != nil {
			return err
		}
	}
	return nil
}

func loadValidProxyIDsTx(ctx context.Context, tx *sql.Tx) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM freebies_proxies`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]bool)
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func UpsertProxiesAndKeysTx(ctx context.Context, tx *sql.Tx, isReplace bool, proxies []ProxyRow, keys []VaultKeyRow, idx LocalIndex, now int64) error {
	for _, p := range proxies {
		if locTS, ok := idx.Proxies[p.ID]; !isReplace && ok && locTS >= p.UpdatedAt {
			continue
		}
		updTS := p.UpdatedAt
		if updTS <= 0 {
			updTS = now
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO freebies_proxies (id, name, scheme, host, port, username, auth_sealed, has_password, enabled, last_latency_ms, last_test_at, last_error, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, '', ?, ?)
			ON CONFLICT(id) DO UPDATE SET name=excluded.name, scheme=excluded.scheme, host=excluded.host, port=excluded.port, username=excluded.username, auth_sealed=excluded.auth_sealed, has_password=excluded.has_password, enabled=excluded.enabled, updated_at=excluded.updated_at`,
			p.ID, strings.TrimSpace(p.Name), p.Scheme, strings.TrimSpace(p.Host), p.Port, strings.TrimSpace(p.Username), p.AuthSealed, boolToInt(p.HasPassword), boolToInt(p.Enabled), updTS, updTS,
		); err != nil {
			return err
		}
	}
	validProxyIDs, err := loadValidProxyIDsTx(ctx, tx)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if locTS, ok := idx.Keys[k.ID]; !isReplace && ok && locTS >= k.UpdatedAt {
			continue
		}
		updTS := k.UpdatedAt
		if updTS <= 0 {
			updTS = now
		}
		proxyID := strings.TrimSpace(k.ProxyID)
		if proxyID != "" && proxyID != "direct" && !validProxyIDs[proxyID] {
			proxyID = ""
		}
		modelsBytes, _ := json.Marshal(k.FreeModels)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO freebies_vault_keys (id, name, provider, api_style, base_url, key_sealed, key_mask, free_models_json, daily_limit_text, expires_at, proxy_id, linked_offer_id, probe_url, status, last_probe_at, last_latency_ms, last_balance_text, last_models_count, last_error, notes, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, '', 0, '', ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET name=excluded.name, provider=excluded.provider, api_style=excluded.api_style, base_url=excluded.base_url, key_sealed=excluded.key_sealed, key_mask=excluded.key_mask, free_models_json=excluded.free_models_json, daily_limit_text=excluded.daily_limit_text, expires_at=excluded.expires_at, proxy_id=excluded.proxy_id, linked_offer_id=excluded.linked_offer_id, probe_url=excluded.probe_url, status=excluded.status, notes=excluded.notes, updated_at=excluded.updated_at`,
			k.ID, strings.TrimSpace(k.Name), strings.TrimSpace(k.Provider), k.APIStyle, strings.TrimSpace(k.BaseURL), k.KeySealed, k.KeyMask, string(modelsBytes), k.DailyLimitText, k.ExpiresAt, proxyID, k.LinkedOfferID, strings.TrimSpace(k.ProbeURL), k.Status, k.Notes, updTS, updTS,
		); err != nil {
			return err
		}
	}
	return nil
}
