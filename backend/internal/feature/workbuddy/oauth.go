package workbuddy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/logging"
)

const (
	wbAPIPrefix       = "/v2/plugin"
	wbPlatformParam   = "workbuddy"
	wbDefaultDomain   = "copilot.tencent.com"
	wbChromeUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	wbOAuthTimeout    = 10 * time.Minute
	wbOAuthPollEvery  = 1500 * time.Millisecond
)

type wbUpsertInput struct {
	Partition                                          string
	Email, UID, Nickname, EnterpriseID, EnterpriseName string
	AccessToken, RefreshToken, TokenType, Domain       string
	ExpiresAt                                          int64
	AuthRaw, ProfileRaw                                map[string]any
	ReauthTargetID                                     string
}

func (p *Plugin) buildUpsertCmd(in wbUpsertInput) spi.UpsertAccountCmd {
	part := NormalizePartition(in.Partition)
	creds := Credentials{AccessToken: in.AccessToken, RefreshToken: in.RefreshToken}
	if in.AuthRaw != nil {
		if b, err := json.Marshal(in.AuthRaw); err == nil {
			creds.AuthRaw = string(b)
		}
	}
	if in.ProfileRaw != nil {
		if b, err := json.Marshal(in.ProfileRaw); err == nil {
			creds.ProfileRaw = string(b)
		}
	}
	pl := Payload{
		Partition: part,
		UID: in.UID, Nickname: in.Nickname, EnterpriseID: strings.TrimSpace(in.EnterpriseID),
		EnterpriseName: in.EnterpriseName, Domain: in.Domain,
		TokenType: spi.NonEmptyOr(in.TokenType, "Bearer"), ExpiresAt: in.ExpiresAt,
	}
	seed := spi.NonEmptyOr(in.UID, spi.NonEmptyOr(in.Email, in.AccessToken))
	idPrefix := "workbuddy"
	if part == PartitionGlobal {
		idPrefix = PartitionGlobal
	}
	id := spi.NonEmptyOr(strings.TrimSpace(in.ReauthTargetID), spi.StableID(idPrefix, seed))
	email := spi.NonEmptyOr(in.Email, spi.NonEmptyOr(in.Nickname, spi.NonEmptyOr(in.UID, "unknown")))
	return spi.UpsertAccountCmd{
		ID: id, Platform: PlatformID, PartitionKey: part, Identity: email, DisplayName: in.Nickname,
		CredentialsSealed: p.sealCredentials(creds), Payload: hostenv.MustMarshalJSON(pl), MarkUsed: true,
	}
}

func (p *Plugin) newRequestFor(ctx context.Context, partition, method, path string, bodyObj any, accessToken, uid, enterpriseID, domain string, noAuthHeaders bool) (*http.Request, error) {
	var bodyReader io.Reader
	if bodyObj != nil {
		raw, err := json.Marshal(bodyObj)
		if err != nil {
			return nil, err
		}
		bodyReader = bytes.NewReader(raw)
	}
	spec := specForPartition(partition)
	req, err := http.NewRequestWithContext(ctx, method, p.apiBaseFor(partition)+path, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", wbChromeUserAgent)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	if spec.IsCN {
		req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	} else {
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	}
	if bodyObj != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if noAuthHeaders {
		req.Header.Set("X-No-Authorization", "true")
		req.Header.Set("X-No-User-Id", "true")
		req.Header.Set("X-No-Enterprise-Id", "true")
		req.Header.Set("X-No-Department-Info", "true")
	}
	if strings.TrimSpace(accessToken) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(accessToken))
	}
	if strings.TrimSpace(uid) != "" {
		req.Header.Set("X-User-Id", strings.TrimSpace(uid))
	}
	if strings.TrimSpace(enterpriseID) != "" {
		eid := strings.TrimSpace(enterpriseID)
		req.Header.Set("X-Enterprise-Id", eid)
		req.Header.Set("X-Tenant-Id", eid)
	}
	if strings.TrimSpace(domain) != "" {
		req.Header.Set("X-Domain", strings.TrimSpace(domain))
	} else if !spec.IsCN {
		req.Header.Set("X-Domain", spec.DefaultDomain)
	}
	return req, nil
}

