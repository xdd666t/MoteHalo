package minimaxcode

import (
	"context"
	"errors"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

const minimaxKeepaliveLeadMs = 15 * 60 * 1000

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
	return strings.TrimSpace(creds.AccessToken) == "" || pl.ExpiresAt <= 0 || pl.ExpiresAt <= nowMs+minimaxKeepaliveLeadMs
}

func (p *Plugin) KeepaliveToken(ctx context.Context, acc spi.StoredAccount, _ bool, nowMs int64) (spi.TokenKeepaliveResult, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	if p.syncAccountFromDiskAuth(&pl, &creds) {
		sealed := p.sealCredentials(creds)
		plRaw := hostenv.MustMarshalJSON(pl)
		if nowMs <= 0 {
			nowMs = time.Now().UnixMilli()
		}
		if strings.TrimSpace(creds.AccessToken) != "" && pl.ExpiresAt > nowMs+minimaxKeepaliveLeadMs {
			return spi.TokenKeepaliveResult{
				Status:      spi.TokenKeepaliveUpdated,
				HasMutation: true,
				Mutation: spi.AccountMutation{
					CredentialsSealed: &sealed,
					Payload:           plRaw,
				},
			}, nil
		}
	}
	if p.isOwnedByRunningClient(pl, creds) {
		return spi.TokenKeepaliveResult{
			Status: spi.TokenKeepaliveDeferred,
			Detail: "运行中的 MiniMax Code 正在持有该账号会话，已让权跳过保活",
		}, nil
	}
	if strings.TrimSpace(creds.RefreshToken) == "" {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}
	hadDiskMatch := false
	if _, ok := p.findMatchingDiskAuth(pl, creds); ok {
		hadDiskMatch = true
	}
	at, rt, exp, err := p.refreshAccessToken(ctx, creds.RefreshToken, pl.Region)
	if err != nil {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, err
	}
	if strings.TrimSpace(at) == "" {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, errors.New("MiniMax Code 刷新未返回有效 accessToken")
	}
	creds.AccessToken = strings.TrimSpace(at)
	if strings.TrimSpace(rt) != "" {
		creds.RefreshToken = strings.TrimSpace(rt)
	}
	if exp > 0 {
		pl.ExpiresAt = exp
	}
	if hadDiskMatch && p.defaultDataDir() != "" {
		_, _ = writeAuthToDataDir(p.defaultDataDir(), pl, creds)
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
