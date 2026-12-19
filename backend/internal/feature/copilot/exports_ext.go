package copilot

import (
	"encoding/json"
	"fmt"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
)

func (p *Plugin) ProcessImageNames(_ string) []string {
	return []string{"Code.exe"}
}

func (p *Plugin) ExportCockpitItem(acc spi.StoredAccount, rawCreds json.RawMessage) (map[string]any, bool) {
	pl := decodePayload(acc)
	var cm map[string]any
	_ = json.Unmarshal(rawCreds, &cm)
	item := map[string]any{
		"id":                  acc.ID,
		"github_login":        spi.NonEmptyOr(pl.GitHubLogin, acc.DisplayName),
		"github_id":           pl.GitHubID,
		"github_name":         pl.GitHubName,
		"github_email":        spi.NonEmptyOr(pl.GitHubEmail, acc.Identity),
		"github_access_token": hostenv.FirstString(cm, "githubAccessToken", "github_access_token"),
		"github_token_type":   pl.TokenType,
		"github_scope":        pl.Scope,
		"copilot_token":       hostenv.FirstString(cm, "copilotToken", "copilot_token"),
		"copilot_plan":        pl.CopilotPlan,
		"created_at":          acc.CreatedAt / 1000,
		"last_used":           acc.LastUsedAt / 1000,
	}
	if pl.ChatEnabled != nil {
		item["copilot_chat_enabled"] = *pl.ChatEnabled
	}
	if pl.TokenBasedBilling != nil {
		item["copilot_token_based_billing"] = *pl.TokenBasedBilling
	}
	if len(acc.Tags) > 0 {
		item["tags"] = acc.Tags
	}
	if acc.Notes != "" {
		item["notes"] = acc.Notes
	}
	if v, ok := cm["quotaSnapshotsRaw"]; ok && v != nil {
		item["copilot_quota_snapshots"] = v
	}
	if v, ok := cm["limitedQuotasRaw"]; ok && v != nil {
		item["copilot_limited_user_quotas"] = v
	}
	if r := hostenv.FirstString(cm, "quotaResetDateRaw"); r != "" {
		item["copilot_quota_reset_date"] = r
	}
	return item, true
}

func (p *Plugin) FormatTaskbarQuota(base contract.TaskbarAIPlatformQuota, active spi.StoredAccount, _ spi.AccountProjection, _ int64) contract.TaskbarAIPlatformQuota {
	q := decodeQuota(active)
	item := base
	item.ShortName = "Copilot"
	item.PrimaryLabel = "GH"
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
	if q.Premium.HasData {
		item.PrimaryLabel = "PRO"
		item.PrimaryPct = hostenv.ClampQuotaInt(q.Premium.Percentage)
		item.PrimaryText = fmt.Sprintf("%d%%", item.PrimaryPct)
		item.HasAlert = item.PrimaryPct < 20
	} else if q.HasUsage {
		item.PrimaryPct = hostenv.ClampQuotaInt(q.RemainingPercent)
		item.PrimaryText = fmt.Sprintf("%d%%", item.PrimaryPct)
		item.HasAlert = item.PrimaryPct < 20
	}
	if q.Chat.HasData && !q.Chat.Unlimited {
		item.SecondaryLabel = "CHT"
		item.SecondaryPct = hostenv.ClampQuotaInt(q.Chat.Percentage)
		item.SecondaryText = fmt.Sprintf("%d%%", item.SecondaryPct)
	}
	return item
}
