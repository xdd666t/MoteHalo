package trae

import (
	"encoding/json"
	"fmt"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
)

var (
	_ spi.CockpitExportCapable   = (*Plugin)(nil)
	_ spi.InstanceProcessCapable = (*Plugin)(nil)
	_ spi.TaskbarQuotaCapable    = (*Plugin)(nil)
)

func (p *Plugin) ProcessImageNames(targetVariant string) []string {
	if strings.TrimSpace(targetVariant) != "" {
		return append([]string(nil), specForVariant(targetVariant).WindowsExes...)
	}
	var all []string
	for _, v := range allTraeVariants {
		all = append(all, specForVariant(v).WindowsExes...)
	}
	return all
}

func (p *Plugin) ExportCockpitItem(acc spi.StoredAccount, rawCreds json.RawMessage) (map[string]any, bool) {
	pl := decodePayload(acc)
	var cm map[string]any
	_ = json.Unmarshal(rawCreds, &cm)
	item := map[string]any{
		"id":            acc.ID,
		"email":         acc.Identity,
		"user_id":       pl.UserID,
		"nickname":      pl.Nickname,
		"_motehalo_variant": NormalizeVariant(pl.Variant),
		"platform_id":   NormalizeVariant(pl.Variant),
		"access_token":  hostenv.FirstString(cm, "accessToken", "access_token"),
		"token_type":    spi.NonEmptyOr(pl.TokenType, "Bearer"),
		"created_at":    acc.CreatedAt / 1000,
		"last_used":     acc.LastUsedAt / 1000,
	}
	if rt := hostenv.FirstString(cm, "refreshToken", "refresh_token"); rt != "" {
		item["refresh_token"] = rt
	}
	if pl.Region != "" {
		item["region"] = pl.Region
	}
	if pl.PlanType != "" {
		item["plan_type"] = pl.PlanType
	}
	if pl.PlanResetAt > 0 {
		item["plan_reset_at"] = pl.PlanResetAt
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
			item["trae_auth_raw"] = obj
		}
	}
	if pl.UserTagRaw != "" {
		item["trae_usertag_raw"] = pl.UserTagRaw
	}
	if raw := hostenv.FirstString(cm, "deviceKeyPair"); raw != "" {
		var obj any
		if json.Unmarshal([]byte(raw), &obj) == nil {
			item["device_key_pair"] = obj
		}
	}
	return item, true
}

func (p *Plugin) FormatTaskbarQuota(base contract.TaskbarAIPlatformQuota, active spi.StoredAccount, _ spi.AccountProjection, nowMs int64) contract.TaskbarAIPlatformQuota {
	q := decodeQuota(active)
	item := base
	item.ShortName = "Trae"
	item.PrimaryLabel = "TR"
	item.PrimaryPct = -1
	item.PrimaryText = "--"
	item.SecondaryLabel = ""
	item.SecondaryPct = -1
	item.SecondaryText = spi.NonEmptyOr(item.PlanBadge, item.AccountLabel)
	item.HasAlert = false
	if q == nil {
		return item
	}
	if q.CreditsUnlimited {
		item.Unlimited = true
		item.PrimaryLabel = "TR"
		item.PrimaryPct = 100
		item.PrimaryText = "MAX"
		return item
	}
	if q.HasUsage {
		item.PrimaryPct = hostenv.ClampQuotaInt(q.RemainingPercent)
		item.PrimaryText = fmt.Sprintf("%d%%", item.PrimaryPct)
		item.HasAlert = item.PrimaryPct < 20
		resetAt := q.ResetAt
		if resetAt <= nowMs {
			resetAt = q.NextBillingAt
		}
		if resetAt > nowMs {
			item.SecondaryLabel = "RST"
			item.SecondaryText = hostenv.FormatShortResetDuration(resetAt - nowMs)
		}
	}
	return item
}

func (p *Plugin) FlushUsageCalibration() { p.calibrator.Flush() }
