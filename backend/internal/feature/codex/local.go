package codex

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"motehalo/backend/internal/feature/codex/revproxy"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/process"
	"motehalo/backend/internal/feature/codex/proto"
)

func (p *Plugin) authJSONPath() string   { return filepath.Join(p.codexHomeDir(), "auth.json") }
func (p *Plugin) configTOMLPath() string { return filepath.Join(p.codexHomeDir(), "config.toml") }

func (p *Plugin) detectLocalCredential() (bool, string) {
	home := p.codexHomeDir()
	ap := p.authJSONPath()
	if hostenv.FileExistsRegular(ap) {
		return true, ap
	}
	agePath := filepath.Join(home, "secrets", "codex_auth.age")
	if hostenv.FileExistsRegular(agePath) {
		return true, agePath
	}
	if _, err := proto.ReadWindowsDirectAuth(p.svc.Host, home); err == nil {
		return true, hostenv.OSCredentialStoreLabel() + " (Codex Auth)"
	}
	return false, ap
}

func (p *Plugin) readLocalAuthRaw() ([]byte, error) {
	return proto.ReadPrimaryAuth(p.svc.Host, p.codexHomeDir())
}

func (p *Plugin) mergeActiveAuthJSON(authPath string, next map[string]any) map[string]any {
	if raw, err := p.readLocalAuthRaw(); err == nil && len(raw) > 0 {
		return proto.MergeAuthJSONFromRaw(raw, next)
	}
	return proto.MergeAuthJSON(authPath, next)
}

func (p *Plugin) syncActiveLocalBeforeSwitch(ctx context.Context) {
	_ = p.syncActiveLocalAuthority(ctx)
}

func (p *Plugin) syncActiveLocalAuthority(ctx context.Context) bool {
	raw, err := p.readLocalAuthRaw()
	if err != nil {
		return false
	}
	accs, err := p.svc.Store.ListAccounts(ctx)
	if err != nil {
		return false
	}
	if matched, ok := proto.MatchBestAccount(raw, accs, p.openCredentials); ok {
		if proto.DecodePayload(matched).AuthMode != "apikey" {
			_, changed := p.syncAccountFromLocalAuthority(ctx, matched)
			return changed
		}
	}
	return false
}

func (p *Plugin) syncAccountFromLocalAuthority(ctx context.Context, acc spi.StoredAccount) (spi.StoredAccount, bool) {
	raw, err := p.readLocalAuthRaw()
	if err != nil {
		return acc, false
	}
	var af proto.AuthFile
	if json.Unmarshal(raw, &af) != nil || af.Tokens == nil || strings.TrimSpace(af.Tokens.AccessToken) == "" {
		return acc, false
	}
	pl := proto.DecodePayload(acc)
	creds := p.openCredentials(acc)
	if !proto.RawMatchesAccount(raw, acc, pl, creds) {
		return acc, false
	}
	localAcc := strings.TrimSpace(af.Tokens.AccessToken)
	localRef := strings.TrimSpace(af.Tokens.RefreshToken)
	localID := strings.TrimSpace(af.Tokens.IDToken)
	storedMismatched := proto.CheckCredentialIdentityMismatch(acc, pl, creds) != ""
	if !storedMismatched && !proto.ShouldAdoptLocalSnapshot(localAcc, localRef, hostenv.ParseTimestampMs(af.LastRefresh)/1000, creds.AccessToken, creds.RefreshToken, pl.TokenUpdatedAt) {
		return acc, false
	}
	creds.AccessToken = localAcc
	if localRef != "" {
		creds.RefreshToken = localRef
	}
	if localID != "" {
		creds.IDToken = localID
	}
	proto.SyncAdoptedTokenIdentity(&pl, creds, af.Tokens.AccountID)
	pl.TokenRevoked = false
	pl.TokenGeneration++
	pl.TokenUpdatedAt = time.Now().Unix()
	sealed := p.sealCredentials(creds)
	mut := spi.AccountMutation{
		CredentialsSealed: &sealed, Payload: hostenv.MustMarshalJSON(pl),
		RequiresReauth: hostenv.BoolPtr(false), ReauthReason: hostenv.StrPtr(""),
	}
	if storedMismatched {
		mut.QuotaError = hostenv.StrPtr("")
	}
	updated, err := p.svc.Store.ApplyAccountMutation(ctx, acc.ID, mut)
	if err != nil {
		return acc, false
	}
	return updated, true
}

