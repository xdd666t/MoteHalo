package trae

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/ai/fingerprint"
	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/trae/codec"
)

const (
	traeAuthStoragePrefix        = codec.AuthStoragePrefix
	traeDeviceKeyStoragePrefix   = codec.DeviceKeyStoragePrefix
	traeUserTagStorageKey        = codec.UserTagStorageKey
	traeServerStoragePrefix      = codec.ServerStoragePrefix
	traeEntitlementStoragePrefix = codec.EntitlementStoragePrefix
	traeDefaultProviderID        = codec.DefaultProviderID

	traeIDEClientID     = codec.IDEClientID
	traeSoloClientID    = codec.SoloClientID
	traeLegacySecret    = "-"
	traeDefaultIDEVer   = "3.5.66"
	traeAPIOriginCN     = codec.APIOriginCN
	traeAPIOriginCNAlt  = "https://api.trae.com.cn"
	traeAPIOriginNormal = codec.APIOriginNormal
	traeAPIOriginSG     = "https://growsg-normal.trae.ai"
	traeAPIOriginUSTTP  = "https://grow-normal.traeapi.us"
)

type (
	variantSpec = codec.VariantSpec
	upsertInput = codec.UpsertInput
)

var (
	specForVariant            = codec.SpecForVariant
	readTraeLocalAuth         = codec.ReadLocalAuth
	detectTraeVariantFromMaps = codec.DetectVariantFromMaps
	parseJSONStr              = codec.ParseJSONStr
)

func (p *Plugin) buildUpsertCmd(in upsertInput, reauthID string) spi.UpsertAccountCmd {
	variant := NormalizeVariant(in.Variant)
	marshalStr := func(v any) string {
		if v == nil {
			return ""
		}
		if b, err := json.Marshal(v); err == nil {
			return string(b)
		}
		return ""
	}
	creds := Credentials{
		AccessToken: strings.TrimSpace(in.AccessToken), RefreshToken: strings.TrimSpace(in.RefreshToken),
		AuthRaw: marshalStr(in.AuthRaw), ProfileRaw: marshalStr(in.ProfileRaw),
		EntitlementRaw: marshalStr(in.EntitlementRaw), UsageRaw: marshalStr(in.UsageRaw),
		ServerRaw: marshalStr(in.ServerRaw),
	}
	if in.DeviceKeyPair != nil && in.DeviceKeyPair.PrivateKeyPEM != "" {
		creds.DeviceKeyPair = marshalStr(in.DeviceKeyPair)
	}
	pl := Payload{
		UserID: in.UserID, Nickname: in.Nickname, Variant: variant, Region: in.Region,
		PlanType: in.PlanType, PlanResetAt: in.PlanResetAt, TokenType: in.TokenType,
		ExpiresAt: in.ExpiresAt, UserTagRaw: in.UserTagRaw,
	}
	var quotaRaw json.RawMessage
	if in.UsageRaw != nil || in.EntitlementRaw != nil || in.ServerRaw != nil {
		quotaRaw = hostenv.MustMarshalJSON(parseTraeQuota(variant, in.UsageRaw, in.EntitlementRaw, in.ServerRaw, in.PlanType, in.PlanResetAt))
	}
	seed := variant + ":" + spi.NonEmptyOr(in.UserID, spi.NonEmptyOr(in.Email, in.AccessToken))
	id := spi.NonEmptyOr(strings.TrimSpace(reauthID), spi.StableID("tr", seed))
	email := strings.ToLower(strings.TrimSpace(spi.NonEmptyOr(in.Email, "unknown")))
	return spi.UpsertAccountCmd{
		ID: id, Platform: PlatformID, Identity: email, DisplayName: in.Nickname, PartitionKey: variant,
		CredentialsSealed: p.sealCredentials(creds), Payload: hostenv.MustMarshalJSON(pl), Quota: quotaRaw, MarkUsed: true,
	}
}

func (p *Plugin) ImportLocal(_ context.Context, target string) ([]spi.UpsertAccountCmd, error) {
	variants := allTraeVariants
	if v := strings.TrimSpace(target); v != "" && v != "all" && v != PlatformID {
		variants = []string{NormalizeVariant(v)}
	}
	var cmds []spi.UpsertAccountCmd
	var lastErr error
	for _, v := range variants {
		sp := p.storagePathForVariant(v)
		if !hostenv.FileExistsRegular(sp) {
			continue
		}
		in, err := readTraeLocalAuth(sp, v)
		if err != nil {
			lastErr = err
			continue
		}
		cmd := p.buildUpsertCmd(in, "")
		cmd.SetActive = true
		cmds = append(cmds, cmd)
	}
	if len(cmds) == 0 {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, errors.New(i18n.T("trae.localAuthNotFound"))
	}
	return cmds, nil
}

