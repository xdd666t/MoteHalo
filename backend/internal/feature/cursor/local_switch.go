package cursor

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/ai/fingerprint"
	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const (
	cursorKeyAccessToken        = "cursorAuth/accessToken"
	cursorKeyRefreshToken       = "cursorAuth/refreshToken"
	cursorKeyCachedEmail        = "cursorAuth/cachedEmail"
	cursorKeyMembershipType     = "cursorAuth/stripeMembershipType"
	cursorKeyMembershipAuthID   = "cursorAuth/stripeMembershipAuthId"
	cursorKeySubscriptionStatus = "cursorAuth/stripeSubscriptionStatus"
	cursorKeyStripeCustomerID   = "cursorAuth/stripeCustomerId"
	cursorKeySignUpType         = "cursorAuth/cachedSignUpType"
	cursorKeyScopedProfile      = "cursorAuth/cachedScopedProfile"
	cursorKeyCachedTeam         = "cursorAuth/cachedTeam"
)

var cursorSwitchDeleteKeys = []string{
	cursorKeyRefreshToken,
	cursorKeyMembershipType,
	cursorKeyMembershipAuthID,
	cursorKeySubscriptionStatus,
	cursorKeyStripeCustomerID,
	cursorKeySignUpType,
	cursorKeyScopedProfile,
	cursorKeyCachedTeam,
}

type upsertInput struct {
	Email              string
	AuthID             string
	Name               string
	MembershipType     string
	SubscriptionStatus string
	SignUpType         string
	IsEnterprise       bool
	IsTeamMember       bool
	StatusReason       string
	AccessToken        string
	RefreshToken       string
	AuthRaw            map[string]any
	UsageRaw           map[string]any
	SandUsage          *SandUsage
}

// normalizeAccessToken 兼容 WorkosCursorSessionToken Cookie、user_xxx::<jwt> 与裸 JWT。
func normalizeAccessToken(raw string) (string, string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", ""
	}
	if strings.Contains(s, "WorkosCursorSessionToken=") {
		for _, part := range strings.Split(s, ";") {
			p := strings.TrimSpace(part)
			if strings.HasPrefix(p, "WorkosCursorSessionToken=") {
				s = strings.TrimPrefix(p, "WorkosCursorSessionToken=")
				break
			}
		}
	}
	if dec, err := url.QueryUnescape(s); err == nil && strings.Contains(dec, "::") {
		s = dec
	}
	if idx := strings.Index(s, "::"); idx > 0 {
		return strings.TrimSpace(s[idx+2:]), strings.TrimSpace(s[:idx])
	}
	return s, ""
}

func extractAuthIDFromJWT(token string) string {
	claims := hostenv.DecodeJWTPayload(token)
	if claims == nil {
		return ""
	}
	return hostenv.FirstString(claims, "sub")
}

func extractUserIDFromJWT(token string) string {
	sub := extractAuthIDFromJWT(token)
	if sub == "" {
		return ""
	}
	if idx := strings.LastIndex(sub, "|"); idx >= 0 && idx+1 < len(sub) {
		return sub[idx+1:]
	}
	return sub
}

func (p *Plugin) readLocalAuth() (upsertInput, error) {
	dbPath := p.stateDBPath()
	if !hostenv.FileExistsRegular(dbPath) {
		return upsertInput{}, fmt.Errorf("%s", i18n.T("cursor.stateDBNotFound", dbPath))
	}
	kv, err := hostenv.ReadSQLiteItemTable(dbPath, []string{
		cursorKeyAccessToken, cursorKeyRefreshToken, cursorKeyCachedEmail,
		cursorKeyMembershipType, cursorKeySubscriptionStatus,
		cursorKeySignUpType, cursorKeyMembershipAuthID,
	})
	if err != nil {
		return upsertInput{}, err
	}
	accessTok, _ := normalizeAccessToken(kv[cursorKeyAccessToken])
	if accessTok == "" {
		return upsertInput{}, errors.New(i18n.T("cursor.stateDBMissingToken"))
	}
	authID := spi.NonEmptyOr(kv[cursorKeyMembershipAuthID], extractAuthIDFromJWT(accessTok))
	email := strings.ToLower(strings.TrimSpace(kv[cursorKeyCachedEmail]))
	if email == "" {
		if claims := hostenv.DecodeJWTPayload(accessTok); claims != nil {
			email = strings.ToLower(hostenv.FirstString(claims, "email"))
		}
	}
	return upsertInput{
		Email:              spi.NonEmptyOr(email, "unknown@cursor.local"),
		AuthID:             authID,
		MembershipType:     strings.TrimSpace(kv[cursorKeyMembershipType]),
		SubscriptionStatus: strings.TrimSpace(kv[cursorKeySubscriptionStatus]),
		SignUpType:         strings.TrimSpace(kv[cursorKeySignUpType]),
		AccessToken:        accessTok,
		RefreshToken:       strings.TrimSpace(kv[cursorKeyRefreshToken]),
		AuthRaw:            map[string]any{"accessToken": accessTok, "refreshToken": strings.TrimSpace(kv[cursorKeyRefreshToken]), "authId": authID},
	}, nil
}

