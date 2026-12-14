package trae

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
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

func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	spec := specForVariant(pl.Variant)
	creds := p.openCredentials(acc)
	accessTok, refreshTok := strings.TrimSpace(creds.AccessToken), strings.TrimSpace(creds.RefreshToken)
	if accessTok == "" {
		return spi.AccountMutation{}, errors.New("Trae 账号缺少 accessToken")
	}
	authRaw, dkRaw := parseJSONStr(creds.AuthRaw), parseJSONStr(creds.DeviceKeyPair)
	credsChanged := false

	protectedLive := p.isAccountLiveInClient(acc, pl)
	if protectedLive {
		if local, err := readTraeLocalAuth(p.storagePathForVariant(pl.Variant), pl.Variant); err == nil && local.AccessToken != "" && local.ExpiresAt > pl.ExpiresAt {
			accessTok, creds.AccessToken, credsChanged = local.AccessToken, local.AccessToken, true
			if local.RefreshToken != "" {
				refreshTok, creds.RefreshToken = local.RefreshToken, local.RefreshToken
			}
			pl.ExpiresAt = local.ExpiresAt
		}
	}
	profileRaw, serverRaw := parseJSONStr(creds.ProfileRaw), parseJSONStr(creds.ServerRaw)
	regionHint := spi.NonEmptyOr(
		pl.Region,
		spi.NonEmptyOr(
			hostenv.FirstString(authRaw, "storeRegion", "aiRegion", "loginRegion", "region"),
			spi.NonEmptyOr(
				hostenv.ExtractNestedString(profileRaw, []string{"Result", "StoreRegion"}, []string{"Result", "AIRegion"}, []string{"storeRegion"}),
				hostenv.FirstString(serverRaw, "storeRegion", "aiRegion", "loginRegion", "region"),
			),
		),
	)
	cookieHdr := hostenv.FirstString(authRaw, "cookie", "Cookie")
	origin := p.apiOrigin(spec, hostenv.FirstString(authRaw, "host", "loginHost"), regionHint)
	if !protectedLive && refreshTok != "" && (pl.ExpiresAt <= 0 || pl.ExpiresAt-time.Now().UnixMilli() <= traeRefreshWindowMs) {
		if newAT, newRT, newExp, refErr := p.tryRefreshToken(ctx, spec, origin, accessTok, refreshTok, authRaw, dkRaw); refErr == nil && newAT != "" {
			accessTok, creds.AccessToken, credsChanged = newAT, newAT, true
			if newRT != "" {
				refreshTok, creds.RefreshToken = newRT, newRT
			}
			if newExp > 0 {
				pl.ExpiresAt = newExp
			}
		}
	}

	if chkResp, err := p.postJSON(ctx, strings.TrimRight(origin, "/")+traeCheckLoginPath, accessTok, "", map[string]any{}); err == nil {
		errCode := hostenv.ExtractNestedString(chkResp, []string{"ResponseMetadata", "Error", "Code"}, []string{"code"})
		if traeInvalidLoginCodes[errCode] {
			recovered := false
			if !protectedLive && refreshTok != "" && !credsChanged {
				if newAT, newRT, newExp, refErr := p.tryRefreshToken(ctx, spec, origin, accessTok, refreshTok, authRaw, dkRaw); refErr == nil && newAT != "" {
					accessTok, creds.AccessToken, credsChanged = newAT, newAT, true
					if newRT != "" {
						creds.RefreshToken = newRT
					}
					if newExp > 0 {
						pl.ExpiresAt = newExp
					}
					if reChk, reErr := p.postJSON(ctx, strings.TrimRight(origin, "/")+traeCheckLoginPath, accessTok, "", map[string]any{}); reErr == nil {
						reCode := hostenv.ExtractNestedString(reChk, []string{"ResponseMetadata", "Error", "Code"}, []string{"code"})
						if !traeInvalidLoginCodes[reCode] {
							recovered = true
						}
					}
				}
			}
			if !recovered {
				msg := fmt.Sprintf("Trae 登录态已失效 (code=%s)", errCode)
				mut := spi.AccountMutation{
					RequiresReauth: hostenv.BoolPtr(true), ReauthReason: hostenv.StrPtr(msg),
					QuotaError: hostenv.StrPtr(msg), Payload: hostenv.MustMarshalJSON(pl), TouchedRefreshed: true,
				}
				if credsChanged {
					sealed := p.sealCredentials(creds)
					mut.CredentialsSealed = &sealed
				}
				return mut, errors.New(msg)
			}
		}
	}

	var idPtr, dnPtr *string
	if profResp, err := p.postJSON(ctx, strings.TrimRight(origin, "/")+traeGetUserInfoPath, accessTok, "", map[string]any{}); err == nil {
		if uid := hostenv.ExtractNestedString(profResp, []string{"Result", "UserID"}, []string{"Result", "userId"}); uid != "" {
			pl.UserID = uid
		}
		if em := hostenv.ExtractNestedString(profResp, []string{"Result", "Email"}, []string{"Result", "NonPlainTextEmail"}); em != "" {
			idPtr = hostenv.StrPtr(strings.ToLower(em))
		}
		if nn := hostenv.ExtractNestedString(profResp, []string{"Result", "ScreenName"}, []string{"Result", "Nickname"}); nn != "" {
			pl.Nickname = nn
			dnPtr = hostenv.StrPtr(nn)
		}
		if rg := hostenv.ExtractNestedString(profResp, []string{"Result", "StoreRegion"}, []string{"Result", "AIRegion"}); rg != "" {
			pl.Region = rg
		}
		if raw, err := json.Marshal(profResp); err == nil {
			creds.ProfileRaw, credsChanged = string(raw), true
		}
	}

	payPaths, usagePaths, usageBody := []string{traePayStatusV1Path}, []string{traeEntUsageV1Path}, map[string]any{"require_usage": true}
	if spec.IsCN {
		payPaths = []string{traePayStatusV2Path, traePayStatusV1Path}
		usagePaths = []string{traeEntUsageV2Path, traeEntUsageV1Path}
		usageBody = map[string]any{"require_usage": true, "req_source": 2}
	}
	var entRaw, usageRaw map[string]any
	var errs []string
	for _, path := range payPaths {
		resp, err := p.postJSONWithCookie(ctx, strings.TrimRight(origin, "/")+path, accessTok, "Cloud-IDE-JWT", cookieHdr, map[string]any{})
		if err != nil {
			errs = append(errs, path+": "+err.Error())
			continue
		}
		entRaw = resp
		if raw, err := json.Marshal(resp); err == nil {
			creds.EntitlementRaw, credsChanged = string(raw), true
		}
		if pt := hostenv.ExtractNestedString(resp, []string{"data", "user_pay_identity_str"}, []string{"user_pay_identity_str"}, []string{"data", "detail", "user_pay_identity_str"}); pt != "" {
			pl.PlanType = pt
		}
		if rs := hostenv.ExtractNestedTimestampMs(resp, []string{"data", "detail", "subscription_renew_time"}, []string{"detail", "subscription_renew_time"}); rs > 0 {
			pl.PlanResetAt = rs
		}
		break
	}
	for _, path := range usagePaths {
		resp, err := p.postJSONWithCookie(ctx, strings.TrimRight(origin, "/")+path, accessTok, "Cloud-IDE-JWT", cookieHdr, usageBody)
		if err != nil {
			errs = append(errs, path+": "+err.Error())
			continue
		}
		usageRaw = resp
		break
	}
	if spec.IsCN && !isTraeCreditsBilling(usageRaw) {
		if listResp, err := p.postJSONWithCookie(ctx, strings.TrimRight(origin, "/")+traeCNEntitlementListPath, accessTok, "Cloud-IDE-JWT", cookieHdr, usageBody); err == nil {
			listResp["_source"] = "user_current_entitlement_list"
			usageRaw = listResp
		}
	}

	mut := spi.AccountMutation{Identity: idPtr, DisplayName: dnPtr, TouchedRefreshed: true}
	if usageRaw != nil {
		if raw, err := json.Marshal(usageRaw); err == nil {
			creds.UsageRaw, credsChanged = string(raw), true
		}
		q := parseTraeQuota(pl.Variant, usageRaw, entRaw, parseJSONStr(creds.ServerRaw), pl.PlanType, pl.PlanResetAt)
		if q.PlanLabel != "" && q.PlanLabel != "UNKNOWN" {
			pl.PlanType = q.PlanLabel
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
	mut.Payload = hostenv.MustMarshalJSON(pl)
	if credsChanged {
		sealed := p.sealCredentials(creds)
		mut.CredentialsSealed = &sealed
	}
	if usageRaw == nil && len(errs) > 0 {
		return mut, errors.New(strings.Join(errs, " | "))
	}
	return mut, nil
}

func (p *Plugin) isAccountLiveInClient(acc spi.StoredAccount, pl Payload) bool {
	spec := specForVariant(pl.Variant)
	if !p.svc.Host.Launcher().IsAnyMatchingRunning(spec.WindowsExes, spec.MacAppFilters) {
		return false
	}
	local, err := readTraeLocalAuth(p.storagePathForVariant(pl.Variant), pl.Variant)
	if err != nil {
		return false
	}
	return (pl.UserID != "" && local.UserID == pl.UserID) || (acc.Identity != "" && acc.Identity != "unknown" && strings.EqualFold(acc.Identity, local.Email))
}

func (p *Plugin) tryRefreshToken(ctx context.Context, spec variantSpec, origin, accessTok, refreshTok string, authRaw, dkRaw map[string]any) (string, string, int64, error) {
	if dkRaw != nil {
		if privPEM, pubPEM := hostenv.FirstString(dkRaw, "privateKeyPEM"), hostenv.FirstString(dkRaw, "publicKeyPEM"); privPEM != "" && pubPEM != "" {
			if proof, err := signDeviceProof(refreshTok, privPEM, spec.ClientID); err == nil {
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
				if resp, e := p.postJSON(ctx, strings.TrimRight(origin, "/")+traeAuthCodeExchangePath, accessTok, "", body); e == nil {
					at := hostenv.ExtractNestedString(resp, []string{"Result", "Token"}, []string{"Result", "AccessToken"}, []string{"Token"}, []string{"accessToken"})
					if at != "" {
						rt := hostenv.ExtractNestedString(resp, []string{"Result", "RefreshToken"}, []string{"refreshToken"})
						exp := hostenv.ExtractNestedTimestampMs(resp, []string{"Result", "TokenExpireAt"}, []string{"Result", "ExpiresAt"}, []string{"expiresAt"})
						return at, rt, exp, nil
					}
				}
			}
		}
	}
	resp, err := p.exchangeLegacyRefresh(ctx, spec, origin, refreshTok, accessTok)
	if err != nil {
		return "", "", 0, err
	}
	at := hostenv.ExtractNestedString(resp, []string{"Result", "Token"}, []string{"Result", "AccessToken"}, []string{"Token"}, []string{"accessToken"})
	rt := hostenv.ExtractNestedString(resp, []string{"Result", "RefreshToken"}, []string{"refreshToken"})
	exp := hostenv.ExtractNestedTimestampMs(resp, []string{"Result", "TokenExpireAt"}, []string{"Result", "ExpiresAt"}, []string{"expiresAt"})
	return at, rt, exp, nil
}

// --- 三模型（credits / fast_request / usd）配额解析 ---

func isTraeCreditsBilling(raw map[string]any) bool {
	for _, root := range collectTraeUsageRoots(raw) {
		if b, ok := root["is_credits_billing"].(bool); ok && b {
			return true
		}
	}
	return false
}

func collectTraeUsageRoots(raw map[string]any) []map[string]any {
	if raw == nil {
		return nil
	}
	out := []map[string]any{raw}
	for _, k := range []string{"data", "Result", "result", "payload", "user_current_entitlement_list", "ide_user_ent_usage"} {
		if m, ok := raw[k].(map[string]any); ok && m != nil {
			out = append(out, m)
		}
	}
	return out
}

func extractTraePacks(raw map[string]any) []map[string]any {
	for _, root := range collectTraeUsageRoots(raw) {
		if arr, ok := root["user_entitlement_pack_list"].([]any); ok {
			out := make([]map[string]any, 0, len(arr))
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					out = append(out, m)
				}
			}
			return out
		}
	}
	return nil
}

