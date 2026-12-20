package qoder

import (
	"context"
	"errors"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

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
	return strings.TrimSpace(creds.AccessToken) == "" || pl.ExpiresAt <= 0 || pl.ExpiresAt <= nowMs+qoderRenewalWindowMs
}

func (p *Plugin) KeepaliveToken(ctx context.Context, acc spi.StoredAccount, _ bool, nowMs int64) (spi.TokenKeepaliveResult, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	if !p.IsTokenKeepaliveDue(ctx, acc, nowMs) {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	newAT, newRT, newExp, err := p.renewDeviceToken(ctx, p.openAPIBase(pl.Channel), strings.TrimSpace(creds.AccessToken), strings.TrimSpace(creds.RefreshToken))
	if err != nil {
		if strings.Contains(err.Error(), "QODER_REAUTH_REQUIRED") {
			reason := i18n.T("qoder.refreshTokenInvalid")
			return spi.TokenKeepaliveResult{
				Status:      spi.TokenKeepaliveUnchanged,
				HasMutation: true,
				Mutation: spi.AccountMutation{
					RequiresReauth: hostenv.BoolPtr(true),
					ReauthReason:   &reason,
				},
			}, err
		}
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, err
	}
	if strings.TrimSpace(newAT) == "" {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, errors.New(i18n.T("qoder.renewMissingAccessToken"))
	}
	creds.AccessToken = strings.TrimSpace(newAT)
	if strings.TrimSpace(newRT) != "" {
		creds.RefreshToken = strings.TrimSpace(newRT)
	}
	if newExp > 0 {
		pl.ExpiresAt = newExp
	}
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