func (p *Plugin) ImportLocal(ctx context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	raw, err := p.readLocalAuthRaw()
	if err != nil {
		return nil, err
	}
	var af proto.AuthFile
	if err = json.Unmarshal(raw, &af); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("codex.parseLocalAuthFailed"), err)
	}
	baseURL, apiModel := proto.ParseConfigTOML(p.configTOMLPath())
	if strings.TrimSpace(af.BaseURL) != "" {
		baseURL = strings.TrimSpace(af.BaseURL)
	}
	apiKey, _ := af.OpenAIAPIKey.(string)
	apiKey = strings.TrimSpace(apiKey)

	if (strings.EqualFold(af.AuthMode, "apikey") || af.Tokens == nil) && apiKey != "" {
		masked := spi.MaskSecret(apiKey)
		label := "API Key (" + masked + ")"
		pl := Payload{AuthMode: "apikey", PlanType: "API_KEY", APIBaseURL: baseURL, APIModel: apiModel, APIKeyMasked: masked}
		return []spi.UpsertAccountCmd{{
			ID: spi.StableID("codex_key", apiKey), Platform: PlatformID, Identity: label, DisplayName: label,
			CredentialsSealed: p.sealCredentials(Credentials{APIKey: apiKey}),
			Payload:           hostenv.MustMarshalJSON(pl), MarkUsed: true, SetActive: true,
		}}, nil
	}
	var bundle tokenBundle
	accHint := ""
	if af.Tokens != nil && strings.TrimSpace(af.Tokens.AccessToken) != "" {
		bundle = tokenBundle{
			IDToken: strings.TrimSpace(af.Tokens.IDToken), AccessToken: strings.TrimSpace(af.Tokens.AccessToken),
			RefreshToken: strings.TrimSpace(af.Tokens.RefreshToken),
		}
		accHint = strings.TrimSpace(af.Tokens.AccountID)
	} else if strings.TrimSpace(af.PersonalAccessToken) != "" {
		bundle = tokenBundle{AccessToken: strings.TrimSpace(af.PersonalAccessToken)}
	} else {
		return nil, errors.New(i18n.T("codex.localAuthMissingTokenOrKey"))
	}
	cmd := p.buildOAuthUpsertCmd(bundle, accHint, "")
	cmd.SetActive = true
	return []spi.UpsertAccountCmd{cmd}, nil
}

func (p *Plugin) buildOAuthUpsertCmd(tokens tokenBundle, accountIDHint, reauthID string) spi.UpsertAccountCmd {
	ident := ExtractIdentity(tokens.IDToken, tokens.AccessToken)
	if ident.AccountID == "" {
		ident.AccountID = strings.TrimSpace(accountIDHint)
	}
	email := ident.Email
	if email == "" {
		if ident.AccountID != "" {
			email = ident.AccountID
		} else {
			sum := sha256.Sum256([]byte(tokens.AccessToken))
			email = "codex-" + hex.EncodeToString(sum[:4])
		}
	}
	targetID := spi.NonEmptyOr(strings.TrimSpace(reauthID), spi.StableID("codex", email+"|"+ident.AccountID+"|"+ident.OrganizationID))
	pl := Payload{
		AuthMode: "oauth", UserID: ident.UserID, PlanType: ident.PlanType,
		AccountID: ident.AccountID, OrganizationID: ident.OrganizationID,
		SubscriptionActiveUntil: ident.SubscriptionActiveUntil,
		TokenGeneration:         1, TokenUpdatedAt: time.Now().Unix(),
	}
	return spi.UpsertAccountCmd{
		ID: targetID, Platform: PlatformID, Identity: email,
		CredentialsSealed: p.sealCredentials(Credentials{
			AccessToken: tokens.AccessToken, RefreshToken: tokens.RefreshToken, IDToken: tokens.IDToken,
		}),
		Payload: hostenv.MustMarshalJSON(pl), MarkUsed: true,
	}
}

