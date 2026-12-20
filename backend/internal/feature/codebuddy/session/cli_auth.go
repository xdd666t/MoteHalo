package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	_ "motehalo/backend/internal/feature/codebuddy/locales"
)

const (
	CLIAuthFileName    = "Tencent-Cloud.coding-copilot.info"
	CLIDefaultDomainCN = "www.codebuddy.cn"
	CLIDefaultDomainGL = "www.codebuddy.ai"
)

var cliAuthWriteMu sync.Mutex

type AccountAuthInput struct {
	DisplayName    string
	Partition      string
	Email          string
	UID            string
	Nickname       string
	EnterpriseID   string
	EnterpriseName string
	Domain         string
	TokenType      string
	ExpiresAt      int64
	AccessToken    string
	RefreshToken   string
}

func SplitUIDAndToken(raw string) (uid, token string) {
	s := strings.TrimSpace(raw)
	if idx := strings.IndexByte(s, '+'); idx > 0 && idx < len(s)-1 {
		return strings.TrimSpace(s[:idx]), strings.TrimSpace(s[idx+1:])
	}
	return "", s
}

func CLILogoutMarkerPath(authFile string) string {
	return authFile + ".logged-out"
}

func DefaultDomainForPartition(partition string) string {
	if NormalizePartition(partition) == "codebuddy" {
		return CLIDefaultDomainGL
	}
	return CLIDefaultDomainCN
}

func RemainingSecs(targetMs, nowMs int64) int64 {
	if targetMs <= 0 || targetMs <= nowMs {
		return 0
	}
	return (targetMs - nowMs) / 1000
}

func resolveRefreshExpiresAtMs(refreshToken string, fallbackExpiresAtMs int64) int64 {
	if expSec := hostenv.JWTExpUnix(refreshToken); expSec > 0 {
		return expSec * 1000
	}
	return fallbackExpiresAtMs
}

func extractSessionState(accessToken string) string {
	claims := hostenv.DecodeJWTPayload(accessToken)
	if claims == nil {
		return ""
	}
	return hostenv.FirstString(claims, "session_state", "sessionState")
}

func setDefaultField(m map[string]any, key string, val any) {
	if _, exists := m[key]; !exists {
		m[key] = val
	}
}

func BuildUnifiedAccountObj(in AccountAuthInput) map[string]any {
	email := strings.TrimSpace(in.Email)
	if email == "" {
		email = spi.NonEmptyOr(strings.TrimSpace(in.Nickname), strings.TrimSpace(in.DisplayName))
	}
	return map[string]any{
		"uid":                      in.UID,
		"id":                       in.UID,
		"nickname":                 spi.NonEmptyOr(in.Nickname, in.DisplayName),
		"label":                    spi.NonEmptyOr(in.Nickname, in.DisplayName),
		"email":                    email,
		"enterpriseId":             in.EnterpriseID,
		"enterpriseName":           in.EnterpriseName,
		"type":                     "personal",
		"accountType":              "",
		"idp":                      "",
		"oneidAccountId":           "",
		"areaInfoComplete":         false,
		"isCurrentOneIdEnterprise": in.EnterpriseID != "",
		"isCurrentOneIdPersonal":   in.EnterpriseID == "",
		"isFirstLogin":             false,
		"isCreator":                false,
		"isAdmin":                  false,
		"uin":                      "",
		"phoneNumber":              "",
		"lastLogin":                true,
		"pluginEnabled":            true,
		"deployStatus":             map[string]any{"statusCode": 0, "statusMsg": "", "detailMsg": ""},
		"sso":                      map[string]any{"domain": "", "domainModifiedTimes": 0},
	}
}

