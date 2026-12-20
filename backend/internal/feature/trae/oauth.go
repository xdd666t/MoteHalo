package trae

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/oauth"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/trae/codec"
)

const (
	traeCallbackPath         = "/authorize"
	traeAuthorizationPath    = "/authorization"
	traeLegacyExchangePath   = "/cloudide/api/v3/trae/oauth/ExchangeToken"
	traeAuthCodeExchangePath = "/trae/api/v3/oauth/ExchangeToken"
	traeGetUserInfoPath      = "/cloudide/api/v3/trae/GetUserInfo"
	traeCheckLoginPath       = "/cloudide/api/v3/trae/CheckLogin"
	traeLoginGuidancePath    = "/cloudide/api/v3/trae/GetLoginGuidance"
	traeOAuthTimeout         = 10 * time.Minute
)

type pendingOAuth struct {
	LoginID, Variant, LoginTraceID, CodeVerifier, CodeChallenge string
	CallbackURL, LoginHost, ClientID, DeviceID, MachineID       string
	ReauthAccountID                                             string
	ExpiresAt                                                   int64
}

func (p *Plugin) StartOAuth(ctx context.Context, req spi.StartOAuthReq) (spi.OAuthSessionView, error) {
	variantHint := req.Mode
	if len(req.Extra) > 0 {
		var ex struct {
			Variant string `json:"variant"`
		}
		if json.Unmarshal(req.Extra, &ex) == nil && strings.TrimSpace(ex.Variant) != "" {
			variantHint = ex.Variant
		}
	}
	normVariant := NormalizeVariant(variantHint)
	spec := specForVariant(normVariant)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return spi.OAuthSessionView{}, fmt.Errorf("%s: %w", i18n.T("trae.listenCallbackFailed"), err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	callbackURL := fmt.Sprintf("http://127.0.0.1:%d%s", port, traeCallbackPath)

	loginID := "tr_oauth_" + spi.RandomHex(6)
	traceID := spi.RandomUUIDv4()
	verifier := oauth.RandomBase64URL(48)
	challenge := oauth.PKCEChallenge(verifier)
	machineID, deviceID := codec.ResolveOAuthDeviceIdentity(p.storagePathForVariant(normVariant), spec.IsCN)
	if prodCID := p.detectProductClientID(normVariant); prodCID != "" {
		spec.ClientID = prodCID
	}

	loginHost, gErr := p.requestLoginGuidance(ctx, normVariant, traceID)
	if gErr != nil || strings.TrimSpace(loginHost) == "" {
		loginHost = spec.DefaultHost
	}
	authURL, err := codec.BuildOAuthVerificationURI(spec, loginHost, traeAuthorizationPath, traceID, callbackURL, machineID, deviceID, challenge)
	if err != nil {
		_ = ln.Close()
		return spi.OAuthSessionView{}, err
	}
	expiresAt := time.Now().Add(traeOAuthTimeout).UnixMilli()
	pend := &pendingOAuth{
		LoginID: loginID, Variant: normVariant, LoginTraceID: traceID, CodeVerifier: verifier, CodeChallenge: challenge,
		CallbackURL: callbackURL, LoginHost: loginHost, ClientID: spec.ClientID, DeviceID: deviceID, MachineID: machineID,
		ReauthAccountID: strings.TrimSpace(req.ReauthAccountID), ExpiresAt: expiresAt,
	}
	view := spi.OAuthSessionView{
		LoginID: loginID, Platform: PlatformID, Mode: normVariant, Status: "pending",
		AuthURL: authURL, CallbackHint: callbackURL, ReauthAccountID: pend.ReauthAccountID, ExpiresAt: expiresAt,
	}
	oauthCtx := p.svc.OAuth.Begin(p.svc.Events.BackgroundContext(), view)
	p.oauthMu.Lock()
	p.pending = pend
	p.oauthMu.Unlock()
	oauth.SpawnLoopbackListener(p.svc.Events.BackgroundWG(), oauthCtx, ln, traeCallbackPath, func(reqURL *url.URL) (string, error) {
		return p.completeCallback(oauthCtx, pend, reqURL)
	})
	return view, nil
}

func (p *Plugin) SubmitOAuthCallback(ctx context.Context, loginID, rawCallback string) error {
	p.oauthMu.Lock()
	pend := p.pending
	p.oauthMu.Unlock()
	if pend == nil || (loginID != "" && pend.LoginID != loginID) {
		return errors.New(i18n.T("trae.noActiveOAuth"))
	}
	u, err := url.Parse(strings.TrimSpace(rawCallback))
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("trae.invalidCallbackURL"), err)
	}
	_, err = p.completeCallback(ctx, pend, u)
	return err
}

