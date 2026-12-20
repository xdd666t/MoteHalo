package proto

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

func IsJWTExpired(jwt string) bool {
	exp := hostenv.JWTExpUnix(jwt)
	return exp > 0 && exp <= time.Now().Unix()+TokenSkewSeconds
}

func ExtractIdentity(idToken, accessToken string) Identity {
	var out Identity
	fallbackSub := ""
	apply := func(claims map[string]any) {
		if claims == nil {
			return
		}
		if out.Email == "" {
			if e := hostenv.FirstString(claims, "email"); e != "" {
				out.Email = e
			} else if prof, ok := claims["https://api.openai.com/profile"].(map[string]any); ok {
				out.Email = hostenv.FirstString(prof, "email")
			}
		}
		if auth, ok := claims["https://api.openai.com/auth"].(map[string]any); ok {
			out.AccountID = spi.NonEmptyOr(out.AccountID, hostenv.FirstString(auth, "chatgpt_account_id", "account_id"))
			out.UserID = spi.NonEmptyOr(out.UserID, hostenv.FirstString(auth, "chatgpt_user_id", "user_id"))
			out.PlanType = spi.NonEmptyOr(out.PlanType, hostenv.FirstString(auth, "chatgpt_plan_type"))
			out.OrganizationID = spi.NonEmptyOr(out.OrganizationID, extractOrgID(auth))
			out.SubscriptionActiveUntil = spi.NonEmptyOr(out.SubscriptionActiveUntil, hostenv.FirstString(auth, "chatgpt_subscription_active_until", "subscription_active_until"))
		}
		fallbackSub = spi.NonEmptyOr(fallbackSub, hostenv.FirstString(claims, "sub"))
	}
	apply(hostenv.DecodeJWTPayload(accessToken))
	apply(hostenv.DecodeJWTPayload(idToken))
	out.UserID = spi.NonEmptyOr(out.UserID, fallbackSub)
	return out
}

// ShouldAdoptSubscriptionUntil 判断候选订阅到期时间是否应覆盖既有值（空值直接采纳，否则仅采纳更晚日期，避免旧 JWT 回退账单最新有效期）。
func ShouldAdoptSubscriptionUntil(cur, next string) bool {
	nextTrim := strings.TrimSpace(next)
	if nextTrim == "" {
		return false
	}
	if strings.TrimSpace(cur) == "" {
		return true
	}
	nextMs := ParseSubscriptionUntilMs(nextTrim)
	if nextMs <= 0 {
		return false
	}
	curMs := ParseSubscriptionUntilMs(cur)
	return curMs <= 0 || nextMs > curMs
}

// SyncTokenSubscriptionMeta 将最新 JWT 中的套餐与订阅到期声明同步到 Payload；
// 确认降级为 Free 且无新订阅到期时间时清除陈旧到期时间，且绝不用更旧的 JWT 覆盖已有更晚的有效期。
func SyncTokenSubscriptionMeta(pl *Payload, ident Identity) {
	if pl == nil {
		return
	}
	if ident.PlanType != "" {
		pl.PlanType = ident.PlanType
	}
	if ident.SubscriptionActiveUntil == "" {
		if strings.EqualFold(strings.TrimSpace(pl.PlanType), "free") {
			pl.SubscriptionActiveUntil = ""
		}
		return
	}
	if ShouldAdoptSubscriptionUntil(pl.SubscriptionActiveUntil, ident.SubscriptionActiveUntil) {
		pl.SubscriptionActiveUntil = ident.SubscriptionActiveUntil
	}
}

// SyncAdoptedTokenIdentity 将新采纳的凭据 JWT 身份与订阅到期声明同步到 Payload。
func SyncAdoptedTokenIdentity(pl *Payload, creds Credentials, accountIDHint string) {
	if pl == nil {
		return
	}
	ident := ExtractIdentity(creds.IDToken, creds.AccessToken)
	pl.AccountID = spi.NonEmptyOr(pl.AccountID, spi.NonEmptyOr(strings.TrimSpace(accountIDHint), ident.AccountID))
	if IsCanonicalChatGPTUserID(ident.UserID) || pl.UserID == "" {
		pl.UserID = spi.NonEmptyOr(ident.UserID, pl.UserID)
	}
	pl.OrganizationID = spi.NonEmptyOr(pl.OrganizationID, ident.OrganizationID)
	SyncTokenSubscriptionMeta(pl, ident)
}

// IsCanonicalChatGPTUserID 判断是否为 ChatGPT 体系 user_id（非 auth0|... 等 OIDC sub）。
func IsCanonicalChatGPTUserID(uid string) bool {
	u := strings.TrimSpace(uid)
	return u != "" && !strings.Contains(u, "|")
}

