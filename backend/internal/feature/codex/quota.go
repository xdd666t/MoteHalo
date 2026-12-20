package codex

import (
	"context"
	"errors"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/feature/codex/appserver"
	"motehalo/backend/internal/feature/codex/proto"
)

// RefreshAccount 通过官方 Codex CLI `app-server` 隔离会话查询账号元数据与 5h/7d/CodeReview/重置券配额。
func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, force bool) (spi.AccountMutation, error) {
	pl := proto.DecodePayload(acc)
	if pl.AuthMode == "apikey" {
		return spi.AccountMutation{}, nil
	}
	if synced, changed := p.syncAccountFromRevProxy(ctx, acc); changed {
		acc = synced
		pl = proto.DecodePayload(acc)
	}
	if synced, changed := p.syncAccountFromLocalAuthority(ctx, acc); changed {
		acc = synced
		pl = proto.DecodePayload(acc)
	}
	creds := p.openCredentials(acc)
	if mismatchMsg := proto.CheckCredentialIdentityMismatch(acc, pl, creds); mismatchMsg != "" {
		p.recordAuthError(ctx, acc, pl, mismatchMsg, true, false)
		return spi.AccountMutation{
			Payload:        hostenv.MustMarshalJSON(pl),
			QuotaError:     &mismatchMsg,
			RequiresReauth: hostenv.BoolPtr(true),
			ReauthReason:   &mismatchMsg,
		}, proto.IdentityMismatchError{Message: mismatchMsg}
	}

	// 注意：ai/runtime 刷新编排层已持有账号锁，因此这里跳过重复账号锁，避免重入死锁。
	opened, err := p.AppServer.OpenAccountSession(ctx, acc, appserver.AccountSessionOptions{SkipAccountLock: true})
	if err != nil {
		return p.handleQuotaAppServerError(ctx, acc, pl, "", err)
	}
	acc, pl, creds = opened.Account, opened.Payload, opened.Creds

	accInfo, accErr, rl, rlErr := p.readAppServerAccountAndLimits(ctx, opened)
	rotated := opened.Close(ctx)
	var rotatedSealed *string
	if rotated && p.svc.Store != nil {
		if latest, found, gErr := p.svc.Store.GetAccount(ctx, acc.ID); gErr == nil && found {
			acc = latest
			pl = proto.DecodePayload(acc)
			creds = p.openCredentials(acc)
			s := acc.CredentialsSealed
			rotatedSealed = &s
		}
	}
	if rlErr != nil {
		mut, outErr := p.handleQuotaAppServerError(ctx, acc, pl, opened.CLI.BinaryPath, rlErr)
		if rotatedSealed != nil {
			mut.CredentialsSealed = rotatedSealed
		}
		return mut, outErr
	}
	if accErr != nil && rl.Primary == nil && rl.Secondary == nil {
		mut, outErr := p.handleQuotaAppServerError(ctx, acc, pl, opened.CLI.BinaryPath, accErr)
		if rotatedSealed != nil {
			mut.CredentialsSealed = rotatedSealed
		}
		return mut, outErr
	}
	if mismatchErr := validateAppServerIdentity(pl, rl.AccountID, accInfo.UserID); mismatchErr != nil {
		msg := mismatchErr.Error()
		p.recordAuthError(ctx, acc, pl, msg, true, false)
		return spi.AccountMutation{
			Payload: hostenv.MustMarshalJSON(pl), QuotaError: &msg,
			RequiresReauth: hostenv.BoolPtr(true), ReauthReason: &msg,
		}, mismatchErr
	}
	return p.finalizeRefreshedFromAppServer(ctx, acc, pl, creds, accInfo, rl, force), nil
}

