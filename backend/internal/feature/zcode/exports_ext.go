package zcode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
)

func zcodeProcessNames() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{"ZCode"}
	case "linux":
		return []string{"zcode", "ZCode"}
	default:
		return []string{"ZCode.exe"}
	}
}

func (p *Plugin) ProcessImageNames(_ string) []string {
	return zcodeProcessNames()
}

func (p *Plugin) ImportAliases() []string {
	return []string{"zcode"}
}

func (p *Plugin) CockpitGroupConfigKeys() []string {
	return []string{"zcode_groups"}
}

func (p *Plugin) DedupeImportKey(cmd spi.UpsertAccountCmd) string {
	pl, _ := hostenv.UnmarshalJSON[Payload](cmd.Payload)
	prov := NormalizeProvider(spi.NonEmptyOr(pl.Provider, cmd.PartitionKey))
	return strings.ToLower(prov + ":" + pl.AuthMode + ":" + spi.NonEmptyOr(pl.UserID, spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(cmd.Identity, cmd.ID))))
}

func (p *Plugin) SanitizeExportAccount(acc spi.PortableAccount, _ string) spi.PortableAccount {
	return acc
}

func (p *Plugin) ClaimImportItem(raw map[string]any, hint string) (spi.UpsertAccountCmd, bool, error) {
	lowHint := strings.ToLower(strings.TrimSpace(hint))
	if hostenv.FirstString(raw, "github_access_token", "windsurf_api_key", "devin_auth1_token", "oidc_client_id", "dosage_notify_code") != "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	authMode := NormalizeAuthMode(hostenv.FirstString(raw, "auth_mode", "authMode"))
	zcodeJWT := hostenv.FirstString(raw, "zcode_jwt_token", "zcodeJwtToken")
	apiKey := hostenv.FirstString(raw, "api_key", "apiKey")
	accessTok := hostenv.FirstString(raw, "access_token", "accessToken")
	provRaw := hostenv.FirstString(raw, "provider", "partition", "partitionKey")

	if lowHint != "" && lowHint != "zcode" && lowHint != "auto" {
		if zcodeJWT == "" {
			return spi.UpsertAccountCmd{}, false, nil
		}
	}
	if lowHint == "auto" && zcodeJWT == "" && !strings.EqualFold(provRaw, PartitionZai) && !strings.EqualFold(provRaw, PartitionBigModel) {
		return spi.UpsertAccountCmd{}, false, nil
	}

	prov := NormalizeProvider(provRaw)
	if authMode == AuthModeAPIKey || (zcodeJWT == "" && accessTok == "" && apiKey != "") {
		if apiKey == "" {
			return spi.UpsertAccountCmd{}, false, nil
		}
		name := spi.NonEmptyOr(hostenv.FirstString(raw, "display_name", "displayName"), fmt.Sprintf("%s API Key %s", providerDisplayName(prov), maskAPIKeyHint(apiKey)))
		pl := Payload{
			Provider:    prov,
			AuthMode:    AuthModeAPIKey,
			DisplayName: name,
			PlanType:    "API Key",
			APIKeyHint:  maskAPIKeyHint(apiKey),
		}
		return spi.UpsertAccountCmd{
			ID:                spi.NonEmptyOr(hostenv.FirstString(raw, "id"), zcodeAPIKeyAccountID(prov, apiKey)),
			Platform:          PlatformID,
			PartitionKey:      prov,
			Identity:          name,
			DisplayName:       name,
			Tags:              hostenv.ExtractStringSlice(raw, "tags"),
			Notes:             hostenv.FirstString(raw, "notes"),
			CredentialsSealed: p.sealCredentials(Credentials{APIKey: apiKey}),
			Payload:           hostenv.MustMarshalJSON(pl),
			CreatedAt:         hostenv.ParseTimestampMs(raw["created_at"]),
			LastUsedAt:        hostenv.ParseTimestampMs(raw["last_used"]),
		}, true, nil
	}

	if zcodeJWT == "" || accessTok == "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	pl := Payload{
		Provider:    prov,
		AuthMode:    AuthModeOAuth,
		Email:       hostenv.FirstString(raw, "email"),
		UserID:      hostenv.FirstString(raw, "user_id", "userId"),
		DisplayName: hostenv.FirstString(raw, "display_name", "displayName"),
		AvatarURL:   hostenv.FirstString(raw, "avatar_url", "avatarUrl"),
		PlanType:    hostenv.FirstString(raw, "plan_type", "planType"),
		UserInfoRaw: raw["user_info_raw"],
	}
	if tp, ok := raw["team_plan"].(map[string]any); ok {
		org := hostenv.FirstString(tp, "organization_id", "organizationId")
		proj := hostenv.FirstString(tp, "project_id", "projectId")
		if org != "" && proj != "" {
			pl.TeamPlan = &TeamPlan{OrganizationID: org, ProjectID: proj}
		}
	}
	if pl.UserID == "" {
		pl.UserID = extractJWTSubject(zcodeJWT)
	}
	identity := spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(pl.DisplayName, spi.NonEmptyOr(pl.UserID, prov+"_"+spi.RandomHex(4))))
	return spi.UpsertAccountCmd{
		ID:           spi.NonEmptyOr(hostenv.FirstString(raw, "id"), zcodeAccountID(prov, pl.UserID, identity)),
		Platform:     PlatformID,
		PartitionKey: prov,
		Identity:     identity,
		DisplayName:  spi.NonEmptyOr(pl.DisplayName, identity),
		Tags:         hostenv.ExtractStringSlice(raw, "tags"),
		Notes:        hostenv.FirstString(raw, "notes"),
		CredentialsSealed: p.sealCredentials(Credentials{
			AccessToken:   accessTok,
			RefreshToken:  hostenv.FirstString(raw, "refresh_token", "refreshToken"),
			ZCodeJWTToken: zcodeJWT,
		}),
		Payload:       hostenv.MustMarshalJSON(pl),
		ImportRefKeys: []string{pl.UserID, pl.Email, hostenv.FirstString(raw, "id")},
		CreatedAt:     hostenv.ParseTimestampMs(raw["created_at"]),
		LastUsedAt:    hostenv.ParseTimestampMs(raw["last_used"]),
	}, true, nil
}

