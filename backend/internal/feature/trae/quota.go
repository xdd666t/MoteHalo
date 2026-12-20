package trae

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/trae/codec"
)

const (
	traePayStatusV1Path       = "/trae/api/v1/pay/ide_user_pay_status"
	traeEntUsageV1Path        = "/trae/api/v1/pay/ide_user_ent_usage"
	traePayStatusV2Path       = "/trae/api/v2/pay/ide_user_pay_status"
	traeEntUsageV2Path        = "/trae/api/v2/pay/ide_user_ent_usage"
	traeCNEntitlementListPath = "/trae/api/v2/pay/user_current_entitlement_list"
	traeRefreshWindowMs       = 24 * 60 * 60 * 1000
)

var traeInvalidLoginCodes = map[string]bool{
	"20324": true, "20101": true, "20315": true, "20125": true, "20126": true,
}

type traeRefreshSession struct {
	spec          variantSpec
	pl            Payload
	creds         Credentials
	accessTok     string
	refreshTok    string
	authRaw       map[string]any
	dkRaw         map[string]any
	cookieHdr     string
	origin        string
	protectedLive bool
	credsChanged  bool
}

func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	sess, err := p.prepareTraeRefreshSession(ctx, acc)
	if err != nil {
		return spi.AccountMutation{}, err
	}
	if reauthMut, reauthErr := p.verifyTraeLoginSession(ctx, sess); reauthErr != nil {
		return reauthMut, reauthErr
	}
	idPtr, dnPtr := p.fetchTraeUserProfile(ctx, sess)
	entRaw, usageRaw, errs := p.fetchTraeEntitlementAndUsage(ctx, sess)
	return p.finalizeTraeRefreshMutation(acc, sess, idPtr, dnPtr, entRaw, usageRaw, errs)
}

func (p *Plugin) prepareTraeRefreshSession(ctx context.Context, acc spi.StoredAccount) (*traeRefreshSession, error) {
	pl := decodePayload(acc)
	spec := specForVariant(pl.Variant)
	creds := p.openCredentials(acc)
	accessTok, refreshTok := strings.TrimSpace(creds.AccessToken), strings.TrimSpace(creds.RefreshToken)
	if accessTok == "" {
		return nil, errors.New(i18n.T("trae.missingAccessToken"))
	}
	sess := &traeRefreshSession{
		spec: spec, pl: pl, creds: creds,
		accessTok: accessTok, refreshTok: refreshTok,
		authRaw: parseJSONStr(creds.AuthRaw), dkRaw: parseJSONStr(creds.DeviceKeyPair),
		protectedLive: p.isAccountLiveInClient(acc, pl),
	}
	if sess.protectedLive {
		p.syncTraeLiveLocalTokens(sess)
	}
	regionHint := resolveTraeRegionHint(sess.pl, sess.authRaw, parseJSONStr(creds.ProfileRaw), parseJSONStr(creds.ServerRaw))
	sess.cookieHdr = hostenv.FirstString(sess.authRaw, "cookie", "Cookie")
	sess.origin = p.apiOrigin(spec, hostenv.FirstString(sess.authRaw, "host", "loginHost"), regionHint)
	if !sess.protectedLive && sess.refreshTok != "" && (sess.pl.ExpiresAt <= 0 || sess.pl.ExpiresAt-time.Now().UnixMilli() <= traeRefreshWindowMs) {
		p.applyTraeTokenRefresh(ctx, sess)
	}
	return sess, nil
}

func (p *Plugin) syncTraeLiveLocalTokens(sess *traeRefreshSession) {
	local, err := readTraeLocalAuth(p.storagePathForVariant(sess.pl.Variant), sess.pl.Variant)
	if err != nil || local.AccessToken == "" || local.ExpiresAt <= sess.pl.ExpiresAt {
		return
	}
	sess.accessTok, sess.creds.AccessToken, sess.credsChanged = local.AccessToken, local.AccessToken, true
	if local.RefreshToken != "" {
		sess.refreshTok, sess.creds.RefreshToken = local.RefreshToken, local.RefreshToken
	}
	sess.pl.ExpiresAt = local.ExpiresAt
}