func (p *Plugin) syncAccountFromRevProxy(ctx context.Context, acc spi.StoredAccount) (spi.StoredAccount, bool) {
	if p.revProxy == nil || (!p.revProxy.IsActiveMode() && !p.revProxy.IsRunning()) {
		return acc, false
	}
	p.revProxy.FlushCredentials(ctx)
	if p.svc.Store == nil {
		return acc, false
	}
	latest, found, err := p.svc.Store.GetAccount(ctx, acc.ID)
	if err != nil || !found {
		return acc, false
	}
	return latest, true
}

func (p *Plugin) readAppServerAccountAndLimits(
	ctx context.Context,
	opened *appserver.OpenedAccountSession,
) (appserver.AccountReadResult, error, appserver.RateLimitsResult, error) {
	readCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()

	needsRefresh := !opened.OfficialUsing && (strings.TrimSpace(opened.Creds.AccessToken) == "" || proto.IsJWTExpired(opened.Creds.AccessToken))
	accInfo, accErr := opened.Session.ReadAccount(readCtx, needsRefresh)
	canRetryAuth := !opened.OfficialUsing && strings.TrimSpace(opened.Creds.RefreshToken) != ""
	if accErr != nil && !needsRefresh && canRetryAuth && isUnauthorizedRPCError(accErr) {
		accInfo, accErr = opened.Session.ReadAccount(readCtx, true)
	}
	rl, rlErr := opened.Session.ReadRateLimits(readCtx)
	if rlErr != nil && canRetryAuth && isUnauthorizedRPCError(rlErr) {
		if info2, rErr := opened.Session.ReadAccount(readCtx, true); rErr == nil {
			accInfo = info2
			rl, rlErr = opened.Session.ReadRateLimits(readCtx)
		} else if class, _, _, _ := proto.ClassifyAuthError(extractAuthErrCodeFromErr(rErr), rErr.Error()); class != proto.AuthErrTransient {
			rlErr = rErr
		}
	}
	return accInfo, accErr, rl, rlErr
}

func shouldQueryReadOnlySubscription(ctx context.Context, pl Payload, accessToken string, force bool, nowMs int64) bool {
	if strings.TrimSpace(accessToken) == "" || spi.IsQuotaOnlyRefresh(ctx) || spi.IsAutoVerifyRefresh(ctx) {
		return false
	}
	plan := strings.TrimSpace(pl.PlanType)
	if plan == "" || strings.EqualFold(plan, "free") {
		return false
	}
	curSub := strings.TrimSpace(pl.SubscriptionActiveUntil)
	staleOrMissing := curSub == ""
	if !staleOrMissing {
		if expMs := proto.ParseSubscriptionUntilMs(curSub); expMs > 0 && expMs <= nowMs {
			staleOrMissing = true
		}
	}
	if !staleOrMissing {
		return false
	}
	if force {
		return true
	}
	return pl.LastAccountCheckAt <= 0 || nowMs-pl.LastAccountCheckAt >= proto.AccountCheckTTL.Milliseconds()
}

func isUnauthorizedRPCError(err error) bool {
	var rpcErr *appserver.RPCError
	return errors.As(err, &rpcErr) && rpcErr.IsUnauthorized
}

func validateAppServerIdentity(pl Payload, respAccID, respUserID string) error {
	if respAccID != "" && pl.AccountID != "" && !strings.EqualFold(respAccID, pl.AccountID) {
		return proto.IdentityMismatchError{Message: i18n.T("codex.quotaAccountIDMismatch")}
	}
	if proto.UserIDsConflict(respUserID, pl.UserID) {
		return proto.IdentityMismatchError{Message: i18n.T("codex.quotaUserIDMismatch")}
	}
	return nil
}

