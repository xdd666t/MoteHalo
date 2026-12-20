package grok

import (
	"context"
	"errors"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const grokKeepaliveLeadSec = 15 * 60

func (p *Plugin) IsTokenKeepaliveDue(_ context.Context, acc spi.StoredAccount, nowMs int64) bool {
	if acc.RequiresReauth || acc.Status == "banned" || acc.Status == "disabled" {
		return false
	}
	pl := decodePayload(acc)
	if pl.AuthMode == AuthModeAPIKey {
		return false
	}
	creds := p.openCredentials(acc)
	if strings.TrimSpace(creds.RefreshToken) == "" {
		return false
	}
	nowSec := nowMs / 1000
	if nowSec <= 0 {
		nowSec = time.Now().Unix()
	}
	return strings.TrimSpace(creds.AccessToken) == "" || pl.ExpiresAt <= 0 || pl.ExpiresAt <= nowSec+grokKeepaliveLeadSec
}

func (p *Plugin) KeepaliveToken(ctx context.Context, acc spi.StoredAccount, _ bool, nowMs int64) (spi.TokenKeepaliveResult, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	if pl.AuthMode == AuthModeAPIKey || !p.IsTokenKeepaliveDue(ctx, acc, nowMs) {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}
	creds := p.openCredentials(acc)
	tr, err := p.refreshOIDCToken(ctx, creds.RefreshToken, pl.TokenEndpoint, pl.OIDCClientID)
	if err != nil {
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "invalid_grant") || strings.Contains(lower, "revoked") || strings.Contains(lower, "expired") {
			reason := i18n.T("grok.refreshTokenExpiredReauth")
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
	newAT := strings.TrimSpace(tr.AccessToken)
	if newAT == "" {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, errors.New(i18n.T("grok.refreshNoAccessToken"))
	}
	creds.AccessToken = newAT
	if rt := strings.TrimSpace(tr.RefreshToken); rt != "" {
		creds.RefreshToken = rt
	}
	if tr.ExpiresIn > 0 {
		pl.ExpiresAt = time.Now().Unix() + tr.ExpiresIn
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
