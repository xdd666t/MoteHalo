package codec

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/qoder/locales"
)

const (
	ChannelCN                = "qoder_cn"
	ChannelGlobal            = "qoder"
	CNWebsite                = "https://qoder.cn"
	GlobalWebsite            = "https://qoder.com"
	CNOpenAPI                = "https://openapi.qoder.com.cn"
	GlobalOpenAPI            = "https://openapi.qoder.sh"
	CNClientID               = "732aef47-9cf2-46a2-95fe-4cebb5d0d1fa"
	IDERedirectURI           = "qoder-ide://aicoding.aicoding-agent/login-success"
	DesktopRedirectURI       = "qoder://aicoding.aicoding-agent/login-success"
	PlatformMismatchErr      = "QODER_PLATFORM_MISMATCH"
	SentinelExpiresAtMs      = int64(253402214400000) // 9999-12-31T00:00:00Z
	CNMacIDEBundleID         = "com.aliyun.lingma.ide"
	GLMacIDEBundleID         = "com.qoder.ide"
)

var plistBundleIDRe = regexp.MustCompile(`(?s)<key>\s*CFBundleIdentifier\s*</key>\s*<string>\s*([^<\s]+)\s*</string>`)

func NormalizeChannel(ch string) string {
	switch strings.ToLower(strings.TrimSpace(ch)) {
	case ChannelGlobal, "global", "intl", "international":
		return ChannelGlobal
	default:
		return ChannelCN
	}
}

type ChannelSpec struct {
	Channel          string
	DisplayName      string
	Website          string
	OpenAPIBase      string
	DesktopDir       string
	IDEDataDir       string
	CLIDir           string
	Marker           string
	IDELoginSource   string
	SupportsIDE      bool
	WindowsExes      []string
	MacAppFilters    []string
	SafeStorageHints []string
	IsCN             bool
}

func SpecForChannel(ch string) ChannelSpec {
	if NormalizeChannel(ch) == ChannelCN {
		return ChannelSpec{
			Channel: ChannelCN, DisplayName: "Qoder CN", Website: CNWebsite,
			OpenAPIBase: CNOpenAPI, DesktopDir: "com.qodercn.app.stable",
			IDEDataDir: "QoderCN", CLIDir: ".qoder-cn", Marker: "qoder_cn", IDELoginSource: "qodercn", SupportsIDE: true,
			WindowsExes:      []string{"Qoder CN.exe", "QoderCN.exe", "Qoder CN IDE.exe"},
			MacAppFilters:    []string{"Qoder CN.app/", "QoderCN.app/", "Qoder CN IDE.app/"},
			SafeStorageHints: []string{"QoderCN", "Qoder CN"},
			IsCN:             true,
		}
	}
	return ChannelSpec{
		Channel: ChannelGlobal, DisplayName: "Qoder", Website: GlobalWebsite,
		OpenAPIBase: GlobalOpenAPI, DesktopDir: "com.qoder.app.stable",
		IDEDataDir: "Qoder", CLIDir: ".qoder", Marker: "qoder", IDELoginSource: "qoder", SupportsIDE: true,
		WindowsExes:      []string{"Qoder.exe", "Qoder Work.exe"},
		MacAppFilters:    []string{"Qoder.app/", "Qoder Work.app/"},
		SafeStorageHints: []string{"Qoder", "Qoder Work"},
		IsCN:             false,
	}
}

func NormalizeLoginMarker(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "qoder_cn", "qodercn", "dedicated_qodercn":
		return ChannelCN
	case "qoder":
		return ChannelGlobal
	default:
		return ""
	}
}

func ValidateChannelMarker(info, plan map[string]any, expectedChannel string) error {
	expected := NormalizeChannel(expectedChannel)
	mInfo := NormalizeLoginMarker(hostenv.FirstString(info, "login_source"))
	mPlan := NormalizeLoginMarker(hostenv.FirstString(plan, "login_source"))
	if mInfo != "" && mPlan != "" && mInfo != mPlan {
		return errors.New(PlatformMismatchErr)
	}
	marker := spi.NonEmptyOr(mInfo, mPlan)
	if marker == "" {
		return nil
	}
	if marker != expected {
		return errors.New(PlatformMismatchErr)
	}
	return nil
}

func DetectChannelFromMaps(hint string, info, plan map[string]any) string {
	mInfo := NormalizeLoginMarker(hostenv.FirstString(info, "login_source"))
	mPlan := NormalizeLoginMarker(hostenv.FirstString(plan, "login_source"))
	if marker := spi.NonEmptyOr(mInfo, mPlan); marker != "" {
		return marker
	}
	return NormalizeChannel(hint)
}