func resolveTraeRegionHint(pl Payload, authRaw, profileRaw, serverRaw map[string]any) string {
	return spi.NonEmptyOr(
		pl.Region,
		spi.NonEmptyOr(
			hostenv.FirstString(authRaw, "storeRegion", "aiRegion", "loginRegion", "region"),
			spi.NonEmptyOr(
				hostenv.ExtractNestedString(profileRaw, []string{"Result", "StoreRegion"}, []string{"Result", "AIRegion"}, []string{"storeRegion"}),
				hostenv.FirstString(serverRaw, "storeRegion", "aiRegion", "loginRegion", "region"),
			),
		),
	)
}

func (p *Plugin) applyTraeTokenRefresh(ctx context.Context, sess *traeRefreshSession) bool {
	newAT, newRT, newExp, resp, refErr := p.tryRefreshToken(ctx, sess.spec, sess.origin, sess.accessTok, sess.refreshTok, sess.authRaw, sess.dkRaw)
	if refErr != nil || newAT == "" {
		return false
	}
	sess.accessTok, sess.creds.AccessToken, sess.credsChanged = newAT, newAT, true
	if newRT != "" {
		sess.refreshTok, sess.creds.RefreshToken = newRT, newRT
	}
	if newExp > 0 {
		sess.pl.ExpiresAt = newExp
	}
	sess.creds.AuthRaw = codec.MergeExchangeIntoAuthRaw(sess.creds.AuthRaw, resp, newAT, newRT, sess.pl.ExpiresAt)
	sess.authRaw = parseJSONStr(sess.creds.AuthRaw)
	return true
}

func (p *Plugin) verifyTraeLoginSession(ctx context.Context, sess *traeRefreshSession) (spi.AccountMutation, error) {
	chkURL := strings.TrimRight(sess.origin, "/") + traeCheckLoginPath
	chkResp, err := p.postJSON(ctx, chkURL, sess.accessTok, "", map[string]any{})
	if err != nil {
		return spi.AccountMutation{}, nil
	}
	errCode := hostenv.ExtractNestedString(chkResp, []string{"ResponseMetadata", "Error", "Code"}, []string{"code"})
	if !traeInvalidLoginCodes[errCode] {
		return spi.AccountMutation{}, nil
	}
	if !sess.protectedLive && sess.refreshTok != "" && !sess.credsChanged && p.applyTraeTokenRefresh(ctx, sess) {
		if reChk, reErr := p.postJSON(ctx, chkURL, sess.accessTok, "", map[string]any{}); reErr == nil {
			reCode := hostenv.ExtractNestedString(reChk, []string{"ResponseMetadata", "Error", "Code"}, []string{"code"})
			if !traeInvalidLoginCodes[reCode] {
				return spi.AccountMutation{}, nil
			}
		}
	}
	msg := i18n.T("trae.sessionInvalidCode", errCode)
	mut := spi.AccountMutation{
		RequiresReauth: hostenv.BoolPtr(true), ReauthReason: hostenv.StrPtr(msg),
		QuotaError: hostenv.StrPtr(msg), Payload: hostenv.MustMarshalJSON(sess.pl), TouchedRefreshed: true,
	}
	if sess.credsChanged {
		sealed := p.sealCredentials(sess.creds)
		mut.CredentialsSealed = &sealed
	}
	return mut, errors.New(msg)
}

func (p *Plugin) fetchTraeUserProfile(ctx context.Context, sess *traeRefreshSession) (*string, *string) {
	profResp, err := p.postJSON(ctx, strings.TrimRight(sess.origin, "/")+traeGetUserInfoPath, sess.accessTok, "", map[string]any{})
	if err != nil {
		return nil, nil
	}
	var idPtr, dnPtr *string
	if uid := hostenv.ExtractNestedString(profResp, []string{"Result", "UserID"}, []string{"Result", "userId"}); uid != "" {
		sess.pl.UserID = uid
	}
	if em := hostenv.ExtractNestedString(profResp, []string{"Result", "Email"}, []string{"Result", "NonPlainTextEmail"}); em != "" {
		idPtr = hostenv.StrPtr(strings.ToLower(em))
	}
	if nn := hostenv.ExtractNestedString(profResp, []string{"Result", "ScreenName"}, []string{"Result", "Nickname"}); nn != "" {
		sess.pl.Nickname = nn
		dnPtr = hostenv.StrPtr(nn)
	}
	if rg := hostenv.ExtractNestedString(profResp, []string{"Result", "StoreRegion"}, []string{"Result", "AIRegion"}); rg != "" {
		sess.pl.Region = rg
	}
	if raw, err := json.Marshal(profResp); err == nil {
		sess.creds.ProfileRaw, sess.credsChanged = string(raw), true
	}
	return idPtr, dnPtr
}

