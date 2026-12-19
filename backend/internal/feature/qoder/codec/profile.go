package codec

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/platform"
)

const (
	DesktopAuthFile = "auth.v1.dat"
	CLIUserFile     = "user"
)

var DesktopOverlayFiles = []string{
	"auth-profile-overlays.v1.dat",
	"channel-activation.v1.json",
}

type UpsertInput struct {
	Email               string
	UserID              string
	DisplayName         string
	Channel             string
	PlanType            string
	VerifiedOpenAPIHost string
	ExpiresAt           int64
	AccessToken         string
	RefreshToken        string
	UserInfoRaw         map[string]any
	UserPlanRaw         map[string]any
	CreditUsageRaw      map[string]any
}

func FromClientProfile(profile map[string]any, channel string) (UpsertInput, error) {
	spec := SpecForChannel(channel)
	tok := hostenv.FirstString(profile, "token", "accessToken", "access_token", "security_oauth_token", "securityOauthToken")
	if tok == "" {
		return UpsertInput{}, errors.New("QODER_NATIVE_TOKEN_MISSING")
	}
	userObj, _ := profile["user"].(map[string]any)
	if err := ValidateChannelMarker(userObj, profile, spec.Channel); err != nil {
		return UpsertInput{}, err
	}
	uid := spi.NonEmptyOr(hostenv.FirstString(userObj, "id", "user_id"), hostenv.FirstString(profile, "uid", "user_id", "id"))
	email := spi.NonEmptyOr(hostenv.FirstString(userObj, "email"), hostenv.FirstString(profile, "email"))
	if email == "" {
		email = "unknown@qoder.local"
	}
	name := spi.NonEmptyOr(hostenv.FirstString(userObj, "name", "nickname"), hostenv.FirstString(profile, "name", "nickname"))
	refreshTok := hostenv.FirstString(profile, "refreshToken", "refresh_token")
	expiresAt := ParseMillis(profile["expiresAt"])
	for _, k := range []string{"expires_at", "expire_time", "expireTime"} {
		if expiresAt == 0 {
			expiresAt = ParseMillis(profile[k])
		}
	}

	info := map[string]any{
		"id": uid, "email": email, "name": name, "token": tok, "login_source": spec.Marker,
	}
	if refreshTok != "" {
		info["refreshToken"] = refreshTok
	}
	if expiresAt > 0 {
		info["expireTime"] = fmt.Sprintf("%d", expiresAt)
	}
	if userObj != nil {
		info["cockpit_native_user"] = userObj
	}
	return UpsertInput{
		Email: strings.ToLower(strings.TrimSpace(email)), UserID: uid, DisplayName: name,
		Channel: spec.Channel, ExpiresAt: expiresAt, AccessToken: tok, RefreshToken: refreshTok,
		UserInfoRaw: info,
	}, nil
}

type ClientProfileInput struct {
	UserID       string
	DisplayName  string
	Email        string
	ExpiresAt    int64
	Info         map[string]any
	AccessToken  string
	RefreshToken string
	Desktop      bool
}

func BuildClientProfile(in ClientProfileInput) map[string]any {
	expiryMs := in.ExpiresAt
	if expiryMs <= 0 {
		expiryMs = time.Now().Add(7 * 24 * time.Hour).UnixMilli()
	}
	user := map[string]any{
		"id":    spi.NonEmptyOr(in.UserID, hostenv.FirstString(in.Info, "id", "uid")),
		"name":  spi.NonEmptyOr(in.DisplayName, hostenv.FirstString(in.Info, "name")),
		"email": in.Email,
	}
	if in.Desktop {
		return map[string]any{
			"schemaVersion": 1, "token": in.AccessToken, "refreshToken": in.RefreshToken,
			"expiresAt": time.UnixMilli(expiryMs).UTC().Format(time.RFC3339), "user": user,
		}
	}
	return map[string]any{
		"uid": user["id"], "security_oauth_token": in.AccessToken, "access_token": in.AccessToken,
		"refresh_token": in.RefreshToken, "expire_time": expiryMs / 1000, "name": user["name"],
		"login_method": "browser", "login_timestamp": time.Now().Unix(),
		"encrypt_user_info": "", "key": "",
	}
}

