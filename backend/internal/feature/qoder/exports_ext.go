package qoder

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
		return append([]string(nil), specForChannel(targetVariant).WindowsExes...)
	}
	var all []string
	for _, ch := range allQoderChannels {
		all = append(all, specForChannel(ch).WindowsExes...)
	}
	return all
}

func (p *Plugin) ExportCockpitItem(acc spi.StoredAccount, rawCreds json.RawMessage) (map[string]any, bool) {
	pl := decodePayload(acc)
	var cm map[string]any
	_ = json.Unmarshal(rawCreds, &cm)
	ch := NormalizeChannel(pl.Channel)
	item := map[string]any{
		"id":            acc.ID,
		"email":         acc.Identity,
		"user_id":       pl.UserID,
		"display_name":  pl.DisplayName,
		"_motehalo_channel": ch,
		"channel":       ch,
		"login_source":  ch,
		"access_token":  hostenv.FirstString(cm, "accessToken", "access_token"),
		"created_at":    acc.CreatedAt / 1000,
		"last_used":     acc.LastUsedAt / 1000,
	}
	if rt := hostenv.FirstString(cm, "refreshToken", "refresh_token"); rt != "" {
		item["refresh_token"] = rt
	}
	if pl.PlanType != "" {
		item["plan_type"] = pl.PlanType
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
	if raw := hostenv.FirstString(cm, "userInfoRaw"); raw != "" {
		var obj any
		if json.Unmarshal([]byte(raw), &obj) == nil {
			item["auth_user_info_raw"] = obj
		}
	}
	if raw := hostenv.FirstString(cm, "userPlanRaw"); raw != "" {
		var obj any
		if json.Unmarshal([]byte(raw), &obj) == nil {
			item["auth_user_plan_raw"] = obj
		}
	}
	return item, true
}

func (p *Plugin) FormatTaskbarQuota(base contract.TaskbarAIPlatformQuota, active spi.StoredAccount, _ spi.AccountProjection, nowMs int64) contract.TaskbarAIPlatformQuota {
	q := decodeQuota(active)
	item := base
	item.ShortName = "Qoder"
	item.PrimaryLabel = "QD"
	item.PrimaryPct = -1
	item.PrimaryText = "--"
	item.SecondaryLabel = ""
	item.SecondaryPct = -1
	item.SecondaryText = spi.NonEmptyOr(item.PlanBadge, item.AccountLabel)
	item.HasAlert = false
	if q != nil && q.HasUsage {
		item.PrimaryPct = hostenv.ClampQuotaInt(q.RemainingPercent)
		item.PrimaryText = fmt.Sprintf("%d%%", item.PrimaryPct)
		item.HasAlert = item.PrimaryPct < 20
		if q.ExpiresAt > nowMs {
			item.SecondaryLabel = "EXP"
			item.SecondaryText = hostenv.FormatShortResetDuration(q.ExpiresAt - nowMs)
		}
	}
	return item
}

func (p *Plugin) FlushUsageCalibration() { p.calibrator.Flush() }
