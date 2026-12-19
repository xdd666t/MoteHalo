package wxide

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

const (
	APIEndpoint       = "https://copilot.tencent.com"
	EnvQRAppID        = "MOTEHALO_WXIDE_QR_APP_ID"
	QRAppIDCacheKey   = "wxide_qr_appid_v1"
	DevtoolsRedirect  = "https://mp.weixin.qq.com/debug/cgi-bin/webdebugger/qrcode"
	ServiceWechat     = "https://servicewechat.com"
	PluginID          = "undefined"
	DevtoolsClientVer = "2022611272"
	MaxQRImageBytes   = 512 * 1024
)

var (
	reQRAppID      = regexp.MustCompile(`^wx[0-9a-f]{16}$`)
	reQRConnectURL = regexp.MustCompile(`open\.weixin\.qq\.com/connect/qrconnect[^"'\s<>]*?appid=(wx[0-9a-f]{16})`)
)

func NormalizeQRAppID(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	if reQRAppID.MatchString(v) {
		return v
	}
	return ""
}

func ProbeLocalWeChatDevtoolsQRAppID(host spi.HostServices) string {
	var roots []string
	switch runtime.GOOS {
	case "darwin":
		roots = []string{"/Applications/wechatwebdevtools.app/Contents/Resources/package.nw"}
	case "windows":
		if host != nil && host.LocalAppDir() != "" {
			roots = append(roots, filepath.Join(host.LocalAppDir(), "微信开发者工具"))
		}
		if host == nil || !host.IsolatedHost() {
			for _, envKey := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
				if base := strings.TrimSpace(os.Getenv(envKey)); base != "" {
					roots = append(roots,
						filepath.Join(base, "Tencent", "微信web开发者工具", "code", "package.nw"),
						filepath.Join(base, "Tencent", "微信开发者工具", "code", "package.nw"),
					)
				}
			}
		}
	}
	for _, root := range roots {
		if id := ScanDirForQRAppID(root, 0); id != "" {
			return id
		}
	}
	return ""
}

func ScanDirForQRAppID(dir string, depth int) string {
	if depth > 4 || strings.TrimSpace(dir) == "" {
		return ""
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		full := filepath.Join(dir, e.Name())
		if e.IsDir() {
			name := strings.ToLower(e.Name())
			if name == "node_modules" || name == ".git" {
				continue
			}
			if found := ScanDirForQRAppID(full, depth+1); found != "" {
				return found
			}
			continue
		}
		if id := scanFileForQRAppID(full, e); id != "" {
			return id
		}
	}
	return ""
}

func scanFileForQRAppID(full string, e os.DirEntry) string {
	ext := strings.ToLower(filepath.Ext(e.Name()))
	if ext != ".js" && ext != ".mjs" && ext != ".cjs" && ext != ".json" && ext != ".html" {
		return ""
	}
	info, err := e.Info()
	if err != nil || info.Size() <= 0 || info.Size() > 8*1024*1024 {
		return ""
	}
	raw, err := os.ReadFile(full)
	if err != nil {
		return ""
	}
	if m := reQRConnectURL.FindSubmatch(raw); len(m) == 2 {
		return NormalizeQRAppID(string(m[1]))
	}
	return ""
}

func QRConnectPageURL(appID string) string {
	q := url.Values{}
	q.Set("appid", appID)
	q.Set("redirect_uri", DevtoolsRedirect)
	q.Set("response_type", "code")
	q.Set("state", "login")
	q.Set("scope", "snsapi_login")
	return "https://open.weixin.qq.com/connect/qrconnect?" + q.Encode()
}

func ExtractLoginUUID(pageHTML string) string {
	const marker = "uuid="
	idx := strings.Index(pageHTML, marker)
	if idx < 0 {
		return ""
	}
	rest := pageHTML[idx+len(marker):]
	var sb strings.Builder
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			sb.WriteByte(c)
		} else {
			break
		}
	}
	if sb.Len() < 6 {
		return ""
	}
	return sb.String()
}

func ParseLoginPoll(body string) (errCode int64, wxCode string) {
	if _, after, ok := strings.Cut(body, "wx_errcode="); ok {
		var digits strings.Builder
		for i := 0; i < len(after); i++ {
			if after[i] >= '0' && after[i] <= '9' {
				digits.WriteByte(after[i])
			} else {
				break
			}
		}
		if v, err := strconv.ParseInt(digits.String(), 10, 64); err == nil {
			errCode = v
		}
	}
	if _, after, ok := strings.Cut(body, "wx_code='"); ok {
		if code, _, ok2 := strings.Cut(after, "'"); ok2 {
			wxCode = code
		}
	}
	return errCode, wxCode
}

func ResolveAppID(sandbox, member map[string]any) (string, error) {
	if sandbox != nil {
		if id := strings.TrimSpace(hostenv.FirstString(sandbox, "appid")); id != "" {
			return id, nil
		}
	}
	if id := findMemberAppID(member); id != "" {
		return id, nil
	}
	return "", errors.New("该微信名下没有可用的开发者工具 appid（getsandbox 与 getweappmember 均为空）")
}

func findMemberAppID(member map[string]any) string {
	if member == nil {
		return ""
	}
	list, ok := member["appinfo_list"].([]any)
	if !ok {
		return ""
	}
	for _, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		if id := strings.TrimSpace(hostenv.FirstString(m, "appid")); id != "" {
			return id
		}
	}
	return ""
}

func ExtractTmpCode(body map[string]any) (string, error) {
	ret := int64(-1)
	if baseResp, ok := body["base_resp"].(map[string]any); ok {
		if v, ok2 := hostenv.JSONInt64Field(baseResp, "ret"); ok2 {
			ret = v
		}
	}
	if ret != 0 {
		return "", fmt.Errorf("gitgentmpcode 失败 (ret=%d)", ret)
	}
	tc := strings.TrimSpace(hostenv.FirstString(body, "tmpcode"))
	if tc == "" {
		return "", fmt.Errorf("gitgentmpcode 响应缺少 tmpcode (ret=%d)", ret)
	}
	return tc, nil
}

func ExtractExchangeData(body map[string]any) (map[string]any, error) {
	code := int64(-1)
	if v, ok := hostenv.JSONInt64Field(body, "code"); ok {
		code = v
	}
	if code != 0 && code != 200 {
		return nil, fmt.Errorf("兑换微信扫码匿名号 token 失败 (code=%d)", code)
	}
	data, ok := body["data"].(map[string]any)
	if !ok || data == nil {
		return nil, fmt.Errorf("兑换响应缺少 data (code=%d)", code)
	}
	return data, nil
}
