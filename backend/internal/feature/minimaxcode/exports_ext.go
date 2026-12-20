package minimaxcode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
)

func (p *Plugin) ProcessImageNames(_ string) []string {
	return minimaxProcessNames()
}

func (p *Plugin) ImportAliases() []string {
	return []string{"minimaxcode", "minimax_code"}
}

func (p *Plugin) CockpitGroupConfigKeys() []string {
	return []string{"minimax_code_groups", "minimaxcode_groups"}
}

func (p *Plugin) DedupeImportKey(cmd spi.UpsertAccountCmd) string {
	pl, _ := hostenv.UnmarshalJSON[Payload](cmd.Payload)
	reg := NormalizeRegion(spi.NonEmptyOr(pl.Region, cmd.PartitionKey))
	return strings.ToLower(reg + ":" + spi.NonEmptyOr(pl.UID, spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(cmd.Identity, cmd.ID))))
}

func (p *Plugin) SanitizeExportAccount(acc spi.PortableAccount, _ string) spi.PortableAccount {
	return acc
}

func (p *Plugin) ClaimImportItem(raw map[string]any, hint string) (spi.UpsertAccountCmd, bool, error) {
	lowHint := strings.ToLower(strings.TrimSpace(hint))
	accessTok := hostenv.FirstString(raw, "access_token", "accessToken")
	if accessTok == "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	if hostenv.FirstString(raw, "github_access_token", "windsurf_api_key", "devin_auth1_token", "oidc_client_id", "zcode_jwt_token", "dosage_notify_code") != "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	if lowHint != "" && lowHint != "minimaxcode" && lowHint != "minimax_code" && lowHint != "auto" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	if lowHint == "auto" {
		authFile := hostenv.FirstString(raw, "auth_file", "authFile")
		id := strings.ToLower(hostenv.FirstString(raw, "id"))
		if !strings.Contains(strings.ToLower(authFile), "minimax") && !strings.HasPrefix(id, "minimax") {
			return spi.UpsertAccountCmd{}, false, nil
		}
	}

	region := NormalizeRegion(hostenv.FirstString(raw, "region", "partition", "partitionKey"))
	pl := Payload{
		Region:    region,
		Email:     hostenv.FirstString(raw, "email"),
		UID:       hostenv.FirstString(raw, "uid"),
		Nickname:  hostenv.FirstString(raw, "nickname"),
		TokenType: spi.NonEmptyOr(hostenv.FirstString(raw, "token_type", "tokenType"), "Bearer"),
		AuthFile:  hostenv.FirstString(raw, "auth_file", "authFile"),
		PlanType:  hostenv.FirstString(raw, "plan_type", "planType"),
	}
	if expMs := hostenv.ParseTimestampMs(raw["expires_at"]); expMs > 0 {
		pl.ExpiresAt = expMs
	}
	identity := spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(pl.UID, region+"_"+spi.RandomHex(4))))
	idSeed := spi.NonEmptyOr(hostenv.FirstString(raw, "id"), accountIDFromSeed(region+":"+spi.NonEmptyOr(pl.UID, identity)))
	return spi.UpsertAccountCmd{
		ID:                idSeed,
		Platform:          PlatformID,
		PartitionKey:      region,
		Identity:          identity,
		DisplayName:       spi.NonEmptyOr(pl.Nickname, identity),
		Tags:              hostenv.ExtractStringSlice(raw, "tags"),
		Notes:             hostenv.FirstString(raw, "notes"),
		CredentialsSealed: p.sealCredentials(Credentials{AccessToken: accessTok, RefreshToken: hostenv.FirstString(raw, "refresh_token", "refreshToken")}),
		Payload:           hostenv.MustMarshalJSON(pl),
		ImportRefKeys:     []string{pl.UID, pl.Email, hostenv.FirstString(raw, "id")},
		CreatedAt:         hostenv.ParseTimestampMs(raw["created_at"]),
		LastUsedAt:        hostenv.ParseTimestampMs(raw["last_used"]),
	}, true, nil
}