// UserIDsConflict 判断两个 Codex user_id 是否明确指向不同用户。
// 若一侧为历史 OIDC sub（含 "|"），另一侧为 ChatGPT user_id，因命名空间不同不判冲突，交由邮箱/工作区校验。
func UserIDsConflict(a, b string) bool {
	aa, bb := strings.TrimSpace(a), strings.TrimSpace(b)
	if aa == "" || bb == "" {
		return false
	}
	if strings.Contains(aa, "|") != strings.Contains(bb, "|") {
		return false
	}
	return !strings.EqualFold(aa, bb)
}

// IdentityConflictReason 检查给定 JWT 身份是否与目标账号的 AccountID / OrganizationID / UserID / 邮箱冲突。
func IdentityConflictReason(acc spi.StoredAccount, pl Payload, ident Identity, localAccID string) string {
	if pl.AccountID != "" && localAccID != "" && !strings.EqualFold(pl.AccountID, localAccID) {
		return i18n.T("codex.identityAccountMismatch")
	}
	if pl.OrganizationID != "" && ident.OrganizationID != "" && !strings.EqualFold(pl.OrganizationID, ident.OrganizationID) {
		return i18n.T("codex.identityOrgMismatch")
	}
	if UserIDsConflict(pl.UserID, ident.UserID) {
		return i18n.T("codex.identityUserMismatch")
	}
	accEmail := strings.TrimSpace(acc.Identity)
	if strings.Contains(accEmail, "@") && ident.Email != "" && !strings.EqualFold(accEmail, ident.Email) {
		return i18n.T("codex.identityEmailMismatch")
	}
	return ""
}

// CheckCredentialIdentityMismatch 校验账号库内存储的 OAuth JWT 凭据是否与目标账号身份冲突。
func CheckCredentialIdentityMismatch(acc spi.StoredAccount, pl Payload, creds Credentials) string {
	if pl.AuthMode == "apikey" {
		return ""
	}
	ident := ExtractIdentity(creds.IDToken, creds.AccessToken)
	return IdentityConflictReason(acc, pl, ident, ident.AccountID)
}

func extractOrgID(auth map[string]any) string {
	if direct := hostenv.FirstString(auth, "organization_id", "chatgpt_organization_id", "chatgpt_org_id", "org_id", "poid", "POID"); direct != "" {
		return direct
	}
	orgs, _ := auth["organizations"].([]any)
	for _, raw := range orgs {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if isDef, _ := m["is_default"].(bool); isDef {
			if id := hostenv.FirstString(m, "id"); id != "" {
				return id
			}
		}
	}
	for _, raw := range orgs {
		if m, ok := raw.(map[string]any); ok {
			if id := hostenv.FirstString(m, "id"); id != "" {
				return id
			}
		}
	}
	return ""
}

func ClassifyAuthError(errCode, errMsg string) (AuthErrorClass, bool, bool, string) {
	lower := strings.ToLower(strings.TrimSpace(errCode + " " + errMsg))
	if strings.Contains(lower, "unsupported_country_region") {
		return AuthErrTransient, false, false, i18n.T("codex.authRegionUnsupported")
	}
	if strings.Contains(lower, "refresh_token_reused") || strings.Contains(lower, "refresh token has been reused") {
		return AuthErrReused, false, false, i18n.T("codex.authTokenReused")
	}
	for _, kw := range []string{
		"refresh_token_invalidated",
		"token_revoked",
		"token_invalidated",
		"account_suspended",
		"account_deactivated",
		"authentication token has been invalidated",
	} {
		if strings.Contains(lower, kw) {
			return AuthErrRevoked, true, true, i18n.T("codex.authRevokedWithCode", kw)
		}
	}
	for _, kw := range []string{
		"refresh_token_expired",
		"invalid_grant",
		"invalid_refresh_token",
		"invalid_client",
		"invalid refresh token",
	} {
		if strings.Contains(lower, kw) {
			return AuthErrRefreshInvalid, true, false, i18n.T("codex.authRefreshInvalidWithCode", kw)
		}
	}
	if code := matchExpiredAuthSignal(lower); code != "" {
		return AuthErrExpired, true, false, i18n.T("codex.authExpiredWithCode", code)
	}
	if strings.Contains(lower, "invalid_token") {
		return AuthErrRefreshInvalid, true, false, i18n.T("codex.authInvalidToken")
	}
	return AuthErrTransient, false, false, errMsg
}

func matchExpiredAuthSignal(lower string) string {
	switch {
	case strings.Contains(lower, "token_expired"):
		return "token_expired"
	case strings.Contains(lower, "session_expired"):
		return "session_expired"
	case strings.Contains(lower, "provided authentication token is expired"),
		strings.Contains(lower, "authentication token is expired"),
		strings.Contains(lower, "please try signing in again"),
		strings.Contains(lower, "log out and sign in again"):
		return "token_expired"
	default:
		return ""
	}
}

