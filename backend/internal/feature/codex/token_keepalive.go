package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/logging"
	"mote/backend/internal/core/persistence"
)

const (
	// 对齐 Codex 官方公开 PKCE OAuth Client ID（无 client_secret，供缺少 id_token 或未装客户端时兜底）。
	defaultCodexPublicClientID = "app_EMoamEEZ73f0CkXaXp7hrann"
	// 对齐 Cockpit Tools：除 access_token 临期（5 分钟 skew）外，距上次令牌更新满 8 天主动滚动保活。
	codexProactiveKeepaliveSec = 8 * 24 * 3600
)

// IsTokenKeepaliveDue 判断 Codex OAuth 账号是否到期需要后台令牌保活。
func (p *Plugin) IsTokenKeepaliveDue(_ context.Context, acc spi.StoredAccount, nowMs int64) bool {
	pl := decodePayload(acc)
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
	if strings.TrimSpace(creds.AccessToken) == "" || isJWTExpired(creds.AccessToken) {
		return true
	}
	nowSec := nowMs / 1000
	if nowSec <= 0 {
		nowSec = time.Now().Unix()
	}
	return pl.TokenUpdatedAt <= 0 || pl.TokenUpdatedAt <= nowSec-codexProactiveKeepaliveSec
}

// KeepaliveToken 对单个 Codex 托管账号执行后台令牌保活，避免长期闲置导致 refresh_token 失效。
// 若本机默认 ~/.codex/auth.json 持有相同 refresh_token，主动让权给官方客户端，防止双方互抢轮换。
func (p *Plugin) KeepaliveToken(ctx context.Context, acc spi.StoredAccount, _ bool, nowMs int64) (spi.TokenKeepaliveResult, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	if pl.AuthMode == "apikey" || pl.DeviceRestricted || pl.TokenRevoked || acc.RequiresReauth {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}
	if synced, changed := p.syncAccountFromLocalAuthority(ctx, acc); changed {
		acc = synced
		pl = decodePayload(acc)
		if !p.IsTokenKeepaliveDue(ctx, acc, nowMs) {
			return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUpdated}, nil
		}
	}
	if !p.IsTokenKeepaliveDue(ctx, acc, nowMs) {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}

	creds := p.openCredentials(acc)
	if strings.TrimSpace(creds.RefreshToken) == "" {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}
	// 运行中的官方客户端或默认 auth.json 持有同一条 refresh_token 链时，直接让权，防止后续启动官方客户端互炸。
	if p.isUsedByRunningClient(acc, pl) || p.defaultProfileOwnsRefreshToken(creds.RefreshToken) {
		return spi.TokenKeepaliveResult{
			Status: spi.TokenKeepaliveDeferred,
			Detail: "默认 Codex 客户端持有同一 refresh_token，由官方客户端负责续期",
		}, nil
	}

	origCreds := creds
	refreshed, errCode, err := p.refreshToken(ctx, creds.RefreshToken, creds.IDToken, creds.AccessToken)
	if err != nil {
		class, reauth, revoked, friendly := classifyAuthError(errCode, err.Error())
		if class == authErrReused {
			if synced, changed := p.syncAccountFromLocalAuthority(ctx, acc); changed && !p.IsTokenKeepaliveDue(ctx, synced, nowMs) {
				return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUpdated}, nil
			}
			// refresh_token_reused 不标终态撤销，仅返回错误进入退避，允许本地同步或手动重试自愈。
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

	if !p.matchesStoredCredentialChain(ctx, acc, origCreds) {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}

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
	}, nil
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
	var af authFile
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
	curPl := decodePayload(current)
	expPl := decodePayload(expected)
	if curPl.TokenGeneration != expPl.TokenGeneration {
		return false
	}
	curCreds := p.openCredentials(current)
	return curCreds.AccessToken == expectedCreds.AccessToken && curCreds.RefreshToken == expectedCreds.RefreshToken
}

// persistRotatedCredentialsIfCurrent 在 refreshToken() 成功后立即原子落盘新凭据，
// 防止后续 fetchUsage/wakeup 失败丢弃已轮换的 refresh_token，同时校验代际避免覆盖并发重登结果。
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
			curPl := decodePayload(current)
			expPl := decodePayload(expected)
			curCreds := p.openCredentials(current)
			if curPl.TokenGeneration != expPl.TokenGeneration ||
				curCreds.AccessToken != expectedCreds.AccessToken ||
				curCreds.RefreshToken != expectedCreds.RefreshToken {
				return current, curPl, curCreds, false
			}
		}
	}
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
	return updated, decodePayload(updated), p.openCredentials(updated), true
}

// writeBackLocalAuthIfMatchingAndIdle 当手动刷新/唤醒轮换了本机默认 auth.json 对应账号的 RT 且客户端未运行时，
// 原子回写本机 auth.json（及已开启的 WSL 配置），避免用户下次打开官方 Codex 拿旧 RT 触发 refresh_token_reused。
func (p *Plugin) writeBackLocalAuthIfMatchingAndIdle(ctx context.Context, acc spi.StoredAccount, prevCreds Credentials, pl Payload, nextCreds Credentials) {
	if p.svc.Host == nil {
		return
	}
	if p.svc.Host.Launcher().IsAnyMatchingRunning(codexProcessNames(), codexMacAppPathFilters()) {
		return
	}
	raw, err := p.readLocalAuthRaw()
	if err != nil || len(raw) == 0 {
		return
	}
	if !rawMatchesAccount(raw, acc, pl, prevCreds) && !rawMatchesAccount(raw, acc, pl, nextCreds) {
		return
	}
	nextPayload, err := buildAuthPayload(pl, nextCreds)
	if err != nil {
		return
	}
	home := p.codexHomeDir()
	authPath := p.authJSONPath()
	agePath := filepath.Join(home, "secrets", "codex_auth.age")
	merged := p.mergeActiveAuthJSON(authPath, nextPayload)
	_, _ = p.writeCredStoreForSwitch(home, authPath, agePath, merged)

	cfg := p.loadSettings(ctx)
	if cfg.SyncWSL && cfg.WSLConfigDir != "" {
		wslAuthPath := filepath.Join(cfg.WSLConfigDir, "auth.json")
		wslMerged := mergeAuthJSON(wslAuthPath, nextPayload)
		if enc, mErr := json.MarshalIndent(wslMerged, "", "  "); mErr == nil {
			_ = persistence.AtomicWriteFile(wslAuthPath, append(enc, '\n'), 0o600)
		}
	}
}