func (p *Plugin) StartOAuth(ctx context.Context, req spi.StartOAuthReq) (spi.OAuthSessionView, error) {
	var extra map[string]any
	if len(req.Extra) > 0 {
		_ = json.Unmarshal(req.Extra, &extra)
	}
	part := NormalizePartition(hostenv.FirstString(extra, "channel", "variant", "partitionKey"))
	if req.ReauthAccountID != "" && p.svc.Store != nil {
		if acc, ok, _ := p.svc.Store.GetAccount(ctx, req.ReauthAccountID); ok {
			part = decodePayload(acc).Partition
		}
	}
	spec := specForPartition(part)
	httpReq, err := p.newRequestFor(ctx, part, http.MethodPost, wbAPIPrefix+"/auth/state?platform="+spec.OAuthPlatform, map[string]any{}, "", "", "", "", true)
	if err != nil {
		return spi.OAuthSessionView{}, err
	}
	resp, err := p.svc.Host.HTTPClient().Do(httpReq)
	if err != nil {
		return spi.OAuthSessionView{}, fmt.Errorf("请求 %s auth/state 失败: %w", spec.DisplayName, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return spi.OAuthSessionView{}, fmt.Errorf("%s auth/state 返回 HTTP %d", spec.DisplayName, resp.StatusCode)
	}
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		return spi.OAuthSessionView{}, err
	}
	data, _ := doc["data"].(map[string]any)
	state := hostenv.FirstString(data, "state")
	if state == "" {
		return spi.OAuthSessionView{}, fmt.Errorf("%s auth/state 响应缺少 state", spec.DisplayName)
	}
	authURL := hostenv.FirstString(data, "authUrl", "auth_url", "url")
	if authURL == "" {
		authURL = p.apiBaseFor(part) + "/login?state=" + url.QueryEscape(state)
	}
	if spec.IsCN {
		authURL = decorateWorkBuddyAuthURL(authURL, spi.RandomHex(16))
	} else if u, uErr := url.Parse(authURL); uErr == nil {
		q := u.Query()
		q.Set("loginSessionId", spi.RandomHex(16))
		u.RawQuery = q.Encode()
		authURL = u.String()
	}

	loginID := "wb_oauth_" + spi.RandomHex(6)
	view := spi.OAuthSessionView{
		Platform: PlatformID, Mode: "browser", LoginID: loginID, AuthURL: authURL,
		CallbackHint:    fmt.Sprintf("请在浏览器中完成 %s 扫码或登录，Mote 将自动轮询并同步账号积分。", spec.DisplayName),
		ReauthAccountID: strings.TrimSpace(req.ReauthAccountID), Status: "pending",
		ExpiresAt: time.Now().Add(wbOAuthTimeout).UnixMilli(),
	}
	pollCtx := p.svc.OAuth.Begin(p.svc.Events.BackgroundContext(), view)
	p.svc.Events.BackgroundWG().Add(1)
	go func() {
		defer p.svc.Events.BackgroundWG().Done()
		p.pollOAuthToken(pollCtx, part, loginID, state, strings.TrimSpace(req.ReauthAccountID))
	}()
	return view, nil
}

func (p *Plugin) SubmitOAuthCallback(_ context.Context, _, _ string) error {
	return errors.New("WorkBuddy 采用自动轮询登录，无需手动提交回调链接")
}

func (p *Plugin) ClearPendingOAuth() {}

func decorateWorkBuddyAuthURL(rawURL, sessionID string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	if strings.EqualFold(u.Scheme, "https") && strings.EqualFold(u.Hostname(), "copilot.tencent.com") && u.Port() == "" && (u.Path == "/login" || u.Path == "/login/") {
		u.Host = "www.workbuddy.cn"
	}
	q := u.Query()
	q.Set("loginSessionId", sessionID)
	u.RawQuery = q.Encode()
	return u.String()
}

