package codec

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

func ExtractJSONAccessToken(v any) string {
	switch obj := v.(type) {
	case string:
		return strings.TrimSpace(obj)
	case []any:
		for _, it := range obj {
			if tok := ExtractJSONAccessToken(it); tok != "" {
				return tok
			}
		}
	case map[string]any:
		if tok := hostenv.FirstString(obj, "token", "access_token", "accessToken"); tok != "" {
			return tok
		}
		if auth, ok := obj["auth"].(map[string]any); ok {
			if tok := hostenv.FirstString(auth, "accessToken", "access_token"); tok != "" {
				return tok
			}
		}
		for _, k := range []string{"session", "data"} {
			if sub, ok := obj[k]; ok {
				if tok := ExtractJSONAccessToken(sub); tok != "" {
					return tok
				}
			}
		}
	}
	return ""
}

func ExtractTokenParts(raw string) (uid, token string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ""
	}
	if prefix, suffix, ok := strings.Cut(trimmed, "+"); ok && strings.TrimSpace(suffix) != "" {
		return strings.TrimSpace(prefix), strings.TrimSpace(suffix)
	}
	if claims := hostenv.DecodeJWTPayload(trimmed); claims != nil {
		if sub, _ := claims["sub"].(string); strings.TrimSpace(sub) != "" {
			return strings.TrimSpace(sub), trimmed
		}
	}
	return "", trimmed
}

func setDef(m map[string]any, k string, v any) {
	if _, ok := m[k]; !ok {
		m[k] = v
	}
}

func buildAccountObj(pl Payload, authRaw, profileRaw map[string]any) map[string]any {
	accObj := hostenv.DeepCloneJSONMap(profileRaw)
	if accObj == nil && authRaw != nil {
		if nested, ok := authRaw["account"].(map[string]any); ok {
			accObj = hostenv.DeepCloneJSONMap(nested)
		}
	}
	if accObj == nil {
		accObj = map[string]any{}
	}
	if pl.UID != "" {
		accObj["uid"] = pl.UID
	}
	if pl.Nickname != "" {
		accObj["nickname"] = pl.Nickname
	}
	if pl.EnterpriseID != "" {
		accObj["enterpriseId"] = pl.EnterpriseID
	}
	if pl.EnterpriseName != "" {
		accObj["enterpriseName"] = pl.EnterpriseName
	}
	setDef(accObj, "type", "personal")
	setDef(accObj, "accountType", "")
	setDef(accObj, "idp", "")
	setDef(accObj, "oneidAccountId", "")
	setDef(accObj, "areaInfoComplete", false)
	setDef(accObj, "isCurrentOneIdEnterprise", false)
	setDef(accObj, "isFirstLogin", false)
	accObj["lastLogin"], accObj["pluginEnabled"] = true, true
	setDef(accObj, "deployStatus", map[string]any{"statusCode": 0, "statusMsg": "", "detailMsg": ""})
	setDef(accObj, "sso", map[string]any{"domain": "", "domainModifiedTimes": 0})
	return accObj
}

func buildAuthObj(pl Payload, accessToken, refreshToken string, authRaw map[string]any) map[string]any {
	var authObj map[string]any
	if authRaw != nil {
		if nested, ok := authRaw["auth"].(map[string]any); ok {
			authObj = hostenv.DeepCloneJSONMap(nested)
		} else if _, hasTok := authRaw["accessToken"]; hasTok {
			authObj = hostenv.DeepCloneJSONMap(authRaw)
		}
	}
	if authObj == nil {
		authObj = map[string]any{}
	}
	nowMs := time.Now().UnixMilli()
	authObj["accessToken"], authObj["refreshToken"] = accessToken, refreshToken
	authObj["tokenType"], authObj["domain"], authObj["lastRefreshTime"] = spi.NonEmptyOr(pl.TokenType, "Bearer"), pl.Domain, nowMs
	if pl.ExpiresAt > 0 {
		authObj["expiresAt"] = pl.ExpiresAt
		authObj["expiresIn"] = max(int64(0), (pl.ExpiresAt-nowMs)/1000)
		refExp, ok := hostenv.JSONInt64Field(authObj, "refreshExpiresAt", "refresh_expires_at")
		if !ok || refExp <= 0 {
			refExp = pl.ExpiresAt
		}
		authObj["refreshExpiresAt"] = refExp
		authObj["refreshExpiresIn"] = max(int64(0), (refExp-nowMs)/1000)
	} else {
		setDef(authObj, "expiresIn", 0)
		setDef(authObj, "refreshExpiresIn", 0)
	}
	setDef(authObj, "scope", "openid profile offline_access email")
	return authObj
}

