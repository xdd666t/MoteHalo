package codebuddy

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/feature/codebuddy/wxide"
)

const (
	wxideAPIEndpoint       = wxide.APIEndpoint
	envWxideQRAppID        = wxide.EnvQRAppID
	wxideQRAppIDCacheKey   = wxide.QRAppIDCacheKey
	wxideDevtoolsRedirect  = wxide.DevtoolsRedirect
	wxideServiceWechat     = wxide.ServiceWechat
	wxidePluginID          = wxide.PluginID
	wxideDevtoolsClientVer = wxide.DevtoolsClientVer
	wxideMaxQRImageBytes   = wxide.MaxQRImageBytes
)

var (
	normalizeWxideQRAppID           = wxide.NormalizeQRAppID
	probeLocalWeChatDevtoolsQRAppID = wxide.ProbeLocalWeChatDevtoolsQRAppID
	extractWxLoginUUID              = wxide.ExtractLoginUUID
	parseWxLoginPoll                = wxide.ParseLoginPoll
	resolveWxAppID                  = wxide.ResolveAppID
	extractWxTmpCode                = wxide.ExtractTmpCode
	extractWxExchangeData           = wxide.ExtractExchangeData
)

// resolveWxideQRAppID 从环境变量、外部配置文件、本地缓存或本机微信开发者工具安装目录动态发现扫码 AppID（源码零硬编码）。
func (p *Plugin) resolveWxideQRAppID(ctx context.Context) (string, error) {
	if id := normalizeWxideQRAppID(os.Getenv(envWxideQRAppID)); id != "" {
		return id, nil
	}
	if p.svc.Host != nil && strings.TrimSpace(p.svc.Host.Paths().DataDir) != "" {
		cfgPath := filepath.Join(p.svc.Host.Paths().DataDir, "wxide_oauth.json")
		if raw, err := os.ReadFile(cfgPath); err == nil {
			var cfg map[string]any
			if json.Unmarshal(raw, &cfg) == nil {
				if id := normalizeWxideQRAppID(hostenv.FirstString(cfg, "qrAppId", "qr_app_id", "appId", "appid")); id != "" {
					return id, nil
				}
			}
		}
	}
	if p.svc.Store != nil {
		if cached, ok, _ := p.svc.Store.GetRawDocument(ctx, wxideQRAppIDCacheKey); ok {
			if id := normalizeWxideQRAppID(cached); id != "" {
				return id, nil
			}
		}
	}
	if id := probeLocalWeChatDevtoolsQRAppID(p.svc.Host); id != "" {
		if p.svc.Store != nil {
			_ = p.svc.Store.PutRawDocument(ctx, wxideQRAppIDCacheKey, id)
		}
		return id, nil
	}
	return "", errors.New("未发现微信开发者工具扫码 AppID：请安装微信开发者工具，或设置环境变量 MOTEHALO_WXIDE_QR_APP_ID，或在数据目录放置 wxide_oauth.json（{\"qrAppId\":\"...\"}）；也可直接使用 CodeBuddy CN 标准 OAuth 登录")
}

func (p *Plugin) startWxIDEOAuth(ctx context.Context, req spi.StartOAuthReq) (spi.OAuthSessionView, error) {
	uuid, dataURL, err := p.fetchWxQRSession(ctx)
	if err != nil {
		return spi.OAuthSessionView{}, err
	}
	loginID := "cb_wxqr_" + spi.RandomHex(6)
	expiresAt := time.Now().Add(10 * time.Minute).UnixMilli()
	view := spi.OAuthSessionView{
		Platform:        PlatformID,
		Mode:            "qr",
		LoginID:         loginID,
		AuthURL:         dataURL,
		CallbackHint:    "请使用微信扫描上方二维码完成 CodeBuddy CN（微信开发者工具通道）登录授权。",
		ReauthAccountID: strings.TrimSpace(req.ReauthAccountID),
		Status:          "pending",
		ExpiresAt:       expiresAt,
	}
	sessCtx := p.svc.OAuth.Begin(p.svc.Events.BackgroundContext(), view)
	pend := &pendingOAuth{
		LoginID:         loginID,
		Partition:       PartitionCN,
		State:           uuid,
		ReauthAccountID: strings.TrimSpace(req.ReauthAccountID),
		ExpiresAt:       expiresAt,
	}
	p.oauthMu.Lock()
	p.pending = pend
	p.oauthMu.Unlock()

	p.svc.Events.BackgroundWG().Add(1)
	go func() {
		defer p.svc.Events.BackgroundWG().Done()
		p.pollWxIDEOAuth(sessCtx, pend)
	}()
	return view, nil
}

