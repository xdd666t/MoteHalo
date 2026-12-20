package copilot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const copilotKeepaliveLeadSec = 15 * 60

func (p *Plugin) IsTokenKeepaliveDue(_ context.Context, acc spi.StoredAccount, nowMs int64) bool {
	if acc.RequiresReauth || acc.Status == "banned" || acc.Status == "disabled" {
		return false
	}
	creds := p.openCredentials(acc)
	if strings.TrimSpace(creds.GitHubAccessToken) == "" {
		return false
	}
	nowSec := nowMs / 1000
	if nowSec <= 0 {
		nowSec = time.Now().Unix()
	}
	return strings.TrimSpace(creds.CopilotToken) == "" || creds.CopilotExpiresAt <= 0 || creds.CopilotExpiresAt <= nowSec+copilotKeepaliveLeadSec
}

func (p *Plugin) KeepaliveToken(ctx context.Context, acc spi.StoredAccount, _ bool, nowMs int64) (spi.TokenKeepaliveResult, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	if !p.IsTokenKeepaliveDue(ctx, acc, nowMs) {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}
	creds := p.openCredentials(acc)
	ghTok := strings.TrimSpace(creds.GitHubAccessToken)
	status, body, err := p.doJSONGet(ctx, p.apiBase()+"/copilot_internal/v2/token", "token "+ghTok, "application/json")
	if err != nil {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, err
	}
	if status == http.StatusUnauthorized {
		reason := i18n.T("copilot.githubAuthExpiredRelogin")
		return spi.TokenKeepaliveResult{
			Status:      spi.TokenKeepaliveUnchanged,
			HasMutation: true,
			Mutation: spi.AccountMutation{
				RequiresReauth: hostenv.BoolPtr(true),
				ReauthReason:   &reason,
			},
		}, errors.New(reason)
	}
	if status < 200 || status >= 300 {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, fmt.Errorf("%s", i18n.T("copilot.refreshTokenHTTP", status))
	}
	var tok copilotTokenResp
	if err := json.Unmarshal(body, &tok); err != nil || strings.TrimSpace(tok.Token) == "" {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, errors.New(i18n.T("copilot.refreshTokenInvalid"))
	}
	creds.CopilotToken = strings.TrimSpace(tok.Token)
	if tok.ExpiresAt > 0 {
		creds.CopilotExpiresAt = tok.ExpiresAt
	}
	if tok.RefreshIn > 0 {
		creds.CopilotRefreshIn = tok.RefreshIn
	}
	sealed := p.sealCredentials(creds)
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
