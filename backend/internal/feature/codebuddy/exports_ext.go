package codebuddy

import (
	"encoding/json"
	"fmt"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
)

func (p *Plugin) ProcessImageNames(targetVariant string) []string {
	if targetVariant != "" {
		return specForPartition(targetVariant).WindowsExes
	}
	return []string{"CodeBuddy CN.exe", "CodeBuddyCN.exe", "CodeBuddy.exe"}
}

func (p *Plugin) ExportCockpitItem(acc spi.StoredAccount, rawCreds json.RawMessage) (map[string]any, bool) {
	pl := decodePayload(acc)
	var cm map[string]any
	_ = json.Unmarshal(rawCreds, &cm)
	accessTok := hostenv.FirstString(cm, "accessToken", "access_token")
	if accessTok == "" {
		return nil, false
	}
	item := map[string]any{
		"id":            acc.ID,
		"partition":     pl.Partition,
		"email":         spi.NonEmptyOr(pl.Email, acc.Identity),
		"uid":           pl.UID,
		"nickname":      pl.Nickname,
		"enterprise_id": pl.EnterpriseID,
		"access_token":  accessTok,
		"refresh_token": hostenv.FirstString(cm, "refreshToken", "refresh_token"),
		"domain":        pl.Domain,
		"plan_type":     pl.PlanType,
		"created_at":    acc.CreatedAt / 1000,
		"last_used":     acc.LastUsedAt / 1000,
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
	item.ShortName = "CodeBuddy"
	if specForPartition(pl.Partition).IsCN {
		item.PrimaryLabel = "CN"
	} else {
		item.PrimaryLabel = "GL"
	}
	item.PrimaryPct = -1
	item.PrimaryText = "--"
	item.SecondaryLabel = ""
	item.SecondaryPct = -1
	item.SecondaryText = item.AccountLabel
	item.HasAlert = false
	if q == nil {
		return item
	}
	if q.IsUnlimited {
		item.Unlimited = true
		item.PrimaryPct = 100
		item.PrimaryText = "MAX"
		return item
	}
	if q.HasUsage {
		item.PrimaryPct = hostenv.ClampQuotaInt(q.RemainingPercent)
		item.PrimaryText = fmt.Sprintf("%d%%", item.PrimaryPct)
		item.HasAlert = item.PrimaryPct < 20
	}
	return item
}