func (p *Plugin) fetchTraeEntitlementAndUsage(ctx context.Context, sess *traeRefreshSession) (map[string]any, map[string]any, []string) {
	payPaths, usagePaths, usageBody := []string{traePayStatusV1Path}, []string{traeEntUsageV1Path}, map[string]any{"require_usage": true}
	if sess.spec.IsCN {
		payPaths = []string{traePayStatusV2Path, traePayStatusV1Path}
		usagePaths = []string{traeEntUsageV2Path, traeEntUsageV1Path}
		usageBody = map[string]any{"require_usage": true, "req_source": 2}
	}
	baseOrigin := strings.TrimRight(sess.origin, "/")
	var entRaw, usageRaw map[string]any
	var errs []string
	for _, path := range payPaths {
		resp, err := p.postJSONWithCookie(ctx, baseOrigin+path, sess.accessTok, "Cloud-IDE-JWT", sess.cookieHdr, map[string]any{})
		if err != nil {
			errs = append(errs, path+": "+err.Error())
			continue
		}
		entRaw = resp
		if raw, err := json.Marshal(resp); err == nil {
			sess.creds.EntitlementRaw, sess.credsChanged = string(raw), true
		}
		if pt := hostenv.ExtractNestedString(resp, []string{"data", "user_pay_identity_str"}, []string{"user_pay_identity_str"}, []string{"data", "detail", "user_pay_identity_str"}); pt != "" {
			sess.pl.PlanType = pt
		}
		if rs := hostenv.ExtractNestedTimestampMs(resp, []string{"data", "detail", "subscription_renew_time"}, []string{"detail", "subscription_renew_time"}); rs > 0 {
			sess.pl.PlanResetAt = rs
		}
		break
	}
	for _, path := range usagePaths {
		resp, err := p.postJSONWithCookie(ctx, baseOrigin+path, sess.accessTok, "Cloud-IDE-JWT", sess.cookieHdr, usageBody)
		if err != nil {
			errs = append(errs, path+": "+err.Error())
			continue
		}
		usageRaw = resp
		break
	}
	if sess.spec.IsCN && !isTraeCreditsBilling(usageRaw) {
		if listResp, err := p.postJSONWithCookie(ctx, baseOrigin+traeCNEntitlementListPath, sess.accessTok, "Cloud-IDE-JWT", sess.cookieHdr, usageBody); err == nil {
			listResp["_source"] = "user_current_entitlement_list"
			usageRaw = listResp
		}
	}
	return entRaw, usageRaw, errs
}

func (p *Plugin) finalizeTraeRefreshMutation(
	acc spi.StoredAccount,
	sess *traeRefreshSession,
	idPtr, dnPtr *string,
	entRaw, usageRaw map[string]any,
	errs []string,
) (spi.AccountMutation, error) {
	mut := spi.AccountMutation{Identity: idPtr, DisplayName: dnPtr, TouchedRefreshed: true}
	if usageRaw != nil {
		if raw, err := json.Marshal(usageRaw); err == nil {
			sess.creds.UsageRaw, sess.credsChanged = string(raw), true
		}
		q := parseTraeQuota(sess.pl.Variant, usageRaw, entRaw, parseJSONStr(sess.creds.ServerRaw), sess.pl.PlanType, sess.pl.PlanResetAt)
		if q.PlanLabel != "" && q.PlanLabel != "UNKNOWN" {
			sess.pl.PlanType = q.PlanLabel
		}
		mut.Quota = hostenv.MustMarshalJSON(q)
		mut.QuotaError = hostenv.StrPtr("")
		mut.RequiresReauth = hostenv.BoolPtr(false)
		mut.ReauthReason = hostenv.StrPtr("")
		if p.svc.Host != nil {
			p.svc.Host.ClearAccountBackoff(PlatformID, acc.ID)
		}
	} else if len(errs) > 0 {
		joined := strings.Join(errs, " | ")
		if strings.Contains(joined, "HTTP 429") && p.svc.Host != nil {
			p.svc.Host.RecordRateLimit(PlatformID, acc.ID, 0, "trae_429", true)
		}
		mut.QuotaError = hostenv.StrPtr(joined)
	}
	mut.Payload = hostenv.MustMarshalJSON(sess.pl)
	if sess.credsChanged {
		sealed := p.sealCredentials(sess.creds)
		mut.CredentialsSealed = &sealed
	}
	if usageRaw == nil && len(errs) > 0 {
		return mut, errors.New(strings.Join(errs, " | "))
	}
	return mut, nil
}

