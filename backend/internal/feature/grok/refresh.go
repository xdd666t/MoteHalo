package grok

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

type httpStatusErr struct {
	status int
	msg    string
}

func (e *httpStatusErr) Error() string { return e.msg }

func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	pl := decodePayload(acc)
	if pl.AuthMode == AuthModeAPIKey {
		empty := ""
		reauthFalse := false
		return spi.AccountMutation{
			QuotaError: &empty, RequiresReauth: &reauthFalse, ReauthReason: &empty, TouchedRefreshed: true,
		}, nil
	}
	creds := p.openCredentials(acc)
	if creds.AccessToken == "" && creds.RefreshToken == "" {
		reauth := true
		reason := i18n.T("grok.missingOIDCCredRelogin")
		return spi.AccountMutation{RequiresReauth: &reauth, ReauthReason: &reason}, nil
	}
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	credsUpdated := p.maybeRefreshOIDCBeforeFetch(ctx, &pl, &creds)
	q, err := p.fetchQuotaBundle(ctx, pl, creds.AccessToken)
	if err != nil && !credsUpdated && isHTTPStatus(err, http.StatusUnauthorized) && p.refreshGrokOIDCInPlace(ctx, &pl, &creds) {
		credsUpdated = true
		q, err = p.fetchQuotaBundle(ctx, pl, creds.AccessToken)
	}
	if err != nil {
		return p.handleGrokRefreshError(acc.ID, pl, creds, credsUpdated, err)
	}
	if p.svc.Host != nil {
		p.svc.Host.ClearAccountBackoff(PlatformID, acc.ID)
	}
	pl.PlanType = spi.NonEmptyOr(q.Plan, pl.PlanType)
	reauthFalse, empty := false, ""
	mut := spi.AccountMutation{
		Payload: hostenv.MustMarshalJSON(pl), Quota: hostenv.MustMarshalJSON(q),
		QuotaError: &empty, RequiresReauth: &reauthFalse, ReauthReason: &empty, TouchedRefreshed: true,
	}
	if credsUpdated {
		sealed := p.sealCredentials(creds)
		mut.CredentialsSealed = &sealed
	}
	return mut, nil
}

func isHTTPStatus(err error, code int) bool {
	var stErr *httpStatusErr
	return errors.As(err, &stErr) && stErr.status == code
}

func (p *Plugin) maybeRefreshOIDCBeforeFetch(ctx context.Context, pl *Payload, creds *Credentials) bool {
	needRefresh := creds.AccessToken == "" || (pl.ExpiresAt > 0 && time.Now().Unix() >= pl.ExpiresAt-300)
	if !needRefresh {
		return false
	}
	return p.refreshGrokOIDCInPlace(ctx, pl, creds)
}

func (p *Plugin) refreshGrokOIDCInPlace(ctx context.Context, pl *Payload, creds *Credentials) bool {
	if creds.RefreshToken == "" {
		return false
	}
	tr, err := p.refreshOIDCToken(ctx, creds.RefreshToken, pl.TokenEndpoint, pl.OIDCClientID)
	if err != nil {
		return false
	}
	creds.AccessToken = strings.TrimSpace(tr.AccessToken)
	if rt := strings.TrimSpace(tr.RefreshToken); rt != "" {
		creds.RefreshToken = rt
	}
	if tr.ExpiresIn > 0 {
		pl.ExpiresAt = time.Now().Unix() + tr.ExpiresIn
	}
	return true
}

func (p *Plugin) handleGrokRefreshError(accID string, pl Payload, creds Credentials, credsUpdated bool, err error) (spi.AccountMutation, error) {
	if isHTTPStatus(err, http.StatusTooManyRequests) && p.svc.Host != nil {
		p.svc.Host.RecordRateLimit(PlatformID, accID, 0, "grok_429", false)
	}
	if isHTTPStatus(err, http.StatusUnauthorized) {
		reauth := true
		reason := i18n.T("grok.sessionExpiredReauth")
		return spi.AccountMutation{
			RequiresReauth: &reauth, ReauthReason: &reason, QuotaError: &reason, TouchedRefreshed: true,
		}, nil
	}
	errMsg := err.Error()
	mut := spi.AccountMutation{QuotaError: &errMsg, TouchedRefreshed: true}
	if credsUpdated {
		sealed := p.sealCredentials(creds)
		mut.CredentialsSealed = &sealed
		mut.Payload = hostenv.MustMarshalJSON(pl)
	}
	return mut, err
}