func (p *Plugin) ImportTokens(ctx context.Context, text, variantHint string) (int, int, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0, 0, errors.New(i18n.T("trae.enterTokenOrJSON"))
	}
	if items := parseTraeJSONImportItems(trimmed); len(items) > 0 {
		added, updated := p.importTraeJSONItems(ctx, items, variantHint)
		if added+updated == 0 {
			return 0, 0, errors.New(i18n.T("trae.jsonNoValidCred"))
		}
		return added, updated, nil
	}
	added, updated := p.importTraeRawTokenLines(ctx, trimmed, variantHint)
	if added+updated == 0 {
		return 0, 0, errors.New(i18n.T("trae.noValidToken"))
	}
	return added, updated, nil
}

func parseTraeJSONImportItems(trimmed string) []map[string]any {
	var items []map[string]any
	if strings.HasPrefix(trimmed, "[") {
		_ = json.Unmarshal([]byte(trimmed), &items)
		return items
	}
	if strings.HasPrefix(trimmed, "{") {
		var obj map[string]any
		if json.Unmarshal([]byte(trimmed), &obj) == nil && obj != nil {
			return []map[string]any{obj}
		}
	}
	return nil
}

func (p *Plugin) importTraeJSONItems(ctx context.Context, items []map[string]any, variantHint string) (added, updated int) {
	source := spi.NonEmptyOr(variantHint, PlatformID)
	for _, m := range items {
		cmd, ok, err := p.ClaimImportItem(m, source)
		if err != nil || !ok {
			continue
		}
		acc, isNew, uErr := p.svc.Store.UpsertAccount(ctx, cmd)
		if uErr != nil {
			continue
		}
		if isNew {
			added++
		} else {
			updated++
		}
		_ = p.svc.Events.TriggerRefreshAccount(ctx, PlatformID, acc.ID, true)
	}
	return added, updated
}

func (p *Plugin) importTraeRawTokenLines(ctx context.Context, trimmed, variantHint string) (added, updated int) {
	variant := NormalizeVariant(variantHint)
	for _, line := range strings.Split(trimmed, "\n") {
		tok := strings.TrimSpace(line)
		if tok == "" || strings.HasPrefix(tok, "#") {
			continue
		}
		cmd := p.buildUpsertCmd(upsertInput{Email: "unknown", Variant: variant, AccessToken: tok}, "")
		acc, isNew, uErr := p.svc.Store.UpsertAccount(ctx, cmd)
		if uErr != nil {
			continue
		}
		if isNew {
			added++
		} else {
			updated++
		}
		_ = p.svc.Events.TriggerRefreshAccount(ctx, PlatformID, acc.ID, true)
	}
	return added, updated
}

func (p *Plugin) SwitchAccount(ctx context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	pl := decodePayload(acc)
	spec := specForVariant(pl.Variant)
	storPath := p.storagePathForVariant(pl.Variant)
	label := spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(acc.DisplayName, spi.NonEmptyOr(acc.Identity, pl.UserID)))
	restart := opts.ShouldRestartClient()
	taskID := opts.OperationID
	var warns []string
	if refreshed, w := p.prepareAccountForSwitch(ctx, acc, storPath); w != "" {
		warns = append(warns, w)
	} else {
		acc = refreshed
	}
	p.svc.SwitchSafety.EmitStage(taskID, 1, 4, label, i18n.T("trae.stageSnapshot"))
	snapID := p.svc.SwitchSafety.CaptureSnapshot(PlatformID, []string{storPath}, nil)
	if restart {
		p.svc.SwitchSafety.EmitStage(taskID, 2, 4, label, i18n.T("trae.stageClosingPrefix")+spec.DisplayName)
		if stopErr := p.StopClient(ctx, pl.Variant); stopErr != nil {
			return spi.SwitchResult{SnapshotID: snapID}, fmt.Errorf("%s: %w", i18n.T("trae.closeClientFailed"), stopErr)
		}
	}
	p.svc.SwitchSafety.EmitStage(taskID, 3, 4, label, i18n.T("trae.stageInjectingPrefix")+spec.DisplayName+" storage.json")
	prevUID := p.capturePrevTraeUID(storPath, pl.Variant)
	if err := p.injectToStoragePath(storPath, acc); err != nil {
		return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
	}
	writtenTarget := storPath
	if note, sWarn := p.maybeTransferSessionsOnSwitch(ctx, storPath, prevUID, pl); note != "" || sWarn != "" {
		if note != "" {
			writtenTarget += " | " + note
		}
		if sWarn != "" {
			warns = append(warns, sWarn)
		}
	}
	restarted := false
	if restart {
		if err := p.svc.SwitchSafety.WaitSwitchCooldown(ctx, taskID, label); err != nil {
			return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
		}
		p.svc.SwitchSafety.EmitStage(taskID, 4, 4, label, i18n.T("trae.stageStartingPrefix")+spec.DisplayName)
		if err := p.LaunchClient(ctx, pl.Variant); err != nil {
			warns = append(warns, err.Error())
		} else {
			restarted = true
		}
	}
	warn := strings.Join(warns, "；")
	return spi.SwitchResult{
		Platform: PlatformID, AccountID: acc.ID, AccountLabel: label,
		SnapshotID: snapID, WrittenTarget: writtenTarget, Restarted: restarted, RestartWarn: warn,
	}, nil
}

