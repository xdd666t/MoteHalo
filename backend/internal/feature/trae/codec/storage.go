package codec

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
)

const (
	AuthStoragePrefix        = "iCubeAuthInfo://"
	DeviceKeyStoragePrefix   = "iCubeAuthInfo://icube-dc:"
	UserTagStorageKey        = "iCubeAuthInfo://usertag"
	ServerStoragePrefix      = "iCubeServerData://"
	EntitlementStoragePrefix = "iCubeEntitlementInfo://"
	DefaultProviderID        = "icube.cloudide"

	IDEClientID     = "ono9krqynydwx5"
	SoloClientID    = "en1oxy7wnw8j9n"
	APIOriginCN     = "https://api.trae.cn"
	APIOriginNormal = "https://grow-normal.trae.ai"

	VariantCN     = "trae_cn"
	VariantGlobal = "trae"
	VariantSoloCN = "trae_solo_cn"
	VariantSolo   = "trae_solo"
)

func NormalizeVariant(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case VariantGlobal, "global", "intl", "international":
		return VariantGlobal
	case VariantSoloCN, "solo_cn", "traesolocn":
		return VariantSoloCN
	case VariantSolo, "solo", "traesolo":
		return VariantSolo
	default:
		return VariantCN
	}
}

type VariantSpec struct {
	Variant, DisplayName, DataDirName string
	WindowsExes                       []string
	MacAppFilters                     []string
	ClientID, DefaultHost, DefaultAPI string
	AuthFrom, PlatformCode            string
	IsCN, IsSolo                      bool
}

func SpecForVariant(variant string) VariantSpec {
	switch NormalizeVariant(variant) {
	case VariantGlobal:
		return VariantSpec{
			Variant: VariantGlobal, DisplayName: "Trae", DataDirName: "Trae", WindowsExes: []string{"Trae.exe"},
			MacAppFilters: []string{"Trae.app/"},
			ClientID:      IDEClientID, DefaultHost: "https://www.trae.ai", DefaultAPI: APIOriginNormal, AuthFrom: "trae", PlatformCode: "IDE_PC",
		}
	case VariantSoloCN:
		return VariantSpec{
			Variant: VariantSoloCN, DisplayName: "TRAE SOLO CN", DataDirName: "TRAE SOLO CN", WindowsExes: []string{"TRAE SOLO CN.exe", "Trae Solo CN.exe"},
			MacAppFilters: []string{"TRAE SOLO CN.app/", "Trae Solo CN.app/"},
			ClientID:      SoloClientID, IsCN: true, IsSolo: true, DefaultHost: "https://www.trae.cn", DefaultAPI: APIOriginCN, AuthFrom: "solo", PlatformCode: "SOLO_PC",
		}
	case VariantSolo:
		return VariantSpec{
			Variant: VariantSolo, DisplayName: "TRAE SOLO", DataDirName: "TRAE SOLO", WindowsExes: []string{"TRAE SOLO.exe", "Trae Solo.exe"},
			MacAppFilters: []string{"TRAE SOLO.app/", "Trae Solo.app/"},
			ClientID:      SoloClientID, IsSolo: true, DefaultHost: "https://www.trae.ai", DefaultAPI: APIOriginNormal, AuthFrom: "solo", PlatformCode: "SOLO_PC",
		}
	default:
		return VariantSpec{
			Variant: VariantCN, DisplayName: "Trae CN", DataDirName: "Trae CN", WindowsExes: []string{"Trae CN.exe"},
			MacAppFilters: []string{"Trae CN.app/"},
			ClientID:      IDEClientID, IsCN: true, DefaultHost: "https://www.trae.cn", DefaultAPI: APIOriginCN, AuthFrom: "trae", PlatformCode: "IDE_PC",
		}
	}
}