func (p *Plugin) isAccountLiveInClient(acc spi.StoredAccount, pl Payload) bool {
	spec := specForVariant(pl.Variant)
	var customPaths map[string]string
	if p.svc.Store != nil {
		customPaths = p.svc.Store.GetGlobalSettings(context.Background()).CustomClientPaths
	}
	if !p.svc.Host.Launcher().IsAnyMatchingRunning(p.variantProcessImages(pl.Variant, customPaths), spec.MacAppFilters) {
		return false
	}
	local, err := readTraeLocalAuth(p.storagePathForVariant(pl.Variant), pl.Variant)
	if err != nil {
		return false
	}
	return (pl.UserID != "" && local.UserID == pl.UserID) || (acc.Identity != "" && acc.Identity != "unknown" && strings.EqualFold(acc.Identity, local.Email))
}

func (p *Plugin) tryRefreshToken(ctx context.Context, spec variantSpec, origin, accessTok, refreshTok string, authRaw, dkRaw map[string]any) (string, string, int64, map[string]any, error) {
	if at, rt, exp, resp, ok := p.tryDeviceProofTokenRefresh(ctx, spec, origin, accessTok, refreshTok, authRaw, dkRaw); ok {
		return at, rt, exp, resp, nil
	}
	resp, err := p.exchangeLegacyRefresh(ctx, spec, origin, refreshTok, accessTok)
	if err != nil {
		return "", "", 0, nil, err
	}
	at := hostenv.ExtractNestedString(resp, []string{"Result", "Token"}, []string{"Result", "AccessToken"}, []string{"Token"}, []string{"accessToken"})
	rt := hostenv.ExtractNestedString(resp, []string{"Result", "RefreshToken"}, []string{"refreshToken"})
	exp := hostenv.ExtractNestedTimestampMs(resp, []string{"Result", "TokenExpireAt"}, []string{"Result", "ExpiresAt"}, []string{"expiresAt"})
	return at, rt, exp, resp, nil
}

func (p *Plugin) tryDeviceProofTokenRefresh(ctx context.Context, spec variantSpec, origin, accessTok, refreshTok string, authRaw, dkRaw map[string]any) (string, string, int64, map[string]any, bool) {
	if dkRaw == nil {
		return "", "", 0, nil, false
	}
	privPEM, pubPEM := hostenv.FirstString(dkRaw, "privateKeyPEM"), hostenv.FirstString(dkRaw, "publicKeyPEM")
	if privPEM == "" || pubPEM == "" {
		return "", "", 0, nil, false
	}
	proof, err := signDeviceProof(refreshTok, privPEM, spec.ClientID)
	if err != nil {
		return "", "", 0, nil, false
	}
	devInfo, _ := authRaw["deviceInfo"].(map[string]any)
	if devInfo == nil {
		devInfo = map[string]any{}
	}
	devInfo["DevicePublicKey"] = pubPEM
	if _, ok := devInfo["PlatformCode"]; !ok {
		devInfo["PlatformCode"] = spec.PlatformCode
	}
	body := map[string]any{
		"ClientID": spec.ClientID, "ClientSecret": "", "RefreshToken": refreshTok,
		"DeviceInfo": devInfo, "DeviceProof": proof, "IDEVersion": traeDefaultIDEVer,
	}
	resp, e := p.postJSON(ctx, strings.TrimRight(origin, "/")+traeAuthCodeExchangePath, accessTok, "", body)
	if e != nil {
		return "", "", 0, nil, false
	}
	at := hostenv.ExtractNestedString(resp, []string{"Result", "Token"}, []string{"Result", "AccessToken"}, []string{"Token"}, []string{"accessToken"})
	if at == "" {
		return "", "", 0, nil, false
	}
	rt := hostenv.ExtractNestedString(resp, []string{"Result", "RefreshToken"}, []string{"refreshToken"})
	exp := hostenv.ExtractNestedTimestampMs(resp, []string{"Result", "TokenExpireAt"}, []string{"Result", "ExpiresAt"}, []string{"expiresAt"})
	return at, rt, exp, resp, true
}