func (p *Plugin) pollOAuthToken(ctx context.Context, partition, loginID, state, reauthID string) {
	deadline := time.Now().Add(wbOAuthTimeout)
	for {
		if time.Now().After(deadline) {
			p.svc.OAuth.Finish(loginID, "failed", "WorkBuddy 登录超时，请重新发起")
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wbOAuthPollEvery):
		}
		req, err := p.newRequestFor(ctx, partition, http.MethodGet, wbAPIPrefix+"/auth/token?state="+url.QueryEscape(state), nil, "", "", "", "", true)
		if err != nil {
			continue
		}
		resp, err := p.svc.Host.HTTPClient().Do(req)
		if err != nil {
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
		resp.Body.Close()
		var body map[string]any
		if json.Unmarshal(raw, &body) != nil {
			continue
		}
		code, hasCode := hostenv.JSONInt64Field(body, "code")
		if !hasCode || (code != 0 && code != 200) {
			continue
		}
		data, _ := body["data"].(map[string]any)
		accessToken := hostenv.FirstString(data, "accessToken", "access_token")
		if accessToken == "" {
			continue
		}
		domain := spi.NonEmptyOr(hostenv.FirstString(data, "domain"), specForPartition(partition).DefaultDomain)
		in := wbUpsertInput{
			Partition:   partition,
			AccessToken: accessToken, RefreshToken: hostenv.FirstString(data, "refreshToken", "refresh_token"),
			TokenType: spi.NonEmptyOr(hostenv.FirstString(data, "tokenType", "token_type"), "Bearer"),
			ExpiresAt: parseWBTokenExpiryMs(data), Domain: domain, AuthRaw: data, ReauthTargetID: reauthID,
		}
		if prof, pErr := p.fetchLoginAccount(ctx, partition, accessToken, state, domain); pErr == nil {
			in.UID, in.Nickname, in.Email = prof.UID, prof.Nickname, prof.Email
			in.EnterpriseID, in.EnterpriseName, in.ProfileRaw = prof.EnterpriseID, prof.EnterpriseName, prof.ProfileRaw
		}
		acc, _, upErr := p.svc.Store.UpsertAccount(ctx, p.buildUpsertCmd(in))
		if upErr != nil {
			p.svc.OAuth.Finish(loginID, "failed", logging.RedactSecrets(upErr.Error()))
			return
		}
		_ = p.svc.Events.TriggerRefreshAccount(ctx, PlatformID, acc.ID, true)
		p.svc.OAuth.Finish(loginID, "completed", "")
		return
	}
}

func (p *Plugin) fetchLoginAccount(ctx context.Context, partition, accessToken, state, domain string) (wbUpsertInput, error) {
	req, err := p.newRequestFor(ctx, partition, http.MethodGet, wbAPIPrefix+"/login/account?state="+url.QueryEscape(state), nil, accessToken, "", "", domain, false)
	if err != nil {
		return wbUpsertInput{}, err
	}
	req.Header.Set("X-No-User-Id", "true")
	req.Header.Set("X-No-Enterprise-Id", "true")
	req.Header.Set("X-No-Department-Info", "true")
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return wbUpsertInput{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		return wbUpsertInput{}, err
	}
	data, _ := doc["data"].(map[string]any)
	return parseWBProfileMap(data), nil
}

func (p *Plugin) fetchAccountsByToken(ctx context.Context, partition, accessToken string) (wbUpsertInput, error) {
	req, err := p.newRequestFor(ctx, partition, http.MethodGet, wbAPIPrefix+"/accounts", nil, accessToken, "", "", "", false)
	if err != nil {
		return wbUpsertInput{}, err
	}
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return wbUpsertInput{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return wbUpsertInput{}, fmt.Errorf("查询 WorkBuddy 账号列表失败 (HTTP %d)", resp.StatusCode)
	}
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		return wbUpsertInput{}, err
	}
	data, _ := doc["data"].(map[string]any)
	arr, _ := data["accounts"].([]any)
	var picked map[string]any
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			if picked == nil {
				picked = m
			}
			if last, _ := m["lastLogin"].(bool); last {
				picked = m
				break
			}
		}
	}
	if picked == nil {
		return wbUpsertInput{}, errors.New("未在 /accounts 中返回有效 WorkBuddy 账号")
	}
	return parseWBProfileMap(picked), nil
}

