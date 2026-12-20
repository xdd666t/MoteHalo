package kiro

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const kiroKeepaliveLeadMs = 15 * 60 * 1000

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
	return strings.TrimSpace(creds.AccessToken) == "" || pl.ExpiresAt <= 0 || pl.ExpiresAt <= nowMs+kiroKeepaliveLeadMs
}

func (p *Plugin) KeepaliveToken(ctx context.Context, acc spi.StoredAccount, isActive bool, nowMs int64) (spi.TokenKeepaliveResult, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	if !p.IsTokenKeepaliveDue(ctx, acc, nowMs) {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	newAT, newRT, newExp, permAuth, err := p.refreshTokenByChannel(ctx, pl, creds, strings.TrimSpace(creds.RefreshToken), strings.TrimSpace(creds.ClientSecret))
	if err != nil {
		if permAuth {
			reason := err.Error()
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
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, errors.New(i18n.T("kiro.refreshNoAccessToken"))
	}
	creds.AccessToken = strings.TrimSpace(newAT)
	if strings.TrimSpace(newRT) != "" {
		creds.RefreshToken = strings.TrimSpace(newRT)
	}
	if newExp > 0 {
		pl.ExpiresAt = newExp
	}
	sealed := p.sealCredentials(creds)
	plRaw := hostenv.MustMarshalJSON(pl)
	updatedAcc := acc
	updatedAcc.CredentialsSealed = sealed
	updatedAcc.Payload = plRaw
	if isActive && p.svc.Host != nil && p.svc.Host.Launcher() != nil &&
		!p.svc.Host.Launcher().IsAnyMatchingRunning(kiroProcessImages, kiroMacAppFilters) {
		authPath := p.authTokenPath()
		if hostenv.FileExistsRegular(authPath) {
			_ = p.injectAccountToPaths(filepath.Dir(authPath), p.profilePath(), p.stateDBPath(), updatedAcc)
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