func (p *Plugin) prepareAccountForSwitch(ctx context.Context, acc spi.StoredAccount, storagePath string) (spi.StoredAccount, string) {
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	accessTok, refreshTok := strings.TrimSpace(creds.AccessToken), strings.TrimSpace(creds.RefreshToken)
	if accessTok == "" || refreshTok == "" || p.isAccountLiveInClient(acc, pl) {
		return acc, ""
	}
	authRaw, serverRaw, profRaw := parseJSONStr(creds.AuthRaw), parseJSONStr(creds.ServerRaw), parseJSONStr(creds.ProfileRaw)
	if !codec.ShouldRefreshTokenByOfficialWindow(accessTok, pl.ExpiresAt, authRaw, serverRaw, profRaw, 0) {
		return acc, ""
	}
	spec := specForVariant(pl.Variant)
	origin := p.apiOrigin(spec, hostenv.FirstString(authRaw, "host", "loginHost"), resolveTraeRegionHint(pl, authRaw, profRaw, serverRaw))
	newAT, newRT, newExp, resp, err := p.tryRefreshToken(ctx, spec, origin, accessTok, refreshTok, authRaw, parseJSONStr(creds.DeviceKeyPair))
	if err != nil || strings.TrimSpace(newAT) == "" {
		return acc, ""
	}
	creds.AccessToken = strings.TrimSpace(newAT)
	if strings.TrimSpace(newRT) != "" {
		creds.RefreshToken = strings.TrimSpace(newRT)
	}
	if newExp > 0 {
		pl.ExpiresAt = newExp
	}
	creds.AuthRaw = codec.MergeExchangeIntoAuthRaw(creds.AuthRaw, resp, creds.AccessToken, creds.RefreshToken, pl.ExpiresAt)
	sealed := p.sealCredentials(creds)
	plRaw := hostenv.MustMarshalJSON(pl)
	acc.CredentialsSealed, acc.Payload = sealed, plRaw
	if p.svc.Store != nil {
		_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{CredentialsSealed: &sealed, Payload: plRaw})
	}
	return acc, ""
}

func (p *Plugin) injectToStoragePath(storagePath string, acc spi.StoredAccount) error {
	creds := p.openCredentials(acc)
	accessTok := strings.TrimSpace(creds.AccessToken)
	if accessTok == "" {
		return errors.New(i18n.T("trae.missingAccessTokenSwitch"))
	}
	refreshTok := strings.TrimSpace(creds.RefreshToken)
	pl := decodePayload(acc)
	accessTok, refreshTok = preferFresherLocalTokens(storagePath, acc, pl, accessTok, refreshTok)

	root := map[string]any{}
	if raw, err := os.ReadFile(storagePath); err == nil {
		_ = json.Unmarshal(raw, &root)
	}
	providerID := codec.DetectStorageProviderID(root)
	existingAuth := codec.ParseStorageObject(root[traeAuthStoragePrefix+providerID])
	spec := specForVariant(pl.Variant)
	authRaw := codec.BuildInjectedAuth(codec.InjectAuthInput{
		RawJSON: creds.AuthRaw, ProfileJSON: creds.ProfileRaw, ServerJSON: creds.ServerRaw,
		ExistingAuth: existingAuth, Identity: acc.Identity, UserID: pl.UserID, Nickname: pl.Nickname,
		Region: pl.Region, TokenType: pl.TokenType, UserTagRaw: pl.UserTagRaw, ExpiresAt: pl.ExpiresAt,
		Spec: spec, AccessToken: accessTok, RefreshToken: refreshTok, ProductClientID: p.detectProductClientID(pl.Variant),
	})

	encodedAuth, err := encodeTraeCipherJSON(authRaw)
	if err != nil {
		return err
	}
	root[traeAuthStoragePrefix+providerID] = encodedAuth
	codec.AttachStorageAuxFields(root, codec.AuxStorageInput{
		ProviderID: providerID, UserID: pl.UserID, UserTagRaw: pl.UserTagRaw,
		DeviceKeyPair: creds.DeviceKeyPair, EntitlementRaw: creds.EntitlementRaw, ServerRaw: creds.ServerRaw, Spec: spec,
	}, authRaw)

	if err := os.MkdirAll(filepath.Dir(storagePath), 0o700); err != nil {
		return err
	}
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	return persistence.AtomicWriteFile(storagePath, out, 0o600)
}

