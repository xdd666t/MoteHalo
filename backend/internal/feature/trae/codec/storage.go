package codec

import (
	"encoding/json"
	"errors"
	"os"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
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
		return UpsertInput{}, errors.New(i18n.T("trae.invalidStorageJSON"))
	}
	authKey := ""
	for k := range root {
		if IsUserAuthKey(k) {
			authKey = k
			break
		}
	}
	if authKey == "" {
		return UpsertInput{}, errors.New(i18n.T("trae.storageMissingAuth"))
	}
	providerID := strings.TrimPrefix(authKey, AuthStoragePrefix)
	authRaw := ParseStorageObject(root[authKey])
	if authRaw == nil {
		return UpsertInput{}, errors.New(i18n.T("trae.decodeStorageAuthFailed"))
	}
	serverRaw := ParseStorageObject(root[ServerStoragePrefix+providerID])
	entRaw := ParseStorageObject(root[EntitlementStoragePrefix+providerID])
	accessTok := hostenv.FirstString(authRaw, "token", "accessToken", "access_token")
	if accessTok == "" {
		return UpsertInput{}, errors.New(i18n.T("trae.localCredMissingAccessToken"))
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

type AuxStorageInput struct {
	ProviderID, UserID, UserTagRaw           string
	DeviceKeyPair, EntitlementRaw, ServerRaw string
	Spec                                     VariantSpec
}

func AttachStorageAuxFields(root map[string]any, in AuxStorageInput, authRaw map[string]any) {
	dkRaw := resolveDeviceKeyPairForInject(in.DeviceKeyPair, authRaw)
	if dkRaw != nil {
		if devID := resolveDeviceID(authRaw, ParseJSONStr(in.ServerRaw), root); devID != "" {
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
	if serverRaw := ParseJSONStr(in.ServerRaw); ShouldWriteServerDataForInject(serverRaw) {
		if b, e := json.Marshal(serverRaw); e == nil {
			root[ServerStoragePrefix+in.ProviderID] = string(b)
		}
	}
	updateStorageUserTag(root, in.Spec, in.UserID, in.UserTagRaw, authRaw, ParseJSONStr(in.ServerRaw))
}

func resolveDeviceKeyPairForInject(explicit string, authRaw map[string]any) map[string]any {
	rawField := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
		return ""
	}
	normalize := func(m map[string]any) map[string]any {
		if m == nil {
			return nil
		}
		priv, pub := rawField(m, "privateKeyPEM", "private_key_pem"), rawField(m, "publicKeyPEM", "public_key_pem")
		if priv == "" || pub == "" {
			return nil
		}
		return map[string]any{"privateKeyPEM": priv, "publicKeyPEM": pub}
	}
	if m := normalize(ParseJSONStr(explicit)); m != nil {
		return m
	}
	if sub, ok := authRaw["deviceKeyPair"].(map[string]any); ok {
		if m := normalize(sub); m != nil {
			return m
		}
	}
	return normalize(authRaw)
}

func resolveDeviceID(authRaw, serverRaw, root map[string]any) string {
	roots := []map[string]any{authRaw, serverRaw}
	cand := pickMultiString(roots,
		[]string{"deviceInfo", "DeviceID"}, []string{"deviceInfo", "deviceId"},
		[]string{"DeviceID"}, []string{"deviceId"}, []string{"device_id"},
		[]string{"callbackQuery", "device_id"}, []string{"callbackQuery", "x_device_id"},
	)
	if IsValidNumericDeviceID(cand) {
		return cand
	}
	if existing := findDeviceIDInStorage(root); existing != "" {
		return existing
	}
	if cand != "" && cand != "0" {
		return cand
	}
	for k := range root {
		if strings.HasPrefix(k, DeviceKeyStoragePrefix) {
			if d := strings.TrimSpace(strings.TrimPrefix(k, DeviceKeyStoragePrefix)); d != "" && d != "0" {
				return d
			}
		}
	}
	return ""
}

func updateStorageUserTag(root map[string]any, spec VariantSpec, userID, userTagRaw string, authRaw, serverRaw map[string]any) {
	tagMap := map[string]string{}
	if rawUT, ok := root[UserTagStorageKey].(string); ok {
		if dec := DecodeUserTagMap(rawUT); dec != nil {
			tagMap = dec
		}
	}
	uid := strings.TrimSpace(userID)
	if uid != "" {
		tagMap[uid] = ResolveUserTagForInject(spec, uid, userTagRaw, authRaw, serverRaw)
	}
	if len(tagMap) > 0 {
		if encUT, e := EncodeCipherJSON(tagMap); e == nil {
			root[UserTagStorageKey] = encUT
		}
		return
	}
	if raw := strings.TrimSpace(userTagRaw); raw != "" {
		root[UserTagStorageKey] = raw
	}
}
