package codec

import (
	"net/url"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

const timeFormatISO = "2006-01-02T15:04:05.000Z"

var officialServerDataKeys = []string{
	"entitlementInfo", "serverTimeInfo", "commercialActivityInfo", "soloCnInfo", "saasEntitlementInfo",
}

// DetectStorageProviderID 按官方顺序从 storage.json 推断 provider ID（auth → server → entitlement → 默认值）。
func DetectStorageProviderID(root map[string]any) string {
	for k := range root {
		if IsUserAuthKey(k) {
			if prov := strings.TrimSpace(strings.TrimPrefix(k, AuthStoragePrefix)); prov != "" {
				return prov
			}
		}
	}
	for _, prefix := range []string{ServerStoragePrefix, EntitlementStoragePrefix} {
		for k := range root {
			if !strings.HasPrefix(k, prefix) {
				continue
			}
			prov := strings.TrimSpace(strings.TrimPrefix(k, prefix))
			if prov != "" && !strings.HasPrefix(prov, "icube-dc:") {
				return prov
			}
		}
	}
	return DefaultProviderID
}

// InjectAuthInput 封装注入 Trae storage.json 所需的完整凭据、资料与既有状态上下文。
type InjectAuthInput struct {
	RawJSON, ProfileJSON, ServerJSON    string
	ExistingAuth                        map[string]any
	Identity, UserID, Nickname, Region  string
	TokenType, UserTagRaw               string
	ExpiresAt                           int64
	Spec                                VariantSpec
	AccessToken, RefreshToken           string
	ProductClientID                     string
}

// BuildInjectedAuth 对齐官方 Trae 客户端与 Cockpit 契约构建完整 iCubeAuthInfo 对象。
func BuildInjectedAuth(in InjectAuthInput) map[string]any {
	authRaw := ParseJSONStr(in.RawJSON)
	profileRoot := unwrapProfileRoot(ParseJSONStr(in.ProfileJSON))
	serverRaw := ParseJSONStr(in.ServerJSON)
	roots := []map[string]any{authRaw, profileRoot, serverRaw}
	aiRoots := []map[string]any{profileRoot, serverRaw, authRaw}

	obj := cloneMap(authRaw)
	mergeMissingKeys(obj, in.ExistingAuth)
	hadTokenType := hasAnyKey(obj, "tokenType", "token_type")
	hadRegion := hasAnyKey(obj, "region")
	hadAIRegion := hasAnyKey(obj, "aiRegion")

	userID := resolveInjectUserID(in.UserID, roots)
	userTag := ResolveUserTagForInject(in.Spec, userID, in.UserTagRaw, authRaw, serverRaw)
	storeRegion := resolveInjectStoreRegion(in.Spec, in.Region, roots)
	aiRegion := resolveInjectAIRegion(in.Spec, in.Region, aiRoots)
	loginRegion := normalizeLoginRegionCode(pickMultiString(roots,
		[]string{"loginRegion"}, []string{"callbackQuery", "userRegion"},
		[]string{"userRegion", "region"}, []string{"userRegion", "_aiRegion"},
		[]string{"storeRegion"}, []string{"AIRegion"},
	))

	apiHost := resolveAuthStorageOrigin(in.Spec, roots, storeRegion, aiRegion, loginRegion)
	clientID := resolveInjectClientID(roots, in.ProductClientID, in.Spec)
	now := time.Now().UTC()
	expiredAt := resolveISOField(in.ExpiresAt, roots,
		[]string{"expiredAt"}, []string{"expiresAt"}, []string{"TokenExpireAt"},
		[]string{"exchangeResponse", "Result", "TokenExpireAt"},
	)
	if expiredAt == "" {
		expiredAt = now.Add(24 * time.Hour).Format(timeFormatISO)
	}
	refreshExpiredAt := resolveISOField(0, roots,
		[]string{"refreshExpiredAt"}, []string{"RefreshExpireAt"},
		[]string{"Result", "RefreshExpireAt"}, []string{"exchangeResponse", "Result", "RefreshExpireAt"},
		[]string{"callbackQuery", "refreshExpireAt"},
	)
	if refreshExpiredAt == "" {
		refreshExpiredAt = expiredAt
	}
	tokenReleaseAt := resolveISOField(0, roots,
		[]string{"tokenReleaseAt"}, []string{"exchangeResponse", "Result", "TokenReleaseAt"},
		[]string{"Result", "TokenReleaseAt"},
	)
	if tokenReleaseAt == "" {
		tokenReleaseAt = now.Format(timeFormatISO)
	}

	accountObj := buildInjectedAccountObj(in, roots, userID, userTag, storeRegion)
	userRegionObj := buildInjectedUserRegionObj(authRaw, in.ExistingAuth, aiRegion)

	obj["token"] = in.AccessToken
	obj["accessToken"] = in.AccessToken
	if rt := resolveInjectRefreshToken(in.RefreshToken, roots); rt != "" {
		obj["refreshToken"] = rt
	}
	if userID != "" {
		obj["userId"] = userID
	}
	if hadTokenType {
		if tt := spi.NonEmptyOr(strings.TrimSpace(in.TokenType), pickMultiString(roots, []string{"tokenType"}, []string{"token_type"})); tt != "" {
			obj["tokenType"] = tt
		}
	}
	obj["expiredAt"] = expiredAt
	obj["refreshExpiredAt"] = refreshExpiredAt
	obj["tokenReleaseAt"] = tokenReleaseAt
	obj["host"] = apiHost
	obj["loginHost"] = apiHost
	obj["platformId"] = in.Spec.Variant
	obj["platformName"] = in.Spec.DisplayName
	obj["authClientId"] = clientID
	obj["authDomain"] = strings.TrimPrefix(strings.TrimPrefix(in.Spec.DefaultHost, "https://"), "http://")
	if hadRegion {
		obj["region"] = aiRegion
	}
	if hadAIRegion {
		obj["aiRegion"] = aiRegion
	}
	obj["userRegion"] = userRegionObj
	obj["account"] = accountObj
	return obj
}

func buildInjectedAccountObj(in InjectAuthInput, roots []map[string]any, userID, userTag, storeRegion string) map[string]any {
	authRaw := roots[0]
	accObj := cloneMap(nestedMap(authRaw, "account"))
	mergeMissingKeys(accObj, nestedMap(in.ExistingAuth, "account"))

	email := normalizeValidEmail(pickMultiString(roots,
		[]string{"NonPlainTextEmail"}, []string{"account", "nonPlainTextEmail"},
		[]string{"account", "email"}, []string{"email"}, []string{"user", "email"},
	))
	if email == "" {
		email = strings.TrimSpace(in.Identity)
	}
	username := spi.NonEmptyOr(strings.TrimSpace(in.Nickname), pickMultiString(roots,
		[]string{"ScreenName"}, []string{"nickname"}, []string{"name"},
		[]string{"displayName"}, []string{"account", "username"},
	))
	if username == "" {
		username = email
	}
	scope := pickMultiString(roots, []string{"account", "scope"}, []string{"scope"})
	if scope == "" || strings.EqualFold(scope, "trae") {
		scope = "marscode"
	}
	loginScope := spi.NonEmptyOr(
		pickMultiString(roots, []string{"account", "loginScope"}, []string{"loginScope"}, []string{"callbackQuery", "scope"}),
		"trae",
	)
	if userID != "" {
		accObj["uid"] = userID
	}
	accObj["username"] = username
	accObj["iss"] = ""
	accObj["iat"] = 0
	accObj["organization"] = ""
	accObj["work_country"] = ""
	accObj["email"] = email
	accObj["avatar_url"] = pickMultiString(roots, []string{"AvatarUrl"}, []string{"avatar_url"}, []string{"account", "avatar_url"})
	accObj["description"] = pickMultiString(roots, []string{"Description"}, []string{"description"}, []string{"account", "description"})
	accObj["scope"] = scope
	accObj["loginScope"] = loginScope
	accObj["storeCountryCode"] = pickMultiString(roots, []string{"StoreCountry"}, []string{"storeCountry"}, []string{"account", "storeCountryCode"})
	accObj["storeCountrySrc"] = pickMultiString(roots, []string{"StoreCountrySrc"}, []string{"storeCountrySrc"}, []string{"account", "storeCountrySrc"})
	accObj["storeRegion"] = storeRegion
	accObj["userTag"] = userTag
	return accObj
}

func buildInjectedUserRegionObj(authRaw, existingAuth map[string]any, aiRegion string) map[string]any {
	ur := cloneMap(nestedMap(authRaw, "userRegion"))
	mergeMissingKeys(ur, nestedMap(existingAuth, "userRegion"))
	ur["region"] = aiRegion
	ur["_aiRegion"] = aiRegion
	return ur
}

// ShouldWriteServerDataForInject 仅当 serverRaw 包含官方业务字段时才回写 iCubeServerData://。
func ShouldWriteServerDataForInject(obj map[string]any) bool {
	if len(obj) == 0 {
		return false
	}
	for _, k := range officialServerDataKeys {
		if _, ok := obj[k]; ok {
			return true
		}
	}
	return false
}

// ResolveUserTagForInject 解析注入所需的 userTag（CN 缺省 "cn"，国际缺省 "row"）。
func ResolveUserTagForInject(spec VariantSpec, userID, userTagRaw string, authRaw, serverRaw map[string]any) string {
	if trimmed := strings.TrimSpace(userTagRaw); trimmed != "" {
		if m := DecodeUserTagMap(trimmed); len(m) > 0 {
			if userID != "" && m[userID] != "" {
				return strings.ToLower(m[userID])
			}
			if len(m) == 1 {
				for _, v := range m {
					return strings.ToLower(v)
				}
			}
		} else if !strings.Contains(trimmed, "{") && len(trimmed) < 32 {
			return strings.ToLower(trimmed)
		}
	}
	if tag := pickMultiString([]map[string]any{authRaw, serverRaw},
		[]string{"account", "userTag"}, []string{"userTag"},
		[]string{"callbackQuery", "userTag"}, []string{"rawQuery", "userTag"}, []string{"data", "userTag"},
	); tag != "" {
		return strings.ToLower(tag)
	}
	if spec.IsCN {
		return "cn"
	}
	return "row"
}

func unwrapProfileRoot(prof map[string]any) map[string]any {
	if prof == nil {
		return nil
	}
	for _, k := range []string{"Result", "result", "data"} {
		if sub, ok := prof[k].(map[string]any); ok {
			return sub
		}
	}
	return prof
}

func cloneMap(src map[string]any) map[string]any {
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func mergeMissingKeys(dst, src map[string]any) {
	for k, v := range src {
		if _, exists := dst[k]; !exists {
			dst[k] = v
		}
	}
}

func nestedMap(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	sub, _ := m[key].(map[string]any)
	return sub
}

func hasAnyKey(m map[string]any, keys ...string) bool {
	for _, k := range keys {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

func pickMultiString(roots []map[string]any, paths ...[]string) string {
	for _, root := range roots {
		if root == nil {
			continue
		}
		if v := hostenv.ExtractNestedString(root, paths...); v != "" {
			return v
		}
	}
	return ""
}

func resolveTimestampMsField(explicitMs int64, roots []map[string]any, paths ...[]string) int64 {
	if explicitMs > 0 {
		return hostenv.ParseTimestampMs(explicitMs)
	}
	for _, root := range roots {
		if root == nil {
			continue
		}
		if ts := hostenv.ExtractNestedTimestampMs(root, paths...); ts > 0 {
			return ts
		}
	}
	return 0
}

func resolveISOField(explicitMs int64, roots []map[string]any, paths ...[]string) string {
	ts := resolveTimestampMsField(explicitMs, roots, paths...)
	if ts <= 0 {
		return ""
	}
	return time.UnixMilli(ts).UTC().Format(timeFormatISO)
}

func resolveInjectUserID(explicit string, roots []map[string]any) string {
	if s := strings.TrimSpace(explicit); s != "" {
		return s
	}
	return pickMultiString(roots, []string{"userId"}, []string{"user_id"}, []string{"uid"}, []string{"UserID"}, []string{"id"}, []string{"account", "uid"})
}

func resolveInjectRefreshToken(explicit string, roots []map[string]any) string {
	if s := strings.TrimSpace(explicit); s != "" {
		return s
	}
	return pickMultiString(roots, []string{"refreshToken"}, []string{"refresh_token"}, []string{"RefreshToken"}, []string{"exchangeResponse", "Result", "RefreshToken"})
}

func normalizeValidEmail(v string) string {
	s := strings.TrimSpace(v)
	if s == "" || !strings.Contains(s, "@") {
		return ""
	}
	return strings.ToLower(s)
}

func toStoreRegion(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "cn", "china", "china-north", "cn-north":
		return "CN"
	case "sg", "singapore", "singapore-central", "ap-southeast-1":
		return "SG"
	case "us", "us-east", "us-east-1", "us-west", "us-west-2":
		return "US"
	case "usttp":
		return "USTTP"
	case "unknown", "":
		return ""
	default:
		return strings.TrimSpace(raw)
	}
}

func normalizeLoginRegionCode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "china-north", "cn-north", "china":
		return "cn"
	case "singapore-central", "singapore", "ap-southeast-1":
		return "sg"
	case "us-east", "us-east-1", "us-west", "us-west-2":
		return "us"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func resolveInjectStoreRegion(spec VariantSpec, fallback string, roots []map[string]any) string {
	raw := pickMultiString(roots,
		[]string{"account", "storeRegion"}, []string{"storeRegion"}, []string{"loginRegion"},
		[]string{"callbackQuery", "userRegion"}, []string{"userRegion"}, []string{"AIRegion"},
	)
	if r := toStoreRegion(spi.NonEmptyOr(raw, fallback)); r != "" {
		return r
	}
	if spec.IsCN {
		return "CN"
	}
	return "UNKNOWN"
}

func resolveInjectAIRegion(spec VariantSpec, fallback string, aiRoots []map[string]any) string {
	raw := pickMultiString(aiRoots,
		[]string{"AIRegion"}, []string{"userRegion", "_aiRegion"}, []string{"userRegion", "region"},
		[]string{"callbackQuery", "userRegion"}, []string{"loginRegion"},
	)
	if r := toStoreRegion(spi.NonEmptyOr(raw, fallback)); r != "" {
		return r
	}
	if spec.IsCN {
		return "CN"
	}
	return "UNKNOWN"
}

func resolveAuthStorageOrigin(spec VariantSpec, roots []map[string]any, storeRegion, aiRegion, loginRegion string) string {
	cand := pickMultiString(roots,
		[]string{"callbackQuery", "host"}, []string{"data", "host"},
		[]string{"apiHost"}, []string{"host"}, []string{"loginHost"},
		[]string{"Result", "Host"}, []string{"Result", "AIPayHost"}, []string{"Result", "AIHost"},
	)
	if orig := normalizeOriginURL(cand); orig != "" && !isWebLandingOrigin(orig) {
		return orig
	}
	if spec.IsCN {
		return APIOriginCN
	}
	reg := toStoreRegion(spi.NonEmptyOr(storeRegion, spi.NonEmptyOr(aiRegion, loginRegion)))
	switch reg {
	case "SG", "US":
		return "https://growsg-normal.trae.ai"
	case "USTTP":
		return "https://grow-normal.traeapi.us"
	default:
		return APIOriginNormal
	}
}

func isWebLandingOrigin(orig string) bool {
	low := strings.ToLower(strings.TrimRight(orig, "/"))
	return low == "https://www.trae.cn" || low == "https://www.trae.ai"
}

func normalizeOriginURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		s = "https://" + strings.TrimLeft(s, "/")
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func resolveInjectClientID(roots []map[string]any, productClientID string, spec VariantSpec) string {
	fallback := spec.ClientID
	first := ""
	for _, p := range [][]string{
		{"authClientId"}, {"clientId"}, {"ClientID"},
		{"platform", "authClientId"}, {"platform", "clientId"},
		{"exchangeResponse", "ClientID"}, {"exchangeResponse", "Result", "ClientID"},
		{"Result", "ClientID"}, {"data", "ClientID"},
	} {
		cand := pickMultiString(roots, p)
		if cand == "" {
			continue
		}
		if first == "" {
			first = cand
		}
		if cand != fallback {
			return cand
		}
	}
	if prod := strings.TrimSpace(productClientID); prod != "" {
		if prod != fallback {
			return prod
		}
		if first == "" {
			first = prod
		}
	}
	return spi.NonEmptyOr(first, fallback)
}
