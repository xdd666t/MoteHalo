package codex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/logging"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/core/process"
	"mote/backend/internal/feature/codex/proto"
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
	home := p.codexHomeDir()
	mode := proto.ParseCredStoreMode(home)
	if mode == proto.CredModeKeyring || proto.IsDirectKeyringStore(home) {
		if raw, err := proto.ReadWindowsDirectAuth(p.svc.Host, home); err == nil && len(raw) > 0 {
			return raw, nil
		}
		if raw, err := proto.ReadWindowsAgeAuth(p.svc.Host, home, filepath.Join(home, "secrets", "codex_auth.age")); err == nil && len(raw) > 0 {
			return raw, nil
		}
	}
	if raw, err := os.ReadFile(p.authJSONPath()); err == nil && len(bytes.TrimSpace(raw)) > 0 {
		return raw, nil
	}
	if raw, err := proto.ReadWindowsAgeAuth(p.svc.Host, home, filepath.Join(home, "secrets", "codex_auth.age")); err == nil && len(raw) > 0 {
		return raw, nil
	}
	if raw, err := proto.ReadWindowsDirectAuth(p.svc.Host, home); err == nil && len(raw) > 0 {
		return raw, nil
	}
	return nil, fmt.Errorf("未在本机找到 Codex 登录文件 (%s)", p.authJSONPath())
}

func (p *Plugin) mergeActiveAuthJSON(authPath string, next map[string]any) map[string]any {
	if raw, err := p.readLocalAuthRaw(); err == nil && len(raw) > 0 {
		return proto.MergeAuthJSONFromRaw(raw, next)
	}
	return proto.MergeAuthJSON(authPath, next)
}