func (p *Plugin) buildUpsertCmd(in upsertInput, forceID string) spi.UpsertAccountCmd {
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if email == "" {
		email = "unknown@cursor.local"
	}
	pl := Payload{
		AuthID: in.AuthID, Name: in.Name, MembershipType: in.MembershipType,
		SubscriptionStatus: in.SubscriptionStatus, SignUpType: in.SignUpType,
		IsEnterprise: in.IsEnterprise, IsTeamMember: in.IsTeamMember, StatusReason: in.StatusReason,
		SandUsage: in.SandUsage,
	}
	var quotaRaw json.RawMessage
	if in.UsageRaw != nil {
		quotaRaw = hostenv.MustMarshalJSON(parseCursorQuota(pl.MembershipType, pl.IsEnterprise, in.UsageRaw, pl.SandUsage))
	}
	seed := strings.ToLower(spi.NonEmptyOr(in.AuthID, spi.NonEmptyOr(func() string {
		if email != "unknown@cursor.local" {
			return email
		}
		return ""
	}(), in.AccessToken)))
	id := spi.NonEmptyOr(strings.TrimSpace(forceID), spi.StableID("cur", seed))
	return spi.UpsertAccountCmd{
		ID: id, Platform: PlatformID, Identity: email, DisplayName: spi.NonEmptyOr(in.Name, email),
		CredentialsSealed: p.sealCredentials(Credentials{
			AccessToken: strings.TrimSpace(in.AccessToken), RefreshToken: strings.TrimSpace(in.RefreshToken),
			AuthRaw: in.AuthRaw, UsageRaw: in.UsageRaw,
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
		return 0, 0, errors.New(i18n.T("cursor.pastePrompt"))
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
		added, updated := p.importCursorJSONItems(ctx, items)
		if added+updated == 0 {
			return 0, 0, errors.New(i18n.T("cursor.jsonNoValidCred"))
		}
		return added, updated, nil
	}
	added, updated := 0, 0
	for _, line := range strings.Split(trimmed, "\n") {
		tok, uid := normalizeAccessToken(line)
		if tok == "" || strings.HasPrefix(tok, "#") {
			continue
		}
		authID := spi.NonEmptyOr(extractAuthIDFromJWT(tok), uid)
		cmd := p.buildUpsertCmd(upsertInput{Email: "unknown@cursor.local", AuthID: authID, AccessToken: tok}, "")
		if p.upsertImportedCursorCmd(ctx, cmd, &added, &updated) {
			continue
		}
	}
	if added+updated == 0 {
		return 0, 0, errors.New(i18n.T("cursor.unrecognizedToken"))
	}
	return added, updated, nil
}

func (p *Plugin) importCursorJSONItems(ctx context.Context, items []map[string]any) (added, updated int) {
	for _, m := range items {
		cmd, ok, err := p.ClaimImportItem(m, PlatformID)
		if err != nil || !ok {
			continue
		}
		p.upsertImportedCursorCmd(ctx, cmd, &added, &updated)
	}
	return added, updated
}

func (p *Plugin) upsertImportedCursorCmd(ctx context.Context, cmd spi.UpsertAccountCmd, added, updated *int) bool {
	acc, isNew, err := p.svc.Store.UpsertAccount(ctx, cmd)
	if err != nil {
		return false
	}
	if isNew {
		*added++
	} else {
		*updated++
	}
	_ = p.svc.Events.TriggerRefreshAccount(ctx, PlatformID, acc.ID, true)
	return true
}

// injectStateDB 在单一 BEGIN IMMEDIATE 事务中先删 8 项旧键再写入新会话。
func (p *Plugin) injectStateDB(dbPath string, acc spi.StoredAccount) error {
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	accessTok := strings.TrimSpace(creds.AccessToken)
	if accessTok == "" {
		return errors.New(i18n.T("cursor.missingAccessTokenSwitch"))
	}
	refreshTok := strings.TrimSpace(creds.RefreshToken)
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?_busy_timeout=3000", filepath.ToSlash(dbPath)))
	if err != nil {
		return err
	}
	defer db.Close()

	_, _ = db.Exec(`CREATE TABLE IF NOT EXISTS ItemTable (key TEXT UNIQUE ON CONFLICT REPLACE, value BLOB)`)
	if _, err := db.Exec(`BEGIN IMMEDIATE`); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("cursor.beginTxFailed"), err)
	}
	rollback := func(e error) error {
		_, _ = db.Exec(`ROLLBACK`)
		return e
	}
	for _, k := range cursorSwitchDeleteKeys {
		if _, err := db.Exec(`DELETE FROM ItemTable WHERE key = ?`, k); err != nil {
			return rollback(err)
		}
	}
	upsert := func(k, v string) error {
		_, e := db.Exec(`INSERT OR REPLACE INTO ItemTable (key, value) VALUES (?, ?)`, k, v)
		return e
	}
	for _, pair := range [][2]string{
		{cursorKeyAccessToken, accessTok},
		{cursorKeyCachedEmail, acc.Identity},
		{"cursor.accessToken", accessTok},
		{"cursor.email", acc.Identity},
	} {
		if err := upsert(pair[0], pair[1]); err != nil {
			return rollback(err)
		}
	}
	for _, pair := range [][2]string{
		{cursorKeyRefreshToken, refreshTok},
		{cursorKeyMembershipType, pl.MembershipType},
		{cursorKeySubscriptionStatus, pl.SubscriptionStatus},
		{cursorKeySignUpType, pl.SignUpType},
	} {
		if strings.TrimSpace(pair[1]) != "" {
			if err := upsert(pair[0], pair[1]); err != nil {
				return rollback(err)
			}
		}
	}
	if strings.TrimSpace(pl.MembershipType) != "" {
		// 严格从 accessToken JWT sub 推导 stripeMembershipAuthId，杜绝写入过期的 pl.AuthID
		if authID := extractAuthIDFromJWT(accessTok); authID != "" {
			if err := upsert(cursorKeyMembershipAuthID, authID); err != nil {
				return rollback(err)
			}
		}
	}
	if _, err := db.Exec(`COMMIT`); err != nil {
		return rollback(err)
	}
	return nil
}