func (p *Plugin) fetchWxQRSession(ctx context.Context) (string, string, error) {
	qrAppID, err := p.resolveWxideQRAppID(ctx)
	if err != nil {
		return "", "", err
	}
	return wxide.FetchQRSession(ctx, p.httpClient(), codebuddyBrowserUA, qrAppID)
}

func (p *Plugin) pollWxIDEOAuth(ctx context.Context, pend *pendingOAuth) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var wxCode string
	for wxCode == "" {
		if time.Now().UnixMilli() >= pend.ExpiresAt {
			p.svc.OAuth.Finish(pend.LoginID, "expired", "微信扫码二维码已过期，请重新发起")
			p.ClearPendingOAuth()
			return
		}
		select {
		case <-ctx.Done():
			p.ClearPendingOAuth()
			return
		case <-ticker.C:
		}
		errCode, code, err := wxide.PollQROnce(ctx, p.httpClient(), codebuddyBrowserUA, pend.State)
		if err != nil {
			continue
		}
		if errCode == 405 && code != "" {
			wxCode = code
		} else if errCode == 402 || errCode == 403 {
			p.svc.OAuth.Finish(pend.LoginID, "expired", "微信二维码已取消或过期，请重新扫码")
			p.ClearPendingOAuth()
			return
		}
	}

	if err := p.completeWxIDEExchange(ctx, pend, wxCode); err != nil {
		p.svc.OAuth.Finish(pend.LoginID, "failed", err.Error())
	} else {
		p.svc.OAuth.Finish(pend.LoginID, "completed", "")
		p.svc.Events.NotifyPlatformChanged(PlatformID)
	}
	p.ClearPendingOAuth()
}

func (p *Plugin) completeWxIDEExchange(ctx context.Context, pend *pendingOAuth, wxCode string) error {
	data, err := wxide.ExchangeCodeForTokenData(ctx, p.httpClient(), codebuddyBrowserUA, wxCode)
	if err != nil {
		return err
	}
	return p.saveWxIDEAccount(ctx, pend.ReauthAccountID, data)
}

func (p *Plugin) saveWxIDEAccount(ctx context.Context, reauthAccountID string, data map[string]any) error {
	accessTok := strings.TrimSpace(hostenv.FirstString(data, "accessToken", "access_token"))
	if accessTok == "" {
		return errors.New("微信扫码兑换响应缺少 accessToken")
	}
	claims := hostenv.DecodeJWTPayload(accessTok)
	uid := strings.TrimSpace(hostenv.FirstString(claims, "sub"))
	if uid == "" {
		return errors.New("微信扫码 token 缺少账号 ID (sub)")
	}
	nick := strings.TrimSpace(hostenv.FirstString(claims, "nickname"))
	identity := spi.NonEmptyOr(nick, spi.NonEmptyOr(strings.TrimSpace(hostenv.FirstString(claims, "preferred_username")), uid))
	expMs := parseTokenExpiryMs(data)
	if jwtExp := hostenv.JWTExpUnix(accessTok); jwtExp > 0 {
		expMs = jwtExp * 1000
	}
	pl := Payload{
		Partition: PartitionCN, UID: uid, Nickname: nick, Email: identity, Domain: hostenv.FirstString(data, "domain"),
		TokenType: spi.NonEmptyOr(hostenv.FirstString(data, "tokenType", "token_type"), "Bearer"), ExpiresAt: expMs,
	}
	creds := Credentials{AccessToken: accessTok, RefreshToken: hostenv.FirstString(data, "refreshToken", "refresh_token")}
	var quotaRaw json.RawMessage
	if q, qErr := p.fetchQuota(ctx, pl, accessTok); qErr == nil {
		pl.PlanType = spi.NonEmptyOr(q.Plan, pl.PlanType)
		quotaRaw = hostenv.MustMarshalJSON(q)
	}
	_, _, err := p.svc.Store.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: reauthAccountID, Platform: PlatformID, PartitionKey: PartitionCN, Identity: identity,
		DisplayName: spi.NonEmptyOr(nick, identity), CredentialsSealed: p.sealCredentials(creds),
		Payload: hostenv.MustMarshalJSON(pl), Quota: quotaRaw, LastRefreshedAt: time.Now().UnixMilli(),
	})
	return err
}