func (p *Plugin) SwitchAccount(ctx context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	pl := proto.DecodePayload(acc)
	if err := proto.ValidateSwitchPreconditions(acc, pl); err != nil {
		return spi.SwitchResult{}, err
	}
	if p.revProxy != nil && (p.revProxy.IsActiveMode() || p.revProxy.IsRunning()) {
		p.revProxy.FlushCredentials(ctx)
	}
	p.syncActiveLocalBeforeSwitch(ctx)
	if latest, found, _ := p.svc.Store.GetAccount(ctx, acc.ID); found {
		acc = latest
		pl = proto.DecodePayload(acc)
	}
	if mismatchMsg := proto.CheckCredentialIdentityMismatch(acc, pl, p.openCredentials(acc)); mismatchMsg != "" {
		p.recordAuthError(ctx, acc, pl, mismatchMsg, true, false)
		return spi.SwitchResult{}, errors.New(mismatchMsg)
	}

	label := spi.NonEmptyOr(acc.Identity, acc.DisplayName)
	taskID := opts.OperationID
	p.emitSwitchStage(taskID, 1, label, i18n.T("codex.stageVerifyAndSnapshot"))

	acc, pl, creds, warns, err := p.refreshExpiredBeforeSwitch(ctx, acc, pl)
	if err != nil {
		return spi.SwitchResult{}, err
	}
	cfg := p.loadSettings(ctx)
	restartClient := opts.ShouldRestartClient()
	if !restartClient {
		cfg.RestartOpenCodeOnSwitch = false
	}
	home, authPath, cfgPath := p.codexHomeDir(), p.authJSONPath(), p.configTOMLPath()
	agePath := filepath.Join(home, "secrets", "codex_auth.age")
	snapID, wslAuthPath, wslCfgPath := p.captureSwitchSnapshot(cfg, home, authPath, agePath, cfgPath)

	nextPayload, bearerToken, bindWarns, err := proto.BuildSwitchAuthAndBearer(ctx, p.svc.Store, pl, creds, p.openCredentials, p.refreshExpiredBeforeSwitch)
	if err != nil {
		return spi.SwitchResult{}, err
	}
	warns = append(warns, bindWarns...)
	if proto.ParseCredStoreMode(home) == proto.CredModeEphemeral {
		return spi.SwitchResult{}, errors.New(i18n.T("codex.ephemeralCannotSwitch"))
	}
	if _, readErr := p.readLocalAuthRaw(); readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return spi.SwitchResult{}, readErr
	}
	var foreignFocusHWND uintptr
	if restartClient {
		foreignFocusHWND, err = p.stopClientBeforeSwitch(ctx, taskID, label, opts, cfg)
		if err != nil {
			return spi.SwitchResult{SnapshotID: snapID}, fmt.Errorf("%s: %w", i18n.T("codex.stopClientFailed"), err)
		}
	}
	p.emitSwitchStage(taskID, 3, label, i18n.T("codex.stageWritingCreds"))
	failed := spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}
	merged := p.mergeActiveAuthJSON(authPath, nextPayload)
	writtenTargets, err := proto.WriteCredStoreForSwitch(p.svc.Host, home, authPath, agePath, merged)
	if err != nil {
		return failed, err
	}
	raw, checkErr := p.readLocalAuthRaw()
	if checkErr != nil || !proto.VerifyWrittenAuthReadback(raw, acc, pl, creds, bearerToken) {
		return failed, errors.New(i18n.T("codex.readbackMismatch"))
	}
	if cfgChanged, cfgErr := proto.SyncConfigTOMLForSwitchWithBearer(cfgPath, pl, label, bearerToken); cfgErr != nil {
		return failed, fmt.Errorf("%s: %w", i18n.T("codex.syncConfigTomlFailed"), cfgErr)
	} else if cfgChanged {
		writtenTargets = append(writtenTargets, cfgPath)
	}
	wslSyncDir := ""
	if cfg.SyncWSL && cfg.WSLConfigDir != "" {
		wslSyncDir = cfg.WSLConfigDir
	}
	if spWarns := p.syncSessionProvidersAfterSwitch(ctx, cfg, home, wslSyncDir, restartClient); len(spWarns) > 0 {
		warns = append(warns, spWarns...)
	}

	if err := p.syncRevProxyAfterSwitch(ctx, acc.ID); err != nil {
		return failed, fmt.Errorf("%s: %w", i18n.T("codex.saveDirectStateFailed"), err)
	}
	extTargets, extWarns := p.syncExternalToolsOnSwitch(ctx, acc, pl, creds, cfg, label, nextPayload, bearerToken, wslAuthPath, wslCfgPath)
	writtenTargets = append(writtenTargets, extTargets...)
	warns = append(warns, extWarns...)

	restarted := false
	if restartClient {
		var rWarns []string
		restarted, rWarns = p.restartClientAfterSwitch(ctx, taskID, label, foreignFocusHWND)
		warns = append(warns, rWarns...)
	}

	warnText := strings.Join(warns, "；")
	writtenStr := strings.Join(writtenTargets, " | ")
	return spi.SwitchResult{
		Platform: PlatformID, AccountID: acc.ID, AccountLabel: label,
		SnapshotID: snapID, WrittenTarget: writtenStr, Restarted: restarted, RestartWarn: warnText,
	}, nil
}

