package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/codex/appserver"
	"motehalo/backend/internal/feature/codex/proto"
)

const (
	defaultCodexPublicClientID = "app_EMoamEEZ73f0CkXaXp7hrann"
	codexProactiveKeepaliveSec = 8 * 24 * 3600
)

func (p *Plugin) IsTokenKeepaliveDue(_ context.Context, acc spi.StoredAccount, nowMs int64) bool {
	pl := proto.DecodePayload(acc)
	if pl.AuthMode == "apikey" || pl.DeviceRestricted || pl.TokenRevoked {
		return false
	}
	if acc.RequiresReauth || acc.Status == "banned" || acc.Status == "disabled" {
		return false
	}
	creds := p.openCredentials(acc)
	if strings.TrimSpace(creds.RefreshToken) == "" {
		return false
	}
	if strings.TrimSpace(creds.AccessToken) == "" || proto.IsJWTExpired(creds.AccessToken) {
		return true
	}
	nowSec := nowMs / 1000
	if nowSec <= 0 {
		nowSec = time.Now().Unix()
	}
	return pl.TokenUpdatedAt <= 0 || pl.TokenUpdatedAt <= nowSec-codexProactiveKeepaliveSec
}

func (p *Plugin) KeepaliveToken(ctx context.Context, acc spi.StoredAccount, _ bool, nowMs int64) (spi.TokenKeepaliveResult, error) {
	pl := proto.DecodePayload(acc)
	if pl.AuthMode == "apikey" || pl.DeviceRestricted || pl.TokenRevoked || acc.RequiresReauth {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}
	if synced, changed := p.syncAccountFromLocalAuthority(ctx, acc); changed {
		acc = synced
		pl = proto.DecodePayload(acc)
		if !p.IsTokenKeepaliveDue(ctx, acc, nowMs) {
			return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUpdated}, nil
		}
	}
	if !p.IsTokenKeepaliveDue(ctx, acc, nowMs) {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}

	creds := p.openCredentials(acc)
	if mismatchMsg := proto.CheckCredentialIdentityMismatch(acc, pl, creds); mismatchMsg != "" {
		return spi.TokenKeepaliveResult{
			Status:      spi.TokenKeepaliveUnchanged,
			HasMutation: true,
			Mutation: spi.AccountMutation{
				Payload:        hostenv.MustMarshalJSON(pl),
				QuotaError:     &mismatchMsg,
				RequiresReauth: hostenv.BoolPtr(true),
				ReauthReason:   &mismatchMsg,
			},
		}, proto.IdentityMismatchError{Message: mismatchMsg}
	}
	if strings.TrimSpace(creds.RefreshToken) == "" {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}
	if p.isUsedByRunningClient(acc, pl) || p.defaultProfileOwnsRefreshToken(creds.RefreshToken) {
		return spi.TokenKeepaliveResult{
			Status: spi.TokenKeepaliveDeferred,
			Detail: i18n.T("codex.kaDeferredLocal"),
		}, nil
	}

	origCreds := creds
	refreshed, errCode, err := p.refreshAccountTokenViaCLI(ctx, acc, true)
	if err != nil {
		return p.handleKeepaliveRefreshError(ctx, acc, pl, origCreds, errCode, err, nowMs)
	}
	if !p.matchesStoredCredentialChain(ctx, acc, origCreds) {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}
	return p.buildKeepaliveSuccessResult(pl, creds, refreshed, nowMs), nil
}

// refreshAccountTokenViaCLI 通过官方 Codex CLI app-server `account/read (refreshToken: true)` 刷新 OAuth Token，并从隔离 auth.json 读取轮换凭据。
func (p *Plugin) refreshAccountTokenViaCLI(ctx context.Context, acc spi.StoredAccount, skipAccountLock bool) (tokenBundle, string, error) {
	if p.AppServer == nil {
		return tokenBundle{}, "", errors.New(i18n.T("codex.appServerNotReady"))
	}
	opened, err := p.AppServer.OpenAccountSession(ctx, acc, appserver.AccountSessionOptions{
		SkipAccountLock: skipAccountLock,
		SkipWriteback:   true,
	})
	if err != nil {
		return tokenBundle{}, "", err
	}
	readCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	_, err = opened.Session.ReadAccount(readCtx, true)
	cancel()
	if err != nil {
		p.AppServer.MarkIncompatibleIfMethodNotFound(opened.CLI.BinaryPath, err)
		opened.Close(ctx)
		return tokenBundle{}, extractAuthErrCodeFromErr(err), err
	}
	// 先关闭 app-server 进程（不直接写库，由调用方按原子 CAS 链回写），读取隔离目录中官方 CLI 轮换后的 auth.json。
	authPath := filepath.Join(opened.ManagedHome, "auth.json")
	_ = opened.Session.Close()
	raw, readErr := os.ReadFile(authPath)
	opened.Close(ctx)
	if readErr != nil || len(raw) == 0 {
		return tokenBundle{}, "", errors.New(i18n.T("codex.kaNoAuthFile"))
	}
	var af proto.AuthFile
	if json.Unmarshal(raw, &af) != nil || af.Tokens == nil || strings.TrimSpace(af.Tokens.AccessToken) == "" {
		return tokenBundle{}, "", errors.New(i18n.T("codex.kaMissingAccessToken"))
	}
	return tokenBundle{
		IDToken:      spi.NonEmptyOr(strings.TrimSpace(af.Tokens.IDToken), opened.Creds.IDToken),
		AccessToken:  strings.TrimSpace(af.Tokens.AccessToken),
		RefreshToken: spi.NonEmptyOr(strings.TrimSpace(af.Tokens.RefreshToken), opened.Creds.RefreshToken),
	}, "", nil
}