func (p *Plugin) ExportCockpitItem(acc spi.StoredAccount, rawCreds json.RawMessage) (map[string]any, bool) {
	pl := decodePayload(acc)
	var cm map[string]any
	_ = json.Unmarshal(rawCreds, &cm)
	at := hostenv.FirstString(cm, "accessToken", "access_token")
	if at == "" {
		return nil, false
	}
	item := map[string]any{
		"id":            acc.ID,
		"email":         spi.NonEmptyOr(pl.Email, acc.Identity),
		"uid":           pl.UID,
		"nickname":      pl.Nickname,
		"access_token":  at,
		"refresh_token": hostenv.FirstString(cm, "refreshToken", "refresh_token"),
		"token_type":    spi.NonEmptyOr(pl.TokenType, "Bearer"),
		"region":        pl.Region,
		"plan_type":     pl.PlanType,
		"created_at":    acc.CreatedAt / 1000,
		"last_used":     acc.LastUsedAt / 1000,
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
	return item, true
}

func (p *Plugin) FormatTaskbarQuota(base contract.TaskbarAIPlatformQuota, active spi.StoredAccount, _ spi.AccountProjection, _ int64) contract.TaskbarAIPlatformQuota {
	pl := decodePayload(active)
	q := decodeQuota(active)
	item := base
	item.ShortName = "MiniMax"
	if pl.Region == PartitionEN {
		item.PrimaryLabel = "EN"
	} else {
		item.PrimaryLabel = "CN"
	}
	item.PrimaryPct = -1
	item.PrimaryText = "--"
	item.SecondaryLabel = ""
	item.SecondaryPct = -1
	item.SecondaryText = item.AccountLabel
	item.HasAlert = false
	if q != nil && q.HasUsage {
		item.PrimaryPct = hostenv.ClampQuotaInt(q.RemainingPercent)
		item.PrimaryText = fmt.Sprintf("%d%%", item.PrimaryPct)
		item.HasAlert = item.PrimaryPct < 20
	}
	return item
}

func extractMinimaxJSONItems(trimmed string) ([]map[string]any, bool) {
	var root any
	if json.Unmarshal([]byte(trimmed), &root) != nil {
		return nil, false
	}
	var rawList []any
	switch v := root.(type) {
	case []any:
		rawList = v
	case map[string]any:
		if arr, ok := v["accounts"].([]any); ok {
			rawList = arr
		} else {
			return []map[string]any{v}, true
		}
	default:
		return nil, true
	}
	items := make([]map[string]any, 0, len(rawList))
	for _, it := range rawList {
		if m, ok := it.(map[string]any); ok {
			items = append(items, m)
		}
	}
	return items, true
}

func (p *Plugin) ImportTokens(ctx context.Context, text, partitionKey string) (int, int, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0, 0, errors.New(i18n.T("minimaxcode.pastePrompt"))
	}
	region := NormalizeRegion(partitionKey)
	var cmds []spi.UpsertAccountCmd
	if items, isJSON := extractMinimaxJSONItems(trimmed); isJSON {
		for _, m := range items {
			if cmd, claimed, _ := p.ClaimImportItem(m, PlatformID); claimed {
				cmds = append(cmds, cmd)
			}
		}
	} else {
		cmds = p.buildMinimaxLineTokenCmds(ctx, trimmed, region)
	}
	if len(cmds) == 0 {
		return 0, 0, errors.New(i18n.T("minimaxcode.noImportableAccount"))
	}
	existing := map[string]bool{}
	accs, _ := p.svc.Store.ListAccounts(ctx)
	for _, a := range accs {
		existing[a.ID] = true
	}
	added, updated := 0, 0
	for _, cmd := range cmds {
		if existing[cmd.ID] {
			updated++
		} else {
			added++
		}
		if _, _, err := p.svc.Store.UpsertAccount(ctx, cmd); err != nil {
			return added, updated, err
		}
	}
	return added, updated, nil
}

func (p *Plugin) buildMinimaxLineTokenCmds(ctx context.Context, trimmed, region string) []spi.UpsertAccountCmd {
	var cmds []spi.UpsertAccountCmd
	for _, line := range strings.Split(trimmed, "\n") {
		tok := strings.TrimSpace(line)
		if tok == "" {
			continue
		}
		uid, nick, email, _ := p.fetchUserInfo(ctx, tok, region)
		identity := spi.NonEmptyOr(email, spi.NonEmptyOr(nick, spi.NonEmptyOr(uid, region+"_tok_"+spi.RandomHex(3))))
		pl := Payload{Region: region, Email: email, UID: uid, Nickname: nick, TokenType: "Bearer"}
		var quotaRaw json.RawMessage
		if q, qErr := p.fetchQuota(ctx, tok, region); qErr == nil {
			pl.PlanType = q.Plan
			quotaRaw = hostenv.MustMarshalJSON(q)
		}
		cmds = append(cmds, spi.UpsertAccountCmd{
			ID:                accountIDFromSeed(region + ":" + spi.NonEmptyOr(uid, identity)),
			Platform:          PlatformID, PartitionKey: region, Identity: identity, DisplayName: spi.NonEmptyOr(nick, identity),
			CredentialsSealed: p.sealCredentials(Credentials{AccessToken: tok}),
			Payload:           hostenv.MustMarshalJSON(pl), Quota: quotaRaw, LastRefreshedAt: time.Now().UnixMilli(),
		})
	}
	return cmds
}
