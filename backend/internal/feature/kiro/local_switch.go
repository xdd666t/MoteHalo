package kiro

import (
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/ai/fingerprint"
	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

const (
	kiroLocalAuthFileName = "kiro-auth-token.json"
	kiroLocalUsageDBKey   = "kiro.kiroAgent"
)

type upsertInput struct {
	Email         string
	UserID        string
	LoginProvider string
	AuthMethod    string
	IDCRegion     string
	IssuerURL     string
	ClientID      string
	ClientIDHash  string
	Scopes        string
	LoginHint     string
	TokenType     string
	ExpiresAt     int64
	Status        string
	StatusReason  string
	AccessToken   string
	RefreshToken  string
	ClientSecret  string
	AuthRaw       map[string]any
	ProfileRaw    map[string]any
	UsageRaw      map[string]any
}

func computeClientIDHash(startURL string) string {
	sum := sha1.Sum([]byte(strings.TrimSpace(startURL)))
	return hex.EncodeToString(sum[:])
}

func isValidClientIDHash(s string) bool {
	if len(s) != 40 {
		return false
	}
	for _, ch := range s {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return false
		}
	}
	return true
}

func (p *Plugin) readLocalAuth() (upsertInput, error) {
	authPath := p.authTokenPath()
	raw, err := os.ReadFile(authPath)
	if err != nil {
		return upsertInput{}, fmt.Errorf("%s", i18n.T("kiro.localAuthNotFound", authPath))
	}
	var authRaw map[string]any
	if err := json.Unmarshal(raw, &authRaw); err != nil || authRaw == nil {
		return upsertInput{}, errors.New(i18n.T("kiro.parseAuthTokenFailed"))
	}

	var profileRaw map[string]any
	if pRaw, err := os.ReadFile(p.profilePath()); err == nil {
		_ = json.Unmarshal(pRaw, &profileRaw)
	}

	var usageRaw map[string]any
	if dbPath := p.stateDBPath(); hostenv.FileExistsRegular(dbPath) {
		if db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=ro&_busy_timeout=2000", filepath.ToSlash(dbPath))); err == nil {
			var val string
			if db.QueryRow(`SELECT value FROM ItemTable WHERE key = ?`, kiroLocalUsageDBKey).Scan(&val) == nil {
				_ = json.Unmarshal([]byte(val), &usageRaw)
			}
			_ = db.Close()
		}
	}

	clientIDHash := strings.ToLower(hostenv.FirstString(authRaw, "clientIdHash", "client_id_hash"))
	clientID := hostenv.FirstString(authRaw, "clientId", "client_id")
	clientSecret := hostenv.FirstString(authRaw, "clientSecret", "client_secret")
	if isValidClientIDHash(clientIDHash) {
		if regBytes, err := os.ReadFile(filepath.Join(p.ssoCacheDir(), clientIDHash+".json")); err == nil {
			var reg map[string]any
			if json.Unmarshal(regBytes, &reg) == nil && reg != nil {
				if clientID == "" {
					clientID = hostenv.FirstString(reg, "clientId", "client_id")
				}
				if clientSecret == "" {
					clientSecret = hostenv.FirstString(reg, "clientSecret", "client_secret")
				}
				authRaw["clientRegistration"] = reg
			}
		}
	}

	accessTok := hostenv.FirstString(authRaw, "accessToken", "access_token", "token")
	refreshTok := hostenv.FirstString(authRaw, "refreshToken", "refresh_token")
	if accessTok == "" && refreshTok == "" {
		return upsertInput{}, errors.New("KIRO_IMPORT_MISSING_CREDENTIALS")
	}
	authMethod := hostenv.FirstString(authRaw, "authMethod", "auth_method")
	if authMethod == "" {
		if clientIDHash != "" || hostenv.FirstString(authRaw, "startUrl", "issuerUrl") != "" {
			authMethod = "IdC"
		} else {
			authMethod = "social"
		}
	}
	provider := spi.NonEmptyOr(hostenv.FirstString(authRaw, "provider", "loginProvider"), hostenv.FirstString(profileRaw, "provider", "loginProvider", "name"))
	if provider == "" && authMethod == "IdC" {
		provider = "BuilderId"
	}
	email := spi.NonEmptyOr(
		hostenv.ExtractNestedString(usageRaw, []string{"userInfo", "email"}, []string{"email"}),
		spi.NonEmptyOr(hostenv.FirstString(profileRaw, "email", "primaryEmail"), hostenv.FirstString(authRaw, "email", "userEmail", "loginHint")),
	)
	if email == "" {
		if claims := hostenv.DecodeJWTPayload(accessTok); claims != nil {
			email = hostenv.FirstString(claims, "email", "preferred_username")
		}
	}
	if email == "" {
		email = "unknown@kiro.local"
	}
	userID := spi.NonEmptyOr(
		hostenv.ExtractNestedString(usageRaw, []string{"userInfo", "userId"}, []string{"userId"}),
		spi.NonEmptyOr(hostenv.FirstString(profileRaw, "userId", "id", "arn"), hostenv.FirstString(authRaw, "userId", "sub", "profileArn")),
	)
	return upsertInput{
		Email: strings.ToLower(strings.TrimSpace(email)), UserID: userID, LoginProvider: provider,
		AuthMethod: authMethod, IDCRegion: spi.NonEmptyOr(hostenv.FirstString(authRaw, "region", "idcRegion"), "us-east-1"),
		IssuerURL: hostenv.FirstString(authRaw, "startUrl", "issuerUrl", "issuer_url"),
		ClientID:  clientID, ClientIDHash: clientIDHash, Scopes: hostenv.FirstString(authRaw, "scopes"),
		LoginHint:   hostenv.FirstString(authRaw, "loginHint", "login_hint"),
		TokenType:   spi.NonEmptyOr(hostenv.FirstString(authRaw, "tokenType", "token_type"), "Bearer"),
		ExpiresAt:   hostenv.ParseTimestampMs(authRaw["expiresAt"]),
		AccessToken: accessTok, RefreshToken: refreshTok, ClientSecret: clientSecret,
		AuthRaw: authRaw, ProfileRaw: profileRaw, UsageRaw: usageRaw,
	}, nil
}