func traePackProductType(pack map[string]any) int {
	if base, ok := pack["entitlement_base_info"].(map[string]any); ok {
		if v, ok := hostenv.AnyFloat(base["product_type"]); ok {
			return int(v)
		}
	}
	if v, ok := hostenv.AnyFloat(pack["product_type"]); ok {
		return int(v)
	}
	return -1
}

func traePackQuotaObj(pack map[string]any) map[string]any {
	base, _ := pack["entitlement_base_info"].(map[string]any)
	if base == nil {
		return nil
	}
	if q, ok := base["quota"].(map[string]any); ok {
		return q
	}
	if pe, ok := base["product_extra"].(map[string]any); ok {
		for _, k := range []string{"subscription_extra", "package_extra"} {
			if se, ok := pe[k].(map[string]any); ok {
				if q, ok := se["quota"].(map[string]any); ok {
					return q
				}
			}
		}
	}
	return nil
}

func traeIdentityFromProductType(pt int) string {
	switch pt {
	case 100:
		return "CNExpress"
	case 6:
		return "Ultra"
	case 4, 5:
		return "Pro+"
	case 1, 9:
		return "Pro"
	case 8:
		return "Lite"
	case 0:
		return "Free"
	default:
		return ""
	}
}

func selectTraePrimaryPack(packs []map[string]any, isCN bool) map[string]any {
	order := []int{6, 4, 1, 9, 8, 0}
	if isCN {
		order = []int{100, 6, 5, 4, 1, 9, 8, 0}
	}
	for _, allowHidden := range []bool{false, true} {
		for _, want := range order {
			for _, pk := range packs {
				if hide, _ := pk["is_hide"].(bool); hide && !allowHidden {
					continue
				}
				if traePackProductType(pk) == want {
					return pk
				}
			}
		}
	}
	return nil
}

