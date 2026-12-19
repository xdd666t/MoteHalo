package windsurf

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

func newWindsurfUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func buildWindsurfAuthStatus(
	acc spi.StoredAccount,
	pl Payload,
	creds Credentials,
	apiKey, apiServerURL, accountLabel string,
	nowMs int64,
) map[string]any {
	authObj := hostenv.DeepCloneJSONMap(creds.AuthStatusRaw)
	if authObj == nil {
		authObj = map[string]any{}
	}
	displayEmail := strings.TrimSpace(spi.NonEmptyOr(pl.Email, acc.Identity))
	displayName := strings.TrimSpace(spi.NonEmptyOr(pl.Name, accountLabel))
	if displayName == "" {
		displayName = displayEmail
	}

	authObj["apiKey"] = apiKey
	authObj["name"] = displayName
	if displayEmail != "" {
		authObj["email"] = displayEmail
	}
	authObj["apiServerUrl"] = apiServerURL
	// IDE 通过 status="SignedIn" 判断已登录，缺该字段会回落到未登录态。
	authObj["status"] = "SignedIn"
	var emailVal any
	if displayEmail != "" {
		emailVal = displayEmail
	}
	authObj["user"] = map[string]any{
		"name":  displayName,
		"email": emailVal,
	}
	authObj["timestamp"] = nowMs

	isAuth1 := strings.HasPrefix(apiKey, "devin-session-token$") || pl.TokenType == "devin-session"
	if isAuth1 {
		authObj["sessionToken"] = apiKey
		authObj["authMethod"] = "auth1"
		if creds.DevinUserStatusProto != "" {
			authObj["userStatusProtoBinaryBase64"] = creds.DevinUserStatusProto
		}
		if pl.DevinAcctID != "" {
			authObj["accountId"] = pl.DevinAcctID
		}
		if pl.DevinOrgID != "" {
			authObj["primaryOrgId"] = pl.DevinOrgID
		}
		delete(authObj, "devinAccountId")
		delete(authObj, "devinOrgId")
	}
	return authObj
}

func readJSONObjectItem(dbPath, key string) map[string]any {
	raw, ok, err := hostenv.ReadVSCodeItem(dbPath, key)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return map[string]any{}
	}
	var obj map[string]any
	if json.Unmarshal([]byte(raw), &obj) != nil || obj == nil {
		return map[string]any{}
	}
	return obj
}

func buildWindsurfExtensionState(dbPath, apiServerURL, accessToken string) (string, error) {
	state := readJSONObjectItem(dbPath, windsurfExtID)
	state["apiServerUrl"] = apiServerURL
	if strings.TrimSpace(accessToken) != "" {
		state["windsurf.pendingApiKeyMigration"] = accessToken
	} else {
		delete(state, "windsurf.pendingApiKeyMigration")
	}
	// 保留已有 codeium.installationId，缺失时补齐 UUID，避免被服务端判为新机器登录触发 error 12。
	if strings.TrimSpace(hostenv.FirstString(state, "codeium.installationId")) == "" {
		state["codeium.installationId"] = newWindsurfUUIDv4()
	}
	raw, err := json.Marshal(state)
	return string(raw), err
}

func buildDevinAuthExtensionState(dbPath, apiServerURL string) (string, error) {
	state := readJSONObjectItem(dbPath, devinAuthExtID)
	state["apiServerUrl"] = apiServerURL
	raw, err := json.Marshal(state)
	return string(raw), err
}

