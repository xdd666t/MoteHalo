package workbuddy

import (
	"context"
	"errors"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const workbuddyKeepaliveLeadMs = 15 * 60 * 1000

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
	return strings.TrimSpace(creds.AccessToken) == "" || pl.ExpiresAt <= 0 || pl.ExpiresAt <= nowMs+workbuddyKeepaliveLeadMs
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
	tokData, err := p.refreshToken(ctx, pl.Partition, strings.TrimSpace(creds.AccessToken), strings.TrimSpace(creds.RefreshToken), pl.Domain)
	if err != nil {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, err
	}
	newAT := hostenv.FirstString(tokData, "accessToken", "access_token")
	if newAT == "" {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, errors.New(i18n.T("workbuddy.refreshMissingAccessToken"))
	}
	creds.AccessToken = newAT
	if nr := hostenv.FirstString(tokData, "refreshToken", "refresh_token"); nr != "" {
		creds.RefreshToken = nr
	}
	if nd := hostenv.FirstString(tokData, "domain"); nd != "" {
		pl.Domain = nd
	}
	if ne := parseWBTokenExpiryMs(tokData); ne > 0 {
		pl.ExpiresAt = ne
	}
	sealed := p.sealCredentials(creds)
	plRaw := hostenv.MustMarshalJSON(pl)
	updatedAcc := acc
	updatedAcc.CredentialsSealed = sealed
	updatedAcc.Payload = plRaw

	if isActive && p.svc.Host != nil && p.svc.Host.Launcher() != nil &&
		!p.svc.Host.Launcher().IsAnyMatchingRunning(
			[]string{"WorkBuddy.exe", "WorkBuddy-app.exe", "WorkBuddyAI.exe", "WorkBuddyAI-app.exe"},
			workbuddyMacAppPathFilters(pl.Partition),
		) {
		authFile := p.authFilePathFor(pl.Partition)
		if hostenv.FileExistsRegular(authFile) {
			_ = p.writeSessionToFile(ctx, authFile, updatedAcc, false)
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
