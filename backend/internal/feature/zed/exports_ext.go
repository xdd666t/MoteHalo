package zed

import (
	"encoding/json"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/platformkit"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
)

func (p *Plugin) ExportCockpitItem(acc spi.StoredAccount, rawCreds json.RawMessage) (map[string]any, bool) {
	pl := decodePayload(acc)
	var cm map[string]any
	_ = json.Unmarshal(rawCreds, &cm)
	userID := spi.NonEmptyOr(hostenv.FirstString(cm, "userId", "user_id"), pl.UserID)
	accessToken := hostenv.FirstString(cm, "accessToken", "access_token")
	if userID == "" || accessToken == "" {
		return nil, false
	}
	item := map[string]any{
		"id":           acc.ID,
		"user_id":      userID,
		"github_login": spi.NonEmptyOr(pl.GitHubLogin, acc.Identity),
		"display_name": spi.NonEmptyOr(pl.DisplayName, acc.DisplayName),
		"avatar_url":   pl.AvatarURL,
		"plan_raw":     pl.PlanRaw,
		"access_token": accessToken,
		"created_at":   acc.CreatedAt / 1000,
		"last_used":    acc.LastUsedAt / 1000,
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
	q := decodeQuota(active)
	spec := platformkit.PercentTaskbarSpec{ShortName: "Zed", PrimaryLabel: "ZD"}
	if q != nil {
		spec.Unlimited = q.IsUnlimited
		spec.HasUsage = q.HasUsage
		spec.RemainingPct = float64(q.RemainingPercent)
	}
	return platformkit.FormatPercentTaskbarQuota(base, spec)
}