// --- InstanceCapable ---

func (p *Plugin) HostDataRoots() []string {
	if p.svc.Host == nil {
		return nil
	}
	var out []string
	for _, v := range allTraeVariants {
		out = append(out, filepath.Join(p.svc.Host.AppDataDir(), specForVariant(v).DataDirName))
	}
	return out
}

func (p *Plugin) HostExtensionsDirs() []string {
	if p.svc.Host == nil {
		return nil
	}
	return []string{filepath.Join(p.svc.Host.HomeDir(), ".trae-cn", "extensions"), filepath.Join(p.svc.Host.HomeDir(), ".trae", "extensions")}
}

func (p *Plugin) IsInstanceLocalStateReady(profileDir string) bool {
	_, err := readTraeLocalAuth(filepath.Join(profileDir, "User", "globalStorage", "storage.json"), VariantCN)
	return err == nil
}

func (p *Plugin) PreflightInstance(_ context.Context, _ spi.ManagedInstance, acc *spi.StoredAccount) []spi.InstancePreflightCheck {
	if acc != nil && acc.RequiresReauth {
		return []spi.InstancePreflightCheck{{Key: "trae_auth", Label: i18n.T("trae.credLabel"), Status: "block", Message: i18n.T("trae.reauthRequired")}}
	}
	return nil
}

func (p *Plugin) PrepareInstanceLaunch(_ context.Context, req spi.InstanceLaunchPrepReq) (spi.InstanceLaunchSpec, error) {
	variant := VariantCN
	if strings.TrimSpace(req.Instance.TargetVariant) != "" {
		variant = NormalizeVariant(req.Instance.TargetVariant)
	}
	if req.BoundAccount != nil && !req.UnboundBootstrap {
		variant = decodePayload(*req.BoundAccount).Variant
		sp := filepath.Join(req.Instance.ProfileDir, "User", "globalStorage", "storage.json")
		if err := p.injectToStoragePath(sp, *req.BoundAccount); err != nil {
			return spi.InstanceLaunchSpec{}, err
		}
	}
	exe := p.resolveVariantExecutable(variant, req.CustomPaths)
	if exe.ExePath == "" {
		return spi.InstanceLaunchSpec{}, hostenv.MissingClientPathError(specForVariant(variant).DisplayName + i18n.T("trae.clientSuffix"))
	}
	_ = fingerprint.ApplyVSCodeProxySettings(req.Instance.ProfileDir, req.EffectiveProxyURL, req.EffectiveProxy.Mode)
	args := append([]string{"--user-data-dir=" + req.Instance.ProfileDir}, req.ProxyFlags...)
	args = append(args, req.ExtraArgs...)
	return spi.InstanceLaunchSpec{
		ExePath: exe.ExePath, Args: args, WorkDir: req.Instance.WorkDir,
		ExtraEnv: req.ProxyEnv, RemoveEnv: req.ProxyRemoveEnv,
	}, nil
}

func (p *Plugin) ReconcileInstanceWriteback(ctx context.Context, profileDir string, acc spi.StoredAccount) bool {
	pl := decodePayload(acc)
	local, err := readTraeLocalAuth(filepath.Join(profileDir, "User", "globalStorage", "storage.json"), pl.Variant)
	if err != nil || local.AccessToken == "" || local.ExpiresAt <= pl.ExpiresAt {
		return false
	}
	if !((pl.UserID != "" && local.UserID == pl.UserID) || (acc.Identity != "" && acc.Identity != "unknown" && strings.EqualFold(acc.Identity, local.Email))) {
		return false
	}
	creds := p.openCredentials(acc)
	creds.AccessToken = local.AccessToken
	if local.RefreshToken != "" {
		creds.RefreshToken = local.RefreshToken
	}
	pl.ExpiresAt = local.ExpiresAt
	sealed := p.sealCredentials(creds)
	_, err = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{CredentialsSealed: &sealed, Payload: hostenv.MustMarshalJSON(pl)})
	return err == nil
}