func (p *Plugin) syncActiveLocalBeforeSwitch(ctx context.Context) {
	raw, err := p.readLocalAuthRaw()
	if err != nil {
		return
	}
	accs, err := p.svc.Store.ListAccounts(ctx)
	if err != nil {
		return
	}
	for _, a := range accs {
		pl := proto.DecodePayload(a)
		if pl.AuthMode != "apikey" && proto.RawMatchesAccount(raw, a, pl, p.openCredentials(a)) {
			_, _ = p.syncAccountFromLocalAuthority(ctx, a)
			return
		}
	}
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
	if !proto.ShouldAdoptLocalSnapshot(localAcc, localRef, hostenv.ParseTimestampMs(af.LastRefresh)/1000, creds.AccessToken, creds.RefreshToken, pl.TokenUpdatedAt) {
		return acc, false
	}
	creds.AccessToken = localAcc
	if localRef != "" {
		creds.RefreshToken = localRef
	}
	if localID != "" {
		creds.IDToken = localID
	}
	pl.TokenGeneration++
	pl.TokenUpdatedAt = time.Now().Unix()
	sealed := p.sealCredentials(creds)
	updated, err := p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
		CredentialsSealed: &sealed, Payload: hostenv.MustMarshalJSON(pl),
		RequiresReauth: hostenv.BoolPtr(false), ReauthReason: hostenv.StrPtr(""),
	})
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
		return nil, fmt.Errorf("解析本机 Codex auth.json 失败: %w", err)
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
		return nil, errors.New("本机 Codex auth.json 缺少有效 OAuth Token 或 API Key")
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
	p.syncActiveLocalBeforeSwitch(ctx)
	if latest, found, _ := p.svc.Store.GetAccount(ctx, acc.ID); found {
		acc = latest
		pl = proto.DecodePayload(acc)
	}

	label := spi.NonEmptyOr(acc.Identity, acc.DisplayName)
	taskID := "sw_" + spi.RandomHex(4)
	p.emitSwitchStage(taskID, 1, label, "正在校验凭据与留存切前快照")

	acc, pl, creds, warns, err := p.refreshExpiredBeforeSwitch(ctx, acc, pl)
	if err != nil {
		return spi.SwitchResult{}, err
	}
	cfg := p.loadSettings(ctx)
	restartClient := opts.ShouldRestartClient()
	home, authPath, cfgPath := p.codexHomeDir(), p.authJSONPath(), p.configTOMLPath()
	agePath := filepath.Join(home, "secrets", "codex_auth.age")
	snapID, wslAuthPath, wslCfgPath := p.captureSwitchSnapshot(cfg, home, authPath, agePath, cfgPath)

	useSpec := (strings.EqualFold(opts.Target, "specified") || (opts.Target == "" && cfg.RestartAppOnSwitch)) && cfg.SpecifiedAppPath != ""
	var foreignFocusHWND uintptr
	if restartClient {
		foreignFocusHWND = p.stopClientBeforeSwitch(ctx, taskID, label, opts, cfg, useSpec)
	}

	p.emitSwitchStage(taskID, 3, label, "正在原子写入 Codex 登录凭据")
	nextPayload, err := proto.BuildAuthPayload(pl, creds)
	if err != nil {
		return spi.SwitchResult{}, err
	}
	merged := p.mergeActiveAuthJSON(authPath, nextPayload)
	writtenTargets, err := proto.WriteCredStoreForSwitch(p.svc.Host, home, authPath, agePath, merged)
	if err != nil {
		return spi.SwitchResult{}, err
	}
	if cfgChanged, cfgErr := proto.SyncConfigTOMLForSwitch(cfgPath, pl, label); cfgErr != nil {
		return spi.SwitchResult{}, fmt.Errorf("同步 Codex config.toml 失败: %w", cfgErr)
	} else if cfgChanged {
		writtenTargets = append(writtenTargets, cfgPath)
	}

	extTargets, extWarns := p.syncExternalToolsOnSwitch(ctx, acc, pl, creds, cfg, label, nextPayload, wslAuthPath, wslCfgPath)
	writtenTargets = append(writtenTargets, extTargets...)
	warns = append(warns, extWarns...)

	restarted := false
	if restartClient {
		var rWarns []string
		restarted, rWarns = p.restartClientAfterSwitch(ctx, taskID, label, cfg, useSpec, foreignFocusHWND)
		warns = append(warns, rWarns...)
	}

	warnText := strings.Join(warns, "；")
	writtenStr := strings.Join(writtenTargets, " | ")
	if p.svc.SwitchSafety != nil {
		p.svc.SwitchSafety.EmitDone(taskID, label, warnText)
	}
	return spi.SwitchResult{
		Platform: PlatformID, AccountID: acc.ID, AccountLabel: label,
		SnapshotID: snapID, WrittenTarget: writtenStr, Restarted: restarted, RestartWarn: warnText,
	}, nil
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
	refreshed, errCode, err := p.refreshToken(ctx, creds.RefreshToken, creds.IDToken, creds.AccessToken)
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
		return acc, pl, creds, []string{"切号前刷新临期 Token 遇临时故障，已沿用当前有效凭据继续切号"}, nil
	}
	p.recordAuthError(ctx, acc, pl, logging.RedactSecrets(friendly), reauth, revoked)
	return acc, pl, creds, nil, fmt.Errorf("切号前刷新过期 Codex Token 失败: %s", logging.RedactSecrets(friendly))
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

func (p *Plugin) stopClientBeforeSwitch(ctx context.Context, taskID, label string, opts spi.SwitchOptions, cfg Settings, useSpec bool) uintptr {
	var foreignFocusHWND uintptr
	if strings.EqualFold(strings.TrimSpace(opts.Trigger), "auto") && (p.svc.Host == nil || !p.svc.Host.IsolatedHost()) {
		foreignFocusHWND = captureForeignForegroundWindow()
	}
	p.emitSwitchStage(taskID, 2, label, "正在完整关闭 Codex 客户端进程树")
	if useSpec && !process.IsWindowsAppsPath(cfg.SpecifiedAppPath) {
		specPath := strings.TrimSpace(cfg.SpecifiedAppPath)
		if strings.HasSuffix(strings.ToLower(specPath), ".app") {
			_ = p.svc.Host.Launcher().StopProcessTree(ctx, nil, []string{filepath.Base(specPath) + "/"}, 6*time.Second)
		} else {
			_ = p.svc.Host.Launcher().StopProcessTree(ctx, []string{filepath.Base(specPath)}, nil, 6*time.Second)
		}
		return foreignFocusHWND
	}
	_ = p.StopClient(ctx, "")
	return foreignFocusHWND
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
			syncWSLFiles(wslAuthPath, wslCfgPath, pl, label, nextPayload, addTarget, addWarn)
		}()
	}
	if pl.AuthMode != "apikey" && p.svc.Host != nil {
		p.launchOpenCodeAndClawSync(ctx, &wg, acc, pl, creds, cfg, addTarget, addWarn)
		p.launchHermesSync(&wg, acc, pl, creds, cfg, addTarget, addWarn)
	}
	wg.Wait()
	return targets, warns
}