func (p *Plugin) finalizeRefreshedFromAppServer(
	ctx context.Context,
	acc spi.StoredAccount,
	pl Payload,
	creds Credentials,
	accInfo appserver.AccountReadResult,
	rl appserver.RateLimitsResult,
	force bool,
) spi.AccountMutation {
	if p.svc.Host != nil {
		p.svc.Host.ClearAccountBackoff(PlatformID, acc.ID)
	}
	tokenIdent := ExtractIdentity(creds.IDToken, creds.AccessToken)
	pl.AccountID = spi.NonEmptyOr(pl.AccountID, spi.NonEmptyOr(rl.AccountID, tokenIdent.AccountID))
	if proto.IsCanonicalChatGPTUserID(tokenIdent.UserID) {
		pl.UserID = tokenIdent.UserID
	} else if proto.IsCanonicalChatGPTUserID(accInfo.UserID) {
		pl.UserID = accInfo.UserID
	} else {
		pl.UserID = spi.NonEmptyOr(tokenIdent.UserID, pl.UserID)
	}
	pl.OrganizationID = spi.NonEmptyOr(tokenIdent.OrganizationID, pl.OrganizationID)
	pl.PlanType = spi.NonEmptyOr(strings.TrimSpace(rl.PlanType), spi.NonEmptyOr(strings.TrimSpace(accInfo.PlanType), spi.NonEmptyOr(tokenIdent.PlanType, pl.PlanType)))
	pl.AccountName = spi.NonEmptyOr(strings.TrimSpace(accInfo.WorkspaceName), pl.AccountName)
	// 先按单调不回退原则采纳 JWT 声明，防止陈旧 JWT 覆盖已同步到的更晚订阅到期时间；确认降级为 Free 且无新订阅时清除旧日期。
	if strings.EqualFold(pl.PlanType, "free") && tokenIdent.SubscriptionActiveUntil == "" {
		pl.SubscriptionActiveUntil = ""
	} else if proto.ShouldAdoptSubscriptionUntil(pl.SubscriptionActiveUntil, tokenIdent.SubscriptionActiveUntil) {
		pl.SubscriptionActiveUntil = tokenIdent.SubscriptionActiveUntil
	}
	// 仅在付费账号当前到期时间缺失或已过期时，用现有 access_token 发只读 GET 补查账单真实有效期（绝不轮换 refresh_token）。
	nowMs := time.Now().UnixMilli()
	if shouldQueryReadOnlySubscription(ctx, pl, creds.AccessToken, force, nowMs) {
		meta := p.fetchSubscriptionMeta(ctx, creds.AccessToken, pl.AccountID, pl.OrganizationID)
		pl.LastAccountCheckAt = nowMs
		pl.AccountID = spi.NonEmptyOr(pl.AccountID, meta.AccountID)
		pl.AccountName = spi.NonEmptyOr(pl.AccountName, meta.AccountName)
		pl.AccountStructure = spi.NonEmptyOr(pl.AccountStructure, meta.AccountStructure)
		if meta.FreeWithoutActiveSub {
			pl.SubscriptionActiveUntil = ""
		} else if meta.SubscriptionActiveUntil != "" {
			pl.SubscriptionActiveUntil = meta.SubscriptionActiveUntil
		}
	}
	pl.TokenRevoked = false
	pl.DeviceRestricted = false
	pl.DeviceRestrictedReason = ""

	return spi.AccountMutation{
		Payload:          hostenv.MustMarshalJSON(pl),
		Quota:            hostenv.MustMarshalJSON(rl.ToQuota()),
		QuotaError:       hostenv.StrPtr(""),
		RequiresReauth:   hostenv.BoolPtr(false),
		ReauthReason:     hostenv.StrPtr(""),
		TouchedRefreshed: true,
	}
}

