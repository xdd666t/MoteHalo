package probe

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
)

const defaultProbeURL = "https://chatgpt.com/backend-api/wham/usage"

// AccountProbeInput 描述对单个 Codex OAuth 账号进行零 Token 消耗连通性拨测的入参。
type AccountProbeInput struct {
	AccountID    string
	AccessToken  string
	ChatGPTAccID string
	ProxyURL     string
	EndpointURL  string
}

// AccountProbeResult 记录单次账号拨测的延迟、状态码与可读结论。
type AccountProbeResult struct {
	AccountID   string `json:"accountId"`
	OK          bool   `json:"ok"`
	StatusCode  int    `json:"statusCode"`
	LatencyMs   int64  `json:"latencyMs"`
	Detail      string `json:"detail"`
	CheckedAtMs int64  `json:"checkedAtMs"`
}

func buildProbeClient(base *http.Client, proxyURL string, timeout time.Duration) *http.Client {
	tr := &http.Transport{
		DisableKeepAlives: true,
	}
	if base != nil {
		if bt, ok := base.Transport.(*http.Transport); ok && bt != nil {
			tr = bt.Clone()
			tr.DisableKeepAlives = true
		}
	}
	trimmed := strings.TrimSpace(proxyURL)
	switch {
	case strings.EqualFold(trimmed, "direct"):
		tr.Proxy = nil
	case trimmed != "":
		if parsed, err := url.Parse(trimmed); err == nil {
			tr.Proxy = http.ProxyURL(parsed)
		}
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// ProbeAccount 向 Codex 官方 wham/usage 接口发起零 Token 消耗的实时连通性与延迟拨测。
func ProbeAccount(ctx context.Context, base *http.Client, in AccountProbeInput) AccountProbeResult {
	now := time.Now()
	res := AccountProbeResult{
		AccountID:   in.AccountID,
		CheckedAtMs: now.UnixMilli(),
	}
	token := strings.TrimSpace(in.AccessToken)
	if token == "" {
		res.Detail = i18n.T("codex.probeMissingAccessToken")
		return res
	}
	target := strings.TrimSpace(in.EndpointURL)
	if target == "" {
		target = defaultProbeURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		res.Detail = i18n.T("codex.probeBuildReqFailed", err.Error())
		return res
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "codex_cli_rs/0.1.0")
	if cid := strings.TrimSpace(in.ChatGPTAccID); cid != "" {
		req.Header.Set("ChatGPT-Account-Id", cid)
	}

	client := buildProbeClient(base, in.ProxyURL, 12*time.Second)
	resp, err := client.Do(req)
	res.LatencyMs = time.Since(now).Milliseconds()
	res.CheckedAtMs = time.Now().UnixMilli()
	if err != nil {
		res.Detail = i18n.T("codex.probeConnectFailed", err.Error())
		return res
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	res.StatusCode = resp.StatusCode
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		res.OK = true
		res.Detail = i18n.T("codex.probeOk", res.LatencyMs)
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		res.Detail = i18n.T("codex.probeAuthDenied", resp.StatusCode)
	case resp.StatusCode == http.StatusTooManyRequests:
		res.Detail = i18n.T("codex.probeRateLimited")
	default:
		res.Detail = i18n.T("codex.probeAbnormalHTTP", resp.StatusCode)
	}
	return res
}