func BuildSignInURL(ch, nonce, challenge string) string {
	spec := SpecForChannel(ch)
	if spec.IsCN {
		cb, _ := url.Parse(spec.Website + "/device/selectAccounts")
		q := cb.Query()
		q.Set("nonce", nonce)
		q.Set("challenge", challenge)
		q.Set("challenge_method", "S256")
		q.Set("client_id", CNClientID)
		cb.RawQuery = q.Encode()

		u, _ := url.Parse(spec.Website + "/users/sign-in")
		sq := u.Query()
		sq.Set("biz_variant", "qoder")
		sq.Set("oauth_callback", cb.String())
		u.RawQuery = sq.Encode()
		return u.String()
	}
	u, _ := url.Parse(spec.Website + "/device/selectAccounts")
	q := u.Query()
	q.Set("nonce", nonce)
	q.Set("challenge", challenge)
	q.Set("challenge_method", "S256")
	q.Set("redirect_uri", IDERedirectURI)
	u.RawQuery = q.Encode()
	return u.String()
}

func ClassifyUserStatus(userStatus map[string]any) (banned bool, reason string) {
	if userStatus == nil {
		return false, ""
	}
	if authSt, ok := hostenv.JSONInt64Field(userStatus, "authStatus", "auth_status"); ok {
		switch authSt {
		case 3:
			return true, i18n.T("qoder.bannedAuth3")
		case 6:
			return true, i18n.T("qoder.restrictedAuth6")
		case 7:
			return true, i18n.T("qoder.frozenAuth7")
		}
	}
	if wlSt, ok := hostenv.JSONInt64Field(userStatus, "whitelistStatus", "whitelist_status"); ok {
		switch wlSt {
		case 5:
			return true, i18n.T("qoder.whitelistRevoked5")
		case 6:
			return true, i18n.T("qoder.whitelistRestricted6")
		case 7:
			return true, i18n.T("qoder.whitelistExpired7")
		}
	}
	return false, ""
}

func ReadMacBundleID(appBundle string) string {
	raw, err := os.ReadFile(filepath.Join(appBundle, "Contents", "Info.plist"))
	if err != nil {
		return ""
	}
	m := plistBundleIDRe.FindSubmatch(raw)
	if len(m) != 2 {
		return ""
	}
	return strings.TrimSpace(string(m[1]))
}

func ResolvePortableOrDefaultIDEDataRoot(ch, exePath string, host spi.HostServices) string {
	spec := SpecForChannel(ch)
	isolated := host == nil || host.IsolatedHost()
	if portable := ResolvePortableUserData(exePath, isolated); portable != "" {
		return portable
	}
	if !isolated {
		if envAppData := strings.TrimSpace(os.Getenv("VSCODE_APPDATA")); envAppData != "" {
			return filepath.Join(envAppData, spec.IDEDataDir)
		}
	}
	if host == nil {
		return spec.IDEDataDir
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(host.HomeDir(), "Library", "Application Support", spec.IDEDataDir)
	case "linux":
		return filepath.Join(host.HomeDir(), ".config", spec.IDEDataDir)
	default:
		return filepath.Join(host.AppDataDir(), spec.IDEDataDir)
	}
}

func ResolvePortableUserData(exePath string, isolated bool) string {
	var portableDir string
	if !isolated {
		if envPort := strings.TrimSpace(os.Getenv("VSCODE_PORTABLE")); envPort != "" {
			portableDir = envPort
		}
	}
	var prodPath string
	if trimmedExe := strings.TrimSpace(exePath); trimmedExe != "" {
		if strings.HasSuffix(strings.ToLower(trimmedExe), ".app") {
			prodPath = filepath.Join(trimmedExe, "Contents", "Resources", "app", "product.json")
			if portableDir == "" {
				portableDir = filepath.Join(filepath.Dir(trimmedExe), "qoder-portable-data")
			}
		} else {
			installDir := filepath.Dir(trimmedExe)
			prodPath = filepath.Join(installDir, "resources", "app", "product.json")
			if portableDir == "" {
				portableDir = filepath.Join(installDir, "data")
			}
		}
	}
	if portableDir == "" {
		return ""
	}
	st, err := os.Stat(portableDir)
	if err != nil || !st.IsDir() {
		return ""
	}
	if prodPath != "" && productJSONHasTarget(prodPath) {
		return ""
	}
	return filepath.Join(portableDir, "user-data")
}

func productJSONHasTarget(prodPath string) bool {
	raw, err := os.ReadFile(prodPath)
	if err != nil {
		return false
	}
	var prod map[string]any
	if json.Unmarshal(raw, &prod) != nil || prod == nil {
		return false
	}
	_, hasTarget := prod["target"]
	return hasTarget
}
