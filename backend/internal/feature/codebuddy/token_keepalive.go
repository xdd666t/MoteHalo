package codebuddy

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

const codebuddyKeepaliveLeadMs = 15 * 60 * 1000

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
	return strings.TrimSpace(creds.AccessToken) == "" || pl.ExpiresAt <= 0 || pl.ExpiresAt <= nowMs+codebuddyKeepaliveLeadMs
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
	newAT, newRT, newExp, newDom, err := p.refreshAccessToken(ctx, pl.Partition, creds.AccessToken, creds.RefreshToken, pl.Domain)
	if err != nil {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, err
	}
	if strings.TrimSpace(newAT) == "" {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, errors.New(i18n.T("codebuddy.refreshNoValidAccessToken"))
	}
	creds.AccessToken = strings.TrimSpace(newAT)
	if strings.TrimSpace(newRT) != "" {
		creds.RefreshToken = strings.TrimSpace(newRT)
	}
	if newExp > 0 {
		pl.ExpiresAt = newExp
	}
	if strings.TrimSpace(newDom) != "" {
		pl.Domain = strings.TrimSpace(newDom)
	}
	sealed := p.sealCredentials(creds)
	plRaw := hostenv.MustMarshalJSON(pl)
	updatedAcc := acc
	updatedAcc.CredentialsSealed = sealed
	updatedAcc.Payload = plRaw

	spec := specForPartition(pl.Partition)
	if isActive && p.svc.Host != nil && p.svc.Host.Launcher() != nil &&
		!p.svc.Host.Launcher().IsAnyMatchingRunning(spec.WindowsExes, spec.MacAppFilters) {
		root := p.dataRootForPartition(pl.Partition)
		if hostenv.FileExistsRegular(filepath.Join(root, "User", "globalStorage", "state.vscdb")) {
			_ = p.injectIntoDataRoot(root, updatedAcc)
		}
		if p.loadSettings(ctx).SyncCLIOnSwitch && hostenv.FileExistsRegular(p.cliAuthFilePath()) {
			_ = p.writeCLIAuthFileWithRetry(updatedAcc, pl, creds)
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