func (p *Plugin) SwitchAccount(ctx context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	var warnParts []string
	if strings.TrimSpace(creds.RefreshToken) != "" && isJWTExpiringSoon(creds.AccessToken, 5*time.Minute) {
		newAT, newRT, shouldLogout, rErr := p.refreshOAuthToken(ctx, strings.TrimSpace(creds.RefreshToken))
		if shouldLogout {
			reason := i18n.T("cursor.sessionLoggedOut")
			if p.svc.Store != nil {
				_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
					RequiresReauth: hostenv.BoolPtr(true), ReauthReason: &reason,
				})
			}
			return spi.SwitchResult{}, errors.New(reason)
		}
		if rErr == nil && newAT != "" {
			creds.AccessToken = newAT
			if newRT != "" {
				creds.RefreshToken = newRT
			}
			sealed := p.sealCredentials(creds)
			acc.CredentialsSealed = sealed
			if p.svc.Store != nil {
				_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{CredentialsSealed: &sealed})
			}
		} else if rErr != nil {
			warnParts = append(warnParts, i18n.T("cursor.refreshBeforeSwitchWarn"))
		}
	}
	label := spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(acc.DisplayName, spi.NonEmptyOr(pl.Name, pl.AuthID)))
	dbPath := p.stateDBPath()
	restart := opts.ShouldRestartClient()
	taskID := opts.OperationID
	p.svc.SwitchSafety.EmitStage(taskID, 1, 4, label, i18n.T("cursor.stageSnapshot"))
	cursorSnapKeys := append([]string{
		cursorKeyAccessToken,
		cursorKeyCachedEmail,
		"cursor.accessToken",
		"cursor.email",
	}, cursorSwitchDeleteKeys...)
	snapID := p.svc.SwitchSafety.CaptureSnapshotEx(PlatformID, nil, nil, []spi.SQLiteKeyBackupSpec{
		{DBPath: dbPath, Table: "ItemTable", Keys: cursorSnapKeys},
	})
	if restart {
		p.svc.SwitchSafety.EmitStage(taskID, 2, 4, label, i18n.T("cursor.stageClosing"))
		if stopErr := p.StopClient(ctx, ""); stopErr != nil {
			return spi.SwitchResult{SnapshotID: snapID}, fmt.Errorf("%s: %w", i18n.T("cursor.closeClientFailed"), stopErr)
		}
	}
	p.svc.SwitchSafety.EmitStage(taskID, 3, 4, label, i18n.T("cursor.stageWriting"))
	if err := p.injectStateDB(dbPath, acc); err != nil {
		return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
	}
	restarted := false
	if restart {
		if err := p.svc.SwitchSafety.WaitSwitchCooldown(ctx, taskID, label); err != nil {
			return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
		}
		p.svc.SwitchSafety.EmitStage(taskID, 4, 4, label, i18n.T("cursor.stageStarting"))
		if err := p.LaunchClient(ctx, ""); err != nil {
			warnParts = append(warnParts, err.Error())
		} else {
			restarted = true
		}
	}
	warn := strings.Join(warnParts, "；")
	return spi.SwitchResult{
		Platform: PlatformID, AccountID: acc.ID, AccountLabel: label, SnapshotID: snapID,
		WrittenTarget: i18n.T("cursor.atomicWrote"), Restarted: restarted, RestartWarn: warn,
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
	return []string{filepath.Join(p.svc.Host.HomeDir(), ".cursor", "extensions")}
}