func mergeSessionAccountList(session map[string]any, key, uid string, accObj map[string]any) []any {
	rawList, _ := session[key].([]any)
	out := make([]any, 0, len(rawList)+1)
	found := false
	for _, item := range rawList {
		m, ok := item.(map[string]any)
		if !ok {
			out = append(out, item)
			continue
		}
		if uid != "" && hostenv.FirstString(m, "uid") == uid {
			out = append(out, hostenv.DeepCloneJSONMap(accObj))
			found = true
		} else {
			cp := hostenv.DeepCloneJSONMap(m)
			cp["lastLogin"] = false
			out = append(out, cp)
		}
	}
	if !found {
		out = append(out, hostenv.DeepCloneJSONMap(accObj))
	}
	return out
}

func BuildClientSession(pl Payload, accessToken, refreshToken string, authRaw, profileRaw, existing map[string]any) map[string]any {
	accObj := buildAccountObj(pl, authRaw, profileRaw)
	authObj := buildAuthObj(pl, accessToken, refreshToken, authRaw)
	base := existing
	if base == nil {
		base = authRaw
	}
	sess := hostenv.DeepCloneJSONMap(base)
	if sess == nil {
		sess = map[string]any{}
	}
	syncSessionTopFields(sess, accObj, authObj)
	sess["account"], sess["auth"] = accObj, authObj
	sess["accounts"] = mergeSessionAccountList(sess, "accounts", pl.UID, accObj)
	sess["allAccounts"] = mergeSessionAccountList(sess, "allAccounts", pl.UID, accObj)
	return sess
}

func syncSessionTopFields(sess, accObj, authObj map[string]any) {
	for _, pair := range [][2]string{
		{"accessToken", "accessToken"}, {"access_token", "accessToken"}, {"token", "accessToken"},
		{"refreshToken", "refreshToken"}, {"refresh_token", "refreshToken"},
		{"tokenType", "tokenType"}, {"token_type", "tokenType"}, {"domain", "domain"}, {"scope", "scope"},
		{"expiresAt", "expiresAt"}, {"expires_at", "expiresAt"}, {"refreshExpiresAt", "refreshExpiresAt"},
		{"expiresIn", "expiresIn"}, {"refreshExpiresIn", "refreshExpiresIn"}, {"lastRefreshTime", "lastRefreshTime"},
	} {
		if _, exists := sess[pair[0]]; exists {
			if val, ok := authObj[pair[1]]; ok && val != nil {
				sess[pair[0]] = val
			} else {
				delete(sess, pair[0])
			}
		}
	}
	for _, idKey := range []string{"uid", "nickname", "enterpriseId", "enterpriseName"} {
		if _, exists := sess[idKey]; exists {
			if val, ok := accObj[idKey]; ok {
				sess[idKey] = val
			}
		}
	}
}

type ParsedImportItem struct {
	ID, Partition, Identity, DisplayName, Notes string
	Tags, ImportRefKeys                         []string
	Payload                                     Payload
	Credentials                                 Credentials
	Quota                                       json.RawMessage
}

