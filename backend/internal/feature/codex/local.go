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
)

type authFile struct {
	AuthMode            string      `json:"auth_mode,omitempty"`
	OpenAIAPIKey        any         `json:"OPENAI_API_KEY"`
	BaseURL             string      `json:"base_url,omitempty"`
	Tokens              *authTokens `json:"tokens,omitempty"`
	PersonalAccessToken string      `json:"personal_access_token,omitempty"`
	LastRefresh         any         `json:"last_refresh,omitempty"`
}

type authTokens struct {
	IDToken      string `json:"id_token"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	AccountID    string `json:"account_id,omitempty"`
}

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
	if _, err := p.readWindowsDirectAuth(home); err == nil {
		return true, hostenv.OSCredentialStoreLabel() + " (Codex Auth)"
	}
	return false, ap
}

func (p *Plugin) readLocalAuthRaw() ([]byte, error) {
	home := p.codexHomeDir()
	mode := parseCredStoreMode(home)
	if mode == credModeKeyring || isDirectKeyringStore(home) {
		if raw, err := p.readWindowsDirectAuth(home); err == nil && len(raw) > 0 {
			return raw, nil
		}
		if raw, err := p.readWindowsAgeAuth(home, filepath.Join(home, "secrets", "codex_auth.age")); err == nil && len(raw) > 0 {
			return raw, nil
		}
	}
	if raw, err := os.ReadFile(p.authJSONPath()); err == nil && len(bytes.TrimSpace(raw)) > 0 {
		return raw, nil
	}
	if raw, err := p.readWindowsAgeAuth(home, filepath.Join(home, "secrets", "codex_auth.age")); err == nil && len(raw) > 0 {
		return raw, nil
	}
	if raw, err := p.readWindowsDirectAuth(home); err == nil && len(raw) > 0 {
		return raw, nil
	}
	return nil, fmt.Errorf("未在本机找到 Codex 登录文件 (%s)", p.authJSONPath())
}

func (p *Plugin) ImportLocal(ctx context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	raw, err := p.readLocalAuthRaw()
	if err != nil {
		return nil, err
	}
	var af authFile
	if err = json.Unmarshal(raw, &af); err != nil {
		return nil, fmt.Errorf("解析本机 Codex auth.json 失败: %w", err)
	}
	baseURL, apiModel := parseConfigTOML(p.configTOMLPath())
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
	targetID := strings.TrimSpace(reauthID)
	if targetID == "" {
		targetID = spi.StableID("codex", email+"|"+ident.AccountID+"|"+ident.OrganizationID)
	}
	pl := Payload{
		AuthMode: "oauth", UserID: ident.UserID, PlanType: ident.PlanType,
		AccountID: ident.AccountID, OrganizationID: ident.OrganizationID,
		SubscriptionActiveUntil: ident.SubscriptionActiveUntil,
		TokenGeneration: 1, TokenUpdatedAt: time.Now().Unix(),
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
	pl := decodePayload(acc)
	if err := validateSwitchPreconditions(acc, pl); err != nil {
		return spi.SwitchResult{}, err
	}
	p.syncActiveLocalBeforeSwitch(ctx)
	if latest, found, _ := p.svc.Store.GetAccount(ctx, acc.ID); found {
		acc = latest
		pl = decodePayload(acc)
	}

	label := spi.NonEmptyOr(acc.Identity, acc.DisplayName)
	taskID := "sw_" + spi.RandomHex(4)
	if p.svc.SwitchSafety != nil {
		p.svc.SwitchSafety.EmitStage(taskID, 1, 4, label, "正在校验凭据与留存切前快照")
	}

	creds := p.openCredentials(acc)
	var warns []string
	if pl.AuthMode != "apikey" && isJWTExpired(creds.AccessToken) && creds.RefreshToken != "" {
		origCreds := creds
		refreshed, errCode, err := p.refreshToken(ctx, creds.RefreshToken, creds.IDToken, creds.AccessToken)
		if err != nil {
			class, reauth, revoked, friendly := classifyAuthError(errCode, err.Error())
			if class == authErrReused {
				if synced, changed := p.syncAccountFromLocalAuthority(ctx, acc); changed {
					acc = synced
					pl = decodePayload(acc)
					creds = p.openCredentials(acc)
					err = nil
				}
			}
			if err != nil {
				expUnix := hostenv.JWTExpUnix(creds.AccessToken)
				if class == authErrTransient && !reauth && !revoked && expUnix > time.Now().Unix()+60 {
					warns = append(warns, "切号前刷新临期 Token 遇临时故障，已沿用当前有效凭据继续切号")
				} else {
					p.recordAuthError(ctx, acc, pl, logging.RedactSecrets(friendly), reauth, revoked)
					return spi.SwitchResult{}, fmt.Errorf("切号前刷新过期 Codex Token 失败: %s", logging.RedactSecrets(friendly))
				}
			}
		} else {
			creds.AccessToken, creds.RefreshToken, creds.IDToken = refreshed.AccessToken, refreshed.RefreshToken, refreshed.IDToken
			acc, pl, creds, _ = p.persistRotatedCredentialsIfCurrent(ctx, acc, origCreds, pl, creds, time.Now().Unix())
		}
	}

	cfg := p.loadSettings(ctx)
	restartClient := opts.ShouldRestartClient()

	home := p.codexHomeDir()
	authPath := p.authJSONPath()
	cfgPath := p.configTOMLPath()
	agePath := filepath.Join(home, "secrets", "codex_auth.age")
	snapFiles := []string{authPath, agePath, cfgPath}
	var wslAuthPath, wslCfgPath string
	if cfg.SyncWSL && cfg.WSLConfigDir != "" {
		wslAuthPath = filepath.Join(cfg.WSLConfigDir, "auth.json")
		wslCfgPath = filepath.Join(cfg.WSLConfigDir, "config.toml")
		snapFiles = append(snapFiles, wslAuthPath, wslCfgPath)
	}
	if cfg.SyncOpenCodeOnSwitch && p.svc.Host != nil {
		if ocPath := hostenv.ResolveOpenCodeAuthPath(p.svc.Host.HomeDir(), p.svc.Host.AppDataDir(), p.svc.Host.IsolatedHost()); ocPath != "" && hostenv.FileExistsRegular(ocPath) {
			snapFiles = append(snapFiles, ocPath)
		}
	}
	if cfg.SyncOpenClawOnSwitch && p.svc.Host != nil {
		if clawPath := hostenv.ResolveOpenClawAuthProfilesPath(p.svc.Host.HomeDir(), p.svc.Host.IsolatedHost()); clawPath != "" && hostenv.FileExistsRegular(clawPath) {
			snapFiles = append(snapFiles, clawPath)
		}
	}
	if cfg.SyncHermesOnSwitch && p.svc.Host != nil {
		if hermesPath := hostenv.ResolveHermesAuthPath(p.svc.Host.HomeDir(), p.svc.Host.IsolatedHost()); hermesPath != "" && hostenv.FileExistsRegular(hermesPath) {
			snapFiles = append(snapFiles, hermesPath)
		}
	}
	credSpecs := append(codexCredSpecs(home, "codex", "secrets"), codexCredSpecs(home, "Codex Auth", "cli")...)
	snapID := ""
	if p.svc.SwitchSafety != nil {
		snapID = p.svc.SwitchSafety.CaptureSnapshot(PlatformID, snapFiles, credSpecs)
	}

	restarted := false
	useSpec := (strings.EqualFold(opts.Target, "specified") || (opts.Target == "" && cfg.RestartAppOnSwitch)) && cfg.SpecifiedAppPath != ""
	var foreignFocusHWND uintptr
	if restartClient {
		if strings.EqualFold(strings.TrimSpace(opts.Trigger), "auto") && (p.svc.Host == nil || !p.svc.Host.IsolatedHost()) {
			if hwnd, pid := process.CaptureForegroundWindow(); hwnd != 0 && pid != 0 {
				isCodex := false
				for _, cp := range process.FindPIDsByImageNames([]string{"Codex.exe", "codex.exe"}) {
					if cp == pid {
						isCodex = true
						break
					}
				}
				if !isCodex {
					foreignFocusHWND = hwnd
				}
			}
		}
		if p.svc.SwitchSafety != nil {
			p.svc.SwitchSafety.EmitStage(taskID, 2, 4, label, "正在完整关闭 Codex 客户端进程树")
		}
		if useSpec && !process.IsWindowsAppsPath(cfg.SpecifiedAppPath) {
			specPath := strings.TrimSpace(cfg.SpecifiedAppPath)
			if strings.HasSuffix(strings.ToLower(specPath), ".app") {
				_ = p.svc.Host.Launcher().StopProcessTree(ctx, nil, []string{filepath.Base(specPath) + "/"}, 6*time.Second)
			} else {
				_ = p.svc.Host.Launcher().StopProcessTree(ctx, []string{filepath.Base(specPath)}, nil, 6*time.Second)
			}
		} else {
			_ = p.StopClient(ctx, "")
		}
	}

	if p.svc.SwitchSafety != nil {
		p.svc.SwitchSafety.EmitStage(taskID, 3, 4, label, "正在原子写入 Codex 登录凭据")
	}
	nextPayload, err := buildAuthPayload(pl, creds)
	if err != nil {
		return spi.SwitchResult{}, err
	}
	merged := p.mergeActiveAuthJSON(authPath, nextPayload)
	writtenTargets, err := p.writeCredStoreForSwitch(home, authPath, agePath, merged)
	if err != nil {
		return spi.SwitchResult{}, err
	}
	cfgChanged, cfgErr := syncConfigTOMLForSwitch(cfgPath, pl, label)
	if cfgErr != nil {
		return spi.SwitchResult{}, fmt.Errorf("同步 Codex config.toml 失败: %w", cfgErr)
	}
	if cfgChanged {
		writtenTargets = append(writtenTargets, cfgPath)
	}
	// 并发同步 WSL / OpenCode / OpenClaw / Hermes 外设凭据，消除串行阻塞拉长切号时间。
	var syncWG sync.WaitGroup
	var syncMu sync.Mutex
	addWarn := func(w string) {
		syncMu.Lock()
		warns = append(warns, w)
		syncMu.Unlock()
	}
	addTarget := func(t string) {
		syncMu.Lock()
		writtenTargets = append(writtenTargets, t)
		syncMu.Unlock()
	}

	if wslAuthPath != "" {
		syncWG.Add(1)
		go func() {
			defer syncWG.Done()
			wslMerged := mergeAuthJSON(wslAuthPath, nextPayload)
			if enc, mErr := json.MarshalIndent(wslMerged, "", "  "); mErr == nil {
				if wErr := persistence.AtomicWriteFile(wslAuthPath, append(enc, '\n'), 0o600); wErr != nil {
					addWarn("同步 WSL auth.json 失败: " + wErr.Error())
				} else {
					addTarget(wslAuthPath)
					if wslCfgChanged, wslCfgErr := syncConfigTOMLForSwitch(wslCfgPath, pl, label); wslCfgErr != nil {
						addWarn("同步 WSL config.toml 失败: " + wslCfgErr.Error())
					} else if wslCfgChanged {
						addTarget(wslCfgPath)
					}
				}
			}
		}()
	}
	if pl.AuthMode != "apikey" && p.svc.Host != nil {
		if cfg.SyncOpenCodeOnSwitch || cfg.SyncOpenClawOnSwitch {
			expSec := hostenv.JWTExpUnix(creds.AccessToken)
			if strings.TrimSpace(creds.RefreshToken) == "" || expSec <= 0 {
				addWarn("缺少 refresh_token 或有效到期时间，已跳过 OpenCode / OpenClaw 同步")
			} else {
				expMs := expSec * 1000
				if cfg.SyncOpenCodeOnSwitch {
					syncWG.Add(1)
					go func() {
						defer syncWG.Done()
						usedV2, v2Target, v2Err := hostenv.SyncOpenCodeV2Credential(ctx, hostenv.OpenCodeV2SyncParams{
							HomeDir:           p.svc.Host.HomeDir(),
							AppDataDir:        p.svc.Host.AppDataDir(),
							Isolated:          p.svc.Host.IsolatedHost(),
							IntegrationID:     "openai",
							AccountKey:        acc.ID,
							ManagedPrefix:     "cred_mote_codex_",
							Label:             "Mote",
							MethodID:          "chatgpt-browser",
							RefreshToken:      creds.RefreshToken,
							AccessToken:       creds.AccessToken,
							ExpiresMs:         expMs,
							MetadataAccountID: pl.AccountID,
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
							entry := map[string]any{
								"type":    "oauth",
								"access":  creds.AccessToken,
								"refresh": creds.RefreshToken,
								"expires": expMs,
							}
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
					}()
				}
				if cfg.SyncOpenClawOnSwitch {
					syncWG.Add(1)
					go func() {
						defer syncWG.Done()
						entry := map[string]any{
							"type":     "oauth",
							"provider": "openai-codex",
							"access":   creds.AccessToken,
							"refresh":  creds.RefreshToken,
							"expires":  expMs,
						}
						if pl.AccountID != "" {
							entry["accountId"] = pl.AccountID
						}
						if acc.Identity != "" {
							entry["email"] = acc.Identity
						}
						if clawPath, clawErr := hostenv.UpsertOpenClawAuthProfile(p.svc.Host.HomeDir(), p.svc.Host.IsolatedHost(), "openai-codex:default", entry); clawErr != nil {
							addWarn("同步 OpenClaw 失败: " + clawErr.Error())
						} else {
							addTarget("OpenClaw (" + filepath.Base(clawPath) + ")")
						}
					}()
				}
			}
		}
		if cfg.SyncHermesOnSwitch {
			if strings.TrimSpace(creds.AccessToken) == "" {
				addWarn("缺少 access_token，已跳过 Hermes 同步")
			} else {
				syncWG.Add(1)
				go func() {
					defer syncWG.Done()
					hermesEntry := map[string]any{
						"type":          "oauth",
						"access_token":  creds.AccessToken,
						"refresh_token": creds.RefreshToken,
						"id_token":      creds.IDToken,
						"account_id":    pl.AccountID,
						"email":         acc.Identity,
					}
					if hPath, hErr := hostenv.UpsertHermesAuthEntry(p.svc.Host.HomeDir(), p.svc.Host.IsolatedHost(), "openai-codex", hermesEntry); hErr != nil {
						addWarn("同步 Hermes 失败: " + hErr.Error())
					} else {
						addTarget("Hermes (" + filepath.Base(hPath) + ")")
					}
				}()
			}
		}
	}
	syncWG.Wait()

	if restartClient {
		if p.svc.SwitchSafety != nil {
			p.svc.SwitchSafety.EmitStage(taskID, 4, 4, label, "正在重启 Codex 客户端")
		}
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

func buildAuthPayload(pl Payload, creds Credentials) (map[string]any, error) {
	if pl.AuthMode == "apikey" {
		if creds.APIKey == "" {
			return nil, errors.New("API Key 账号缺少有效密钥")
		}
		return map[string]any{"auth_mode": "apikey", "OPENAI_API_KEY": creds.APIKey}, nil
	}
	if creds.AccessToken == "" {
		return nil, errors.New("Codex OAuth 账号缺少 access_token")
	}
	if creds.IDToken == "" && creds.RefreshToken == "" {
		return map[string]any{"OPENAI_API_KEY": nil, "personal_access_token": creds.AccessToken}, nil
	}
	tokObj := map[string]any{"id_token": creds.IDToken, "access_token": creds.AccessToken, "refresh_token": creds.RefreshToken}
	if pl.AccountID != "" {
		tokObj["account_id"] = pl.AccountID
	}
	out := map[string]any{"auth_mode": "chatgpt", "OPENAI_API_KEY": nil, "tokens": tokObj}
	if pl.TokenUpdatedAt > 0 {
		out["last_refresh"] = time.Unix(pl.TokenUpdatedAt, 0).UTC().Format(time.RFC3339)
	}
	return out, nil
}

func validateSwitchPreconditions(acc spi.StoredAccount, pl Payload) error {
	if pl.AuthMode == "apikey" {
		return nil
	}
	if pl.DeviceRestricted {
		return errors.New("该 Codex 账号已触发设备限制（Device limit reached），已拦截切号")
	}
	if pl.TokenRevoked {
		return errors.New("该 Codex 账号授权已被撤销或失效，请重新登录后再切换")
	}
	if acc.RequiresReauth {
		return errors.New("该 Codex 账号需要重新授权后再切换")
	}
	return nil
}