func (p *Plugin) buildUpsertCmd(in upsertInput, forceID string) spi.UpsertAccountCmd {
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if email == "" {
		email = "unknown@kiro.local"
	}
	hash := strings.ToLower(strings.TrimSpace(in.ClientIDHash))
	if hash == "" && in.IssuerURL != "" {
		hash = computeClientIDHash(in.IssuerURL)
	}
	pl := Payload{
		UserID: in.UserID, LoginProvider: in.LoginProvider, AuthMethod: spi.NonEmptyOr(in.AuthMethod, "social"),
		IDCRegion: spi.NonEmptyOr(in.IDCRegion, "us-east-1"), IssuerURL: in.IssuerURL,
		ClientID: in.ClientID, ClientIDHash: hash, Scopes: in.Scopes, LoginHint: in.LoginHint,
		TokenType: spi.NonEmptyOr(in.TokenType, "Bearer"), ExpiresAt: in.ExpiresAt,
	}
	var quotaRaw json.RawMessage
	if in.UsageRaw != nil {
		quotaRaw = hostenv.MustMarshalJSON(parseKiroQuota(in.UsageRaw))
	}
	seed := strings.ToLower(spi.NonEmptyOr(in.UserID, spi.NonEmptyOr(func() string {
		if email != "unknown@kiro.local" {
			return email
		}
		return ""
	}(), spi.NonEmptyOr(in.RefreshToken, in.AccessToken))))
	id := spi.NonEmptyOr(strings.TrimSpace(forceID), spi.StableID("kr", seed))
	return spi.UpsertAccountCmd{
		ID: id, Platform: PlatformID, Identity: email, DisplayName: email,
		CredentialsSealed: p.sealCredentials(Credentials{
			AccessToken: strings.TrimSpace(in.AccessToken), RefreshToken: strings.TrimSpace(in.RefreshToken),
			ClientSecret: strings.TrimSpace(in.ClientSecret), AuthRaw: in.AuthRaw, ProfileRaw: in.ProfileRaw, UsageRaw: in.UsageRaw,
		}),
		Payload: hostenv.MustMarshalJSON(pl), Quota: quotaRaw, MarkUsed: true,
	}
}