func (p *Plugin) IsInstanceLocalStateReady(profileDir string) bool {
	return hostenv.FileExistsRegular(filepath.Join(profileDir, "User", "globalStorage", "state.vscdb"))
}

func (p *Plugin) PreflightInstance(_ context.Context, _ spi.ManagedInstance, acc *spi.StoredAccount) []spi.InstancePreflightCheck {
	if acc != nil && acc.RequiresReauth {
		return []spi.InstancePreflightCheck{{Key: "cursor_auth", Label: i18n.T("cursor.credTitle"), Status: "block", Message: i18n.T("cursor.sessionExpiredRelogin")}}
	}
	return nil
}

func (p *Plugin) PrepareInstanceLaunch(_ context.Context, req spi.InstanceLaunchPrepReq) (spi.InstanceLaunchSpec, error) {
	if req.BoundAccount != nil && !req.UnboundBootstrap {
		dbPath := filepath.Join(req.Instance.ProfileDir, "User", "globalStorage", "state.vscdb")
		if err := p.injectStateDB(dbPath, *req.BoundAccount); err != nil {
			return spi.InstanceLaunchSpec{}, err
		}
	}
	exe := p.ResolveExecutable(req.CustomPaths)
	if exe.ExePath == "" {
		return spi.InstanceLaunchSpec{}, errors.New(i18n.T("cursor.exeNotDetected"))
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
	dbPath := filepath.Join(profileDir, "User", "globalStorage", "state.vscdb")
	kv, err := hostenv.ReadSQLiteItemTable(dbPath, []string{cursorKeyAccessToken, cursorKeyRefreshToken, cursorKeyCachedEmail})
	if err != nil {
		return false
	}
	localAT, _ := normalizeAccessToken(kv[cursorKeyAccessToken])
	localRT := strings.TrimSpace(kv[cursorKeyRefreshToken])
	localEmail := strings.TrimSpace(kv[cursorKeyCachedEmail])
	if localAT == "" || (acc.Identity != "" && localEmail != "" && !strings.EqualFold(acc.Identity, localEmail)) {
		return false
	}
	creds := p.openCredentials(acc)
	if localAT == creds.AccessToken || hostenv.JWTExpUnix(localAT) <= hostenv.JWTExpUnix(creds.AccessToken) {
		return false
	}
	creds.AccessToken = localAT
	if localRT != "" {
		creds.RefreshToken = localRT
	}
	sealed := p.sealCredentials(creds)
	_, err = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{CredentialsSealed: &sealed})
	return err == nil
}