func BuildIDESecretPayloads(ch string, info, plan, usage map[string]any, accessTok, refreshTok string) (infoDoc, planDoc map[string]any, personalUsage any, enterpriseUsage any) {
	spec := SpecForChannel(ch)
	infoDoc = hostenv.DeepCloneJSONMap(info)
	if infoDoc == nil {
		infoDoc = map[string]any{}
	}
	infoDoc["token"] = accessTok
	infoDoc["securityOauthToken"] = accessTok
	if refreshTok != "" {
		infoDoc["refreshToken"] = refreshTok
	}
	infoDoc["login_source"] = spec.IDELoginSource

	planDoc = hostenv.DeepCloneJSONMap(plan)
	if spec.IsCN {
		if planDoc == nil {
			planDoc = map[string]any{}
		}
		planDoc["login_source"] = spec.IDELoginSource
		planDoc["login_version"] = "2.0"
	}

	if usage != nil {
		if ent, ok := usage["enterpriseUsage"].(map[string]any); ok {
			enterpriseUsage = hostenv.DeepCloneJSONMap(ent)
		} else if ent, ok := usage["enterprise_usage"].(map[string]any); ok {
			enterpriseUsage = hostenv.DeepCloneJSONMap(ent)
		}
		if pers, ok := usage["qoderUsage"].(map[string]any); ok {
			personalUsage = hostenv.DeepCloneJSONMap(pers)
		} else if strings.EqualFold(hostenv.FirstString(usage, "displayMode"), "enterprise") {
			personalUsage = nil
		} else {
			personalUsage = hostenv.DeepCloneJSONMap(usage)
		}
	}
	return infoDoc, planDoc, personalUsage, enterpriseUsage
}

func WriteEncryptedCLIProfile(cliDir, cliFile string, profile map[string]any) bool {
	rawCLI, err := json.Marshal(profile)
	if err != nil {
		return false
	}
	encCLI, err := EncryptCLIBytes(cliDir, rawCLI)
	if err != nil {
		return false
	}
	return persistence.AtomicWriteFile(cliFile, encCLI, 0o600) == nil
}

func WriteEncryptedDesktopProfile(deskDir, deskFile, ch string, profile map[string]any) bool {
	rawDesk, err := json.Marshal(profile)
	if err != nil {
		return false
	}
	encDesk, err := EncryptSafeStorage(deskDir, ch, rawDesk)
	if err != nil {
		return false
	}
	if persistence.AtomicWriteFile(deskFile, encDesk, 0o600) != nil {
		return false
	}
	for _, ov := range DesktopOverlayFiles {
		_ = os.Remove(filepath.Join(deskDir, ov))
	}
	return true
}

func ReadProfileDiskAuth(profileDir string, spec ChannelSpec) (UpsertInput, bool) {
	if in, ok := readProfileDesktopAuth(profileDir, spec); ok {
		return in, true
	}
	return readProfileCLIAuth(filepath.Join(profileDir, spec.CLIDir, ".auth"), spec.Channel)
}

func readProfileDesktopAuth(profileDir string, spec ChannelSpec) (UpsertInput, bool) {
	raw, err := os.ReadFile(filepath.Join(profileDir, DesktopAuthFile))
	if err != nil || len(raw) == 0 {
		return UpsertInput{}, false
	}
	plain, err := platform.DecryptElectronSafeStorageForApp(profileDir, spec.SafeStorageHints, raw)
	if err != nil {
		return UpsertInput{}, false
	}
	return parseProfileAuthJSON(plain, spec.Channel)
}

func readProfileCLIAuth(cliDir, channel string) (UpsertInput, bool) {
	raw, err := os.ReadFile(filepath.Join(cliDir, CLIUserFile))
	if err != nil || len(raw) == 0 {
		return UpsertInput{}, false
	}
	plain, err := DecryptCLIBytes(cliDir, raw)
	if err != nil {
		return UpsertInput{}, false
	}
	return parseProfileAuthJSON(plain, channel)
}

func parseProfileAuthJSON(plain []byte, channel string) (UpsertInput, bool) {
	var obj map[string]any
	if json.Unmarshal(plain, &obj) != nil || obj == nil {
		return UpsertInput{}, false
	}
	in, err := FromClientProfile(obj, channel)
	if err != nil || in.AccessToken == "" {
		return UpsertInput{}, false
	}
	return in, true
}

func ParseImportItems(trimmed string) []map[string]any {
	if strings.HasPrefix(trimmed, "[") {
		var items []map[string]any
		_ = json.Unmarshal([]byte(trimmed), &items)
		return items
	}
	if !strings.HasPrefix(trimmed, "{") {
		return nil
	}
	var obj map[string]any
	if json.Unmarshal([]byte(trimmed), &obj) != nil || obj == nil {
		return nil
	}
	arr, ok := obj["accounts"].([]any)
	if !ok {
		return []map[string]any{obj}
	}
	var items []map[string]any
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			items = append(items, m)
		}
	}
	return items
}