func extractAuthErrCodeFromErr(err error) string {
	var rpcErr *appserver.RPCError
	if errors.As(err, &rpcErr) && rpcErr.CodexErrorInfo != "" {
		return rpcErr.CodexErrorInfo
	}
	return ""
}

func (p *Plugin) handleKeepaliveRefreshError(
	ctx context.Context,
	acc spi.StoredAccount,
	pl Payload,
	origCreds Credentials,
	errCode string,
	err error,
	nowMs int64,
) (spi.TokenKeepaliveResult, error) {
	class, reauth, revoked, friendly := proto.ClassifyAuthError(errCode, err.Error())
	if class == proto.AuthErrReused {
		if synced, changed := p.syncAccountFromLocalAuthority(ctx, acc); changed && !p.IsTokenKeepaliveDue(ctx, synced, nowMs) {
			return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUpdated}, nil
		}
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, fmt.Errorf("%s", logging.RedactSecrets(friendly))
	}
	if reauth || revoked {
		if p.matchesStoredCredentialChain(ctx, acc, origCreds) {
			if revoked {
				pl.TokenRevoked = true
			}
			msg := logging.RedactSecrets(friendly)
			return spi.TokenKeepaliveResult{
				Status:      spi.TokenKeepaliveUnchanged,
				HasMutation: true,
				Mutation: spi.AccountMutation{
					Payload:        hostenv.MustMarshalJSON(pl),
					RequiresReauth: hostenv.BoolPtr(true),
					ReauthReason:   &msg,
				},
			}, fmt.Errorf("%s", msg)
		}
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}
	return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, fmt.Errorf("%s", logging.RedactSecrets(friendly))
}

func (p *Plugin) buildKeepaliveSuccessResult(pl Payload, creds Credentials, refreshed tokenBundle, nowMs int64) spi.TokenKeepaliveResult {
	nowSec := nowMs / 1000
	if nowSec <= 0 {
		nowSec = time.Now().Unix()
	}
	creds.AccessToken = refreshed.AccessToken
	if refreshed.RefreshToken != "" {
		creds.RefreshToken = refreshed.RefreshToken
	}
	if refreshed.IDToken != "" {
		creds.IDToken = refreshed.IDToken
	}
	tokenIdent := ExtractIdentity(creds.IDToken, creds.AccessToken)
	pl.AccountID = spi.NonEmptyOr(pl.AccountID, tokenIdent.AccountID)
	pl.UserID = spi.NonEmptyOr(tokenIdent.UserID, pl.UserID)
	pl.OrganizationID = spi.NonEmptyOr(tokenIdent.OrganizationID, pl.OrganizationID)
	proto.SyncTokenSubscriptionMeta(&pl, tokenIdent)
	pl.TokenGeneration++
	pl.TokenUpdatedAt = nowSec
	pl.TokenRevoked = false

	sealed := p.sealCredentials(creds)
	return spi.TokenKeepaliveResult{
		Status:      spi.TokenKeepaliveUpdated,
		HasMutation: true,
		Mutation: spi.AccountMutation{
			CredentialsSealed: &sealed,
			Payload:           hostenv.MustMarshalJSON(pl),
			RequiresReauth:    hostenv.BoolPtr(false),
			ReauthReason:      hostenv.StrPtr(""),
		},
	}
}

