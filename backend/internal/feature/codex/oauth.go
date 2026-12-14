package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/oauth"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/logging"
	"mote/backend/internal/feature/codex/proto"
)

const (
	envOAuthClientID      = "MOTE_CODEX_OAUTH_CLIENT_ID"
	oauthScopes           = "openid profile email offline_access api.connectors.read api.connectors.invoke"
	oauthOriginator       = "Codex Desktop"
	defaultClientVer      = "26.1.0"
	webReferer            = "https://chatgpt.com/"
	webUserAgent          = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0.0.0 Safari/537.36"
	oauthCallbackPort     = 1455
	oauthFallbackPort     = 1457
	oauthScanChunkBytes   = 1024 * 1024
	oauthScanOverlapBytes = 512
)

var reCodexClientID = regexp.MustCompile(`app_[A-Za-z0-9]{24}`)

type tokenBundle struct {
	IDToken      string
	AccessToken  string
	RefreshToken string
}

type pendingOAuth struct {
	LoginID         string
	State           string
	CodeVerifier    string
	RedirectURI     string
	ReauthAccountID string
	ExpiresAt       int64
}

func (p *Plugin) desktopUserAgent(ctx context.Context) string {
	ver := defaultClientVer
	if p.svc.Host != nil && !p.svc.Host.IsolatedHost() && p.svc.Store != nil {
		gs := p.svc.Store.GetGlobalSettings(ctx)
		if t := p.ResolveExecutable(gs.CustomClientPaths); strings.TrimSpace(t.Version) != "" {
			ver = strings.TrimSpace(t.Version)
		}
	}
	osLabel := runtime.GOOS
	switch runtime.GOOS {
	case "windows":
		osLabel = "Windows 11"
	case "darwin":
		osLabel = "Mac OS"
	case "linux":
		osLabel = "Linux"
	}
	archLabel := runtime.GOARCH
	if archLabel == "amd64" {
		archLabel = "x86_64"
	}
	return fmt.Sprintf("%s/%s (%s; %s)", oauthOriginator, ver, osLabel, archLabel)
}

func (p *Plugin) applyAuthHeaders(ctx context.Context, req *http.Request) {
	req.Header.Set("User-Agent", p.desktopUserAgent(ctx))
	req.Header.Set("originator", oauthOriginator)
}

func (p *Plugin) resolveOAuthClientID(ctx context.Context, hintIDToken ...string) (string, error) {
	if cid := strings.TrimSpace(p.OAuthClientID); cid != "" {
		return cid, nil
	}
	if p.svc.Host != nil && !p.svc.Host.IsolatedHost() {
		if cid := strings.TrimSpace(os.Getenv(envOAuthClientID)); cid != "" {
			return cid, nil
		}
	}
	if p.svc.Host != nil {
		var sec struct {
			ClientID    string `json:"client_id"`
			ClientIDAlt string `json:"clientId"`
		}
		if oauth.ReadExternalOAuthClientsSection(p.svc.Host.Paths().DataDir, PlatformID, &sec) {
			if c := spi.NonEmptyOr(sec.ClientID, sec.ClientIDAlt); c != "" {
				return c, nil
			}
		}
	}
	for _, h := range hintIDToken {
		if cid := extractClientIDFromJWT(h); cid != "" {
			return cid, nil
		}
	}
	hint := ""
	if len(hintIDToken) > 0 {
		hint = hintIDToken[0]
	}
	if cid := p.discoverClientIDFromLocal(ctx, hint); cid != "" {
		return cid, nil
	}
	return defaultCodexPublicClientID, nil
}

func (p *Plugin) StartOAuth(ctx context.Context, req spi.StartOAuthReq) (spi.OAuthSessionView, error) {
	return p.startBrowserOAuth(ctx, req.ReauthAccountID)
}

func (p *Plugin) SubmitOAuthCallback(ctx context.Context, loginID, callbackURL string) error {
	parsed, err := url.Parse(strings.TrimSpace(callbackURL))
	if err != nil {
		return fmt.Errorf("回调链接格式无效: %w", err)
	}
	if parsed.Path != "/auth/callback" {
		return errors.New("回调链接路径必须为 /auth/callback")
	}
	_, err = p.handleCallbackQuery(ctx, loginID, parsed.Query())
	return err
}

func (p *Plugin) ClearPendingOAuth() {
	p.oauthMu.Lock()
	p.pending = nil
	p.oauthMu.Unlock()
}

