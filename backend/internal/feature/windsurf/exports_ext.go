package windsurf

import (
	"encoding/json"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/platformkit"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
)

func (p *Plugin) ProcessImageNames(_ string) []string {
	return []string{"Windsurf.exe", "Devin.exe"}
}

func (p *Plugin) ExportCockpitItem(acc spi.StoredAccount, rawCreds json.RawMessage) (map[string]any, bool) {
	pl := decodePayload(acc)
	var cm map[string]any
	_ = json.Unmarshal(rawCreds, &cm)
	item := map[string]any{
		"id":                      acc.ID,
		"github_login":            spi.NonEmptyOr(pl.Name, acc.DisplayName),
		"github_email":            spi.NonEmptyOr(pl.Email, acc.Identity),
		"copilot_plan":            pl.PlanName,
		"windsurf_api_key":        hostenv.FirstString(cm, "apiKey", "windsurf_api_key"),
		"windsurf_api_server_url": pl.APIServerURL,
		"windsurf_auth_token":     hostenv.FirstString(cm, "authToken", "windsurf_auth_token"),
		"windsurf_token_type":     pl.TokenType,
		"created_at":              acc.CreatedAt / 1000,
		"last_used":               acc.LastUsedAt / 1000,
	}
	if v := hostenv.FirstString(cm, "devinAuth1Token"); v != "" {
		item["devin_auth1_token"] = v
	}
	if v := hostenv.FirstString(cm, "devinSessionToken"); v != "" {
		item["devin_session_token"] = v
	}
	if v := hostenv.FirstString(cm, "devinUserStatusProtoB64"); v != "" {
		item["devin_user_status_proto_b64"] = v
	}
	if pl.DevinAcctID != "" {
		item["devin_account_id"] = pl.DevinAcctID
	}
	if pl.DevinOrgID != "" {
		item["devin_org_id"] = pl.DevinOrgID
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
	spec := platformkit.PercentTaskbarSpec{ShortName: "Windsurf", PrimaryLabel: "WS"}
	if q != nil {
		spec.Unlimited = q.IsUnlimited
		spec.HasUsage = q.HasUsage
		spec.RemainingPct = float64(q.RemainingPercent)
	}
	return platformkit.FormatPercentTaskbarQuota(base, spec)
}