func (p *Plugin) ImportLocal(_ context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	in, err := p.readLocalAuth()
	if err != nil {
		return nil, err
	}
	cmd := p.buildUpsertCmd(in, "")
	cmd.SetActive = true
	return []spi.UpsertAccountCmd{cmd}, nil
}

func (p *Plugin) ImportTokens(ctx context.Context, text string) (int, int, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0, 0, errors.New(i18n.T("kiro.pastePrompt"))
	}
	var items []map[string]any
	if strings.HasPrefix(trimmed, "[") {
		_ = json.Unmarshal([]byte(trimmed), &items)
	} else if strings.HasPrefix(trimmed, "{") {
		var obj map[string]any
		if json.Unmarshal([]byte(trimmed), &obj) == nil && obj != nil {
			items = []map[string]any{obj}
		}
	}
	if len(items) > 0 {
		added, updated := p.importKiroJSONItems(ctx, items)
		if added+updated == 0 {
			return 0, 0, errors.New(i18n.T("kiro.jsonNoValidCred"))
		}
		return added, updated, nil
	}
	added, updated := 0, 0
	for _, line := range strings.Split(trimmed, "\n") {
		tok := strings.TrimSpace(line)
		if tok == "" || strings.HasPrefix(tok, "#") {
			continue
		}
		cmd := p.buildUpsertCmd(upsertInput{Email: "unknown@kiro.local", AuthMethod: "social", RefreshToken: tok}, "")
		p.upsertImportedKiroCmd(ctx, cmd, &added, &updated)
	}
	if added+updated == 0 {
		return 0, 0, errors.New(i18n.T("kiro.unrecognizedToken"))
	}
	return added, updated, nil
}

func (p *Plugin) importKiroJSONItems(ctx context.Context, items []map[string]any) (added, updated int) {
	for _, m := range items {
		cmd, ok, err := p.ClaimImportItem(m, PlatformID)
		if err != nil || !ok {
			continue
		}
		p.upsertImportedKiroCmd(ctx, cmd, &added, &updated)
	}
	return added, updated
}

func (p *Plugin) upsertImportedKiroCmd(ctx context.Context, cmd spi.UpsertAccountCmd, added, updated *int) {
	acc, isNew, err := p.svc.Store.UpsertAccount(ctx, cmd)
	if err != nil {
		return
	}
	if isNew {
		*added++
	} else {
		*updated++
	}
	_ = p.svc.Events.TriggerRefreshAccount(ctx, PlatformID, acc.ID, true)
}

func buildKiroAuthTokenDoc(acc spi.StoredAccount, pl Payload, creds Credentials, hash string, isIdC bool) map[string]any {
	authDoc := hostenv.DeepCloneJSONMap(creds.AuthRaw)
	if authDoc == nil {
		authDoc = map[string]any{}
	}
	authDoc["accessToken"] = strings.TrimSpace(creds.AccessToken)
	if rt := strings.TrimSpace(creds.RefreshToken); rt != "" {
		authDoc["refreshToken"] = rt
	}
	if tt := strings.TrimSpace(pl.TokenType); tt != "" {
		authDoc["tokenType"] = tt
	}
	if pl.ExpiresAt > 0 {
		authDoc["expiresAt"] = time.UnixMilli(pl.ExpiresAt).UTC().Format(time.RFC3339)
	}
	if profileArn := spi.NonEmptyOr(hostenv.FirstString(creds.ProfileRaw, "arn"), hostenv.FirstString(creds.AuthRaw, "profileArn")); profileArn != "" {
		authDoc["profileArn"] = profileArn
	}
	if pl.LoginProvider != "" {
		authDoc["provider"] = pl.LoginProvider
		authDoc["loginProvider"] = pl.LoginProvider
	}
	if pl.AuthMethod != "" {
		authDoc["authMethod"] = pl.AuthMethod
	}
	if pl.IDCRegion != "" {
		authDoc["region"] = pl.IDCRegion
		authDoc["idc_region"] = pl.IDCRegion
		authDoc["idcRegion"] = pl.IDCRegion
	}
	if pl.IssuerURL != "" {
		authDoc["startUrl"] = pl.IssuerURL
		authDoc["issuer_url"] = pl.IssuerURL
		authDoc["issuerUrl"] = pl.IssuerURL
	}
	if pl.ClientID != "" {
		authDoc["client_id"] = pl.ClientID
		authDoc["clientId"] = pl.ClientID
	}
	if pl.Scopes != "" {
		authDoc["scopes"] = pl.Scopes
		authDoc["scope"] = pl.Scopes
	}
	if pl.LoginHint != "" {
		authDoc["login_hint"] = pl.LoginHint
		authDoc["loginHint"] = pl.LoginHint
	}
	if email := strings.TrimSpace(acc.Identity); email != "" && !strings.EqualFold(email, "unknown@kiro.local") {
		authDoc["email"] = email
	}
	if pl.UserID != "" {
		authDoc["userId"] = pl.UserID
		authDoc["user_id"] = pl.UserID
	}
	if isIdC && isValidClientIDHash(hash) {
		authDoc["clientIdHash"] = hash
		delete(authDoc, "clientSecret")
		delete(authDoc, "client_secret")
		delete(authDoc, "clientRegistration")
		delete(authDoc, "client_registration")
	}
	return authDoc
}