func writeWindsurfStateDB(
	dataRoot string,
	acc spi.StoredAccount,
	pl Payload,
	creds Credentials,
	apiKey string,
) error {
	nowMs := time.Now().UnixMilli()
	apiServerURL := spi.NonEmptyOr(pl.APIServerURL, defaultLegacyAPIServer)
	accountLabel := spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(pl.Name, acc.Identity))
	dbPath := hostenv.VSCodeStateDBPath(dataRoot)

	authObj := buildWindsurfAuthStatus(acc, pl, creds, apiKey, apiServerURL, accountLabel, nowMs)
	authEncoded, err := json.Marshal(authObj)
	if err != nil {
		return err
	}
	extStateJSON, err := buildWindsurfExtensionState(dbPath, apiServerURL, apiKey)
	if err != nil {
		return err
	}
	onboardingJSON, err := json.Marshal(map[string]any{
		"completed": true,
		"version":   1,
		"timestamp": nowMs,
	})
	if err != nil {
		return err
	}
	usageJSON, err := json.Marshal([]map[string]any{{
		"extensionId":   windsurfExtID,
		"extensionName": "Devin",
		"scopes":        []string{},
		"lastUsed":      nowMs,
	}})
	if err != nil {
		return err
	}

	items := map[string]string{
		windsurfAuthStatusKey:                   string(authEncoded),
		windsurfLoginHintKey:                    accountLabel,
		windsurfExtID:                           extStateJSON,
		windsurfOnboardingKey:                   string(onboardingJSON),
		"windsurf_auth-" + accountLabel:         "[]",
		"windsurf_auth-" + accountLabel + "-usages": string(usageJSON),
	}

	isDevinAccount := strings.HasPrefix(apiKey, "devin-session-token$") ||
		pl.TokenType == "devin-session" ||
		pl.DevinAcctID != ""
	devinSessKey := hostenv.VSCodeSecretStorageKey(devinAuthExtID, windsurfSecretKey)
	_, hasDevinSecret, _ := hostenv.ReadVSCodeItem(dbPath, devinSessKey)
	writeDevinSecrets := isDevinAccount || hasDevinSecret || strings.EqualFold(filepath.Base(dataRoot), "Devin")

	if hostenv.IsElectronSafeStorageReady(dataRoot) {
		accountID := spi.NonEmptyOr(hostenv.FirstString(authObj, "userId"), spi.NonEmptyOr(pl.DevinAcctID, accountLabel))
		sessPlain, _ := json.Marshal([]map[string]any{{
			"id":          newWindsurfUUIDv4(),
			"accessToken": apiKey,
			"account": map[string]any{
				"label": accountLabel,
				"id":    accountID,
			},
			"scopes": []string{},
		}})
		if encSess, encErr := hostenv.EncodeVSCodeSecretStorageForApp(dataRoot, windsurfSafeStorageApps, string(sessPlain)); encErr == nil {
			items[hostenv.VSCodeSecretStorageKey(windsurfExtID, windsurfSecretKey)] = encSess
			if writeDevinSecrets {
				items[devinSessKey] = encSess
			}
		}
		if encAPI, encErr := hostenv.EncodeVSCodeSecretStorageForApp(dataRoot, windsurfSafeStorageApps, apiServerURL); encErr == nil {
			items[hostenv.VSCodeSecretStorageKey(windsurfExtID, windsurfAPIServerSecretKey)] = encAPI
			if writeDevinSecrets {
				items[hostenv.VSCodeSecretStorageKey(devinAuthExtID, windsurfAPIServerSecretKey)] = encAPI
			}
		}
	}
	if writeDevinSecrets {
		if devinExtJSON, dErr := buildDevinAuthExtensionState(dbPath, apiServerURL); dErr == nil {
			items[devinAuthExtID] = devinExtJSON
		}
	}

	// 清理历史 windsurf_auth-* 动态登录键，防止旧账号 usages 干扰客户端选号。
	_ = hostenv.DeleteVSCodeItemsByPrefix(dbPath, "windsurf_auth-")
	return hostenv.WriteVSCodeItems(dbPath, items)
}

func windsurfSnapshotKeys() []string {
	return []string{
		windsurfAuthStatusKey,
		windsurfLoginHintKey,
		windsurfExtID,
		devinAuthExtID,
		windsurfOnboardingKey,
		hostenv.VSCodeSecretStorageKey(windsurfExtID, windsurfSecretKey),
		hostenv.VSCodeSecretStorageKey(windsurfExtID, windsurfAPIServerSecretKey),
		hostenv.VSCodeSecretStorageKey(devinAuthExtID, windsurfSecretKey),
		hostenv.VSCodeSecretStorageKey(devinAuthExtID, windsurfAPIServerSecretKey),
	}
}