// EffectiveAuthIssue 综合账号持久化标记与存量配额错误，判断是否存在明确的授权撤销/过期/需重登状态。
func EffectiveAuthIssue(acc spi.StoredAccount, pl Payload) (reauth bool, revoked bool, reason string) {
	if strings.EqualFold(pl.AuthMode, "apikey") {
		return false, false, ""
	}
	if pl.TokenRevoked {
		return true, true, spi.NonEmptyOr(acc.ReauthReason, i18n.T("codex.authRevoked"))
	}
	if acc.RequiresReauth {
		return true, false, spi.NonEmptyOr(acc.ReauthReason, i18n.T("codex.authExpiredRelogin"))
	}
	if strings.TrimSpace(acc.QuotaError) != "" {
		_, qReauth, qRevoked, friendly := ClassifyAuthError("", acc.QuotaError)
		if qReauth || qRevoked {
			return true, qRevoked, friendly
		}
	}
	return false, false, ""
}

func IsDeviceLimitMessage(body []byte) bool {
	low := strings.ToLower(string(body))
	return strings.Contains(low, "device limit") || strings.Contains(low, "maximum number of devices") || strings.Contains(low, "too many devices")
}

func BuildAuthPayload(pl Payload, creds Credentials) (map[string]any, error) {
	if pl.AuthMode == "apikey" {
		if creds.APIKey == "" {
			return nil, errors.New(i18n.T("codex.apiKeyMissingSecret"))
		}
		return map[string]any{"auth_mode": "apikey", "OPENAI_API_KEY": creds.APIKey}, nil
	}
	if creds.AccessToken == "" {
		return nil, errors.New(i18n.T("codex.oauthMissingAccessToken"))
	}
	if creds.IDToken == "" && creds.RefreshToken == "" {
		return map[string]any{"OPENAI_API_KEY": nil, "personal_access_token": creds.AccessToken}, nil
	}
	tokObj := map[string]any{"id_token": creds.IDToken, "access_token": creds.AccessToken, "refresh_token": creds.RefreshToken}
	if pl.AccountID != "" {
		tokObj["account_id"] = pl.AccountID
	}
	out := map[string]any{"auth_mode": "chatgpt", "OPENAI_API_KEY": nil, "tokens": tokObj}
	if pl.TokenUpdatedAt > 0 {
		out["last_refresh"] = time.Unix(pl.TokenUpdatedAt, 0).UTC().Format(time.RFC3339)
	}
	return out, nil
}

func MergeAuthJSONFromRaw(raw []byte, next map[string]any) map[string]any {
	merged := make(map[string]any)
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &merged)
	}
	for k := range merged {
		switch strings.ToLower(k) {
		case "auth_mode", "openai_api_key", "tokens", "personal_access_token", "agent_identity", "last_refresh", "access_token", "refresh_token", "id_token", "base_url", "api_base_url":
			delete(merged, k)
		}
	}
	for k, v := range next {
		merged[k] = v
	}
	return merged
}

func MergeAuthJSON(authPath string, next map[string]any) map[string]any {
	raw, _ := os.ReadFile(authPath)
	return MergeAuthJSONFromRaw(raw, next)
}

func NormalizeWakeupModel(raw string) string {
	m := strings.TrimSpace(raw)
	if m == "" {
		return DefaultWakeupModel
	}
	return m
}

func NormalizeWakeupReasoningEffort(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "low", "medium", "high", "xhigh", "max", "ultra":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return DefaultWakeupReasoningEffort
	}
}

func TruncateRunes(s string, maxRunes int) string {
	clean := strings.TrimSpace(s)
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	return string(runes[:maxRunes]) + "..."
}

func SummarizeCLIError(stderr, stdout []byte, runErr error, exitCode int) string {
	for _, raw := range [][]byte{stderr, stdout} {
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		for i := len(lines) - 1; i >= 0; i-- {
			line := strings.TrimSpace(lines[i])
			if line != "" {
				return TruncateRunes(line, 240)
			}
		}
	}
	if runErr != nil {
		return TruncateRunes(runErr.Error(), 240)
	}
	return i18n.T("codex.exitCode", exitCode)
}

func SafeAccountDirKey(accountID string) string {
	safeID := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, strings.TrimSpace(accountID))
	if safeID == "" {
		return "acc"
	}
	return safeID
}

func RemoteAnchorPct(cur int, remote *int, live *spi.LiveQuotaWindowMeta) int {
	if remote != nil {
		return hostenv.ClampQuotaInt(*remote)
	}
	if live != nil && live.Projected && !live.AnchorFromReset {
		return hostenv.ClampQuotaInt(live.AnchorPercentage)
	}
	return hostenv.ClampQuotaInt(cur)
}

func unmarshalJSONBytes(raw []byte, dst any) error {
	return json.Unmarshal(raw, dst)
}
