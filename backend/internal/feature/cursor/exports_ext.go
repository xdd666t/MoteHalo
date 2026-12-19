package cursor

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
	return []string{"Cursor.exe"}
}

func (p *Plugin) ExportCockpitItem(acc spi.StoredAccount, rawCreds json.RawMessage) (map[string]any, bool) {
	pl := decodePayload(acc)
	var cm map[string]any
	_ = json.Unmarshal(rawCreds, &cm)
	item := map[string]any{
		"id":                 acc.ID,
		"email":              acc.Identity,
		"auth_id":            pl.AuthID,
		"name":               pl.Name,
		"membership_type":    pl.MembershipType,
		"subscription_status": pl.SubscriptionStatus,
		"sign_up_type":       pl.SignUpType,
		"access_token":       hostenv.FirstString(cm, "accessToken", "access_token"),
		"created_at":         acc.CreatedAt / 1000,
		"last_used":          acc.LastUsedAt / 1000,
	}
	if rt := hostenv.FirstString(cm, "refreshToken", "refresh_token"); rt != "" {
		item["refresh_token"] = rt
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
			item["cursor_auth_raw"] = obj
		}
	}
	return item, true
}

func (p *Plugin) FormatTaskbarQuota(base contract.TaskbarAIPlatformQuota, active spi.StoredAccount, _ spi.AccountProjection, _ int64) contract.TaskbarAIPlatformQuota {
	q := decodeQuota(active)
	spec := platformkit.PercentTaskbarSpec{ShortName: "Cursor", PrimaryLabel: "CR"}
	if q != nil {
		spec.Unlimited = q.IsUnlimited
		spec.HasUsage = q.HasUsage
		spec.RemainingPct = float64(q.RemainingPercent)
	}
	return platformkit.FormatPercentTaskbarQuota(base, spec)
}