func (p *Plugin) startBrowserOAuth(ctx context.Context, reauthAccountID string) (spi.OAuthSessionView, error) {
	clientID, err := p.resolveOAuthClientID(ctx)
	if err != nil {
		return spi.OAuthSessionView{}, err
	}
	loginID := "codex_oauth_" + spi.RandomHex(6)
	state := oauth.RandomBase64URL(24)
	verifier := oauth.RandomBase64URL(32)
	challenge := oauth.PKCEChallenge(verifier)
	port := oauthCallbackPort
	listener, bindErr := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if bindErr != nil {
		if alt, altErr := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", oauthFallbackPort)); altErr == nil {
			listener, bindErr, port = alt, nil, oauthFallbackPort
		}
	}
	redirectURI := fmt.Sprintf("http://localhost:%d/auth/callback", port)

	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", oauthScopes)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	q.Set("state", state)
	q.Set("id_token_add_organizations", "true")
	q.Set("codex_cli_simplified_flow", "true")
	q.Set("originator", oauthOriginator)
	authURL := strings.TrimRight(p.AuthBaseURL, "/") + "/oauth/authorize?" + q.Encode()

	expiresAt := time.Now().Add(5 * time.Minute).UnixMilli()
	hint := "完成浏览器授权后会自动回到 Mote；若未自动跳转，可复制地址栏回调链接粘贴至下方。"
	if bindErr != nil {
		hint = fmt.Sprintf("本地端口 %d/%d 均被占用，请完成浏览器授权后复制回调链接粘贴至下方。", oauthCallbackPort, oauthFallbackPort)
	}
	view := spi.OAuthSessionView{
		Platform: PlatformID, Mode: "browser", LoginID: loginID, AuthURL: authURL,
		CallbackHint: hint, ReauthAccountID: strings.TrimSpace(reauthAccountID),
		Status: "pending", ExpiresAt: expiresAt,
	}
	sessCtx := p.svc.OAuth.Begin(p.svc.Events.BackgroundContext(), view)
	p.oauthMu.Lock()
	p.pending = &pendingOAuth{
		LoginID: loginID, State: state, CodeVerifier: verifier, RedirectURI: redirectURI,
		ReauthAccountID: strings.TrimSpace(reauthAccountID), ExpiresAt: expiresAt,
	}
	p.oauthMu.Unlock()
	if listener != nil {
		oauth.SpawnLoopbackListener(p.svc.Events.BackgroundWG(), sessCtx, listener, "/auth/callback", func(reqURL *url.URL) (string, error) {
			return p.handleCallbackQuery(sessCtx, loginID, reqURL.Query())
		})
	}
	return view, nil
}

func (p *Plugin) handleCallbackQuery(ctx context.Context, loginID string, q url.Values) (string, error) {
	if errParam := strings.TrimSpace(q.Get("error")); errParam != "" {
		msg := strings.TrimSpace(fmt.Sprintf("授权被拒绝: %s %s", errParam, strings.TrimSpace(q.Get("error_description"))))
		p.svc.OAuth.Finish(loginID, "failed", msg)
		return "", errors.New(msg)
	}
	code, gotState := strings.TrimSpace(q.Get("code")), strings.TrimSpace(q.Get("state"))
	if code == "" || gotState == "" {
		return "", errors.New("回调缺少 code 或 state 参数")
	}
	p.oauthMu.Lock()
	pending := p.pending
	p.oauthMu.Unlock()
	if pending == nil || pending.LoginID != loginID {
		return "", errors.New("OAuth 会话已失效，请重新发起")
	}
	if gotState != pending.State {
		return "", errors.New("回调 state 校验失败")
	}
	tokens, err := p.exchangeCode(ctx, code, pending.CodeVerifier, pending.RedirectURI)
	if err != nil {
		p.svc.OAuth.Finish(loginID, "failed", logging.RedactSecrets(err.Error()))
		return "", err
	}
	cmd := p.buildOAuthUpsertCmd(tokens, "", pending.ReauthAccountID)
	acc, _, err := p.svc.Store.UpsertAccount(ctx, cmd)
	if err != nil {
		p.svc.OAuth.Finish(loginID, "failed", logging.RedactSecrets(err.Error()))
		return "", err
	}
	_ = p.svc.Events.TriggerRefreshAccount(ctx, PlatformID, acc.ID, true)
	p.svc.OAuth.Finish(loginID, "completed", "")
	return acc.Identity, nil
}