func (p *Plugin) ClearPendingOAuth() {
	p.oauthMu.Lock()
	p.pending = nil
	p.oauthMu.Unlock()
}

func (p *Plugin) requestLoginGuidance(ctx context.Context, variant, traceID string) (string, error) {
	spec := specForVariant(variant)
	var endpoints []string
	if spec.IsCN {
		if p.CNAPIBase != "" {
			endpoints = []string{strings.TrimRight(p.CNAPIBase, "/") + traeLoginGuidancePath}
		} else {
			endpoints = []string{"https://api.trae.cn" + traeLoginGuidancePath, "https://api.trae.com.cn" + traeLoginGuidancePath}
		}
	} else {
		if p.GlobalAPIBase != "" {
			endpoints = []string{strings.TrimRight(p.GlobalAPIBase, "/") + traeLoginGuidancePath}
		} else {
			endpoints = []string{"https://api.marscode.com" + traeLoginGuidancePath, "https://api.trae.ai" + traeLoginGuidancePath}
		}
	}
	payload, _ := json.Marshal(map[string]any{"loginTraceID": traceID, "login_trace_id": traceID})
	for _, ep := range endpoints {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep, bytes.NewReader(payload))
		if err != nil {
			continue
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Trae/1.0.0 motehalo-ai")
		resp, err := p.svc.Host.HTTPClient().Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			continue
		}
		var obj map[string]any
		if json.Unmarshal(body, &obj) != nil {
			continue
		}
		if host := hostenv.ExtractNestedString(obj,
			[]string{"Result", "LoginHost"}, []string{"Result", "loginHost"}, []string{"Result", "LoginURL"},
			[]string{"result", "loginHost"}, []string{"data", "loginHost"}, []string{"LoginHost"}, []string{"loginHost"},
		); host != "" {
			return host, nil
		}
	}
	return spec.DefaultHost, nil
}

func (p *Plugin) completeCallback(ctx context.Context, pend *pendingOAuth, reqURL *url.URL) (string, error) {
	q := reqURL.Query()
	if strings.EqualFold(q.Get("isRedirect"), "false") {
		err := errors.New(i18n.T("trae.callbackRedirectFalse"))
		p.svc.OAuth.Finish(pend.LoginID, "failed", err.Error())
		return "", err
	}
	refreshTok := codec.FirstQueryVal(q, "refreshToken", "refresh_token", "RefreshToken", "refresh-token")
	authCode := codec.ExtractCallbackAuthCode(q)
	if refreshTok == "" && authCode == "" {
		err := errors.New(i18n.T("trae.callbackMissingTokens"))
		p.svc.OAuth.Finish(pend.LoginID, "failed", err.Error())
		return "", err
	}
	loginHost := spi.NonEmptyOr(codec.FirstQueryVal(q, "loginHost", "login_host", "LoginHost", "host", "consoleHost"), pend.LoginHost)
	loginRegion := codec.FirstQueryVal(q, "loginRegion", "login_region", "region", "userRegion", "storeRegion")
	userTag := codec.FirstQueryVal(q, "userTag", "user_tag", "UserTag")
	cloudTok := codec.FirstQueryVal(q, "cloudideToken", "cloudide_token", "token")

	spec := specForVariant(pend.Variant)
	ex, err := p.exchangeOAuthCallbackTokens(ctx, pend, spec, loginHost, authCode, refreshTok, cloudTok)
	if err != nil {
		p.svc.OAuth.Finish(pend.LoginID, "failed", err.Error())
		return "", err
	}
	profileRaw, _ := p.postJSON(ctx, strings.TrimRight(p.apiOrigin(spec, loginHost, ""), "/")+traeGetUserInfoPath, ex.accessTok, "", map[string]any{})
	uid := hostenv.ExtractNestedString(profileRaw, []string{"Result", "UserID"}, []string{"Result", "userId"}, []string{"Result", "UID"}, []string{"data", "userId"})
	email := spi.NonEmptyOr(hostenv.ExtractNestedString(profileRaw, []string{"Result", "Email"}, []string{"Result", "NonPlainTextEmail"}, []string{"data", "email"}), "unknown")
	nick := hostenv.ExtractNestedString(profileRaw, []string{"Result", "ScreenName"}, []string{"Result", "Nickname"}, []string{"Result", "Name"})
	region := spi.NonEmptyOr(hostenv.ExtractNestedString(profileRaw, []string{"Result", "StoreRegion"}, []string{"Result", "AIRegion"}), loginRegion)

	origin := p.apiOrigin(spec, loginHost, region)
	authRaw := map[string]any{
		"token": ex.accessTok, "accessToken": ex.accessTok, "refreshToken": ex.refreshTok, "userId": uid, "email": email,
		"tokenType": ex.tokenType, "host": origin, "loginHost": loginHost, "apiHost": origin, "loginRegion": region,
		"authClientId": spi.NonEmptyOr(pend.ClientID, spec.ClientID), "platformId": spec.Variant,
		"platformName": spec.DisplayName, "callbackQuery": codec.FlattenQueryMap(q), "exchangeResponse": ex.exchangeResp,
	}
	if ex.deviceInfo != nil {
		authRaw["deviceInfo"] = ex.deviceInfo
	}
	if ex.deviceKP != nil {
		authRaw["deviceKeyPair"] = map[string]any{"privateKeyPEM": ex.deviceKP.PrivateKeyPEM, "publicKeyPEM": ex.deviceKP.PublicKeyPEM}
	}
	if userTag != "" {
		authRaw["userTag"] = userTag
	}
	cmd := p.buildUpsertCmd(upsertInput{
		Email: strings.ToLower(strings.TrimSpace(email)), UserID: uid, Nickname: nick, Variant: pend.Variant,
		Region: region, TokenType: ex.tokenType, ExpiresAt: ex.expiresAt, AccessToken: ex.accessTok, RefreshToken: ex.refreshTok,
		AuthRaw: authRaw, ProfileRaw: profileRaw, UserTagRaw: userTag, DeviceKeyPair: ex.deviceKP,
	}, pend.ReauthAccountID)
	cmd.SetActive = true
	acc, _, err := p.svc.Store.UpsertAccount(ctx, cmd)
	if err != nil {
		p.svc.OAuth.Finish(pend.LoginID, "failed", err.Error())
		return "", err
	}
	_ = p.svc.Events.TriggerRefreshAccount(ctx, PlatformID, acc.ID, true)
	p.svc.OAuth.Finish(pend.LoginID, "completed", "")
	return spi.NonEmptyOr(nick, spi.NonEmptyOr(email, uid)), nil
}