func parseTraeQuota(variant string, usageRaw, entRaw, serverRaw map[string]any, fallbackPlan string, fallbackReset int64) *Quota {
	isCN := IsCNVariant(variant)
	q := &Quota{PlanLabel: spi.NonEmptyOr(fallbackPlan, "UNKNOWN"), UsageModel: "usd", ResetAt: fallbackReset, UpdatedAt: time.Now().UnixMilli()}
	if isCN {
		q.UsageModel = "unknown"
	}
	if entRaw != nil {
		if pl := hostenv.ExtractNestedString(entRaw, []string{"data", "user_pay_identity_str"}, []string{"user_pay_identity_str"}, []string{"entitlementInfo", "identityStr"}); pl != "" {
			q.PlanLabel = pl
		}
	}
	if q.PlanLabel == "UNKNOWN" && serverRaw != nil {
		if pl := hostenv.ExtractNestedString(serverRaw, []string{"entitlementInfo", "identityStr"}, []string{"identityStr"}); pl != "" {
			q.PlanLabel = pl
		}
	}
	packs := extractTraePacks(usageRaw)
	if len(packs) == 0 {
		return q
	}

	if isTraeCreditsBilling(usageRaw) {
		var used, limit, rem float64
		known, unlimited := false, false
		for _, pack := range packs {
			if hide, _ := pack["is_hide"].(bool); hide {
				continue
			}
			pq, pu := traePackQuotaObj(pack), map[string]any(nil)
			pu, _ = pack["usage"].(map[string]any)
			capVal, hasCap := hostenv.AnyFloat(pq["credits_limit"])
			spent, _ := hostenv.AnyFloat(pu["credits_amount"])
			if hasCap && capVal == -1 {
				known, unlimited = true, true
			} else if hasCap && capVal > 0 {
				known = true
				limit += capVal
				rem += math.Max(capVal-spent, 0)
			}
			if hasCap && capVal != 0 {
				used += spent
			}
		}
		q.UsageModel, q.CreditsUsed, q.CreditsLimit, q.CreditsRemaining, q.CreditsUnlimited, q.HasUsage = "credits", used, limit, rem, unlimited, known
		if unlimited {
			q.RemainingPercent = 100
		} else if limit > 0 {
			pct := int(math.Round(hostenv.ClampFloat(used/limit*100, 0, 100)))
			q.UsedPercent, q.RemainingPercent, q.UsageExhausted = pct, 100-pct, rem <= 0
		}
		if sel := selectTraePrimaryPack(packs, isCN); sel != nil {
			if desc := hostenv.FirstString(sel, "display_desc"); desc != "" && isCN {
				q.PlanLabel, q.IdentityStr = desc, desc
			} else if id := traeIdentityFromProductType(traePackProductType(sel)); id != "" {
				q.PlanLabel, q.IdentityStr = id, id
			}
			if rs := hostenv.ParseTimestampMs(sel["next_billing_time"]); rs > 0 {
				q.NextBillingAt = rs
			}
			if base, ok := sel["entitlement_base_info"].(map[string]any); ok {
				if end := hostenv.ParseTimestampMs(base["end_time"]); end > 0 {
					q.ResetAt = end
				}
			}
		}
		return q
	}

	if isCN {
		var totalLimit, totalUsed float64
		hasFast, unlimited := false, false
		for _, pack := range packs {
			if hide, _ := pack["is_hide"].(bool); hide {
				continue
			}
			pq := traePackQuotaObj(pack)
			pu, _ := pack["usage"].(map[string]any)
			if lim, ok := hostenv.AnyFloat(pq["premium_model_fast_request_limit"]); ok {
				hasFast = true
				if lim == -1 {
					unlimited = true
				} else if lim > 0 {
					totalLimit += lim
				}
			}
			if u, ok := hostenv.AnyFloat(pu["premium_model_fast_amount"]); ok {
				hasFast = true
				totalUsed += u
			}
		}
		if hasFast {
			q.UsageModel, q.FastRequestUsed, q.HasUsage = "fast_request", totalUsed, true
			if unlimited {
				q.FastRequestLimit, q.FastRequestAvailable, q.RemainingPercent = -1, -1, 100
			} else {
				q.FastRequestLimit, q.FastRequestAvailable = totalLimit, math.Max(totalLimit-totalUsed, 0)
				if totalLimit > 0 {
					pct := int(math.Round(hostenv.ClampFloat(totalUsed/totalLimit*100, 0, 100)))
					q.UsedPercent, q.RemainingPercent, q.UsageExhausted = pct, 100-pct, q.FastRequestAvailable <= 0
				}
			}
		}
	}

	if sel := selectTraePrimaryPack(packs, isCN); sel != nil {
		if isCN {
			if desc := hostenv.FirstString(sel, "display_desc"); desc != "" {
				q.PlanLabel, q.IdentityStr = desc, desc
			}
		}
		if q.IdentityStr == "" {
			if id := traeIdentityFromProductType(traePackProductType(sel)); id != "" {
				q.PlanLabel, q.IdentityStr = id, id
			}
		}
		pq := traePackQuotaObj(sel)
		pu, _ := sel["usage"].(map[string]any)
		q.BasicQuota, _ = hostenv.AnyFloat(pq["basic_usage_limit"])
		q.BasicUsage, _ = hostenv.AnyFloat(pu["basic_usage_amount"])
		q.BonusQuota, _ = hostenv.AnyFloat(pq["bonus_usage_limit"])
		q.BonusUsage, _ = hostenv.AnyFloat(pu["bonus_usage_amount"])
		if rs := hostenv.ParseTimestampMs(sel["next_billing_time"]); rs > 0 {
			q.NextBillingAt = rs
		}
		if base, ok := sel["entitlement_base_info"].(map[string]any); ok {
			if end := hostenv.ParseTimestampMs(base["end_time"]); end > 0 {
				q.ResetAt = end
			}
		}
		if q.UsageModel != "fast_request" && q.BasicQuota > 0 {
			q.UsageModel, q.SpentUSD, q.TotalUSD, q.HasUsage = "usd", q.BasicUsage, q.BasicQuota, true
			pct := int(math.Round(hostenv.ClampFloat(q.BasicUsage/q.BasicQuota*100, 0, 100)))
			q.UsedPercent, q.RemainingPercent = pct, 100-pct
			q.UsageExhausted = q.BasicUsage >= q.BasicQuota && (q.BonusQuota <= 0 || q.BonusUsage >= q.BonusQuota)
		}
	}
	for _, pack := range packs {
		if traePackProductType(pack) == 7 {
			q.PayAsYouGoOpen = true
			if pu, ok := pack["usage"].(map[string]any); ok {
				if usd, ok := hostenv.AnyFloat(pu["basic_usage_amount"]); ok {
					q.PayAsYouGoUSD = usd
				}
			}
		}
	}
	return q
}
