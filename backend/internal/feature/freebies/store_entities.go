package freebies

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
)

func (r *repository) upsertCustomOffer(ctx context.Context, it OfferItem) (OfferItem, error) {
	now := time.Now().UnixMilli()
	if strings.TrimSpace(it.ID) == "" {
		it.ID = randomID("offer")
	}
	it.FeedID = "manual"
	it.Category = normalizeCategory(it.Category)
	if it.FirstSeenAt == 0 {
		it.FirstSeenAt = now
	}
	it.LastSeenAt = now
	if it.Fingerprint == "" {
		it.Fingerprint = offerFingerprint(it)
	}
	if it.Thresholds == nil {
		it.Thresholds = []string{}
	}
	thBytes, _ := json.Marshal(it.Thresholds)
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO freebies_offers
			(id, feed_id, fingerprint, category, title, provider, value_text, cny_value, how_to_claim, usable_models,
			 thresholds_json, validity_text, deadline_at, deadline_text, verified_at_text, claim_url, diff_status,
			 first_seen_at, last_seen_at, removed_at)
		VALUES (?, 'manual', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, 0)
		ON CONFLICT(id) DO UPDATE SET
			fingerprint=excluded.fingerprint, category=excluded.category, title=excluded.title, provider=excluded.provider,
			value_text=excluded.value_text, cny_value=excluded.cny_value, how_to_claim=excluded.how_to_claim,
			usable_models=excluded.usable_models, thresholds_json=excluded.thresholds_json, validity_text=excluded.validity_text,
			deadline_at=excluded.deadline_at, deadline_text=excluded.deadline_text, verified_at_text=excluded.verified_at_text,
			claim_url=excluded.claim_url, last_seen_at=excluded.last_seen_at, removed_at=0`,
		it.ID, it.Fingerprint, it.Category, it.Title, it.Provider, it.ValueText, it.CNYValue, it.HowToClaim, it.UsableModels,
		string(thBytes), it.ValidityText, it.DeadlineAt, it.DeadlineText, it.VerifiedAtText, it.ClaimURL, it.FirstSeenAt, it.LastSeenAt,
	)
	return it, err
}

func (r *repository) deleteCustomOffer(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM freebies_offers WHERE id = ? AND feed_id = 'manual'`, id)
	return err
}