// BuildCLIAuthJSON 构造 cbc 登录态 JSON（merge 既有顶层与 auth 私有键，替换 accounts[] 避免幽灵条目）。
func BuildCLIAuthJSON(in AccountAuthInput, existingRaw []byte) ([]byte, error) {
	root := map[string]any{}
	if len(bytes.TrimSpace(existingRaw)) > 0 {
		var parsed any
		if err := json.Unmarshal(existingRaw, &parsed); err != nil {
			return nil, fmt.Errorf("%s: %w", i18n.T("codebuddy.cliAuthInvalidJSON"), err)
		}
		obj, ok := parsed.(map[string]any)
		if !ok || obj == nil {
			return nil, errors.New(i18n.T("codebuddy.cliAuthNotJSONObject"))
		}
		root = obj
	}
	authMap := map[string]any{}
	if prevAuth, ok := root["auth"].(map[string]any); ok && prevAuth != nil {
		for k, v := range prevAuth {
			authMap[k] = v
		}
	}
	domain := spi.NonEmptyOr(strings.TrimSpace(in.Domain), DefaultDomainForPartition(in.Partition))
	tokenType := spi.NonEmptyOr(strings.TrimSpace(in.TokenType), "Bearer")
	nowMs := time.Now().UnixMilli()
	refreshExpAt := resolveRefreshExpiresAtMs(in.RefreshToken, in.ExpiresAt)

	accountObj := BuildUnifiedAccountObj(in)
	setDefaultField(accountObj, "uniqueUserId", "")
	setDefaultField(accountObj, "logOutEnable", false)

	authMap["accessToken"] = in.AccessToken
	authMap["refreshToken"] = in.RefreshToken
	authMap["tokenType"] = tokenType
	authMap["domain"] = domain
	authMap["expiresAt"] = in.ExpiresAt
	authMap["expiresIn"] = RemainingSecs(in.ExpiresAt, nowMs)
	authMap["refreshExpiresAt"] = refreshExpAt
	authMap["refreshExpiresIn"] = RemainingSecs(refreshExpAt, nowMs)
	authMap["lastRefreshTime"] = nowMs
	if ss := extractSessionState(in.AccessToken); ss != "" {
		authMap["sessionState"] = ss
	} else {
		setDefaultField(authMap, "sessionState", "")
	}

	root["account"] = accountObj
	root["auth"] = authMap
	root["accounts"] = []any{accountObj}

	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func WriteCLIAuthFileAt(authPath string, in AccountAuthInput) error {
	if strings.TrimSpace(in.AccessToken) == "" {
		return errors.New(i18n.T("codebuddy.missingAccessTokenCLI"))
	}
	cliAuthWriteMu.Lock()
	defer cliAuthWriteMu.Unlock()

	var existing []byte
	var existingHash [32]byte
	hasExisting := false
	if raw, err := os.ReadFile(authPath); err == nil {
		existing = raw
		existingHash = sha256.Sum256(raw)
		hasExisting = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s: %w", i18n.T("codebuddy.readCLIAuthFailed"), err)
	}
	payloadBytes, err := BuildCLIAuthJSON(in, existing)
	if err != nil {
		return err
	}
	if hasExisting {
		curRaw, rErr := os.ReadFile(authPath)
		if rErr != nil || sha256.Sum256(curRaw) != existingHash {
			return errors.New(i18n.T("codebuddy.cliAuthModifiedDuringInject"))
		}
	} else if _, stErr := os.Stat(authPath); stErr == nil {
		return errors.New(i18n.T("codebuddy.cliAuthCreatedDuringInject"))
	}
	if err := persistence.AtomicWriteFile(authPath, payloadBytes, 0o600); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("codebuddy.writeCLIAuthFailed"), err)
	}
	_ = os.Remove(CLILogoutMarkerPath(authPath))

	verifyRaw, err := os.ReadFile(authPath)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("codebuddy.verifyCLIAuthFailed"), err)
	}
	var verifyDoc map[string]any
	if err := json.Unmarshal(verifyRaw, &verifyDoc); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("codebuddy.verifyCLIAuthJSONFailed"), err)
	}
	authObj, _ := verifyDoc["auth"].(map[string]any)
	if hostenv.FirstString(authObj, "accessToken") != in.AccessToken {
		return errors.New(i18n.T("codebuddy.verifyCLIAuthTokenMismatch"))
	}
	return nil
}

func ReadCLITokenFromFile(authPath string) (token, uid, partition string, err error) {
	raw, err := os.ReadFile(authPath)
	if err != nil {
		return "", "", "", err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil || doc == nil {
		return "", "", "", fmt.Errorf("%s: %w", i18n.T("codebuddy.parseCLIAuthFileFailed"), err)
	}
	authObj, _ := doc["auth"].(map[string]any)
	accObj, _ := doc["account"].(map[string]any)
	rawTok := spi.NonEmptyOr(hostenv.FirstString(authObj, "accessToken"), hostenv.FirstString(doc, "token", "accessToken"))
	uid = hostenv.FirstString(accObj, "uid", "id")
	tokUID, cleanTok := SplitUIDAndToken(rawTok)
	if uid == "" {
		uid = tokUID
	}
	domain := strings.ToLower(spi.NonEmptyOr(hostenv.FirstString(authObj, "domain"), hostenv.FirstString(doc, "domain")))
	partition = "codebuddy_cn"
	if strings.Contains(domain, "codebuddy.ai") {
		partition = "codebuddy"
	}
	return cleanTok, uid, partition, nil
}

func BuildClientSessionJSON(clientID string, in AccountAuthInput) string {
	combined := in.AccessToken
	if in.UID != "" {
		combined = in.UID + "+" + in.AccessToken
	}
	nowMs := time.Now().UnixMilli()
	payload := map[string]any{
		"id":           clientID,
		"token":        in.AccessToken,
		"refreshToken": in.RefreshToken,
		"expiresAt":    in.ExpiresAt,
		"domain":       in.Domain,
		"accessToken":  combined,
		"converted":    true,
		"account": map[string]any{
			"id":             in.UID,
			"uid":            in.UID,
			"label":          spi.NonEmptyOr(in.Nickname, in.DisplayName),
			"nickname":       spi.NonEmptyOr(in.Nickname, in.DisplayName),
			"enterpriseId":   in.EnterpriseID,
			"enterpriseName": in.EnterpriseName,
			"pluginEnabled":  true,
			"lastLogin":      true,
		},
		"auth": map[string]any{
			"accessToken":      in.AccessToken,
			"refreshToken":     in.RefreshToken,
			"tokenType":        spi.NonEmptyOr(in.TokenType, "Bearer"),
			"domain":           in.Domain,
			"expiresAt":        in.ExpiresAt,
			"expiresIn":        RemainingSecs(in.ExpiresAt, nowMs),
			"refreshExpiresIn": 0,
			"refreshExpiresAt": 0,
			"lastRefreshTime":  nowMs,
		},
	}
	b, _ := json.Marshal(payload)
	return string(b)
}

func ExtractImportJSONItems(trimmed string) []map[string]any {
	var anyVal any
	if json.Unmarshal([]byte(trimmed), &anyVal) != nil {
		return nil
	}
	var rawList []any
	switch x := anyVal.(type) {
	case []any:
		rawList = x
	case map[string]any:
		if arr, ok := x["accounts"].([]any); ok {
			rawList = arr
		} else {
			return []map[string]any{x}
		}
	}
	var items []map[string]any
	for _, el := range rawList {
		if m, ok := el.(map[string]any); ok {
			items = append(items, m)
		}
	}
	return items
}