func (p *Plugin) syncRevProxyAfterSwitch(ctx context.Context, nextAccountID string) error {
	if p.revProxy == nil || revproxy.Restoring(ctx) {
		return nil
	}
	if p.revProxy.IsActiveMode() {
		return p.revProxy.OnSwitchToNormalAccount(nextAccountID)
	}
	if p.revProxy.IsRunning() {
		p.revProxy.SyncPoolAuthFiles(ctx)
	}
	return nil
}

func (p *Plugin) emitSwitchStage(taskID string, stage int, label, msg string) {
	if p.svc.SwitchSafety != nil {
		p.svc.SwitchSafety.EmitStage(taskID, stage, 4, label, msg)
	}
}

func (p *Plugin) refreshExpiredBeforeSwitch(ctx context.Context, acc spi.StoredAccount, pl Payload) (spi.StoredAccount, Payload, Credentials, []string, error) {
	creds := p.openCredentials(acc)
	if pl.AuthMode == "apikey" || !proto.IsJWTExpired(creds.AccessToken) || creds.RefreshToken == "" {
		return acc, pl, creds, nil, nil
	}
	origCreds := creds
	refreshed, errCode, err := p.refreshAccountTokenViaCLI(ctx, acc, false)
	if err == nil {
		creds.AccessToken, creds.RefreshToken, creds.IDToken = refreshed.AccessToken, refreshed.RefreshToken, refreshed.IDToken
		acc, pl, creds, _ = p.persistRotatedCredentialsIfCurrent(ctx, acc, origCreds, pl, creds, time.Now().Unix())
		return acc, pl, creds, nil, nil
	}
	class, reauth, revoked, friendly := proto.ClassifyAuthError(errCode, err.Error())
	if class == proto.AuthErrReused {
		if synced, changed := p.syncAccountFromLocalAuthority(ctx, acc); changed {
			return synced, proto.DecodePayload(synced), p.openCredentials(synced), nil, nil
		}
	}
	expUnix := hostenv.JWTExpUnix(creds.AccessToken)
	if class == proto.AuthErrTransient && !reauth && !revoked && expUnix > time.Now().Unix()+60 {
		return acc, pl, creds, []string{i18n.T("codex.switchRefreshTempFailed")}, nil
	}
	p.recordAuthError(ctx, acc, pl, logging.RedactSecrets(friendly), reauth, revoked)
	return acc, pl, creds, nil, errors.New(i18n.T("codex.switchRefreshExpiredFailed", logging.RedactSecrets(friendly)))
}

