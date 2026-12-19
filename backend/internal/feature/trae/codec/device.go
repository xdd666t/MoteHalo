package codec

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

const (
	RefreshWindowMs   = 24 * 60 * 60 * 1000
	DefaultIDEVersion = "3.5.66"
)

// DetectProductAuthClientID 从已安装的 Trae product.json 读取官方 authClientId。
func DetectProductAuthClientID(exePath string, spec VariantSpec) string {
	if strings.TrimSpace(exePath) == "" {
		return ""
	}
	prod := readTraeProductJSON(exePath)
	if prod == nil {
		return ""
	}
	icubeApp, _ := prod["iCubeApp"].(map[string]any)
	authCfg, _ := icubeApp["authConfig"].(map[string]any)
	group := "TRAE"
	if spec.IsSolo {
		group = "SOLO"
	}
	entries, _ := authCfg[group].(map[string]any)
	if len(entries) == 0 {
		return ""
	}
	if q := strings.ToLower(strings.TrimSpace(hostenv.FirstString(prod, "quality"))); q != "" {
		if v := strings.TrimSpace(hostenv.FirstString(entries, q)); v != "" {
			return v
		}
	}
	if v := strings.TrimSpace(hostenv.FirstString(entries, "stable")); v != "" {
		return v
	}
	for _, raw := range entries {
		if s, ok := raw.(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// ShouldRefreshTokenByOfficialWindow 按 Trae 官方刷新窗口（≤24h、已过 2/3 生命周期或缺少过期时间）判断是否应提前续期。
func ShouldRefreshTokenByOfficialWindow(accessToken string, expiresAtMs int64, authRaw, serverRaw, profileRaw map[string]any, nowMs int64) bool {
	if strings.TrimSpace(accessToken) == "" {
		return false
	}
	roots := []map[string]any{authRaw, serverRaw, profileRaw}
	expMs := resolveTimestampMsField(expiresAtMs, roots,
		[]string{"expiredAt"}, []string{"expiresAt"},
		[]string{"exchangeResponse", "Result", "TokenExpireAt"}, []string{"Result", "TokenExpireAt"},
	)
	if expMs <= 0 {
		return true
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	remaining := expMs - nowMs
	if remaining <= RefreshWindowMs {
		return true
	}
	relMs := resolveTimestampMsField(0, roots,
		[]string{"tokenReleaseAt"}, []string{"exchangeResponse", "Result", "TokenReleaseAt"},
		[]string{"Result", "TokenReleaseAt"},
	)
	return relMs > 0 && expMs > relMs && (expMs-relMs)/3 > remaining
}

// MergeExchangeIntoAuthRaw 将 ExchangeToken 响应的最新令牌与时间戳合并进 authRaw。
func MergeExchangeIntoAuthRaw(rawJSON string, resp map[string]any, accessTok, refreshTok string, expiresAtMs int64) string {
	obj := cloneMap(ParseJSONStr(rawJSON))
	if resp != nil {
		obj["exchangeResponse"] = resp
	}
	obj["token"] = accessTok
	obj["accessToken"] = accessTok
	if strings.TrimSpace(refreshTok) != "" {
		obj["refreshToken"] = strings.TrimSpace(refreshTok)
	}
	respRoots := []map[string]any{resp}
	if exp := resolveISOField(expiresAtMs, respRoots, []string{"expiredAt"}, []string{"expiresAt"}, []string{"TokenExpireAt"}, []string{"Result", "TokenExpireAt"}); exp != "" {
		obj["expiredAt"] = exp
	}
	if refExp := resolveISOField(0, respRoots, []string{"refreshExpiredAt"}, []string{"RefreshExpireAt"}, []string{"Result", "RefreshExpireAt"}); refExp != "" {
		obj["refreshExpiredAt"] = refExp
	}
	if rel := resolveISOField(0, respRoots, []string{"tokenReleaseAt"}, []string{"TokenReleaseAt"}, []string{"Result", "TokenReleaseAt"}); rel != "" {
		obj["tokenReleaseAt"] = rel
	} else {
		obj["tokenReleaseAt"] = time.Now().UTC().Format(timeFormatISO)
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return rawJSON
	}
	return string(b)
}

// ResolveOAuthDeviceIdentity 优先复用本机 Trae storage.json 中的真实 machineId 与 deviceId；缺失时按官方形态生成。
func ResolveOAuthDeviceIdentity(storagePath string, isCN bool) (machineID, deviceID string) {
	if raw, err := os.ReadFile(storagePath); err == nil {
		var root map[string]any
		if json.Unmarshal(raw, &root) == nil && root != nil {
			machineID = hostenv.FirstString(root, "telemetry.machineId", "machine_id", "x_machine_id")
			deviceID = findDeviceIDInStorage(root)
		}
	}
	if machineID == "" {
		machineID = GenerateServiceMachineID(isCN)
	}
	if deviceID == "" {
		deviceID = GenerateServiceDeviceID(isCN)
	}
	return machineID, deviceID
}

func findDeviceIDInStorage(root map[string]any) string {
	cand := hostenv.FirstString(root, "device_id", "deviceId", "x_device_id", "iCubeDeviceId", "iCubeDeviceID", "icube.device_id")
	if IsValidNumericDeviceID(cand) {
		return cand
	}
	for k := range root {
		if !strings.HasPrefix(k, DeviceKeyStoragePrefix) {
			continue
		}
		if d := strings.TrimSpace(strings.TrimPrefix(k, DeviceKeyStoragePrefix)); IsValidNumericDeviceID(d) {
			return d
		}
	}
	return ""
}

// IsValidNumericDeviceID 校验 Trae 客户端数字设备 ID（8–24 位纯数字，排除历史占位 "0"）。
func IsValidNumericDeviceID(v string) bool {
	s := strings.TrimSpace(v)
	if len(s) < 8 || len(s) > 24 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// GenerateServiceDeviceID 按官方客户端形态生成数字设备 ID（CN 15 位 / 国际 19 位）。
func GenerateServiceDeviceID(isCN bool) string {
	length := 19
	if isCN {
		length = 15
	}
	var b strings.Builder
	b.Grow(length)
	first, _ := rand.Int(rand.Reader, big.NewInt(9))
	b.WriteByte(byte('1' + first.Int64()))
	for i := 1; i < length; i++ {
		d, _ := rand.Int(rand.Reader, big.NewInt(10))
		b.WriteByte(byte('0' + d.Int64()))
	}
	return b.String()
}

// GenerateServiceMachineID 按官方客户端形态生成十六进制机器 ID（CN 64 hex / 国际 32 hex）。
func GenerateServiceMachineID(isCN bool) string {
	n := 16
	if isCN {
		n = 32
	}
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

// ResolveExecutableBasename 提取可执行路径文件名（用于 StopClient 精准匹配变体进程）。
func ResolveExecutableBasename(exePath string) string {
	p := strings.TrimSpace(exePath)
	if p == "" {
		return ""
	}
	return filepath.Base(p)
}

// BuildOAuthVerificationURI 构造 Trae 官方桌面端 OAuth 授权跳转地址。
func BuildOAuthVerificationURI(spec VariantSpec, loginHost, authPath, traceID, callbackURL, machineID, deviceID, codeChallenge string) (string, error) {
	base := strings.TrimSpace(spi.NonEmptyOr(loginHost, spec.DefaultHost))
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		base = "https://" + strings.TrimLeft(base, "/")
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	u.Path = authPath
	osType, brand := "windows", "PC"
	if runtime.GOOS == "darwin" {
		osType, brand = "mac", "Apple"
	} else if runtime.GOOS == "linux" {
		osType, brand = "linux", "Linux"
	}
	pairs := [][3]string{
		{"login_version", "1", "0"}, {"auth_from", spec.AuthFrom, "0"}, {"login_channel", "native_ide", "0"},
		{"plugin_version", "local", "1"}, {"auth_type", "local", "0"}, {"client_id", spec.ClientID, "0"},
		{"redirect", "0", "0"}, {"login_trace_id", traceID, "1"}, {"auth_callback_url", callbackURL, "0"},
		{"machine_id", machineID, "1"}, {"device_id", deviceID, "1"}, {"x_device_id", deviceID, "1"},
		{"x_machine_id", machineID, "1"}, {"x_device_brand", brand, "1"}, {"x_device_type", osType, "1"},
		{"x_os_version", runtime.GOOS, "1"}, {"x_env", "prod", "1"}, {"x_app_version", DefaultIDEVersion, "1"},
		{"x_app_type", "stable", "1"}, {"code_challenge", codeChallenge, "1"}, {"code_challenge_method", "S256", "0"},
	}
	if spec.IsSolo {
		pairs = append(pairs, [3]string{"hide_saas_login", "true", "0"})
	}
	var q strings.Builder
	for i, pr := range pairs {
		if i > 0 {
			q.WriteByte('&')
		}
		q.WriteString(pr[0])
		q.WriteByte('=')
		if pr[2] == "1" {
			q.WriteString(url.QueryEscape(pr[1]))
		} else {
			q.WriteString(pr[1])
		}
	}
	u.RawQuery = q.String()
	return u.String(), nil
}

// ExtractCallbackAuthCode 从回调 query 中解析 authCode 或嵌套 authCodeInfo。
func ExtractCallbackAuthCode(q url.Values) string {
	if code := FirstQueryVal(q, "authCode", "auth_code", "AuthCode", "code"); code != "" {
		return code
	}
	if info := FirstQueryVal(q, "authCodeInfo", "auth_code_info"); info != "" {
		var obj map[string]any
		if json.Unmarshal([]byte(info), &obj) == nil && obj != nil {
			return hostenv.FirstString(obj, "AuthCode", "authCode", "auth_code", "code")
		}
	}
	return ""
}

// FirstQueryVal 返回 query 中首个非空参数值。
func FirstQueryVal(q url.Values, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(q.Get(k)); v != "" {
			return v
		}
	}
	return ""
}

// FlattenQueryMap 将 OAuth 回调 query 扁平化为首值映射，供注入时保留 callbackQuery 上下文。
func FlattenQueryMap(q url.Values) map[string]string {
	out := make(map[string]string, len(q))
	for k, vals := range q {
		if len(vals) > 0 && strings.TrimSpace(vals[0]) != "" {
			out[k] = strings.TrimSpace(vals[0])
		}
	}
	return out
}

// NormalizeRegion 归一化 Trae 区域标识（cn / sg / us / usttp）。
func NormalizeRegion(raw string) string {
	return normalizeLoginRegionCode(raw)
}