type oauthExchangeOutcome struct {
	accessTok, refreshTok, tokenType string
	expiresAt                        int64
	deviceKP                         *DeviceKeyPair
	deviceInfo, exchangeResp         map[string]any
}

func (p *Plugin) exchangeOAuthCallbackTokens(ctx context.Context, pend *pendingOAuth, spec variantSpec, loginHost, authCode, refreshTok, cloudTok string) (oauthExchangeOutcome, error) {
	var out oauthExchangeOutcome
	if authCode != "" {
		kp, kErr := generateDeviceKeyPair()
		if kErr != nil {
			return out, kErr
		}
		out.deviceKP = &kp
		out.deviceInfo = map[string]any{
			"DeviceID": pend.DeviceID, "MachineID": pend.MachineID, "PlatformCode": spec.PlatformCode,
			"DeviceType": "PC", "DeviceName": "PC", "DeviceModel": "PC", "ClientVersion": traeDefaultIDEVer,
			"DevicePublicKey": kp.PublicKeyPEM, "DeviceBrand": "Microsoft", "DeviceCPU": "",
			"OSInfo": runtime.GOOS, "OSVersion": runtime.GOOS,
		}
		exResp, exErr := p.exchangeAuthCode(ctx, spec, loginHost, authCode, pend.CodeVerifier, out.deviceInfo)
		if exErr != nil {
			return out, exErr
		}
		out.exchangeResp = exResp
		out.accessTok = hostenv.ExtractNestedString(exResp, []string{"Result", "AccessToken"}, []string{"Result", "Token"}, []string{"result", "accessToken"}, []string{"data", "accessToken"}, []string{"Token"}, []string{"accessToken"})
		out.refreshTok = hostenv.ExtractNestedString(exResp, []string{"Result", "RefreshToken"}, []string{"result", "refreshToken"}, []string{"data", "refreshToken"}, []string{"refreshToken"})
		out.tokenType = hostenv.ExtractNestedString(exResp, []string{"Result", "TokenType"}, []string{"tokenType"})
		out.expiresAt = hostenv.ExtractNestedTimestampMs(exResp, []string{"Result", "TokenExpireAt"}, []string{"Result", "ExpiresAt"}, []string{"data", "expiresAt"}, []string{"expiresAt"})
	} else {
		exResp, exErr := p.exchangeLegacyRefresh(ctx, spec, loginHost, refreshTok, cloudTok)
		if exErr != nil {
			return out, exErr
		}
		out.exchangeResp = exResp
		out.accessTok = hostenv.ExtractNestedString(exResp, []string{"Result", "AccessToken"}, []string{"Result", "Token"}, []string{"Token"}, []string{"accessToken"})
		out.refreshTok = spi.NonEmptyOr(hostenv.ExtractNestedString(exResp, []string{"Result", "RefreshToken"}, []string{"refreshToken"}), refreshTok)
		out.tokenType = hostenv.ExtractNestedString(exResp, []string{"Result", "TokenType"}, []string{"tokenType"})
		out.expiresAt = hostenv.ExtractNestedTimestampMs(exResp, []string{"Result", "TokenExpireAt"}, []string{"Result", "ExpiresAt"}, []string{"expiresAt"})
	}
	if out.accessTok == "" {
		return out, errors.New(i18n.T("trae.exchangeMissingAccessToken"))
	}
	return out, nil
}