func (p *Plugin) captureSwitchSnapshot(cfg Settings, home, authPath, agePath, cfgPath string) (snapID, wslAuthPath, wslCfgPath string) {
	snapFiles := []string{authPath, agePath, cfgPath}
	if cfg.SyncWSL && cfg.WSLConfigDir != "" {
		wslAuthPath = filepath.Join(cfg.WSLConfigDir, "auth.json")
		wslCfgPath = filepath.Join(cfg.WSLConfigDir, "config.toml")
		snapFiles = append(snapFiles, wslAuthPath, wslCfgPath)
	}
	if p.svc.Host != nil {
		if cfg.SyncOpenCodeOnSwitch {
			if ocPath := hostenv.ResolveOpenCodeAuthPath(p.svc.Host.HomeDir(), p.svc.Host.AppDataDir(), p.svc.Host.IsolatedHost()); ocPath != "" && hostenv.FileExistsRegular(ocPath) {
				snapFiles = append(snapFiles, ocPath)
			}
		}
		if cfg.SyncOpenClawOnSwitch {
			if clawPath := hostenv.ResolveOpenClawAuthProfilesPath(p.svc.Host.HomeDir(), p.svc.Host.IsolatedHost()); clawPath != "" && hostenv.FileExistsRegular(clawPath) {
				snapFiles = append(snapFiles, clawPath)
			}
		}
		if cfg.SyncHermesOnSwitch {
			if hermesPath := hostenv.ResolveHermesAuthPath(p.svc.Host.HomeDir(), p.svc.Host.IsolatedHost()); hermesPath != "" && hostenv.FileExistsRegular(hermesPath) {
				snapFiles = append(snapFiles, hermesPath)
			}
		}
	}
	credSpecs := append(proto.CredSpecs(home, "codex", "secrets"), proto.CredSpecs(home, "Codex Auth", "cli")...)
	if p.svc.SwitchSafety != nil {
		snapID = p.svc.SwitchSafety.CaptureSnapshot(PlatformID, snapFiles, credSpecs)
	}
	return snapID, wslAuthPath, wslCfgPath
}

func (p *Plugin) stopClientBeforeSwitch(ctx context.Context, taskID, label string, opts spi.SwitchOptions, cfg Settings) (uintptr, error) {
	var foreignFocusHWND uintptr
	if strings.EqualFold(strings.TrimSpace(opts.Trigger), "auto") && (p.svc.Host == nil || !p.svc.Host.IsolatedHost()) {
		foreignFocusHWND = captureForeignForegroundWindow()
	}
	p.emitSwitchStage(taskID, 2, label, i18n.T("codex.stageStoppingClientTree"))
	target := p.desktopTarget(ctx, cfg)
	return foreignFocusHWND, proto.StopDesktop(ctx, p.svc.Host, target, opts.Trigger == "auto")
}

func captureForeignForegroundWindow() uintptr {
	hwnd, pid := process.CaptureForegroundWindow()
	if hwnd == 0 || pid == 0 {
		return 0
	}
	for _, cp := range process.FindPIDsByImageNames([]string{"Codex.exe", "codex.exe"}) {
		if cp == pid {
			return 0
		}
	}
	return hwnd
}

