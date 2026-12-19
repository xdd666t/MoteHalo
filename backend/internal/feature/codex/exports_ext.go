package codex

import (
	"encoding/json"
	"fmt"
	"motehalo/backend/internal/feature/codex/revproxy"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/feature/codex/proto"
)

var (
	_ spi.CockpitExportCapable   = (*Plugin)(nil)
	_ spi.SettingsSyncSanitizer  = (*Plugin)(nil)
	_ spi.InstanceProcessCapable = (*Plugin)(nil)
	_ spi.TaskbarQuotaCapable    = (*Plugin)(nil)
)

func (p *Plugin) ProcessImageNames(_ string) []string {
	return proto.ProcessNames()
}

func (p *Plugin) SanitizeSyncedSettings(incoming, local json.RawMessage) json.RawMessage {
	inCfg := DefaultSettings()
	locCfg := DefaultSettings()
	if len(incoming) > 0 {
		_ = json.Unmarshal(incoming, &inCfg)
	}
	if len(local) > 0 {
		_ = json.Unmarshal(local, &locCfg)
	}
	inCfg.WSLConfigDir = locCfg.WSLConfigDir
	inCfg.SpecifiedAppPath = locCfg.SpecifiedAppPath
	if runtime.GOOS != "windows" && strings.TrimSpace(inCfg.WSLConfigDir) == "" {
		inCfg.SyncWSL = false
	}
	return hostenv.MustMarshalJSON(NormalizeSettings(inCfg))
}

func (p *Plugin) SanitizeExportAccount(acc spi.PortableAccount, _ string) spi.PortableAccount {
	return acc
}

// ClaimImportItem 认领外部导出（cockpit-tools ZIP/JSON / OpenAI auth.json / 裸 sk- API Key）。
func (p *Plugin) ClaimImportItem(raw map[string]any, hint string) (spi.UpsertAccountCmd, bool, error) {
	hintLow := strings.ToLower(strings.TrimSpace(hint))
	isCodexHint := hintLow == PlatformID || strings.Contains(hintLow, "codex") || strings.Contains(hintLow, "openai")
	raw = proto.NormalizeRawImportToken(raw, isCodexHint)
	if hintLow != "" && !isCodexHint {
		if _, hasOpenAI := raw["OPENAI_API_KEY"]; !hasOpenAI && hostenv.FirstString(raw, "chatgpt_account_id", "id_token") == "" {
			return spi.UpsertAccountCmd{}, false, nil
		}
	}
	tags := hostenv.ExtractStringSlice(raw, "tags")
	notes := hostenv.FirstString(raw, "account_note", "notes", "note")
	authMode := strings.ToLower(hostenv.FirstString(raw, "auth_mode", "authMode"))
	if cmd, ok := p.claimAPIKeyImport(raw, authMode, tags, notes); ok {
		return cmd, true, nil
	}
	return p.claimOAuthImport(raw, authMode, isCodexHint, tags, notes)
}

func (p *Plugin) claimAPIKeyImport(raw map[string]any, authMode string, tags []string, notes string) (spi.UpsertAccountCmd, bool) {
	apiKey := hostenv.FirstString(raw, "OPENAI_API_KEY", "openai_api_key", "api_key", "apiKey")
	if apiKey == "" || (!strings.HasPrefix(apiKey, "sk-") && authMode != "apikey") {
		return spi.UpsertAccountCmd{}, false
	}
	name := spi.NonEmptyOr(hostenv.FirstString(raw, "account_name", "displayName", "name", "label", "email"), "API Key ("+spi.MaskSecret(apiKey)+")")
	pl := Payload{
		AuthMode: "apikey", PlanType: "API_KEY",
		APIBaseURL:   hostenv.FirstString(raw, "api_base_url", "base_url", "baseUrl", "apiBaseUrl"),
		APIModel:     hostenv.FirstString(raw, "model", "apiModel"),
		APIKeyMasked: spi.MaskSecret(apiKey),
	}
	return spi.UpsertAccountCmd{
		ID: spi.StableID("codex_key", apiKey), Platform: PlatformID, Identity: name, DisplayName: name,
		Tags: tags, Notes: notes,
		CredentialsSealed: hostenv.SealJSONMap(p.svc.Host, map[string]any{"apiKey": apiKey}),
		Payload:           hostenv.MustMarshalJSON(pl),
		ImportRefKeys:     []string{strings.ToLower(name)},
	}, true
}