func (r *repository) listVaultKeys(ctx context.Context) ([]VaultKeyRecord, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, provider, api_style, base_url, key_sealed, key_mask, free_models_json,
		       daily_limit_text, expires_at, proxy_id, linked_offer_id, probe_url, status,
		       last_probe_at, last_latency_ms, last_balance_text, last_models_count, last_error, notes, created_at, updated_at
		FROM freebies_vault_keys
		ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]VaultKeyRecord, 0)
	for rows.Next() {
		var k VaultKeyRecord
		var modelsJSON string
		if err = rows.Scan(
			&k.ID, &k.Name, &k.Provider, &k.APIStyle, &k.BaseURL, &k.KeySealed, &k.KeyMask, &modelsJSON,
			&k.DailyLimitText, &k.ExpiresAt, &k.ProxyID, &k.LinkedOfferID, &k.ProbeURL, &k.Status,
			&k.LastProbeAt, &k.LastLatencyMs, &k.LastBalanceText, &k.LastModelsCount, &k.LastError, &k.Notes, &k.CreatedAt, &k.UpdatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(modelsJSON), &k.FreeModels)
		if k.FreeModels == nil {
			k.FreeModels = []string{}
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (r *repository) getVaultKey(ctx context.Context, id string) (VaultKeyRecord, bool, error) {
	list, err := r.listVaultKeys(ctx)
	if err != nil {
		return VaultKeyRecord{}, false, err
	}
	for _, k := range list {
		if k.ID == id {
			return k, true, nil
		}
	}
	return VaultKeyRecord{}, false, nil
}

func (r *repository) saveVaultKey(ctx context.Context, k VaultKeyRecord) (VaultKeyRecord, error) {
	now := time.Now().UnixMilli()
	if strings.TrimSpace(k.ID) == "" {
		k.ID = randomID("vkey")
	}
	if k.CreatedAt == 0 {
		k.CreatedAt = now
	}
	if strings.TrimSpace(k.APIStyle) == "" {
		k.APIStyle = "openai"
	}
	if strings.TrimSpace(k.Status) == "" {
		k.Status = "unknown"
	}
	if k.FreeModels == nil {
		k.FreeModels = []string{}
	}
	k.UpdatedAt = now
	modelsBytes, _ := json.Marshal(k.FreeModels)
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO freebies_vault_keys
			(id, name, provider, api_style, base_url, key_sealed, key_mask, free_models_json,
			 daily_limit_text, expires_at, proxy_id, linked_offer_id, probe_url, status,
			 last_probe_at, last_latency_ms, last_balance_text, last_models_count, last_error, notes, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name=excluded.name, provider=excluded.provider, api_style=excluded.api_style, base_url=excluded.base_url,
			key_sealed=excluded.key_sealed, key_mask=excluded.key_mask, free_models_json=excluded.free_models_json,
			daily_limit_text=excluded.daily_limit_text, expires_at=excluded.expires_at, proxy_id=excluded.proxy_id,
			linked_offer_id=excluded.linked_offer_id, probe_url=excluded.probe_url, status=excluded.status,
			last_probe_at=excluded.last_probe_at, last_latency_ms=excluded.last_latency_ms,
			last_balance_text=excluded.last_balance_text, last_models_count=excluded.last_models_count,
			last_error=excluded.last_error, notes=excluded.notes, updated_at=excluded.updated_at`,
		k.ID, strings.TrimSpace(k.Name), strings.TrimSpace(k.Provider), k.APIStyle, strings.TrimSpace(k.BaseURL),
		k.KeySealed, k.KeyMask, string(modelsBytes), k.DailyLimitText, k.ExpiresAt, k.ProxyID, k.LinkedOfferID,
		strings.TrimSpace(k.ProbeURL), k.Status, k.LastProbeAt, k.LastLatencyMs, k.LastBalanceText, k.LastModelsCount,
		k.LastError, k.Notes, k.CreatedAt, k.UpdatedAt,
	)
	return k, err
}

func (r *repository) deleteVaultKey(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM freebies_vault_keys WHERE id = ?`, id)
	return err
}

func (r *repository) listProxies(ctx context.Context) ([]ProxyRecord, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, scheme, host, port, username, auth_sealed, has_password, enabled,
		       last_latency_ms, last_test_at, last_error, created_at, updated_at
		FROM freebies_proxies
		ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ProxyRecord, 0)
	for rows.Next() {
		var p ProxyRecord
		var hp, en int
		if err = rows.Scan(
			&p.ID, &p.Name, &p.Scheme, &p.Host, &p.Port, &p.Username, &p.AuthSealed, &hp, &en,
			&p.LastLatencyMs, &p.LastTestAt, &p.LastError, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, err
		}
		p.HasPassword = hp != 0
		p.Enabled = en != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *repository) getProxy(ctx context.Context, id string) (ProxyRecord, bool, error) {
	list, err := r.listProxies(ctx)
	if err != nil {
		return ProxyRecord{}, false, err
	}
	for _, p := range list {
		if p.ID == id {
			return p, true, nil
		}
	}
	return ProxyRecord{}, false, nil
}

func (r *repository) saveProxy(ctx context.Context, p ProxyRecord) (ProxyRecord, error) {
	now := time.Now().UnixMilli()
	if strings.TrimSpace(p.ID) == "" {
		p.ID = randomID("proxy")
	}
	if p.CreatedAt == 0 {
		p.CreatedAt = now
	}
	p.UpdatedAt = now
	p.Scheme = strings.ToLower(strings.TrimSpace(p.Scheme))
	switch p.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return p, fmt.Errorf("%s", i18n.T("freebies.unsupportedProxyProto", p.Scheme))
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO freebies_proxies
			(id, name, scheme, host, port, username, auth_sealed, has_password, enabled,
			 last_latency_ms, last_test_at, last_error, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name=excluded.name, scheme=excluded.scheme, host=excluded.host, port=excluded.port,
			username=excluded.username, auth_sealed=excluded.auth_sealed, has_password=excluded.has_password,
			enabled=excluded.enabled, last_latency_ms=excluded.last_latency_ms, last_test_at=excluded.last_test_at,
			last_error=excluded.last_error, updated_at=excluded.updated_at`,
		p.ID, strings.TrimSpace(p.Name), p.Scheme, strings.TrimSpace(p.Host), p.Port, strings.TrimSpace(p.Username),
		p.AuthSealed, boolToInt(p.HasPassword), boolToInt(p.Enabled), p.LastLatencyMs, p.LastTestAt, p.LastError, p.CreatedAt, p.UpdatedAt,
	)
	return p, err
}

func (r *repository) deleteProxy(ctx context.Context, id string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `UPDATE freebies_vault_keys SET proxy_id = '' WHERE proxy_id = ?`, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM freebies_proxies WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}
