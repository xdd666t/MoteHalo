package wxide

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/codebuddy/locales"
)

func FetchQRSession(ctx context.Context, client *http.Client, ua, qrAppID string) (string, string, error) {
	pageReq, err := http.NewRequestWithContext(ctx, http.MethodGet, QRConnectPageURL(qrAppID), nil)
	if err != nil {
		return "", "", err
	}
	pageReq.Header.Set("User-Agent", ua)
	pageResp, err := client.Do(pageReq)
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", i18n.T("codebuddy.wxRequestLoginPageFailed"), err)
	}
	defer pageResp.Body.Close()
	if pageResp.StatusCode < 200 || pageResp.StatusCode >= 300 {
		return "", "", errors.New(i18n.T("codebuddy.wxRequestLoginPageHTTP", pageResp.StatusCode))
	}
	pageBody, _ := io.ReadAll(io.LimitReader(pageResp.Body, 512*1024))
	uuid := ExtractLoginUUID(string(pageBody))
	if uuid == "" {
		return "", "", errors.New(i18n.T("codebuddy.wxLoginPageMissingUUID"))
	}

	imgReq, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://open.weixin.qq.com/connect/qrcode/"+url.PathEscape(uuid), nil)
	if err != nil {
		return "", "", err
	}
	imgReq.Header.Set("User-Agent", ua)
	imgResp, err := client.Do(imgReq)
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", i18n.T("codebuddy.wxRequestQRImageFailed"), err)
	}
	defer imgResp.Body.Close()
	if imgResp.StatusCode < 200 || imgResp.StatusCode >= 300 {
		return "", "", errors.New(i18n.T("codebuddy.wxRequestQRImageHTTP", imgResp.StatusCode))
	}
	imgBytes, err := io.ReadAll(io.LimitReader(imgResp.Body, MaxQRImageBytes+1))
	if err != nil {
		return "", "", err
	}
	if len(imgBytes) > MaxQRImageBytes {
		return "", "", errors.New(i18n.T("codebuddy.wxQRImageTooLarge"))
	}
	mime, err := detectQRImageMIME(imgBytes)
	if err != nil {
		return "", "", err
	}
	return uuid, "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(imgBytes), nil
}

func detectQRImageMIME(imgBytes []byte) (string, error) {
	switch {
	case bytes.HasPrefix(imgBytes, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}):
		return "image/png", nil
	case bytes.HasPrefix(imgBytes, []byte{0xFF, 0xD8, 0xFF}):
		return "image/jpeg", nil
	case bytes.HasPrefix(imgBytes, []byte("GIF87a")) || bytes.HasPrefix(imgBytes, []byte("GIF89a")):
		return "image/gif", nil
	default:
		return "", errors.New(i18n.T("codebuddy.wxQRImageInvalid"))
	}
}

func PollQROnce(ctx context.Context, client *http.Client, ua, uuid string) (int64, string, error) {
	pollURL := "https://lp.open.weixin.qq.com/connect/l/qrconnect?uuid=" + url.QueryEscape(uuid)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pollURL, nil)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Referer", "https://open.weixin.qq.com/")
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	_ = resp.Body.Close()
	errCode, code := ParseLoginPoll(string(body))
	return errCode, code, nil
}

func ExchangeCodeForTokenData(ctx context.Context, client *http.Client, ua, wxCode string) (map[string]any, error) {
	ticket, err := exchangeCodeForTicket(ctx, client, ua, wxCode)
	if err != nil {
		return nil, err
	}
	escTicket := url.QueryEscape(ticket)
	sandbox := fetchDevtoolsJSON(ctx, client, ua, fmt.Sprintf("%s/wxa-dev-logic/getsandbox?tab=miniprogram&newticket=%s&os=win&clientversion=%s", ServiceWechat, escTicket, DevtoolsClientVer))
	var member map[string]any
	if sandbox == nil || strings.TrimSpace(hostenv.FirstString(sandbox, "appid")) == "" {
		member = fetchDevtoolsJSON(ctx, client, ua, fmt.Sprintf("%s/wxa-dev-logic/getweappmember?newticket=%s&os=win&clientversion=%s", ServiceWechat, escTicket, DevtoolsClientVer))
	}
	appID, err := ResolveAppID(sandbox, member)
	if err != nil {
		return nil, err
	}
	tmpBody := fetchDevtoolsJSON(ctx, client, ua, fmt.Sprintf("%s/wxa-dev-qbase/gitgentmpcode?codetype=6&appid=%s&pluginid=%s&projectid=&os=win&clientversion=%s&newticket=%s",
		ServiceWechat, url.QueryEscape(appID), PluginID, DevtoolsClientVer, escTicket))
	if tmpBody == nil {
		return nil, errors.New(i18n.T("codebuddy.wxRequestTmpCodeFailed"))
	}
	tmpCode, err := ExtractTmpCode(tmpBody)
	if err != nil {
		return nil, err
	}
	return exchangeTmpCodeForToken(ctx, client, ua, tmpCode)
}

func exchangeCodeForTicket(ctx context.Context, client *http.Client, ua, wxCode string) (string, error) {
	q := url.Values{"code": {wxCode}, "state": {"login"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, DevtoolsRedirect+"?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Referer", "https://open.weixin.qq.com/")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("codebuddy.wxRequestTicketFailed"), err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	_ = resp.Body.Close()
	ticket := strings.TrimSpace(resp.Header.Get("debugger-newticket"))
	if ticket == "" {
		return "", errors.New(i18n.T("codebuddy.wxMissingNewTicket"))
	}
	return ticket, nil
}

func fetchDevtoolsJSON(ctx context.Context, client *http.Client, ua, endpoint string) map[string]any {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil
	}
	r.Header.Set("User-Agent", ua)
	resp, err := client.Do(r)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var obj map[string]any
	_ = json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&obj)
	return obj
}

func exchangeTmpCodeForToken(ctx context.Context, client *http.Client, ua, tmpCode string) (map[string]any, error) {
	exReq, err := http.NewRequestWithContext(ctx, http.MethodPost, APIEndpoint+"/v2/auth/token/wxide?tmpCode="+url.QueryEscape(tmpCode), bytes.NewReader([]byte("{}")))
	if err != nil {
		return nil, err
	}
	exReq.Header.Set("User-Agent", ua)
	exReq.Header.Set("X-Domain", "copilot.tencent.com")
	exReq.Header.Set("Content-Type", "application/json")
	exResp, err := client.Do(exReq)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("codebuddy.wxExchangeTokenFailed"), err)
	}
	defer exResp.Body.Close()
	var exBody map[string]any
	if err = json.NewDecoder(io.LimitReader(exResp.Body, 256*1024)).Decode(&exBody); err != nil {
		return nil, err
	}
	return ExtractExchangeData(exBody)
}
