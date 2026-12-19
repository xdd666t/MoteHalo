package grok

import (
	"encoding/json"
	"fmt"
	"runtime"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
)

func grokProcessNames() []string {
	if runtime.GOOS == "windows" {
		return []string{"grok.exe"}
	}
	return []string{"grok"}
}

func (p *Plugin) ProcessImageNames(_ string) []string {
	return grokProcessNames()
}

func (p *Plugin) ExportCockpitItem(acc spi.StoredAccount, rawCreds json.RawMessage) (map[string]any, bool) {
	pl := decodePayload(acc)
	var cm map[string]any
	_ = json.Unmarshal(rawCreds, &cm)
	item := map[string]any{
		"id":         acc.ID,
		"email":      spi.NonEmptyOr(pl.Email, acc.Identity),
		"auth_mode":  spi.NonEmptyOr(pl.AuthMode, AuthModeOAuth),
		"plan_type":  pl.PlanType,
		"created_at": acc.CreatedAt,
		"last_used":  acc.LastUsedAt,
	}
	if pl.AuthMode == AuthModeAPIKey {
		key := hostenv.FirstString(cm, "apiKey", "api_key")
		if key == "" {
			return nil, false
		}
		item["api_key"] = key
		if pl.APIBaseURL != "" {
			item["api_base_url"] = pl.APIBaseURL
		}
		if pl.APIModel != "" {
			item["api_model"] = pl.APIModel
		}
	} else {
		tok := hostenv.FirstString(cm, "accessToken", "access_token", "key")
		rt := hostenv.FirstString(cm, "refreshToken", "refresh_token")
		if tok == "" && rt == "" {
			return nil, false
		}
		item["access_token"] = tok
		if rt != "" {
			item["refresh_token"] = rt
		}
		if pl.UserID != "" {
			item["user_id"] = pl.UserID
		}
		if pl.PrincipalID != "" {
			item["principal_id"] = pl.PrincipalID
		}
		if pl.OIDCIssuer != "" {
			item["oidc_issuer"] = pl.OIDCIssuer
		}
		if pl.OIDCClientID != "" {
			item["oidc_client_id"] = pl.OIDCClientID
		}
		if pl.ExpiresAt > 0 {
			item["expires_at"] = pl.ExpiresAt
		}
	}
	if len(acc.Tags) > 0 {
		item["tags"] = acc.Tags
	}
	if acc.Notes != "" {
		item["notes"] = acc.Notes
	}
	return item, true
}

func (p *Plugin) FormatTaskbarQuota(base contract.TaskbarAIPlatformQuota, active spi.StoredAccount, _ spi.AccountProjection, _ int64) contract.TaskbarAIPlatformQuota {
	pl := decodePayload(active)
	q := decodeQuota(active)
	item := base
	item.ShortName = "Grok"
	item.PrimaryLabel = "GK"
	item.PrimaryPct = -1
	item.PrimaryText = "--"
	item.SecondaryLabel = ""
	item.SecondaryPct = -1
	item.SecondaryText = item.AccountLabel
	item.HasAlert = false
	if pl.AuthMode == AuthModeAPIKey {
		item.PrimaryPct = 100
		item.PrimaryText = "KEY"
		return item
	}
	if q != nil && q.HasUsage {
		item.PrimaryPct = hostenv.ClampQuotaInt(q.RemainingPercent)
		item.PrimaryText = fmt.Sprintf("%d%%", item.PrimaryPct)
		item.HasAlert = item.PrimaryPct < 20
	}
	return item
}
