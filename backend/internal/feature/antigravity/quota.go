package antigravity

import (
	"context"
	"net/http"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/antigravity/proto"
)

const (
	agCacheTTL                       = 60 * time.Second
	agBackgroundRefreshMinIntervalMs = 60 * 60 * 1000
	agForegroundRefreshMinIntervalMs = 15 * 60 * 1000
	agIdleFullSkipIntervalMs         = 12 * 60 * 60 * 1000
)

// RefreshAccount 严格仅通过官方 agy CLI 查额，绝不直连或回退至 Cloud Code 内部 HTTP 接口。
func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, force bool) (spi.AccountMutation, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	prevQ := decodeQuota(acc)
	creds := p.openCredentials(acc)
	autoVerify := spi.IsAutoVerifyRefresh(ctx)

	if !force && !autoVerify && !proto.HasPriorDenialState(acc, pl, prevQ) && acc.QuotaError == "" && (prevQ == nil || !prevQ.Stale) {
		p.cacheMu.Lock()
		cached, hit := p.qCache[acc.Identity]
		p.cacheMu.Unlock()
		if hit && time.Since(cached.UpdatedAt) < agCacheTTL && cached.Quota != nil && !cached.Quota.IsForbidden && !cached.Quota.Stale && len(cached.Quota.Buckets) > 0 {
			return p.buildQuotaMutation(pl, prevQ, cached.Quota, "", 0, "", "", false, false, false), nil
		}
	}

	cliOut, cliErr := p.FetchQuotaViaCLI(ctx, acc, pl, creds, force)
	if cliErr != nil {
		pl.AgyError = sanitizeAgyDiagnosticText(cliErr.Code+": "+cliErr.Message, creds.AccessToken, creds.RefreshToken, creds.IDToken)
		isForbidden := cliErr.Code == "VALIDATION_REQUIRED" || cliErr.Code == "ACCOUNT_DISABLED" || cliErr.Code == "SUBSCRIPTION_REQUIRED"
		reauth := isForbidden || cliErr.Code == "INVALID_GRANT" || cliErr.Code == "ANTIGRAVITY_QUOTA_AUTH_REQUIRED"
		errCode := 0
		if isForbidden || cliErr.Code == "INVALID_GRANT" {
			errCode = http.StatusForbidden
		}
		if cliErr.Code == "VALIDATION_REQUIRED" || cliErr.Code == "ACCOUNT_DISABLED" {
			p.svc.Host.RecordRateLimit(PlatformID, acc.ID, 0, strings.ToLower(cliErr.Code), false)
		}
		return p.buildStaleErrorMutation(pl, prevQ, cliErr.Message, errCode, cliErr.Code, cliErr.ValidationURL, reauth), cliErr
	}

	origAccess, origRefresh, origIDTok := creds.AccessToken, creds.RefreshToken, creds.IDToken
	if cliOut.RenewedAccess != "" {
		creds.AccessToken = cliOut.RenewedAccess
		creds.RefreshToken = spi.NonEmptyOr(cliOut.RenewedRef, creds.RefreshToken)
		creds.IDToken = spi.NonEmptyOr(cliOut.RenewedIDTok, creds.IDToken)
		if cliOut.RenewedExpiry > 0 {
			pl.TokenExpirySec = cliOut.RenewedExpiry
		}
	}
	pl.AgyError = ""
	if cliOut.MissingAICodeScope {
		pl.ScopeWarning = i18n.T("antigravity.oldAuthMissingAICodeScope")
	} else if strings.Contains(pl.OAuthScope, agRequiredScope) {
		pl.ScopeWarning = ""
	}
	mut := p.buildQuotaMutation(pl, prevQ, cliOut.Quota, "", 0, "", "", false, len(cliOut.Quota.Buckets) == 0, len(cliOut.Quota.Buckets) == 0)
	if cliOut.RenewedAccess != "" || creds.AccessToken != origAccess || creds.RefreshToken != origRefresh || creds.IDToken != origIDTok {
		sealed := p.sealCredentials(creds)
		mut.CredentialsSealed = &sealed
	}
	if len(cliOut.Quota.Buckets) > 0 && !cliOut.Quota.Stale {
		p.cacheMu.Lock()
		p.qCache[acc.Identity] = cachedQuota{UpdatedAt: time.Now(), Quota: cliOut.Quota}
		p.cacheMu.Unlock()
	}
	p.svc.Host.ClearAccountBackoff(PlatformID, acc.ID)
	return mut, nil
}

func (p *Plugin) buildQuotaMutation(pl Payload, prevQ, q *Quota, errMsg string, errCode int, reason, valURL string, reauth, summaryStale, preserveDenial bool) spi.AccountMutation {
	proto.PreservePreviousQuota(q, prevQ, summaryStale)
	if q.ProjectID != "" {
		pl.ProjectID = q.ProjectID
	}
	keepPrior := preserveDenial && !reauth && errMsg == "" && (pl.ErrorReason == "VALIDATION_REQUIRED" || pl.ValidationURL != "" || (prevQ != nil && prevQ.IsForbidden))
	if keepPrior {
		q.IsForbidden, q.Stale = true, true
		return spi.AccountMutation{Payload: hostenv.MustMarshalJSON(pl), Quota: hostenv.MustMarshalJSON(q), TouchedRefreshed: true}
	}
	pl.QuotaErrorCode, pl.ErrorReason = errCode, reason
	if valURL != "" {
		pl.ValidationURL = valURL
	} else if !reauth || (reason != "" && reason != "VALIDATION_REQUIRED") {
		pl.ValidationURL = ""
	}
	mut := spi.AccountMutation{
		RequiresReauth:   hostenv.BoolPtr(reauth),
		QuotaError:       hostenv.StrPtr(errMsg),
		Payload:          hostenv.MustMarshalJSON(pl),
		Quota:            hostenv.MustMarshalJSON(q),
		TouchedRefreshed: true,
	}
	if reauth {
		mut.ReauthReason = hostenv.StrPtr(errMsg)
	} else {
		mut.ReauthReason = hostenv.StrPtr("")
		mut.Status = hostenv.StrPtr("active")
	}
	return mut
}