func buildKiroProfileDoc(acc spi.StoredAccount, pl Payload, creds Credentials) map[string]any {
	prof := hostenv.DeepCloneJSONMap(creds.ProfileRaw)
	if prof == nil {
		prof = map[string]any{}
	}
	email := strings.TrimSpace(acc.Identity)
	if strings.EqualFold(email, "unknown@kiro.local") {
		email = ""
	}
	arn := spi.NonEmptyOr(
		hostenv.FirstString(prof, "arn"),
		spi.NonEmptyOr(hostenv.FirstString(creds.AuthRaw, "profileArn"), spi.NonEmptyOr(pl.UserID, email)),
	)
	name := spi.NonEmptyOr(
		hostenv.FirstString(prof, "name"),
		spi.NonEmptyOr(pl.LoginProvider, email),
	)
	if arn != "" {
		prof["arn"] = arn
	}
	if name != "" {
		prof["name"] = name
	}
	if email != "" {
		prof["email"] = email
	}
	if pl.UserID != "" {
		prof["userId"] = pl.UserID
	}
	if pl.LoginProvider != "" {
		prof["loginProvider"] = pl.LoginProvider
	}
	return prof
}

// injectAccountToPaths 将 Kiro 凭据写入指定 SSO 缓存目录、profile.json 与 state.vscdb（IdC 自动剥离主文件 secret 并写 <hash>.json）。
func (p *Plugin) injectAccountToPaths(ssoCacheDir, profilePath, stateDBPath string, acc spi.StoredAccount) error {
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	accessTok := strings.TrimSpace(creds.AccessToken)
	refreshTok := strings.TrimSpace(creds.RefreshToken)
	clientSecret := strings.TrimSpace(creds.ClientSecret)
	if accessTok == "" && refreshTok == "" {
		return errors.New(i18n.T("kiro.missingCredSwitch"))
	}
	if err := os.MkdirAll(ssoCacheDir, 0o700); err != nil {
		return err
	}
	hash := strings.ToLower(strings.TrimSpace(pl.ClientIDHash))
	if hash == "" && pl.IssuerURL != "" {
		hash = computeClientIDHash(pl.IssuerURL)
	}
	isIdC := strings.EqualFold(pl.AuthMethod, "IdC")
	authDoc := buildKiroAuthTokenDoc(acc, pl, creds, hash, isIdC)

	if isIdC && isValidClientIDHash(hash) {
		reg := map[string]any{
			"clientId":     pl.ClientID,
			"clientSecret": clientSecret,
			"expiresAt":    time.Now().Add(90 * 24 * time.Hour).UTC().Format(time.RFC3339),
		}
		if rawReg, err := json.MarshalIndent(reg, "", "  "); err == nil {
			if err := persistence.AtomicWriteFile(filepath.Join(ssoCacheDir, hash+".json"), rawReg, 0o600); err != nil {
				return err
			}
		}
	}

	rawAuth, err := json.MarshalIndent(authDoc, "", "  ")
	if err != nil {
		return err
	}
	if err := persistence.AtomicWriteFile(filepath.Join(ssoCacheDir, kiroLocalAuthFileName), rawAuth, 0o600); err != nil {
		return err
	}

	if strings.TrimSpace(profilePath) != "" {
		profDoc := buildKiroProfileDoc(acc, pl, creds)
		if err := os.MkdirAll(filepath.Dir(profilePath), 0o700); err == nil {
			if rawProf, err := json.MarshalIndent(profDoc, "", "  "); err == nil {
				_ = persistence.AtomicWriteFile(profilePath, rawProf, 0o600)
			}
		}
	}
	if len(creds.UsageRaw) > 0 && strings.TrimSpace(stateDBPath) != "" && hostenv.FileExistsRegular(stateDBPath) {
		if rawUsage, err := json.Marshal(creds.UsageRaw); err == nil {
			_ = hostenv.WriteVSCodeItems(stateDBPath, map[string]string{kiroLocalUsageDBKey: string(rawUsage)})
		}
	}
	return nil
}