func (p *Plugin) ExportCockpitItem(acc spi.StoredAccount, rawCreds json.RawMessage) (map[string]any, bool) {
	pl := decodePayload(acc)
	var cm map[string]any
	_ = json.Unmarshal(rawCreds, &cm)
	item := map[string]any{
		"id":           acc.ID,
		"auth_mode":    pl.AuthMode,
		"provider":     pl.Provider,
		"email":        spi.NonEmptyOr(pl.Email, acc.Identity),
		"user_id":      pl.UserID,
		"display_name": spi.NonEmptyOr(pl.DisplayName, acc.DisplayName),
		"plan_type":    pl.PlanType,
		"created_at":   acc.CreatedAt / 1000,
		"last_used":    acc.LastUsedAt / 1000,
	}
	if pl.AuthMode == AuthModeAPIKey {
		ak := hostenv.FirstString(cm, "apiKey", "api_key")
		if ak == "" {
			return nil, false
		}
		item["api_key"] = ak
	} else {
		jwt := hostenv.FirstString(cm, "zcodeJwtToken", "zcode_jwt_token")
		at := hostenv.FirstString(cm, "accessToken", "access_token")
		if jwt == "" || at == "" {
			return nil, false
		}
		item["zcode_jwt_token"] = jwt
		item["access_token"] = at
		if rt := hostenv.FirstString(cm, "refreshToken", "refresh_token"); rt != "" {
			item["refresh_token"] = rt
		}
	}
	if pl.TeamPlan != nil {
		item["team_plan"] = map[string]any{
			"organization_id": pl.TeamPlan.OrganizationID,
			"project_id":      pl.TeamPlan.ProjectID,
		}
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
	item.ShortName = "ZCode"
	if pl.Provider == PartitionZai {
		item.PrimaryLabel = "Z.ai"
	} else {
		item.PrimaryLabel = "BM"
	}
	item.PrimaryPct = -1
	item.PrimaryText = "--"
	item.SecondaryLabel = ""
	item.SecondaryPct = -1
	item.SecondaryText = item.AccountLabel
	item.HasAlert = false
	if pl.AuthMode == AuthModeAPIKey {
		item.PrimaryText = "KEY"
		return item
	}
	if q != nil && q.HasUsage {
		item.PrimaryPct = hostenv.ClampQuotaInt(q.RemainingPercent)
		item.PrimaryText = fmt.Sprintf("%d%%", item.PrimaryPct)
		item.HasAlert = item.PrimaryPct < 20
	}
	return item
}

func (p *Plugin) AddAPIKey(ctx context.Context, apiKey, provider, label string) (string, error) {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return "", errors.New("请输入有效的 ZCode API Key")
	}
	if strings.ContainsAny(key, " \t\r\n") {
		return "", errors.New("ZCode API Key 不能包含空白字符")
	}
	prov := NormalizeProvider(provider)
	name := strings.TrimSpace(label)
	if name == "" {
		name = fmt.Sprintf("%s API Key %s", providerDisplayName(prov), maskAPIKeyHint(key))
	}
	pl := Payload{
		Provider:    prov,
		AuthMode:    AuthModeAPIKey,
		DisplayName: name,
		PlanType:    "API Key",
		APIKeyHint:  maskAPIKeyHint(key),
	}
	cmd := spi.UpsertAccountCmd{
		ID:                zcodeAPIKeyAccountID(prov, key),
		Platform:          PlatformID,
		PartitionKey:      prov,
		Identity:          name,
		DisplayName:       name,
		CredentialsSealed: p.sealCredentials(Credentials{APIKey: key}),
		Payload:           hostenv.MustMarshalJSON(pl),
		LastRefreshedAt:   time.Now().UnixMilli(),
	}
	saved, _, err := p.svc.Store.UpsertAccount(ctx, cmd)
	if err != nil {
		return "", err
	}
	return saved.ID, nil
}