func syncWSLFiles(wslAuthPath, wslCfgPath string, pl Payload, label string, nextPayload map[string]any, addTarget, addWarn func(string)) {
	wslMerged := proto.MergeAuthJSON(wslAuthPath, nextPayload)
	enc, mErr := json.MarshalIndent(wslMerged, "", "  ")
	if mErr != nil {
		return
	}
	if wErr := persistence.AtomicWriteFile(wslAuthPath, append(enc, '\n'), 0o600); wErr != nil {
		addWarn("同步 WSL auth.json 失败: " + wErr.Error())
		return
	}
	addTarget(wslAuthPath)
	if wslCfgChanged, wslCfgErr := proto.SyncConfigTOMLForSwitch(wslCfgPath, pl, label); wslCfgErr != nil {
		addWarn("同步 WSL config.toml 失败: " + wslCfgErr.Error())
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
		addWarn("缺少 refresh_token 或有效到期时间，已跳过 OpenCode / OpenClaw 同步")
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
		IntegrationID: "openai", AccountKey: accID, ManagedPrefix: "cred_mote_codex_",
		Label: "Mote", MethodID: "chatgpt-browser", RefreshToken: creds.RefreshToken,
		AccessToken: creds.AccessToken, ExpiresMs: expMs, MetadataAccountID: pl.AccountID,
	})
	ocSynced := false
	if usedV2 {
		if v2Err != nil {
			addWarn("同步 OpenCode V2 失败: " + v2Err.Error())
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
			addWarn("同步 OpenCode 失败: " + ocErr.Error())
		} else {
			addTarget("OpenCode (" + filepath.Base(ocPath) + ")")
			ocSynced = true
		}
	}
	if ocSynced && cfg.RestartOpenCodeOnSwitch {
		if rErr := hostenv.RestartOpenCodeDesktop(ctx, p.svc.Host.HomeDir(), "", p.svc.Host.IsolatedHost()); rErr != nil {
			addWarn("重启 OpenCode 失败: " + rErr.Error())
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
		addWarn("同步 OpenClaw 失败: " + clawErr.Error())
	} else {
		addTarget("OpenClaw (" + filepath.Base(clawPath) + ")")
	}
}

func (p *Plugin) launchHermesSync(wg *sync.WaitGroup, acc spi.StoredAccount, pl Payload, creds Credentials, cfg Settings, addTarget, addWarn func(string)) {
	if !cfg.SyncHermesOnSwitch {
		return
	}
	if strings.TrimSpace(creds.AccessToken) == "" {
		addWarn("缺少 access_token，已跳过 Hermes 同步")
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
			addWarn("同步 Hermes 失败: " + hErr.Error())
		} else {
			addTarget("Hermes (" + filepath.Base(hPath) + ")")
		}
	}()
}

func (p *Plugin) restartClientAfterSwitch(ctx context.Context, taskID, label string, cfg Settings, useSpec bool, foreignFocusHWND uintptr) (bool, []string) {
	p.emitSwitchStage(taskID, 4, label, "正在重启 Codex 客户端")
	restarted := false
	var warns []string
	if useSpec && !process.IsWindowsAppsPath(cfg.SpecifiedAppPath) {
		if !hostenv.FileExistsRegular(cfg.SpecifiedAppPath) {
			warns = append(warns, "指定重启应用路径不存在: "+cfg.SpecifiedAppPath)
		} else if _, lErr := p.svc.Host.Launcher().LaunchDetachedWithEnv(cfg.SpecifiedAppPath, nil, nil, ""); lErr != nil {
			warns = append(warns, "重启指定应用失败: "+lErr.Error())
		} else {
			restarted = true
		}
	} else if lErr := p.LaunchClient(ctx, ""); lErr != nil {
		warns = append(warns, lErr.Error())
	} else {
		restarted = true
	}
	if restarted && foreignFocusHWND != 0 {
		go func(h uintptr) {
			for _, delay := range []time.Duration{350 * time.Millisecond, 900 * time.Millisecond} {
				time.Sleep(delay)
				process.RestoreForegroundWindowIfAlive(h)
			}
		}(foreignFocusHWND)
	}
	return restarted, warns
}
