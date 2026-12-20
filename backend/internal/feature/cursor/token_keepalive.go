package cursor

import (
	"context"
	"errors"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const cursorKeepaliveLead = 15 * time.Minute

func (p *Plugin) IsTokenKeepaliveDue(_ context.Context, acc spi.StoredAccount, _ int64) bool {
	if acc.RequiresReauth || acc.Status == "banned" || acc.Status == "disabled" {
		return false
	}
	creds := p.openCredentials(acc)
	if strings.TrimSpace(creds.RefreshToken) == "" {
		return false
	}
	return strings.TrimSpace(creds.AccessToken) == "" || isJWTExpiringSoon(creds.AccessToken, cursorKeepaliveLead)
}

func (p *Plugin) KeepaliveToken(ctx context.Context, acc spi.StoredAccount, isActive bool, _ int64) (spi.TokenKeepaliveResult, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	creds := p.openCredentials(acc)
	refreshTok := strings.TrimSpace(creds.RefreshToken)
	if refreshTok == "" {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}
	if strings.TrimSpace(creds.AccessToken) != "" && !isJWTExpiringSoon(creds.AccessToken, cursorKeepaliveLead) {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}
	newAT, newRT, shouldLogout, err := p.refreshOAuthToken(ctx, refreshTok)
	if shouldLogout {
		reason := i18n.T("cursor.sessionLoggedOut")
		return spi.TokenKeepaliveResult{
			Status:      spi.TokenKeepaliveUnchanged,
			HasMutation: true,
			Mutation: spi.AccountMutation{
				RequiresReauth: hostenv.BoolPtr(true),
				ReauthReason:   &reason,
			},
		}, errors.New(reason)
	}
	if err != nil {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, err
	}
	if newAT == "" {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, errors.New(i18n.T("cursor.refreshNoAccessToken"))
	}
	creds.AccessToken = newAT
	if newRT != "" {
		creds.RefreshToken = newRT
	}
	sealed := p.sealCredentials(creds)
	updatedAcc := acc
	updatedAcc.CredentialsSealed = sealed
	if isActive && p.svc.Host != nil && p.svc.Host.Launcher() != nil &&
		!p.svc.Host.Launcher().IsAnyMatchingRunning(cursorProcessImages, cursorMacAppFilters) {
		dbPath := p.stateDBPath()
		if hostenv.FileExistsRegular(dbPath) {
			_ = p.injectStateDB(dbPath, updatedAcc)
		}
	}
	return spi.TokenKeepaliveResult{
		Status:      spi.TokenKeepaliveUpdated,
		HasMutation: true,
		Mutation: spi.AccountMutation{
			CredentialsSealed: &sealed,
			RequiresReauth:    hostenv.BoolPtr(false),
			ReauthReason:      hostenv.StrPtr(""),
		},
	}, nil
}
