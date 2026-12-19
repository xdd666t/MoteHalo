package workbuddy

import (
	"encoding/json"
	"math"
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
		return specForPartition(targetVariant).ExeNames
	}
	return []string{"WorkBuddy.exe", "WorkBuddy-app.exe", "WorkBuddyAI.exe", "WorkBuddyAI-app.exe"}
}

func (p *Plugin) ExportCockpitItem(acc spi.StoredAccount, rawCreds json.RawMessage) (map[string]any, bool) {
	pl := decodePayload(acc)
	var cm map[string]any
	_ = json.Unmarshal(rawCreds, &cm)
	item := map[string]any{
		"id":           acc.ID,
		"partition":    pl.Partition,
		"email":        acc.Identity,
		"access_token": hostenv.FirstString(cm, "accessToken", "access_token"),
		"token_type":   spi.NonEmptyOr(pl.TokenType, "Bearer"),
		"created_at":   acc.CreatedAt / 1000,
		"last_used":    acc.LastUsedAt / 1000,
	}
	if pl.UID != "" {
		item["uid"] = pl.UID
	}
	if pl.Nickname != "" {
		item["nickname"] = pl.Nickname
	}
	if pl.EnterpriseID != "" {
		item["enterprise_id"] = pl.EnterpriseID
	}
	if pl.EnterpriseName != "" {
		item["enterprise_name"] = pl.EnterpriseName
	}
	if rt := hostenv.FirstString(cm, "refreshToken", "refresh_token"); rt != "" {
		item["refresh_token"] = rt
	}
	if pl.ExpiresAt > 0 {
		item["expires_at"] = pl.ExpiresAt
	}
	if pl.Domain != "" {
		item["domain"] = pl.Domain
	}
	if pl.PaymentType != "" {
		item["payment_type"] = pl.PaymentType
	}
	if q := decodeQuota(acc); q != nil && q.PlanBadge != "" {
		item["plan_type"] = q.PlanBadge
	}
	if len(acc.Tags) > 0 {
		item["tags"] = acc.Tags
	}
	if acc.Notes != "" {
		item["notes"] = acc.Notes
	}
	if acc.LastSwitchedAt > 0 {
		item["last_switched_at"] = acc.LastSwitchedAt / 1000
	}
	if acc.LastRefreshedAt > 0 {
		item["usage_updated_at"] = acc.LastRefreshedAt / 1000
	}
	if raw := hostenv.FirstString(cm, "authRaw"); raw != "" {
		var obj any
		if json.Unmarshal([]byte(raw), &obj) == nil {
			item["auth_raw"] = obj
		}
	}
	return item, true
}

func (p *Plugin) FormatTaskbarQuota(base contract.TaskbarAIPlatformQuota, active spi.StoredAccount, _ spi.AccountProjection, _ int64) contract.TaskbarAIPlatformQuota {
	q := decodeQuota(active)
	item := base
	item.ShortName = "WB"
	item.PrimaryLabel = "PT"
	item.PrimaryPct = -1
	item.PrimaryText = "--"
	item.SecondaryLabel = "WB"
	item.SecondaryPct = -1
	item.SecondaryText = item.AccountLabel
	item.HasAlert = false
	if q == nil {
		return item
	}
	if badge := strings.ToUpper(strings.TrimSpace(q.PlanLabel)); badge != "" {
		item.PlanBadge = badge
	}
	if q.Unlimited {
		item.Unlimited = true
		item.PrimaryLabel = "WB"
		item.PrimaryPct = 100
		item.PrimaryText = "MAX"
		item.SecondaryLabel = ""
		item.SecondaryText = spi.NonEmptyOr(item.PlanBadge, "PRO")
		return item
	}
	if q.HasTotalLeft {
		item.PrimaryLabel = "PT"
		item.PrimaryText = hostenv.FormatCompactCredits(q.TotalLeft)
		switch {
		case q.TotalLeft <= 0:
			item.PrimaryPct = 0
			item.HasAlert = true
		case q.TotalLeft < 200:
			item.PrimaryPct = int(math.Round(math.Min(100, q.TotalLeft/2)))
			item.HasAlert = q.TotalLeft < 50
		default:
			item.PrimaryPct = 85
		}
		if q.Expiring24h > 0 {
			item.SecondaryLabel = "24h"
			item.SecondaryText = hostenv.FormatCompactCredits(q.Expiring24h)
		} else {
			item.SecondaryLabel = ""
			item.SecondaryText = spi.NonEmptyOr(item.PlanBadge, item.AccountLabel)
		}
	}
	return item
}

func (p *Plugin) FlushUsageCalibration() { p.calibrator.Flush() }