// DesktopAppSpecForVariant 返回指定 Trae 变体的跨平台桌面客户端多源探测规格。
func DesktopAppSpecForVariant(spec VariantSpec) hostenv.DesktopAppSpec {
	folders := []string{spec.DataDirName}
	exes := append([]string(nil), spec.WindowsExes...)
	macApps := []string{spec.DataDirName + ".app"}
	linuxBin := strings.ToLower(strings.ReplaceAll(spec.DataDirName, " ", "-"))
	linuxBins := []string{linuxBin}
	var schemes, cliBins, displayNames []string
	switch spec.Variant {
	case VariantCN:
		folders = append(folders, "TraeCN", "TraeWork CN", "TraeWork")
		exes = append(exes, "TraeWork CN.exe", "TraeWork.exe")
		macApps = append(macApps, "TraeWork CN.app", "TraeWork.app")
		linuxBins = append(linuxBins, "traecn")
		schemes = []string{"trae-cn", "traecn"}
		cliBins = []string{"trae-cn.cmd", "trae-cn.exe"}
		displayNames = []string{"Trae CN", "TraeCN", "TraeWork CN"}
	case VariantGlobal:
		folders = append(folders, "TraeWork")
		exes = append(exes, "TraeWork.exe")
		macApps = append(macApps, "TraeWork.app")
		schemes = []string{"trae"}
		cliBins = []string{"trae.cmd", "trae.exe"}
		displayNames = []string{"Trae", "TraeWork"}
	case VariantSoloCN:
		folders = append(folders, "Trae Solo CN")
		macApps = append(macApps, "Trae Solo CN.app")
		schemes = []string{"trae-solo-cn"}
		cliBins = []string{"trae-solo-cn.cmd"}
		displayNames = []string{"TRAE SOLO CN", "Trae Solo CN"}
	case VariantSolo:
		folders = append(folders, "Trae Solo")
		macApps = append(macApps, "Trae Solo.app")
		schemes = []string{"trae-solo"}
		cliBins = []string{"trae-solo.cmd"}
		displayNames = []string{"TRAE SOLO", "Trae Solo"}
	}
	return hostenv.DesktopAppSpec{
		WindowsExes:     exes,
		WindowsFolders:  folders,
		URLSchemes:      schemes,
		CLIBinNames:     cliBins,
		DisplayNames:    displayNames,
		MacAppNames:     macApps,
		LinuxBins:       linuxBins,
		LinuxExtraPaths: []string{"/usr/bin/" + linuxBin, "/opt/" + spec.DataDirName + "/" + linuxBin},
		Validate:        func(cand string) bool { return AppMatchesVariantSpec(cand, spec.IsCN, spec.IsSolo) },
	}
}

type UpsertInput struct {
	Email, UserID, Nickname, Variant, Region, PlanType, TokenType, UserTagRaw string
	AccessToken, RefreshToken                                                 string
	PlanResetAt, ExpiresAt                                                    int64
	AuthRaw, ProfileRaw, EntitlementRaw, UsageRaw, ServerRaw                  map[string]any
	DeviceKeyPair                                                             *DeviceKeyPair
}

func IsUserAuthKey(k string) bool {
	return strings.HasPrefix(k, AuthStoragePrefix) && k != UserTagStorageKey && !strings.HasPrefix(k, DeviceKeyStoragePrefix)
}

func ParseJSONStr(s string) map[string]any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(s), &m) != nil {
		return nil
	}
	return m
}