func ParseImportItem(raw map[string]any, hint string) (ParsedImportItem, bool) {
	hintLow := strings.ToLower(strings.TrimSpace(hint))
	isWBHint := hintLow == PlatformID || strings.Contains(hintLow, "workbuddy")
	authRawObj := extractRawSubMap(raw, "auth_raw", "auth", "authRaw")
	profileRawObj := extractRawSubMap(raw, "profile_raw", "account", "profileRaw")
	quotaRawObj, _ := raw["quota_raw"].(map[string]any)

	tok := resolveImportToken(raw, authRawObj, isWBHint)
	if tok == "" || !matchesWorkBuddyShape(raw, isWBHint, authRawObj, profileRawObj, quotaRawObj) {
		return ParsedImportItem{}, false
	}
	uidFromTok, cleanTok := ExtractTokenParts(tok)
	uid := spi.NonEmptyOr(hostenv.FirstString(raw, "uid"), spi.NonEmptyOr(hostenv.FirstString(profileRawObj, "uid", "id"), uidFromTok))
	nick := spi.NonEmptyOr(hostenv.FirstString(raw, "nickname", "name", "displayName"), hostenv.FirstString(profileRawObj, "nickname", "label"))
	email := spi.NonEmptyOr(hostenv.FirstString(raw, "email"), spi.NonEmptyOr(hostenv.FirstString(profileRawObj, "email"), spi.NonEmptyOr(nick, spi.NonEmptyOr(uid, "unknown"))))
	domain := spi.NonEmptyOr(hostenv.FirstString(raw, "domain"), hostenv.FirstString(authRawObj, "domain"))
	part := resolveImportPartition(raw, hintLow, domain)
	checkin := parseImportCheckin(raw, SpecForPartition(part).IsCN)

	expAt := ParseTokenExpiryMs(raw)
	if expAt == 0 && authRawObj != nil {
		expAt = ParseTokenExpiryMs(authRawObj)
	}
	payType := hostenv.FirstString(raw, "payment_type", "paymentType")
	pl := Payload{
		Partition: part, UID: uid, Nickname: nick,
		EnterpriseID:   spi.NonEmptyOr(hostenv.FirstString(raw, "enterprise_id", "enterpriseId"), hostenv.FirstString(profileRawObj, "enterpriseId", "enterprise_id")),
		EnterpriseName: spi.NonEmptyOr(hostenv.FirstString(raw, "enterprise_name", "enterpriseName"), hostenv.FirstString(profileRawObj, "enterpriseName", "enterprise_name")),
		Domain: domain, TokenType: spi.NonEmptyOr(hostenv.FirstString(raw, "token_type", "tokenType"), spi.NonEmptyOr(hostenv.FirstString(authRawObj, "tokenType", "token_type"), "Bearer")),
		ExpiresAt: expAt, PaymentType: payType, Checkin: checkin,
	}
	creds, quotaRaw := buildImportCredsAndQuota(raw, cleanTok, authRawObj, profileRawObj, quotaRawObj, payType)
	var refs []string
	for _, r := range []string{email, uid, hostenv.FirstString(raw, "id")} {
		if r != "" {
			refs = append(refs, strings.ToLower(r))
		}
	}
	idPrefix := PlatformID
	if part == PartitionGlobal {
		idPrefix = PartitionGlobal
	}
	return ParsedImportItem{
		ID: spi.StableID(idPrefix, spi.NonEmptyOr(uid, spi.NonEmptyOr(email, cleanTok))),
		Partition: part, Identity: email, DisplayName: nick,
		Tags: hostenv.ExtractStringSlice(raw, "tags"), Notes: hostenv.FirstString(raw, "notes", "note", "account_note"),
		ImportRefKeys: refs, Payload: pl, Credentials: creds, Quota: quotaRaw,
	}, true
}

func extractRawSubMap(raw map[string]any, key1, key2, jsonStrKey string) map[string]any {
	if m, ok := raw[key1].(map[string]any); ok && m != nil {
		return m
	}
	if m, ok := raw[key2].(map[string]any); ok && m != nil {
		return m
	}
	if s := hostenv.FirstString(raw, jsonStrKey); s != "" {
		var m map[string]any
		_ = json.Unmarshal([]byte(s), &m)
		return m
	}
	return nil
}

func resolveImportToken(raw, authRawObj map[string]any, isWBHint bool) string {
	tok := hostenv.FirstString(raw, "access_token", "accessToken", "token")
	if tok == "" && authRawObj != nil {
		tok = hostenv.FirstString(authRawObj, "accessToken", "access_token")
	}
	if tok == "" && isWBHint {
		tok = hostenv.FirstString(raw, "raw_token")
	}
	return tok
}

func matchesWorkBuddyShape(raw map[string]any, isWBHint bool, authRaw, profileRaw, quotaRaw map[string]any) bool {
	return isWBHint ||
		hostenv.FirstString(raw, "enterprise_id", "enterpriseId", "domain") == DefaultDomain ||
		quotaRaw != nil || profileRaw != nil || authRaw != nil ||
		raw["payment_type"] != nil || raw["dosage_notify_code"] != nil || raw["checkin_streak"] != nil
}

func resolveImportPartition(raw map[string]any, hintLow, domain string) string {
	rawID := hostenv.FirstString(raw, "id")
	if hintLow == PartitionGlobal || strings.HasPrefix(strings.ToLower(rawID), "workbuddy_ai_") || strings.Contains(strings.ToLower(domain), "workbuddy.ai") {
		return PartitionGlobal
	}
	if rawPart := hostenv.FirstString(raw, "partition", "partitionKey"); rawPart != "" {
		return NormalizePartition(rawPart)
	}
	return PartitionCN
}