func (p *Plugin) fetchProfileStrict(ctx context.Context, pl Payload, accessToken, domain string) (wbUpsertInput, error) {
	uid := strings.TrimSpace(pl.UID)
	if uid == "" {
		return wbUpsertInput{}, errors.New("缺少 UID")
	}
	entID := strings.TrimSpace(pl.EnterpriseID)
	req, err := p.newRequestFor(ctx, pl.Partition, http.MethodGet, wbAPIPrefix+"/accounts", nil, accessToken, "", "", domain, false)
	if err != nil {
		return wbUpsertInput{}, err
	}
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return wbUpsertInput{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return wbUpsertInput{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		return wbUpsertInput{}, err
	}
	if code, ok := hostenv.JSONInt64Field(doc, "code"); ok && code != 0 && code != 200 {
		return wbUpsertInput{}, fmt.Errorf("code=%d", code)
	}
	data, _ := doc["data"].(map[string]any)
	arr, _ := data["accounts"].([]any)
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok &&
			strings.TrimSpace(hostenv.FirstString(m, "uid", "id")) == uid &&
			strings.TrimSpace(hostenv.FirstString(m, "enterpriseId", "enterprise_id")) == entID {
			return parseWBProfileMap(m), nil
		}
	}
	return wbUpsertInput{}, errors.New("未匹配 UID/企业身份")
}

func (p *Plugin) refreshToken(ctx context.Context, partition, accessToken, refreshToken, domain string) (map[string]any, error) {
	spec := specForPartition(partition)
	req, err := p.newRequestFor(ctx, partition, http.MethodPost, wbAPIPrefix+"/auth/token/refresh", map[string]any{}, accessToken, "", "", spi.NonEmptyOr(domain, spec.DefaultDomain), false)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Refresh-Token", refreshToken)
	req.Header.Set("X-Auth-Refresh-Source", "plugin")
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("刷新 WorkBuddy Token 失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	code, ok := hostenv.JSONInt64Field(doc, "code")
	if !ok || (code != 0 && code != 200) {
		return nil, fmt.Errorf("刷新 WorkBuddy Token 失败 (code=%d): %s", code, spi.NonEmptyOr(hostenv.FirstString(doc, "message", "msg"), "unknown"))
	}
	data, _ := doc["data"].(map[string]any)
	if data == nil {
		return nil, errors.New("刷新 WorkBuddy Token 响应缺少 data")
	}
	return data, nil
}

func parseWBProfileMap(data map[string]any) wbUpsertInput {
	if data == nil {
		return wbUpsertInput{}
	}
	uid := hostenv.FirstString(data, "uid", "id")
	nick := hostenv.FirstString(data, "nickname", "label", "name")
	email := spi.NonEmptyOr(hostenv.FirstString(data, "email"), spi.NonEmptyOr(nick, uid))
	return wbUpsertInput{
		Email: email, UID: uid, Nickname: nick,
		EnterpriseID: hostenv.FirstString(data, "enterpriseId", "enterprise_id"), EnterpriseName: hostenv.FirstString(data, "enterpriseName", "enterprise_name"),
		ProfileRaw: data,
	}
}

func parseWBTokenExpiryMs(data map[string]any) int64 {
	if v, ok := hostenv.JSONInt64Field(data, "expiresAt", "expires_at"); ok && v > 0 {
		if v < 100_000_000_000 {
			return v * 1000
		}
		return v
	}
	if sec, ok := hostenv.JSONInt64Field(data, "expiresIn", "expires_in"); ok && sec > 0 {
		return time.Now().Add(time.Duration(sec) * time.Second).UnixMilli()
	}
	return 0
}