func (p *Plugin) claimOAuthImport(raw map[string]any, authMode string, isCodexHint bool, tags []string, notes string) (spi.UpsertAccountCmd, bool, error) {
	access, refresh, idTok, accHint := proto.ExtractImportOAuthTokens(raw)
	if access == "" && refresh == "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	ident := ExtractIdentity(idTok, access)
	accID := spi.NonEmptyOr(accHint, ident.AccountID)
	orgID := spi.NonEmptyOr(hostenv.FirstString(raw, "organization_id", "organizationId"), ident.OrganizationID)
	userID := spi.NonEmptyOr(hostenv.FirstString(raw, "user_id", "userId"), ident.UserID)
	if !isCodexHint && ident.AccountID == "" && idTok == "" && authMode != "chatgpt" && raw["tokens"] == nil && raw["plan_type"] == nil {
		return spi.UpsertAccountCmd{}, false, nil
	}
	email := strings.ToLower(spi.NonEmptyOr(hostenv.FirstString(raw, "email"), ident.Email))
	if email == "" {
		email = spi.NonEmptyOr(accID, spi.StableID("codex", spi.NonEmptyOr(access, refresh)))
	}
	tokGen, _ := hostenv.JSONInt64Field(raw, "token_generation", "tokenGeneration")
	tokUpdated, _ := hostenv.JSONInt64Field(raw, "token_updated_at", "tokenUpdatedAt")
	if tokUpdated == 0 {
		tokUpdated = time.Now().Unix()
	}
	pl := Payload{
		AuthMode: "oauth", UserID: userID,
		PlanType:  spi.NonEmptyOr(hostenv.FirstString(raw, "plan_type", "planType"), ident.PlanType),
		AccountID: accID, OrganizationID: orgID,
		AccountName:             hostenv.FirstString(raw, "account_name", "accountName"),
		AccountStructure:        hostenv.FirstString(raw, "account_structure", "accountStructure"),
		SubscriptionActiveUntil: spi.NonEmptyOr(hostenv.FirstString(raw, "subscription_active_until", "subscriptionActiveUntil"), ident.SubscriptionActiveUntil),
		TokenGeneration:         tokGen, TokenUpdatedAt: tokUpdated,
	}
	var quotaRaw json.RawMessage
	if q := proto.ParseImportedQuota(raw["quota"]); q != nil {
		quotaRaw = hostenv.MustMarshalJSON(q)
	}
	var refs []string
	for _, r := range []string{email, accID, userID, hostenv.FirstString(raw, "id")} {
		if r != "" {
			refs = append(refs, strings.ToLower(r))
		}
	}
	creds := map[string]any{"accessToken": access, "refreshToken": refresh, "idToken": idTok}
	return spi.UpsertAccountCmd{
		ID: spi.StableID("codex", email+"|"+accID+"|"+orgID), Platform: PlatformID, Identity: email,
		DisplayName: hostenv.FirstString(raw, "account_name", "displayName", "name"),
		Tags:        tags, Notes: notes,
		CredentialsSealed: hostenv.SealJSONMap(p.svc.Host, creds),
		Payload:           hostenv.MustMarshalJSON(pl), Quota: quotaRaw, ImportRefKeys: refs,
	}, true, nil
}

func (p *Plugin) ExportCockpitItem(acc spi.StoredAccount, rawCreds json.RawMessage) (map[string]any, bool) {
	return proto.BuildCockpitExportItem(acc, rawCreds), true
}

func (p *Plugin) FormatTaskbarQuota(base contract.TaskbarAIPlatformQuota, active spi.StoredAccount, projection spi.AccountProjection, nowMs int64) contract.TaskbarAIPlatformQuota {
	if projection.ID == revproxy.VirtualActiveID {
		return base
	}
	pl := proto.DecodePayload(active)
	q := proto.DecodeQuota(active)
	item := base
	item.ShortName, item.PrimaryLabel, item.PrimaryPct, item.PrimaryText = "Codex", "5h", -1, "--"
	item.SecondaryLabel, item.SecondaryPct, item.SecondaryText, item.HasAlert = "7d", -1, "--", false
	if strings.EqualFold(pl.AuthMode, "apikey") {
		item.PlanBadge, item.PrimaryLabel, item.PrimaryText, item.SecondaryLabel, item.SecondaryText = "API", "API", "Key", "", item.AccountLabel
		return item
	}
	hasH, hPct, hasW, wPct := proto.EffectiveQuota(q, nowMs)
	if !hasH && !hasW {
		return item
	}
	hLabel := proto.HourlyWindowShortLabel(q)
	wLabel := proto.WeeklyWindowShortLabel(q)
	if hasH {
		item.PrimaryLabel, item.PrimaryPct, item.PrimaryText = hLabel, hPct, fmt.Sprintf("%d%%", hPct)
		if hPct < 20 {
			item.HasAlert = true
		}
	}
	if hasW {
		item.SecondaryLabel, item.SecondaryPct, item.SecondaryText = wLabel, wPct, fmt.Sprintf("%d%%", wPct)
		if wPct < 20 {
			item.HasAlert = true
		}
	} else if q != nil && q.HourlyResetAt > nowMs {
		item.SecondaryLabel = "RST"
		item.SecondaryText = hostenv.FormatShortResetDuration(q.HourlyResetAt - nowMs)
	}
	if !hasH && hasW {
		item.PrimaryLabel, item.PrimaryPct, item.PrimaryText = wLabel, wPct, fmt.Sprintf("%d%%", wPct)
		item.SecondaryLabel, item.SecondaryPct, item.SecondaryText = "", -1, spi.NonEmptyOr(item.PlanBadge, item.AccountLabel)
	}
	return item
}
