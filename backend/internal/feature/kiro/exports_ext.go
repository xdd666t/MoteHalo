package kiro

import (
	"encoding/json"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/platformkit"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
)

var (
	_ spi.CockpitExportCapable   = (*Plugin)(nil)
	_ spi.InstanceProcessCapable = (*Plugin)(nil)
	_ spi.TaskbarQuotaCapable    = (*Plugin)(nil)
)

func (p *Plugin) ProcessImageNames(_ string) []string {
	return []string{"Kiro.exe"}
}

func (p *Plugin) ExportCockpitItem(acc spi.StoredAccount, rawCreds json.RawMessage) (map[string]any, bool) {
	pl := decodePayload(acc)
	var cm map[string]any
	_ = json.Unmarshal(rawCreds, &cm)
	item := map[string]any{
		"id":             acc.ID,
		"email":          acc.Identity,
		"user_id":        pl.UserID,
		"login_provider": pl.LoginProvider,
		"auth_method":    pl.AuthMethod,
		"idc_region":     pl.IDCRegion,
		"issuer_url":     pl.IssuerURL,
		"client_id":      pl.ClientID,
		"client_id_hash": pl.ClientIDHash,
		"token_type":     spi.NonEmptyOr(pl.TokenType, "Bearer"),
		"access_token":   hostenv.FirstString(cm, "accessToken", "access_token"),
		"refresh_token":  hostenv.FirstString(cm, "refreshToken", "refresh_token"),
		"created_at":     acc.CreatedAt / 1000,
		"last_used":      acc.LastUsedAt / 1000,
	}
	if cs := hostenv.FirstString(cm, "clientSecret", "client_secret"); cs != "" {
		item["client_secret"] = cs
	}
	if pl.Scopes != "" {
		item["scopes"] = pl.Scopes
	}
	if pl.LoginHint != "" {
		item["login_hint"] = pl.LoginHint
	}
	if pl.ExpiresAt > 0 {
		item["expires_at"] = pl.ExpiresAt
	}
	if len(acc.Tags) > 0 {
		item["tags"] = acc.Tags
	}
	if acc.Notes != "" {
		item["notes"] = acc.Notes
	}
	if raw := hostenv.FirstString(cm, "authRaw"); raw != "" {
		var obj any
		if json.Unmarshal([]byte(raw), &obj) == nil {
			item["kiro_auth_token_raw"] = obj
		}
	}
	return item, true
}

func (p *Plugin) FormatTaskbarQuota(base contract.TaskbarAIPlatformQuota, active spi.StoredAccount, _ spi.AccountProjection, _ int64) contract.TaskbarAIPlatformQuota {
	q := decodeQuota(active)
	spec := platformkit.PercentTaskbarSpec{ShortName: "Kiro", PrimaryLabel: "KR"}
	if q != nil && q.HasCredits {
		spec.HasUsage = true
		spec.RemainingPct = float64(q.RemainingPercent)
	}
	return platformkit.FormatPercentTaskbarQuota(base, spec)
}