func (p *Plugin) buildStaleErrorMutation(pl Payload, prevQ *Quota, errMsg string, errCode int, reason, valURL string, reauth bool) spi.AccountMutation {
	q := prevQ
	if q != nil {
		cp := *q
		cp.Stale = true
		q = &cp
	}
	if reason == "VALIDATION_REQUIRED" || reason == "ACCOUNT_DISABLED" || reason == "SUBSCRIPTION_REQUIRED" || strings.TrimSpace(valURL) != "" {
		if q == nil {
			q = &Quota{UpdatedAt: time.Now().UnixMilli()}
		}
		q.IsForbidden, q.Stale = true, true
	}
	pl.QuotaErrorCode, pl.ErrorReason = errCode, reason
	if strings.TrimSpace(valURL) != "" {
		pl.ValidationURL = valURL
	} else if reason != "" && reason != "VALIDATION_REQUIRED" && reauth {
		pl.ValidationURL = ""
	}
	mut := spi.AccountMutation{QuotaError: hostenv.StrPtr(errMsg), Payload: hostenv.MustMarshalJSON(pl)}
	if q != nil {
		mut.Quota = hostenv.MustMarshalJSON(q)
	}
	if reauth {
		mut.RequiresReauth = hostenv.BoolPtr(true)
		mut.ReauthReason = hostenv.StrPtr(errMsg)
		if reason == "INVALID_GRANT" || reason == "ACCOUNT_DISABLED" || strings.Contains(strings.ToLower(errMsg), "invalid_grant") {
			mut.Status = hostenv.StrPtr("disabled")
		}
	}
	return mut
}

func validProjectID(pid string) string {
	t := strings.TrimSpace(pid)
	if t == "" || t == "aicode-consumers" {
		return ""
	}
	return t
}

func (p *Plugin) RefreshMaxConcurrency() int { return 1 }

func (p *Plugin) RefreshSpacingMs() (int, int) { return 2000, 4500 }

func allAGRemoteBucketsFull(q *Quota) bool {
	if q == nil || len(q.Buckets) == 0 {
		return false
	}
	for _, b := range q.Buckets {
		pct, _ := proto.RemoteBucketAnchor(b)
		if pct < 100 || b.Exhausted {
			return false
		}
	}
	return true
}

func (p *Plugin) shouldAllowAGAutoRefresh(ctx context.Context, acc spi.StoredAccount, force bool) bool {
	pl := decodePayload(acc)
	if pl.PendingOAuth {
		return false
	}
	if force {
		return true
	}
	if acc.RequiresReauth || acc.Status == "disabled" || acc.Status == "banned" {
		return false
	}
	if strings.EqualFold(pl.ErrorReason, "ACCOUNT_DISABLED") || strings.EqualFold(pl.ErrorReason, "INVALID_GRANT") || pl.QuotaErrorCode == 403 {
		return false
	}
	return p.shouldAllowAutoRefreshBySource(ctx, acc)
}

func (p *Plugin) shouldAllowAutoRefreshBySource(ctx context.Context, acc spi.StoredAccount) bool {
	src := spi.AutoRefreshSource(ctx)
	if src != spi.RefreshSourceBackground && src != spi.RefreshSourceActiveOnly && src != spi.RefreshSourceForeground {
		return true
	}
	gs := spi.DefaultGlobalAISettings()
	if p.svc.Store != nil {
		gs = p.svc.Store.GetGlobalSettings(ctx)
	}
	strategy, _ := spi.ResolvePlatformQuotaStrategy(gs, p.Descriptor())
	if !spi.IsPlatformAutoRefreshEnabledForDescriptor(strategy, p.Descriptor()) ||
		(src == spi.RefreshSourceBackground && strategy.AutoRefreshMinutes == 0) ||
		(src == spi.RefreshSourceActiveOnly && strategy.ActiveRefreshMinutes == 0) ||
		(src == spi.RefreshSourceForeground && !strategy.ForegroundRefreshEnabled) {
		return false
	}
	if acc.LastRefreshedAt <= 0 {
		return true
	}
	nowMs := time.Now().UnixMilli()
	minGap := int64(agBackgroundRefreshMinIntervalMs)
	if src == spi.RefreshSourceForeground {
		minGap = int64(agForegroundRefreshMinIntervalMs)
	}
	if nowMs-acc.LastRefreshedAt < minGap {
		return false
	}
	return !p.shouldSkipIdleFullAutoRefresh(ctx, acc, src, nowMs)
}

func (p *Plugin) shouldSkipIdleFullAutoRefresh(ctx context.Context, acc spi.StoredAccount, src string, nowMs int64) bool {
	if !allAGRemoteBucketsFull(decodeQuota(acc)) || nowMs-acc.LastRefreshedAt >= agIdleFullSkipIntervalMs {
		return false
	}
	if src == spi.RefreshSourceForeground {
		return true
	}
	activeID := ""
	if p.svc.Store != nil {
		activeID = p.svc.Store.GetActiveAccountID(ctx)
	}
	return activeID == "" || acc.ID != activeID
}