func (p *Plugin) ImportTokens(ctx context.Context, text, partitionKey string) (int, int, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0, 0, errors.New("请粘贴 ZCode 导出 JSON、credentials.json 或 config.json")
	}
	cmds := p.parseZCodeImportCmds(trimmed)
	if len(cmds) == 0 {
		return 0, 0, errors.New("未识别到可导入的 ZCode 账号（支持 Cockpit JSON、credentials.json 或带 zcode_jwt_token + access_token 的对象）")
	}
	existing := map[string]bool{}
	accs, _ := p.svc.Store.ListAccounts(ctx)
	for _, a := range accs {
		existing[a.ID] = true
	}
	added, updated := 0, 0
	for _, cmd := range cmds {
		if partitionKey != "" && cmd.PartitionKey == "" {
			cmd.PartitionKey = NormalizeProvider(partitionKey)
		}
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

func (p *Plugin) parseZCodeImportCmds(trimmed string) []spi.UpsertAccountCmd {
	var root any
	if err := json.Unmarshal([]byte(trimmed), &root); err != nil {
		return nil
	}
	switch v := root.(type) {
	case []any:
		return p.claimZCodeImportSlice(v)
	case map[string]any:
		return p.claimZCodeImportObject(v)
	}
	return nil
}

func (p *Plugin) claimZCodeImportSlice(items []any) []spi.UpsertAccountCmd {
	var cmds []spi.UpsertAccountCmd
	for _, it := range items {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		if cmd, claimed, _ := p.ClaimImportItem(m, PlatformID); claimed {
			cmds = append(cmds, cmd)
		}
	}
	return cmds
}

func (p *Plugin) claimZCodeImportObject(v map[string]any) []spi.UpsertAccountCmd {
	if arr, ok := v["accounts"].([]any); ok {
		return p.claimZCodeImportSlice(arr)
	}
	if _, hasJWT := v[zcodeJWTKey]; hasJWT {
		pl, creds, err := p.readAccountFromCredentialsMap(v, p.defaultV2Dir(), p.defaultSettingsPath())
		if err != nil {
			return nil
		}
		identity := spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(pl.DisplayName, pl.UserID))
		return []spi.UpsertAccountCmd{{
			ID:                zcodeAccountID(pl.Provider, pl.UserID, identity),
			Platform:          PlatformID,
			PartitionKey:      pl.Provider,
			Identity:          spi.NonEmptyOr(identity, pl.Provider+"_import"),
			DisplayName:       spi.NonEmptyOr(pl.DisplayName, identity),
			CredentialsSealed: p.sealCredentials(creds),
			Payload:           hostenv.MustMarshalJSON(pl),
		}}
	}
	if cmd, claimed, _ := p.ClaimImportItem(v, PlatformID); claimed {
		return []spi.UpsertAccountCmd{cmd}
	}
	return nil
}