func (p *Plugin) SwitchAccount(ctx context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	if rt := strings.TrimSpace(creds.RefreshToken); rt != "" && (strings.TrimSpace(creds.AccessToken) == "" || pl.ExpiresAt <= 0 || pl.ExpiresAt-time.Now().UnixMilli() <= 5*60*1000) {
		if newAT, newRT, newExp, _, refErr := p.refreshTokenByChannel(ctx, pl, creds, rt, strings.TrimSpace(creds.ClientSecret)); refErr == nil && newAT != "" {
			creds.AccessToken = newAT
			if newRT != "" {
				creds.RefreshToken = newRT
			}
			if newExp > 0 {
				pl.ExpiresAt = newExp
			}
			sealed := p.sealCredentials(creds)
			acc.CredentialsSealed = sealed
			acc.Payload = hostenv.MustMarshalJSON(pl)
			if p.svc.Store != nil {
				_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
					CredentialsSealed: &sealed, Payload: acc.Payload,
				})
			}
		}
	}
	label := spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(acc.DisplayName, pl.UserID))
	authPath := p.authTokenPath()
	profPath := p.profilePath()
	backupPaths := []string{authPath, profPath}
	hash := strings.ToLower(strings.TrimSpace(pl.ClientIDHash))
	if hash == "" && pl.IssuerURL != "" {
		hash = computeClientIDHash(pl.IssuerURL)
	}
	if isValidClientIDHash(hash) {
		backupPaths = append(backupPaths, filepath.Join(p.ssoCacheDir(), hash+".json"))
	}

	restart := opts.ShouldRestartClient()
	taskID := opts.OperationID
	p.svc.SwitchSafety.EmitStage(taskID, 1, 4, label, i18n.T("kiro.stageSnapshot"))
	stateDB := p.stateDBPath()
	var sqlSpecs []spi.SQLiteKeyBackupSpec
	if hostenv.FileExistsRegular(stateDB) {
		sqlSpecs = append(sqlSpecs, spi.SQLiteKeyBackupSpec{
			DBPath: stateDB, Table: "ItemTable", Keys: []string{kiroLocalUsageDBKey},
		})
	}
	snapID := p.svc.SwitchSafety.CaptureSnapshotEx(PlatformID, backupPaths, nil, sqlSpecs)
	if restart {
		p.svc.SwitchSafety.EmitStage(taskID, 2, 4, label, i18n.T("kiro.stageClosing"))
		if stopErr := p.StopClient(ctx, ""); stopErr != nil {
			return spi.SwitchResult{SnapshotID: snapID}, fmt.Errorf("%s: %w", i18n.T("kiro.closeClientFailed"), stopErr)
		}
	}
	p.svc.SwitchSafety.EmitStage(taskID, 3, 4, label, i18n.T("kiro.stageWriting"))
	if err := p.injectAccountToPaths(p.ssoCacheDir(), profPath, stateDB, acc); err != nil {
		return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
	}
	var warn string
	restarted := false
	if restart {
		if err := p.svc.SwitchSafety.WaitSwitchCooldown(ctx, taskID, label); err != nil {
			return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
		}
		p.svc.SwitchSafety.EmitStage(taskID, 4, 4, label, i18n.T("kiro.stageStarting"))
		if err := p.LaunchClient(ctx, ""); err != nil {
			warn = err.Error()
		} else {
			restarted = true
		}
	}
	return spi.SwitchResult{
		Platform: PlatformID, AccountID: acc.ID, AccountLabel: label, SnapshotID: snapID,
		WrittenTarget: i18n.T("kiro.wroteCredCache", spi.NonEmptyOr(pl.AuthMethod, "social")),
		Restarted:     restarted, RestartWarn: warn,
	}, nil
}