func ReadLocalAuth(storagePath, variantHint string) (UpsertInput, error) {
	raw, err := os.ReadFile(storagePath)
	if err != nil {
		return UpsertInput{}, err
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil || root == nil {
		return UpsertInput{}, errors.New("Trae storage.json 格式非法")
	}
	authKey := ""
	for k := range root {
		if IsUserAuthKey(k) {
			authKey = k
			break
		}
	}
	if authKey == "" {
		return UpsertInput{}, errors.New("未在 Trae storage.json 找到登录凭据")
	}
	providerID := strings.TrimPrefix(authKey, AuthStoragePrefix)
	authRaw := ParseStorageObject(root[authKey])
	if authRaw == nil {
		return UpsertInput{}, errors.New("解码 Trae 登录凭据失败")
	}
	serverRaw := ParseStorageObject(root[ServerStoragePrefix+providerID])
	entRaw := ParseStorageObject(root[EntitlementStoragePrefix+providerID])
	accessTok := hostenv.FirstString(authRaw, "token", "accessToken", "access_token")
	if accessTok == "" {
		return UpsertInput{}, errors.New("Trae 本地凭据缺少 accessToken")
	}
	accObj, _ := authRaw["account"].(map[string]any)
	uid := spi.NonEmptyOr(hostenv.FirstString(authRaw, "userId", "user_id", "uid"), hostenv.FirstString(accObj, "uid", "userId", "user_id"))
	email := spi.NonEmptyOr(hostenv.FirstString(accObj, "email"), spi.NonEmptyOr(hostenv.FirstString(authRaw, "email"), "unknown"))
	nick := spi.NonEmptyOr(hostenv.FirstString(accObj, "username", "nickname", "name"), hostenv.FirstString(authRaw, "nickname", "name"))
	region := spi.NonEmptyOr(hostenv.FirstString(accObj, "storeRegion", "aiRegion"), hostenv.FirstString(authRaw, "region", "aiRegion"))
	expAt := hostenv.ParseTimestampMs(authRaw["expiredAt"])
	if expAt == 0 {
		expAt = hostenv.ParseTimestampMs(authRaw["expiresAt"])
	}
	userTagRaw, _ := root[UserTagStorageKey].(string)
	dk := extractDeviceKeyPair(root)
	return UpsertInput{
		Email: strings.ToLower(strings.TrimSpace(email)), UserID: uid, Nickname: nick,
		Variant: DetectVariantFromMaps(variantHint, authRaw, serverRaw, entRaw), Region: region,
		TokenType: hostenv.FirstString(authRaw, "tokenType", "token_type"), ExpiresAt: expAt,
		AccessToken: accessTok, RefreshToken: hostenv.FirstString(authRaw, "refreshToken", "refresh_token"),
		AuthRaw: authRaw, EntitlementRaw: entRaw, ServerRaw: serverRaw, UserTagRaw: strings.TrimSpace(userTagRaw), DeviceKeyPair: dk,
	}, nil
}

func extractDeviceKeyPair(root map[string]any) *DeviceKeyPair {
	for k, v := range root {
		if !strings.HasPrefix(k, DeviceKeyStoragePrefix) {
			continue
		}
		obj := ParseStorageObject(v)
		if obj == nil {
			continue
		}
		if priv, pub := hostenv.FirstString(obj, "privateKeyPEM"), hostenv.FirstString(obj, "publicKeyPEM"); priv != "" && pub != "" {
			return &DeviceKeyPair{PrivateKeyPEM: priv, PublicKeyPEM: pub}
		}
	}
	return nil
}

func DetectVariantFromMaps(hint string, maps ...map[string]any) string {
	switch strings.ToLower(strings.TrimSpace(hint)) {
	case VariantCN, VariantGlobal, VariantSoloCN, VariantSolo:
		return strings.ToLower(strings.TrimSpace(hint))
	}
	var explicit, clientID, domainHint, provHint string
	for _, m := range maps {
		if m == nil {
			continue
		}
		explicit = spi.NonEmptyOr(explicit, hostenv.FirstString(m, "platformId", "platform_id", "variant"))
		clientID = spi.NonEmptyOr(clientID, hostenv.FirstString(m, "authClientId", "clientId", "ClientID"))
		domainHint = spi.NonEmptyOr(domainHint, hostenv.FirstString(m, "authDomain", "loginHost", "apiHost", "host"))
		provHint = spi.NonEmptyOr(provHint, hostenv.FirstString(m, "providerCode", "packageType", "platformName"))
	}
	switch strings.ToLower(strings.TrimSpace(explicit)) {
	case VariantCN, "traecn":
		return VariantCN
	case VariantSoloCN, "traesolocn":
		return VariantSoloCN
	case VariantSolo, "traesolo":
		return VariantSolo
	case VariantGlobal:
		return VariantGlobal
	}
	isSolo := clientID == SoloClientID || strings.Contains(strings.ToLower(provHint), "solo")
	dl, pl := strings.ToLower(domainHint), strings.ToLower(provHint)
	isCN := strings.Contains(dl, "trae.cn") || strings.Contains(dl, "trae.com.cn") || pl == "cn" || strings.HasSuffix(pl, "_cn")
	if isSolo && isCN {
		return VariantSoloCN
	}
	if isSolo {
		return VariantSolo
	}
	if isCN {
		return VariantCN
	}
	if clientID == IDEClientID {
		return VariantGlobal
	}
	return VariantCN
}

func DetectStorageProviderID(root map[string]any) string {
	for k := range root {
		if IsUserAuthKey(k) {
			return strings.TrimPrefix(k, AuthStoragePrefix)
		}
	}
	return DefaultProviderID
}

type InjectAuthInput struct {
	RawJSON, Identity, UserID, Nickname string
	ExpiresAt                           int64
	Spec                                VariantSpec
	AccessToken, RefreshToken           string
}

func BuildInjectedAuth(in InjectAuthInput) map[string]any {
	authRaw := ParseJSONStr(in.RawJSON)
	if authRaw == nil {
		authRaw = map[string]any{}
	}
	authRaw["token"], authRaw["accessToken"] = in.AccessToken, in.AccessToken
	if in.RefreshToken != "" {
		authRaw["refreshToken"] = in.RefreshToken
	}
	if in.UserID != "" {
		authRaw["userId"] = in.UserID
	}
	if in.ExpiresAt > 0 {
		authRaw["expiredAt"] = time.UnixMilli(in.ExpiresAt).UTC().Format(time.RFC3339Nano)
	}
	authRaw["authClientId"], authRaw["platformId"] = in.Spec.ClientID, in.Spec.Variant
	if _, ok := authRaw["host"]; !ok {
		authRaw["host"] = in.Spec.DefaultAPI
	}
	if _, ok := authRaw["loginHost"]; !ok {
		authRaw["loginHost"] = in.Spec.DefaultAPI
	}
	accObj, _ := authRaw["account"].(map[string]any)
	if accObj == nil {
		accObj = map[string]any{}
	}
	if in.UserID != "" {
		accObj["uid"] = in.UserID
	}
	if in.Identity != "" && in.Identity != "unknown" {
		accObj["email"] = in.Identity
	}
	if in.Nickname != "" {
		accObj["username"] = in.Nickname
	}
	if strings.EqualFold(hostenv.FirstString(accObj, "scope"), "trae") {
		accObj["scope"] = "marscode"
	}
	authRaw["account"] = accObj
	return authRaw
}

type AuxStorageInput struct {
	ProviderID, UserID, UserTagRaw           string
	DeviceKeyPair, EntitlementRaw, ServerRaw string
	Spec                                     VariantSpec
}

func AttachStorageAuxFields(root map[string]any, in AuxStorageInput, authRaw map[string]any) {
	if dkRaw := ParseJSONStr(in.DeviceKeyPair); dkRaw != nil {
		if devID := resolveDeviceID(authRaw, root); devID != "" {
			if encDK, e := EncodeCipherJSON(dkRaw); e == nil {
				root[DeviceKeyStoragePrefix+devID] = encDK
			}
		}
	}
	if entRaw := ParseJSONStr(in.EntitlementRaw); entRaw != nil {
		if b, e := json.Marshal(entRaw); e == nil {
			root[EntitlementStoragePrefix+in.ProviderID] = string(b)
		}
	}
	if serverRaw := ParseJSONStr(in.ServerRaw); serverRaw != nil {
		if b, e := json.Marshal(serverRaw); e == nil {
			root[ServerStoragePrefix+in.ProviderID] = string(b)
		}
	}
	if in.UserID != "" {
		updateStorageUserTag(root, in.Spec, in.UserID, in.UserTagRaw)
	}
}

func resolveDeviceID(authRaw, root map[string]any) string {
	if devID := hostenv.FirstString(authRaw, "deviceId", "device_id"); devID != "" {
		return devID
	}
	if devInfo, ok := authRaw["deviceInfo"].(map[string]any); ok {
		if devID := hostenv.FirstString(devInfo, "DeviceID"); devID != "" {
			return devID
		}
	}
	for k := range root {
		if strings.HasPrefix(k, DeviceKeyStoragePrefix) {
			return strings.TrimPrefix(k, DeviceKeyStoragePrefix)
		}
	}
	return ""
}

func updateStorageUserTag(root map[string]any, spec VariantSpec, userID, userTagRaw string) {
	tagMap := map[string]string{}
	if rawUT, ok := root[UserTagStorageKey].(string); ok {
		if dec := DecodeUserTagMap(rawUT); dec != nil {
			tagMap = dec
		}
	}
	tagVal := "row"
	if spec.IsCN {
		tagVal = "cn"
	}
	if userTagRaw != "" {
		if dec := DecodeUserTagMap(userTagRaw); dec != nil && dec[userID] != "" {
			tagVal = dec[userID]
		} else if !strings.Contains(userTagRaw, "{") && len(userTagRaw) < 32 {
			tagVal = strings.ToLower(strings.TrimSpace(userTagRaw))
		}
	}
	tagMap[userID] = tagVal
	if encUT, e := EncodeCipherJSON(tagMap); e == nil {
		root[UserTagStorageKey] = encUT
	}
}
