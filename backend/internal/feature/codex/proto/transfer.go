package proto

import (
	"encoding/json"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

func NormalizeRawImportToken(raw map[string]any, isCodexHint bool) map[string]any {
	rawTok := hostenv.FirstString(raw, "raw_token")
	if rawTok == "" {
		return raw
	}
	if strings.HasPrefix(rawTok, "sk-") {
		return map[string]any{"auth_mode": "apikey", "OPENAI_API_KEY": rawTok}
	}
	if hostenv.DecodeJWTPayload(rawTok) != nil {
		return map[string]any{"access_token": rawTok}
	}
	if isCodexHint {
		return map[string]any{"refresh_token": rawTok}
	}
	return raw
}

func ExtractImportOAuthTokens(raw map[string]any) (access, refresh, idTok, accHint string) {
	access = hostenv.FirstString(raw, "access_token", "accessToken", "personal_access_token")
	refresh = hostenv.FirstString(raw, "refresh_token", "refreshToken")
	idTok = hostenv.FirstString(raw, "id_token", "idToken")
	accHint = hostenv.FirstString(raw, "account_id", "accountId", "chatgpt_account_id")
	if tokMap, _ := raw["tokens"].(map[string]any); tokMap != nil {
		access = spi.NonEmptyOr(access, hostenv.FirstString(tokMap, "access_token", "accessToken"))
		refresh = spi.NonEmptyOr(refresh, hostenv.FirstString(tokMap, "refresh_token", "refreshToken"))
		idTok = spi.NonEmptyOr(idTok, hostenv.FirstString(tokMap, "id_token", "idToken"))
		accHint = spi.NonEmptyOr(accHint, hostenv.FirstString(tokMap, "account_id", "accountId", "chatgpt_account_id"))
	}
	return access, refresh, idTok, accHint
}

func ParseImportedQuota(raw any) *Quota {
	m, ok := raw.(map[string]any)
	if !ok || len(m) == 0 {
		return nil
	}
	q := &Quota{UpdatedAt: time.Now().UnixMilli()}
	if v, ok := hostenv.JSONInt64Field(m, "hourly_percentage", "hourlyPercentage"); ok {
		q.HourlyPercentage = hostenv.ClampQuotaInt(int(v))
		q.HourlyPresent = true
	}
	if v, ok := hostenv.JSONInt64Field(m, "hourly_reset_time", "hourlyResetAt"); ok && v > 0 {
		q.HourlyResetAt = hostenv.ParseTimestampMs(v)
	}
	if v, ok := hostenv.JSONInt64Field(m, "hourly_window_minutes", "hourlyWindowMinutes"); ok && v > 0 {
		q.HourlyWindowMinutes = v
	}
	if b, ok := hostenv.ParseJSONBool(m, "hourly_window_present", "hourlyPresent"); ok {
		q.HourlyPresent = b
	}
	if v, ok := hostenv.JSONInt64Field(m, "weekly_percentage", "weeklyPercentage"); ok {
		q.WeeklyPercentage = hostenv.ClampQuotaInt(int(v))
		q.WeeklyPresent = true
	}
	if v, ok := hostenv.JSONInt64Field(m, "weekly_reset_time", "weeklyResetAt"); ok && v > 0 {
		q.WeeklyResetAt = hostenv.ParseTimestampMs(v)
	}
	if v, ok := hostenv.JSONInt64Field(m, "weekly_window_minutes", "weeklyWindowMinutes"); ok && v > 0 {
		q.WeeklyWindowMinutes = v
	}
	if b, ok := hostenv.ParseJSONBool(m, "weekly_window_present", "weeklyPresent"); ok {
		q.WeeklyPresent = b
	}
	if v, ok := hostenv.JSONInt64Field(m, "reset_credits_available", "resetCreditsAvailable"); ok && v > 0 {
		q.ResetCreditsAvailable = int(v)
	}
	if !q.HourlyPresent && !q.WeeklyPresent {
		return nil
	}
	return q
}

func BuildCockpitExportItem(acc spi.StoredAccount, rawCreds json.RawMessage) map[string]any {
	pl := DecodePayload(acc)
	q := DecodeQuota(acc)
	var cm map[string]any
	_ = json.Unmarshal(rawCreds, &cm)
	item := map[string]any{
		"id":         acc.ID,
		"email":      acc.Identity,
		"auth_mode":  spi.NonEmptyOr(pl.AuthMode, "oauth"),
		"plan_type":  pl.PlanType,
		"created_at": acc.CreatedAt / 1000,
		"last_used":  acc.LastUsedAt / 1000,
	}
	setOptionalExportStrings(item, acc, pl)
	setOptionalExportTimestamps(item, acc, pl)
	if strings.EqualFold(pl.AuthMode, "apikey") {
		item["openai_api_key"] = hostenv.FirstString(cm, "apiKey", "openai_api_key")
		if pl.APIBaseURL != "" {
			item["api_base_url"] = pl.APIBaseURL
		}
		if pl.APIModel != "" {
			item["model"] = pl.APIModel
		}
	} else {
		item["tokens"] = map[string]any{
			"id_token":      hostenv.FirstString(cm, "idToken", "id_token"),
			"access_token":  hostenv.FirstString(cm, "accessToken", "access_token"),
			"refresh_token": hostenv.FirstString(cm, "refreshToken", "refresh_token"),
		}
	}
	if q != nil {
		item["quota"] = map[string]any{
			"hourly_percentage":       q.HourlyPercentage,
			"hourly_reset_time":       q.HourlyResetAt / 1000,
			"hourly_window_minutes":   q.HourlyWindowMinutes,
			"hourly_window_present":   q.HourlyPresent,
			"weekly_percentage":       q.WeeklyPercentage,
			"weekly_reset_time":       q.WeeklyResetAt / 1000,
			"weekly_window_minutes":   q.WeeklyWindowMinutes,
			"weekly_window_present":   q.WeeklyPresent,
			"reset_credits_available": q.ResetCreditsAvailable,
		}
	}
	return item
}

func setOptionalExportStrings(item map[string]any, acc spi.StoredAccount, pl Payload) {
	for k, v := range map[string]string{
		"account_name":              pl.AccountName,
		"account_structure":         pl.AccountStructure,
		"subscription_active_until": pl.SubscriptionActiveUntil,
		"account_id":                pl.AccountID,
		"organization_id":           pl.OrganizationID,
		"user_id":                   pl.UserID,
		"account_note":              acc.Notes,
	} {
		if v != "" {
			item[k] = v
		}
	}
	if len(acc.Tags) > 0 {
		item["tags"] = acc.Tags
	}
}

func setOptionalExportTimestamps(item map[string]any, acc spi.StoredAccount, pl Payload) {
	if acc.LastSwitchedAt > 0 {
		item["last_switched_at"] = acc.LastSwitchedAt / 1000
	}
	if acc.LastRefreshedAt > 0 {
		item["usage_updated_at"] = acc.LastRefreshedAt / 1000
	}
	if pl.TokenGeneration > 0 {
		item["token_generation"] = pl.TokenGeneration
	}
	if pl.TokenUpdatedAt > 0 {
		item["token_updated_at"] = pl.TokenUpdatedAt
	}
}