// --- InstanceCapable ---

func (p *Plugin) HostDataRoots() []string {
	if p.svc.Host == nil {
		return nil
	}
	return []string{p.dataRoot()}
}

func (p *Plugin) HostExtensionsDirs() []string {
	if p.svc.Host == nil {
		return nil
	}
	return []string{filepath.Join(p.svc.Host.HomeDir(), ".kiro", "extensions")}
}

func (p *Plugin) IsInstanceLocalStateReady(profileDir string) bool {
	return hostenv.FileExistsRegular(filepath.Join(profileDir, ".aws", "sso", "cache", kiroLocalAuthFileName))
}

func (p *Plugin) PreflightInstance(_ context.Context, _ spi.ManagedInstance, acc *spi.StoredAccount) []spi.InstancePreflightCheck {
	if acc != nil && acc.RequiresReauth {
		return []spi.InstancePreflightCheck{{Key: "kiro_auth", Label: i18n.T("kiro.credTitle"), Status: "block", Message: i18n.T("kiro.needRelogin")}}
	}
	return nil
}

func (p *Plugin) PrepareInstanceLaunch(_ context.Context, req spi.InstanceLaunchPrepReq) (spi.InstanceLaunchSpec, error) {
	baseEnv := hostenv.BuildIsolatedDesktopBaseEnv(req.Instance.ProfileDir)
	if req.BoundAccount != nil && !req.UnboundBootstrap {
		ssoDir := filepath.Join(req.Instance.ProfileDir, ".aws", "sso", "cache")
		profPath := filepath.Join(req.Instance.ProfileDir, "User", "globalStorage", "kiro.kiroagent", "profile.json")
		dbPath := hostenv.VSCodeStateDBPath(req.Instance.ProfileDir)
		if err := p.injectAccountToPaths(ssoDir, profPath, dbPath, *req.BoundAccount); err != nil {
			return spi.InstanceLaunchSpec{}, err
		}
	}
	exe := p.ResolveExecutable(req.CustomPaths)
	if exe.ExePath == "" {
		return spi.InstanceLaunchSpec{}, errors.New(i18n.T("kiro.exeNotDetected"))
	}
	_ = fingerprint.ApplyVSCodeProxySettings(req.Instance.ProfileDir, req.EffectiveProxyURL, req.EffectiveProxy.Mode)
	args := append([]string{"--user-data-dir=" + req.Instance.ProfileDir}, req.ProxyFlags...)
	args = append(args, req.ExtraArgs...)
	return spi.InstanceLaunchSpec{
		ExePath: exe.ExePath, Args: args, WorkDir: req.Instance.WorkDir,
		ExtraEnv: append(baseEnv, req.ProxyEnv...), RemoveEnv: req.ProxyRemoveEnv,
	}, nil
}

func (p *Plugin) ReconcileInstanceWriteback(ctx context.Context, profileDir string, acc spi.StoredAccount) bool {
	raw, err := os.ReadFile(filepath.Join(profileDir, ".aws", "sso", "cache", kiroLocalAuthFileName))
	if err != nil || len(raw) == 0 {
		return false
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return false
	}
	pl := decodePayload(acc)
	localAT := hostenv.FirstString(doc, "accessToken", "access_token")
	localRT := hostenv.FirstString(doc, "refreshToken", "refresh_token")
	localExp := hostenv.ParseTimestampMs(doc["expiresAt"])
	if localAT == "" || localExp <= pl.ExpiresAt {
		return false
	}
	creds := p.openCredentials(acc)
	creds.AccessToken = localAT
	if localRT != "" {
		creds.RefreshToken = localRT
	}
	pl.ExpiresAt = localExp
	sealed := p.sealCredentials(creds)
	_, err = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
		CredentialsSealed: &sealed, Payload: hostenv.MustMarshalJSON(pl),
	})
	return err == nil
}
