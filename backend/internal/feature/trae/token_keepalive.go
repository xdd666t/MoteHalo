package trae

import (
	"context"
	"errors"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/trae/codec"
)

const traeSessionExpiredBackoff = 60 * time.Minute

func (p *Plugin) IsTokenKeepaliveDue(_ context.Context, acc spi.StoredAccount, nowMs int64) bool {
	if acc.RequiresReauth || acc.Status == "banned" || acc.Status == "disabled" {
		return false
	}
	creds := p.openCredentials(acc)
	if strings.TrimSpace(creds.RefreshToken) == "" {
		return false
	}
	pl := decodePayload(acc)
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	return strings.TrimSpace(creds.AccessToken) == "" || pl.ExpiresAt <= 0 || pl.ExpiresAt <= nowMs+traeRefreshWindowMs
}

func (p *Plugin) KeepaliveToken(ctx context.Context, acc spi.StoredAccount, isActive bool, nowMs int64) (spi.TokenKeepaliveResult, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	if !p.IsTokenKeepaliveDue(ctx, acc, nowMs) {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}
	pl := decodePayload(acc)
	spec := specForVariant(pl.Variant)
	creds := p.openCredentials(acc)
	accessTok, refreshTok := strings.TrimSpace(creds.AccessToken), strings.TrimSpace(creds.RefreshToken)
	if refreshTok == "" {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}

	// 运行中的 Trae 客户端持有该账号会话时，先尝试回采本地最新令牌，绝不主动调 ExchangeToken 防互刷。
	if p.isAccountLiveInClient(acc, pl) {
		if local, err := readTraeLocalAuth(p.storagePathForVariant(pl.Variant), pl.Variant); err == nil &&
			local.AccessToken != "" && local.ExpiresAt > pl.ExpiresAt {
			creds.AccessToken = local.AccessToken
			if local.RefreshToken != "" {
				creds.RefreshToken = local.RefreshToken
			}
			pl.ExpiresAt = local.ExpiresAt
			sealed := p.sealCredentials(creds)
			return spi.TokenKeepaliveResult{
				Status:      spi.TokenKeepaliveUpdated,
				HasMutation: true,
				Mutation: spi.AccountMutation{
					CredentialsSealed: &sealed,
					Payload:           hostenv.MustMarshalJSON(pl),
				},
			}, nil
		}
		return spi.TokenKeepaliveResult{
			Status: spi.TokenKeepaliveDeferred,
			Detail: i18n.T("trae.keepaliveDeferred"),
		}, nil
	}

	authRaw, dkRaw := parseJSONStr(creds.AuthRaw), parseJSONStr(creds.DeviceKeyPair)
	profileRaw, serverRaw := parseJSONStr(creds.ProfileRaw), parseJSONStr(creds.ServerRaw)
	regionHint := spi.NonEmptyOr(
		pl.Region,
		spi.NonEmptyOr(
			hostenv.FirstString(authRaw, "storeRegion", "aiRegion", "loginRegion", "region"),
			spi.NonEmptyOr(
				hostenv.ExtractNestedString(profileRaw, []string{"Result", "StoreRegion"}, []string{"Result", "AIRegion"}, []string{"storeRegion"}),
				hostenv.FirstString(serverRaw, "storeRegion", "aiRegion", "loginRegion", "region"),
			),
		),
	)
	origin := p.apiOrigin(spec, hostenv.FirstString(authRaw, "host", "loginHost"), regionHint)
	newAT, newRT, newExp, resp, err := p.tryRefreshToken(ctx, spec, origin, accessTok, refreshTok, authRaw, dkRaw)
	if err != nil {
		return spi.TokenKeepaliveResult{
			Status:       spi.TokenKeepaliveUnchanged,
			BackoffAfter: traeKeepaliveFailureBackoff(err.Error()),
		}, err
	}
	if strings.TrimSpace(newAT) == "" {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, errors.New(i18n.T("trae.refreshMissingAccessToken"))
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
	updatedAcc := acc
	updatedAcc.CredentialsSealed = sealed
	updatedAcc.Payload = plRaw

	if isActive && p.svc.Host != nil && p.svc.Host.Launcher() != nil &&
		!p.svc.Host.Launcher().IsAnyMatchingRunning(spec.WindowsExes, spec.MacAppFilters) {
		storPath := p.storagePathForVariant(pl.Variant)
		if hostenv.FileExistsRegular(storPath) {
			_ = p.injectToStoragePath(storPath, updatedAcc)
		}
	}
	return spi.TokenKeepaliveResult{
		Status:      spi.TokenKeepaliveUpdated,
		HasMutation: true,
		Mutation: spi.AccountMutation{
			CredentialsSealed: &sealed,
			Payload:           plRaw,
			RequiresReauth:    hostenv.BoolPtr(false),
			ReauthReason:      hostenv.StrPtr(""),
		},
	}, nil
}

func traeKeepaliveFailureBackoff(errMsg string) time.Duration {
	// @i18n-ignore: legacy Chinese error keyword matcher
	if strings.Contains(errMsg, "会话已过期") ||
		// @i18n-ignore: legacy Chinese error keyword matcher
		strings.Contains(errMsg, "未认证") ||
		// @i18n-ignore: legacy Chinese error keyword matcher
		strings.Contains(errMsg, "设备密钥") ||
		// @i18n-ignore: legacy Chinese error keyword matcher
		strings.Contains(errMsg, "互刷") ||
		strings.Contains(errMsg, "ExchangeToken") {
		return traeSessionExpiredBackoff
	}
	return 0
}