func (p *Plugin) exchangeCode(ctx context.Context, code, verifier, redirectURI string) (tokenBundle, error) {
	clientID, err := p.resolveOAuthClientID(ctx)
	if err != nil {
		return tokenBundle{}, err
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", clientID)
	form.Set("code_verifier", verifier)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.AuthBaseURL, "/")+"/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return tokenBundle{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	p.applyAuthHeaders(ctx, req)
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return tokenBundle{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return tokenBundle{}, fmt.Errorf("Codex Token 交换失败 (HTTP %d)", resp.StatusCode)
	}
	var tok struct {
		IDToken      string `json:"id_token"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err = json.Unmarshal(body, &tok); err != nil || strings.TrimSpace(tok.AccessToken) == "" {
		return tokenBundle{}, errors.New("Codex Token 响应无效")
	}
	return tokenBundle{IDToken: strings.TrimSpace(tok.IDToken), AccessToken: strings.TrimSpace(tok.AccessToken), RefreshToken: strings.TrimSpace(tok.RefreshToken)}, nil
}

func (p *Plugin) refreshToken(ctx context.Context, refreshToken, currentIDToken string, extraJWTHints ...string) (tokenBundle, string, error) {
	hints := make([]string, 0, 1+len(extraJWTHints))
	if currentIDToken != "" {
		hints = append(hints, currentIDToken)
	}
	hints = append(hints, extraJWTHints...)
	clientID, err := p.resolveOAuthClientID(ctx, hints...)
	if err != nil {
		return tokenBundle{}, "missing_oauth_config", err
	}
	payload, _ := json.Marshal(map[string]string{
		"client_id": clientID, "grant_type": "refresh_token", "refresh_token": refreshToken,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.AuthBaseURL, "/")+"/oauth/token", bytes.NewReader(payload))
	if err != nil {
		return tokenBundle{}, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	p.applyAuthHeaders(ctx, req)
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return tokenBundle{}, "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errCode := oauth.ExtractJSONErrorCode(body)
		return tokenBundle{}, errCode, fmt.Errorf("Codex Token 刷新失败 (HTTP %d, code=%s)", resp.StatusCode, errCode)
	}
	var tok struct {
		IDToken      string `json:"id_token"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err = json.Unmarshal(body, &tok); err != nil || strings.TrimSpace(tok.AccessToken) == "" {
		return tokenBundle{}, "", errors.New("刷新响应缺少 access_token")
	}
	return tokenBundle{
		IDToken:      spi.NonEmptyOr(strings.TrimSpace(tok.IDToken), currentIDToken),
		AccessToken:  strings.TrimSpace(tok.AccessToken),
		RefreshToken: spi.NonEmptyOr(strings.TrimSpace(tok.RefreshToken), refreshToken),
	}, "", nil
}

func (p *Plugin) refreshTokenProto(ctx context.Context, refreshToken, currentIDToken, currentAccessToken string) (proto.RefreshedToken, string, error) {
	tb, errCode, err := p.refreshToken(ctx, refreshToken, currentIDToken, currentAccessToken)
	return proto.RefreshedToken{IDToken: tb.IDToken, AccessToken: tb.AccessToken, RefreshToken: tb.RefreshToken}, errCode, err
}

func extractClientIDFromJWT(token string) string {
	claims := hostenv.DecodeJWTPayload(token)
	if claims == nil {
		return ""
	}
	for _, k := range []string{"client_id", "azp"} {
		if s, ok := claims[k].(string); ok && strings.HasPrefix(strings.TrimSpace(s), "app_") && len(strings.TrimSpace(s)) >= 16 {
			return strings.TrimSpace(s)
		}
	}
	switch aud := claims["aud"].(type) {
	case string:
		if strings.HasPrefix(aud, "app_") && len(aud) >= 16 {
			return strings.TrimSpace(aud)
		}
	case []any:
		for _, el := range aud {
			if s, ok := el.(string); ok && strings.HasPrefix(s, "app_") && len(s) >= 16 {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func (p *Plugin) discoverClientIDFromLocal(ctx context.Context, hintIDToken string) string {
	if cid := extractClientIDFromJWT(hintIDToken); cid != "" {
		return cid
	}
	if cid := p.discoverClientIDFromStoredAccounts(ctx); cid != "" {
		return cid
	}
	if cid := p.discoverClientIDFromAuthFile(); cid != "" {
		return cid
	}
	p.oauthDiscoveryMu.Lock()
	defer p.oauthDiscoveryMu.Unlock()
	if p.discoveredID != "" {
		return p.discoveredID
	}
	if cid := p.discoverClientIDFromInstalledBinaries(ctx); cid != "" {
		p.discoveredID = cid
		return cid
	}
	return ""
}

func (p *Plugin) discoverClientIDFromStoredAccounts(ctx context.Context) string {
	if p.svc.Store == nil {
		return ""
	}
	accs, err := p.svc.Store.ListAccounts(ctx)
	if err != nil {
		return ""
	}
	for _, a := range accs {
		if proto.DecodePayload(a).AuthMode == "apikey" {
			continue
		}
		if cid := extractClientIDFromJWT(p.openCredentials(a).IDToken); cid != "" {
			return cid
		}
	}
	return ""
}

func (p *Plugin) discoverClientIDFromAuthFile() string {
	raw, err := p.readLocalAuthRaw()
	if err != nil {
		return ""
	}
	var af proto.AuthFile
	if json.Unmarshal(raw, &af) != nil || af.Tokens == nil {
		return ""
	}
	return extractClientIDFromJWT(af.Tokens.IDToken)
}

func (p *Plugin) discoverClientIDFromInstalledBinaries(ctx context.Context) string {
	var cands []string
	if runtime.GOOS == "windows" && p.svc.Host != nil && p.svc.Host.AppDataDir() != "" {
		cands = append(cands,
			filepath.Join(p.svc.Host.AppDataDir(), "npm", "node_modules", "@openai", "codex", "node_modules", "@openai", "codex-win32-x64", "vendor", "x86_64-pc-windows-msvc", "bin", "codex.exe"),
			filepath.Join(p.svc.Host.AppDataDir(), "npm", "node_modules", "@openai", "codex", "node_modules", "@openai", "codex-win32-arm64", "vendor", "aarch64-pc-windows-msvc", "bin", "codex.exe"),
		)
	}
	if p.svc.Host != nil && !p.svc.Host.IsolatedHost() {
		var customPaths map[string]string
		if p.svc.Store != nil {
			customPaths = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
		}
		if tgt := p.ResolveExecutable(customPaths); tgt.ExePath != "" {
			cands = append(cands, binaryCandidatesForTarget(tgt.ExePath)...)
		}
		if runtime.GOOS != "windows" {
			cands = append(cands, "/opt/homebrew/bin/codex", "/usr/local/bin/codex", "/usr/bin/codex")
		}
	}
	for _, bp := range cands {
		if hostenv.FileExistsRegular(bp) {
			if cid := scanClientIDInBinary(bp); cid != "" {
				return cid
			}
		}
	}
	return ""
}

func binaryCandidatesForTarget(exePath string) []string {
	dir := filepath.Dir(exePath)
	cands := []string{
		exePath,
		filepath.Join(dir, "resources", "app.asar"),
		filepath.Join(dir, "resources", "codex.exe"),
		filepath.Join(dir, "resources", "codex"),
	}
	if strings.HasSuffix(strings.ToLower(exePath), ".app") {
		cands = append(cands,
			filepath.Join(exePath, "Contents", "Resources", "codex"),
			filepath.Join(exePath, "Contents", "Resources", "app.asar"),
		)
	}
	return cands
}

func scanClientIDInBinary(binPath string) string {
	f, err := os.Open(binPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, oauthScanChunkBytes)
	var tail []byte
	r := bufio.NewReaderSize(f, oauthScanChunkBytes)
	for {
		n, rErr := r.Read(buf)
		if n > 0 {
			win := append(append([]byte(nil), tail...), buf[:n]...)
			if cid := findClientIDNearAuthHost(win); cid != "" {
				return cid
			}
			if len(win) > oauthScanOverlapBytes {
				tail = append(tail[:0], win[len(win)-oauthScanOverlapBytes:]...)
			} else {
				tail = append(tail[:0], win...)
			}
		}
		if rErr != nil {
			break
		}
	}
	return ""
}

func findClientIDNearAuthHost(win []byte) string {
	idx := strings.Index(string(win), "https://auth.openai.com")
	if idx < 0 {
		return ""
	}
	lo, hi := max(0, idx-4096), min(len(win), idx+4096)
	for _, m := range reCodexClientID.FindAll(win[lo:hi], 16) {
		if s := string(m); strings.HasPrefix(s, "app_") {
			return s
		}
	}
	return ""
}
