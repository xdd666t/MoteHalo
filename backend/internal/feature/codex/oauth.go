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
	"regexp"
	"runtime"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/oauth"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/logging"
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
	tokenSkewSeconds      = 300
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

type authErrorClass string

const (
	authErrTransient      authErrorClass = "transient"
	authErrReused         authErrorClass = "reused"
	authErrRefreshInvalid authErrorClass = "refresh_invalid"
	authErrRevoked        authErrorClass = "revoked"
)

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
			listener = alt
			bindErr = nil
			port = oauthFallbackPort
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

func isJWTExpired(jwt string) bool {
	exp := hostenv.JWTExpUnix(jwt)
	return exp > 0 && exp <= time.Now().Unix()+tokenSkewSeconds
}

func ExtractIdentity(idToken, accessToken string) Identity {
	var out Identity
	apply := func(claims map[string]any) {
		if claims == nil {
			return
		}
		if out.Email == "" {
			if e := hostenv.FirstString(claims, "email"); e != "" {
				out.Email = e
			} else if prof, ok := claims["https://api.openai.com/profile"].(map[string]any); ok {
				out.Email = hostenv.FirstString(prof, "email")
			}
		}
		if auth, ok := claims["https://api.openai.com/auth"].(map[string]any); ok {
			out.AccountID = spi.NonEmptyOr(out.AccountID, hostenv.FirstString(auth, "chatgpt_account_id", "account_id"))
			out.UserID = spi.NonEmptyOr(out.UserID, hostenv.FirstString(auth, "chatgpt_user_id", "user_id"))
			out.PlanType = spi.NonEmptyOr(out.PlanType, hostenv.FirstString(auth, "chatgpt_plan_type"))
			out.OrganizationID = spi.NonEmptyOr(out.OrganizationID, extractOrgID(auth))
			out.SubscriptionActiveUntil = spi.NonEmptyOr(out.SubscriptionActiveUntil, hostenv.FirstString(auth, "chatgpt_subscription_active_until", "subscription_active_until"))
		}
		out.UserID = spi.NonEmptyOr(out.UserID, hostenv.FirstString(claims, "sub"))
	}
	apply(hostenv.DecodeJWTPayload(accessToken))
	apply(hostenv.DecodeJWTPayload(idToken))
	return out
}

func extractOrgID(auth map[string]any) string {
	if direct := hostenv.FirstString(auth, "organization_id", "chatgpt_organization_id", "chatgpt_org_id", "org_id", "poid", "POID"); direct != "" {
		return direct
	}
	orgs, _ := auth["organizations"].([]any)
	for _, raw := range orgs {
		if m, ok := raw.(map[string]any); ok {
			if isDef, _ := m["is_default"].(bool); isDef {
				if id := hostenv.FirstString(m, "id"); id != "" {
					return id
				}
			}
		}
	}
	if len(orgs) > 0 {
		if m, ok := orgs[0].(map[string]any); ok {
			return hostenv.FirstString(m, "id")
		}
	}
	return ""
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
	if p.svc.Store != nil {
		if accs, err := p.svc.Store.ListAccounts(ctx); err == nil {
			for _, a := range accs {
				if decodePayload(a).AuthMode != "apikey" {
					if cid := extractClientIDFromJWT(p.openCredentials(a).IDToken); cid != "" {
						return cid
					}
				}
			}
		}
	}
	if raw, err := p.readLocalAuthRaw(); err == nil {
		var af authFile
		if json.Unmarshal(raw, &af) == nil && af.Tokens != nil {
			if cid := extractClientIDFromJWT(af.Tokens.IDToken); cid != "" {
				return cid
			}
		}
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
			if idx := strings.Index(string(win), "https://auth.openai.com"); idx >= 0 {
				lo, hi := max(0, idx-4096), min(len(win), idx+4096)
				for _, m := range reCodexClientID.FindAll(win[lo:hi], 16) {
					if s := string(m); strings.HasPrefix(s, "app_") {
						return s
					}
				}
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

func classifyAuthError(errCode, errMsg string) (authErrorClass, bool, bool, string) {
	lower := strings.ToLower(strings.TrimSpace(errCode + " " + errMsg))
	if strings.Contains(lower, "unsupported_country_region") {
		return authErrTransient, false, false, "当前网络地区不支持刷新 Codex 授权，请切换代理/网络地区后重试"
	}
	if strings.Contains(lower, "refresh_token_reused") {
		return authErrReused, false, false, "检测到官方客户端或其他实例已轮换 refresh_token（refresh_token_reused），请等待本地同步或重新登录"
	}
	for _, kw := range []string{"refresh_token_invalidated", "token_revoked", "token_invalidated", "account_suspended", "account_deactivated", "authentication token has been invalidated"} {
		if strings.Contains(lower, kw) {
			return authErrRevoked, true, true, "Codex 授权已被服务端撤销或失效（" + kw + "），请重新 OAuth 登录"
		}
	}
	for _, kw := range []string{"refresh_token_expired", "invalid_grant", "invalid_refresh_token", "invalid_client"} {
		if strings.Contains(lower, kw) {
			return authErrRefreshInvalid, true, false, "Codex 刷新授权已失效（" + kw + "），请重新 OAuth 登录"
		}
	}
	return authErrTransient, false, false, errMsg
}