func (p *Plugin) syncExternalToolsOnSwitch(
	ctx context.Context,
	acc spi.StoredAccount,
	pl Payload,
	creds Credentials,
	cfg Settings,
	label string,
	nextPayload map[string]any,
	bearerToken string,
	wslAuthPath, wslCfgPath string,
) (targets, warns []string) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	addWarn := func(w string) { mu.Lock(); warns = append(warns, w); mu.Unlock() }
	addTarget := func(t string) { mu.Lock(); targets = append(targets, t); mu.Unlock() }

	if wslAuthPath != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			syncWSLFiles(wslAuthPath, wslCfgPath, pl, label, nextPayload, bearerToken, addTarget, addWarn)
		}()
	}
	if pl.AuthMode != "apikey" && p.svc.Host != nil {
		p.launchOpenCodeAndClawSync(ctx, &wg, acc, pl, creds, cfg, addTarget, addWarn)
		p.launchHermesSync(&wg, acc, pl, creds, cfg, addTarget, addWarn)
	}
	wg.Wait()
	return targets, warns
}

func syncWSLFiles(wslAuthPath, wslCfgPath string, pl Payload, label string, nextPayload map[string]any, bearerToken string, addTarget, addWarn func(string)) {
	wslMerged := proto.MergeAuthJSON(wslAuthPath, nextPayload)
	enc, mErr := json.MarshalIndent(wslMerged, "", "  ")
	if mErr != nil {
		return
	}
	if wErr := persistence.AtomicWriteFile(wslAuthPath, append(enc, '\n'), 0o600); wErr != nil {
		addWarn(i18n.T("codex.syncWSLAuthFailed", wErr.Error()))
		return
	}
	addTarget(wslAuthPath)
	if wslCfgChanged, wslCfgErr := proto.SyncConfigTOMLForSwitchWithBearer(wslCfgPath, pl, label, bearerToken); wslCfgErr != nil {
		addWarn(i18n.T("codex.syncWSLConfigFailed", wslCfgErr.Error()))
	} else if wslCfgChanged {
		addTarget(wslCfgPath)
	}
}

func (p *Plugin) launchOpenCodeAndClawSync(
	ctx context.Context,
	wg *sync.WaitGroup,
	acc spi.StoredAccount,
	pl Payload,
	creds Credentials,
	cfg Settings,
	addTarget, addWarn func(string),
) {
	if !cfg.SyncOpenCodeOnSwitch && !cfg.SyncOpenClawOnSwitch {
		return
	}
	expSec := hostenv.JWTExpUnix(creds.AccessToken)
	if strings.TrimSpace(creds.RefreshToken) == "" || expSec <= 0 {
		addWarn(i18n.T("codex.skipOpenCodeClawNoToken"))
		return
	}
	expMs := expSec * 1000
	if cfg.SyncOpenCodeOnSwitch {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.syncOpenCodeEntry(ctx, acc.ID, pl, creds, cfg, expMs, addTarget, addWarn)
		}()
	}
	if cfg.SyncOpenClawOnSwitch {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.syncOpenClawEntry(acc.Identity, pl, creds, expMs, addTarget, addWarn)
		}()
	}
}

func (p *Plugin) syncOpenCodeEntry(ctx context.Context, accID string, pl Payload, creds Credentials, cfg Settings, expMs int64, addTarget, addWarn func(string)) {
	usedV2, v2Target, v2Err := hostenv.SyncOpenCodeV2Credential(ctx, hostenv.OpenCodeV2SyncParams{
		HomeDir: p.svc.Host.HomeDir(), AppDataDir: p.svc.Host.AppDataDir(), Isolated: p.svc.Host.IsolatedHost(),
		IntegrationID: "openai", AccountKey: accID, ManagedPrefix: "cred_motehalo_codex_",
		Label: "MoteHalo", MethodID: "chatgpt-browser", RefreshToken: creds.RefreshToken,
		AccessToken: creds.AccessToken, ExpiresMs: expMs, MetadataAccountID: pl.AccountID,
	})
	ocSynced := false
	if usedV2 {
		if v2Err != nil {
			addWarn(i18n.T("codex.syncOpenCodeV2Failed", v2Err.Error()))
		} else {
			addTarget(v2Target)
			ocSynced = true
		}
	} else {
		entry := map[string]any{"type": "oauth", "access": creds.AccessToken, "refresh": creds.RefreshToken, "expires": expMs}
		if pl.AccountID != "" {
			entry["accountId"] = pl.AccountID
		}
		if ocPath, ocErr := hostenv.UpsertOpenCodeAuthEntry(p.svc.Host.HomeDir(), p.svc.Host.AppDataDir(), p.svc.Host.IsolatedHost(), "openai", entry); ocErr != nil {
			addWarn(i18n.T("codex.syncOpenCodeFailed", ocErr.Error()))
		} else {
			addTarget("OpenCode (" + filepath.Base(ocPath) + ")")
			ocSynced = true
		}
	}
	if ocSynced && cfg.RestartOpenCodeOnSwitch {
		if rErr := hostenv.RestartOpenCodeDesktop(ctx, p.svc.Host.HomeDir(), "", p.svc.Host.IsolatedHost()); rErr != nil {
			addWarn(i18n.T("codex.restartOpenCodeFailed", rErr.Error()))
		}
	}
}