func (p *Plugin) defaultProfileOwnsRefreshToken(refreshToken string) bool {
	rt := strings.TrimSpace(refreshToken)
	if rt == "" {
		return false
	}
	raw, err := p.readLocalAuthRaw()
	if err != nil || len(raw) == 0 {
		return false
	}
	var af proto.AuthFile
	if json.Unmarshal(raw, &af) != nil || af.Tokens == nil {
		return false
	}
	return strings.TrimSpace(af.Tokens.RefreshToken) == rt
}

func (p *Plugin) matchesStoredCredentialChain(ctx context.Context, expected spi.StoredAccount, expectedCreds Credentials) bool {
	if p.svc.Store == nil {
		return true
	}
	current, found, err := p.svc.Store.GetAccount(ctx, expected.ID)
	if err != nil || !found {
		return false
	}
	curPl := proto.DecodePayload(current)
	expPl := proto.DecodePayload(expected)
	if curPl.TokenGeneration != expPl.TokenGeneration {
		return false
	}
	curCreds := p.openCredentials(current)
	return curCreds.AccessToken == expectedCreds.AccessToken && curCreds.RefreshToken == expectedCreds.RefreshToken
}

func (p *Plugin) persistRotatedCredentialsIfCurrent(
	ctx context.Context,
	expected spi.StoredAccount,
	expectedCreds Credentials,
	pl Payload,
	nextCreds Credentials,
	nowSec int64,
) (spi.StoredAccount, Payload, Credentials, bool) {
	if p.svc.Store != nil {
		current, found, err := p.svc.Store.GetAccount(ctx, expected.ID)
		if err == nil && found {
			curPl := proto.DecodePayload(current)
			expPl := proto.DecodePayload(expected)
			curCreds := p.openCredentials(current)
			if curPl.TokenGeneration != expPl.TokenGeneration ||
				curCreds.AccessToken != expectedCreds.AccessToken ||
				curCreds.RefreshToken != expectedCreds.RefreshToken {
				return current, curPl, curCreds, false
			}
		}
	}
	tokenIdent := ExtractIdentity(nextCreds.IDToken, nextCreds.AccessToken)
	pl.AccountID = spi.NonEmptyOr(pl.AccountID, tokenIdent.AccountID)
	pl.OrganizationID = spi.NonEmptyOr(pl.OrganizationID, tokenIdent.OrganizationID)
	proto.SyncTokenSubscriptionMeta(&pl, tokenIdent)
	pl.TokenGeneration++
	pl.TokenUpdatedAt = nowSec
	pl.TokenRevoked = false
	if p.svc.Store == nil {
		return expected, pl, nextCreds, true
	}
	sealed := p.sealCredentials(nextCreds)
	updated, err := p.svc.Store.ApplyAccountMutation(ctx, expected.ID, spi.AccountMutation{
		CredentialsSealed: &sealed,
		Payload:           hostenv.MustMarshalJSON(pl),
		RequiresReauth:    hostenv.BoolPtr(false),
		ReauthReason:      hostenv.StrPtr(""),
	})
	if err != nil {
		return expected, pl, nextCreds, false
	}
	return updated, proto.DecodePayload(updated), p.openCredentials(updated), true
}

func (p *Plugin) writeBackLocalAuthIfMatchingAndIdle(ctx context.Context, acc spi.StoredAccount, prevCreds Credentials, pl Payload, nextCreds Credentials) {
	if p.svc.Host == nil {
		return
	}
	if p.svc.Host.Launcher().IsAnyMatchingRunning(proto.ProcessNames(), proto.MacAppPathFilters()) {
		return
	}
	raw, err := p.readLocalAuthRaw()
	if err != nil || len(raw) == 0 {
		return
	}
	if !proto.RawMatchesAccount(raw, acc, pl, prevCreds) && !proto.RawMatchesAccount(raw, acc, pl, nextCreds) {
		return
	}
	nextPayload, err := proto.BuildAuthPayload(pl, nextCreds)
	if err != nil {
		return
	}
	home := p.codexHomeDir()
	authPath := p.authJSONPath()
	agePath := filepath.Join(home, "secrets", "codex_auth.age")
	merged := p.mergeActiveAuthJSON(authPath, nextPayload)
	_, _ = proto.WriteCredStoreForSwitch(p.svc.Host, home, authPath, agePath, merged)

	cfg := p.loadSettings(ctx)
	if cfg.SyncWSL && cfg.WSLConfigDir != "" {
		wslAuthPath := filepath.Join(cfg.WSLConfigDir, "auth.json")
		wslMerged := proto.MergeAuthJSON(wslAuthPath, nextPayload)
		if enc, mErr := json.MarshalIndent(wslMerged, "", "  "); mErr == nil {
			_ = persistence.AtomicWriteFile(wslAuthPath, append(enc, '\n'), 0o600)
		}
	}
}