func (p *Plugin) exchangeAuthCode(ctx context.Context, spec variantSpec, loginHost, authCode, verifier string, deviceInfo map[string]any) (map[string]any, error) {
	return p.postJSON(ctx, strings.TrimRight(p.apiOrigin(spec, loginHost, ""), "/")+traeAuthCodeExchangePath, "", "", map[string]any{
		"ClientID": spec.ClientID, "AuthCode": authCode, "CodeVerifier": verifier, "DeviceInfo": deviceInfo, "IDEVersion": traeDefaultIDEVer,
	})
}

func (p *Plugin) exchangeLegacyRefresh(ctx context.Context, spec variantSpec, loginHost, refreshTok, cloudTok string) (map[string]any, error) {
	return p.postJSON(ctx, strings.TrimRight(p.apiOrigin(spec, loginHost, ""), "/")+traeLegacyExchangePath, cloudTok, "", map[string]any{
		"ClientID": spec.ClientID, "RefreshToken": refreshTok, "ClientSecret": traeLegacySecret, "UserID": "",
	})
}

func normalizeTraeRegion(raw string) string {
	return codec.NormalizeRegion(raw)
}

func (p *Plugin) apiOrigin(spec variantSpec, host, region string) string {
	if spec.IsCN && p.CNAPIBase != "" && p.CNAPIBase != traeAPIOriginCN {
		return strings.TrimRight(p.CNAPIBase, "/")
	}
	if !spec.IsCN && p.GlobalAPIBase != "" && p.GlobalAPIBase != traeAPIOriginNormal {
		return strings.TrimRight(p.GlobalAPIBase, "/")
	}
	if spec.IsCN {
		return traeAPIOriginCN
	}
	switch normalizeTraeRegion(region) {
	case "sg", "us":
		return traeAPIOriginSG
	case "usttp":
		return traeAPIOriginUSTTP
	case "cn":
		return traeAPIOriginCN
	}
	if h := strings.TrimSpace(host); strings.HasPrefix(h, "http://") || strings.HasPrefix(h, "https://") {
		if u, err := url.Parse(h); err == nil && u.Host != "" {
			orig := u.Scheme + "://" + u.Host
			switch orig {
			case traeAPIOriginNormal, traeAPIOriginSG, traeAPIOriginUSTTP, traeAPIOriginCN, traeAPIOriginCNAlt:
				return orig
			}
		}
	}
	return spec.DefaultAPI
}

func (p *Plugin) postJSON(ctx context.Context, endpoint, accessTok, authScheme string, payload any) (map[string]any, error) {
	return p.postJSONWithCookie(ctx, endpoint, accessTok, authScheme, "", payload)
}

func (p *Plugin) postJSONWithCookie(ctx context.Context, endpoint, accessTok, authScheme, cookie string, payload any) (map[string]any, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	doOnce := func() (map[string]any, int, error) {
		req, rErr := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
		if rErr != nil {
			return nil, 0, rErr
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Trae/1.0.0 motehalo-ai")
		if strings.TrimSpace(cookie) != "" {
			req.Header.Set("Cookie", strings.TrimSpace(cookie))
		}
		if accessTok != "" {
			if authScheme == "Cloud-IDE-JWT" {
				req.Header.Set("Authorization", "Cloud-IDE-JWT "+accessTok)
			} else {
				req.Header.Set("Authorization", "Bearer "+accessTok)
				req.Header.Set("x-cloudide-token", accessTok)
			}
		} else {
			req.Header.Set("x-cloudide-token", "")
		}
		resp, dErr := p.svc.Host.HTTPClient().Do(req)
		if dErr != nil {
			return nil, 0, dErr
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, resp.StatusCode, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		var out map[string]any
		if uErr := json.Unmarshal(body, &out); uErr != nil {
			return nil, resp.StatusCode, fmt.Errorf("%s: %w", i18n.T("trae.parseRespFailed"), uErr)
		}
		return out, resp.StatusCode, nil
	}
	out, status, err := doOnce()
	if err != nil && (status == 0 || status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500) {
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(time.Second):
			out, _, err = doOnce()
		}
	}
	return out, err
}