func (p *Plugin) syncOpenClawEntry(identity string, pl Payload, creds Credentials, expMs int64, addTarget, addWarn func(string)) {
	entry := map[string]any{"type": "oauth", "provider": "openai-codex", "access": creds.AccessToken, "refresh": creds.RefreshToken, "expires": expMs}
	if pl.AccountID != "" {
		entry["accountId"] = pl.AccountID
	}
	if identity != "" {
		entry["email"] = identity
	}
	if clawPath, clawErr := hostenv.UpsertOpenClawAuthProfile(p.svc.Host.HomeDir(), p.svc.Host.IsolatedHost(), "openai-codex:default", entry); clawErr != nil {
		addWarn(i18n.T("codex.syncOpenClawFailed", clawErr.Error()))
	} else {
		addTarget("OpenClaw (" + filepath.Base(clawPath) + ")")
	}
}

func (p *Plugin) launchHermesSync(wg *sync.WaitGroup, acc spi.StoredAccount, pl Payload, creds Credentials, cfg Settings, addTarget, addWarn func(string)) {
	if !cfg.SyncHermesOnSwitch {
		return
	}
	if strings.TrimSpace(creds.AccessToken) == "" {
		addWarn(i18n.T("codex.skipHermesNoToken"))
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		hermesEntry := map[string]any{
			"type": "oauth", "access_token": creds.AccessToken, "refresh_token": creds.RefreshToken,
			"id_token": creds.IDToken, "account_id": pl.AccountID, "email": acc.Identity,
		}
		if hPath, hErr := hostenv.UpsertHermesAuthEntry(p.svc.Host.HomeDir(), p.svc.Host.IsolatedHost(), "openai-codex", hermesEntry); hErr != nil {
			addWarn(i18n.T("codex.syncHermesFailed", hErr.Error()))
		} else {
			addTarget("Hermes (" + filepath.Base(hPath) + ")")
		}
	}()
}

func (p *Plugin) restartClientAfterSwitch(ctx context.Context, taskID, label string, foreignFocusHWND uintptr) (bool, []string) {
	if p.svc.SwitchSafety != nil {
		if err := p.svc.SwitchSafety.WaitSwitchCooldown(ctx, taskID, label); err != nil {
			return false, []string{err.Error()}
		}
	}
	p.emitSwitchStage(taskID, 4, label, i18n.T("codex.stageRestartingClient"))
	if lErr := p.LaunchClient(ctx, ""); lErr != nil {
		return false, []string{lErr.Error()}
	}
	if foreignFocusHWND != 0 {
		go func(h uintptr) {
			time.Sleep(350 * time.Millisecond)
			process.RestoreForegroundWindowIfAlive(h)
			time.Sleep(550 * time.Millisecond)
			process.RestoreForegroundWindowIfAlive(h)
		}(foreignFocusHWND)
	}
	return true, nil
}