func parseImportCheckin(raw map[string]any, isCN bool) *CheckinInfo {
	if !isCN {
		return nil
	}
	streak, hasStreak := hostenv.JSONInt64Field(raw, "checkin_streak", "checkinStreak")
	if !hasStreak && raw["last_checkin_time"] == nil {
		return nil
	}
	lastTs, _ := hostenv.JSONInt64Field(raw, "last_checkin_time", "lastCheckinTime")
	lastMs := hostenv.ParseTimestampMs(lastTs)
	checkedToday := lastMs > 0 && time.UnixMilli(lastMs).Format("2006-01-02") == time.Now().Format("2006-01-02")
	var todayCredit int64
	if rw, ok := raw["checkin_rewards"].(map[string]any); ok {
		todayCredit, _ = hostenv.JSONInt64Field(rw, "credit", "todayCredit")
	}
	return &CheckinInfo{CheckedInToday: checkedToday, Active: true, StreakDays: int(streak), TodayCredit: todayCredit, LastCheckinAt: lastMs}
}

func buildImportCredsAndQuota(raw map[string]any, cleanTok string, authRawObj, profileRawObj, quotaRawObj map[string]any, payType string) (Credentials, json.RawMessage) {
	creds := Credentials{
		AccessToken:  cleanTok,
		RefreshToken: spi.NonEmptyOr(hostenv.FirstString(raw, "refresh_token", "refreshToken"), hostenv.FirstString(authRawObj, "refreshToken", "refresh_token")),
	}
	if authRawObj != nil {
		if b, err := json.Marshal(authRawObj); err == nil {
			creds.AuthRaw = string(b)
		}
	}
	if profileRawObj != nil {
		if b, err := json.Marshal(profileRawObj); err == nil {
			creds.ProfileRaw = string(b)
		}
	}
	var quotaRaw json.RawMessage
	if quotaRawObj != nil {
		if b, err := json.Marshal(quotaRawObj); err == nil {
			creds.QuotaRaw = string(b)
		}
		if q := BuildQuotaFromRaw(quotaRawObj, profileRawObj, payType, time.Now().UnixMilli()); q != nil {
			quotaRaw = hostenv.MustMarshalJSON(q)
		}
	} else if qm, ok := raw["quota"].(map[string]any); ok && len(qm) > 0 {
		if b, err := json.Marshal(qm); err == nil {
			var q Quota
			if json.Unmarshal(b, &q) == nil {
				quotaRaw = b
			}
		}
	}
	return creds, quotaRaw
}

func ReadFileSHA256(path string) ([32]byte, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return [32]byte{}, false
	}
	return sha256.Sum256(raw), true
}

func UnmarshalOptionalJSON(raw string) map[string]any {
	if raw == "" {
		return nil
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(raw), &m)
	return m
}

func ReadExistingSessionFile(authFile string) ([]byte, [32]byte, map[string]any, bool, error) {
	raw, err := os.ReadFile(authFile)
	if err != nil {
		return nil, [32]byte{}, nil, false, nil
	}
	var existingJSON map[string]any
	if uErr := json.Unmarshal(raw, &existingJSON); uErr != nil {
		return nil, [32]byte{}, nil, false, fmt.Errorf("%s: %w", i18n.T("workbuddy.existingSessionInvalidJSON"), uErr)
	}
	return raw, sha256.Sum256(raw), existingJSON, true, nil
}

func VerifyWrittenSessionFile(authFile, accessToken string, encrypt bool, wbKey *OfficialKey) error {
	verifyBytes, err := os.ReadFile(authFile)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("workbuddy.readbackSessionFailed"), err)
	}
	var verified map[string]any
	if err = json.Unmarshal(verifyBytes, &verified); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("workbuddy.readbackJSONFailed"), err)
	}
	if encrypt {
		if err = DecodeSessionWithKey(verified, wbKey); err != nil {
			return err
		}
	}
	authObj, _ := verified["auth"].(map[string]any)
	if hostenv.FirstString(authObj, "accessToken") != accessToken {
		return errors.New(i18n.T("workbuddy.verifySessionTargetMismatch"))
	}
	for _, reqKey := range []string{"account", "auth", "accounts", "allAccounts"} {
		if _, exists := verified[reqKey]; !exists {
			return errors.New(i18n.T("workbuddy.verifySessionMissingField", reqKey))
		}
	}
	return nil
}

func InstanceAuthFilePathFor(profileDir, partition string) string {
	fileName := SpecForPartition(partition).AuthFile
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(profileDir, "Library", "Application Support", "CodeBuddyExtension", "Data", "Public", "auth", fileName)
	case "linux":
		return filepath.Join(profileDir, ".local", "share", "CodeBuddyExtension", "Data", "Public", "auth", fileName)
	default:
		return filepath.Join(profileDir, "localappdata", "CodeBuddyExtension", "Data", "Public", "auth", fileName)
	}
}

func LogoutMarkerPath(authFile string) string { return authFile + ".logged-out" }