// SaveRateLimitsFromAppServer 将降智检测或唤醒同进程读取到的配额快照直接落库并联动校准器，避免二次启停进程。
func (p *Plugin) SaveRateLimitsFromAppServer(ctx context.Context, acc spi.StoredAccount, rl appserver.RateLimitsResult) (*Quota, error) {
	q := rl.ToQuota()
	if p.svc.Store == nil {
		return q, nil
	}
	prevQuotaRaw := acc.Quota
	prevAnchorMs := acc.LastRefreshedAt
	pl := proto.DecodePayload(acc)
	if rl.PlanType != "" {
		pl.PlanType = rl.PlanType
	}
	if rl.AccountID != "" && pl.AccountID == "" {
		pl.AccountID = rl.AccountID
	}
	pl.DeviceRestricted = false
	pl.DeviceRestrictedReason = ""
	updated, err := p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
		Payload:          hostenv.MustMarshalJSON(pl),
		Quota:            hostenv.MustMarshalJSON(q),
		QuotaError:       hostenv.StrPtr(""),
		TouchedRefreshed: true,
	})
	if err == nil && p.Telemetry() != nil {
		p.Telemetry().OnQuotaUpdated(ctx, updated, prevQuotaRaw, prevAnchorMs)
	}
	return q, err
}

func (p *Plugin) handleQuotaAppServerError(ctx context.Context, acc spi.StoredAccount, pl Payload, binaryPath string, err error) (spi.AccountMutation, error) {
	if binaryPath != "" && p.AppServer != nil {
		p.AppServer.MarkIncompatibleIfMethodNotFound(binaryPath, err)
	}
	var rpcErr *appserver.RPCError
	isRPC := errors.As(err, &rpcErr)
	if (isRPC && rpcErr.IsDeviceLimited) || proto.IsDeviceLimitMessage([]byte(err.Error())) {
		msg := proto.DeviceLimitMsg()
		pl.DeviceRestricted = true
		pl.DeviceRestrictedReason = msg
		return spi.AccountMutation{
			Payload:    hostenv.MustMarshalJSON(pl),
			QuotaError: hostenv.StrPtr(msg),
		}, proto.ErrDeviceRestricted
	}
	if isRPC && rpcErr.IsRateLimited && p.svc.Host != nil {
		p.svc.Host.RecordRateLimit(PlatformID, acc.ID, 0, "codex_429", true)
	}
	if isRPC && rpcErr.IsMethodNotFound {
		msg := i18n.T("codex.quotaCliTooLow")
		return spi.AccountMutation{QuotaError: &msg, TouchedRefreshed: true}, errors.New(msg)
	}
	_, reauth, revoked, friendly := proto.ClassifyAuthError(extractAuthErrCodeFromErr(err), err.Error())
	if errors.Is(err, proto.ErrIdentityMismatch) {
		reauth = true
	}
	if revoked {
		pl.TokenRevoked = true
	}
	redacted := logging.RedactSecrets(friendly)
	p.recordAuthError(ctx, acc, pl, redacted, reauth, revoked)
	mut := spi.AccountMutation{Payload: hostenv.MustMarshalJSON(pl), QuotaError: hostenv.StrPtr(redacted)}
	if reauth {
		mut.RequiresReauth = hostenv.BoolPtr(true)
		mut.ReauthReason = hostenv.StrPtr(redacted)
	}
	return mut, err
}

func (p *Plugin) recordAuthError(ctx context.Context, acc spi.StoredAccount, pl Payload, msg string, reauth, revoked bool) {
	if p.svc.Store == nil {
		return
	}
	if revoked {
		pl.TokenRevoked = true
	}
	mut := spi.AccountMutation{QuotaError: &msg, Payload: hostenv.MustMarshalJSON(pl)}
	if reauth {
		mut.RequiresReauth = hostenv.BoolPtr(true)
		mut.ReauthReason = &msg
	}
	_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, mut)
}

func (p *Plugin) isUsedByRunningClient(acc spi.StoredAccount, pl Payload) bool {
	if p.svc.Host == nil || p.svc.Host.IsolatedHost() || p.svc.Host.Launcher() == nil {
		return false
	}
	if !p.svc.Host.Launcher().IsAnyMatchingRunning(proto.ProcessNames(), proto.MacAppPathFilters()) {
		return false
	}
	raw, err := p.readLocalAuthRaw()
	if err != nil {
		return false
	}
	return proto.RawMatchesAccount(raw, acc, pl, p.openCredentials(acc))
}
