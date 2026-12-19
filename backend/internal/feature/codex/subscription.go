package codex

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/feature/codex/proto"
)

const (
	codexAccountsCheckURL = "https://chatgpt.com/backend-api/accounts/check/v4-2023-04-27"
	codexSubscriptionsURL = "https://chatgpt.com/backend-api/subscriptions"
	codexWebReferer       = "https://chatgpt.com/"
	codexWebUserAgent     = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0.0.0 Safari/537.36"
	codexSubQueryTimeout  = 12 * time.Second
)

// fetchSubscriptionMeta 仅用现有 access_token 发起只读 GET 查询（绝不轮换 refresh_token），
// 优先采用工作区 /subscriptions 的真实到期日，失败时静默降级不影响配额刷新。
func (p *Plugin) fetchSubscriptionMeta(ctx context.Context, accessToken, chatgptAccountID, preferredOrgID string) proto.SubscriptionMeta {
	if p.svc.Host == nil || p.svc.Host.HTTPClient() == nil || strings.TrimSpace(accessToken) == "" {
		return proto.SubscriptionMeta{}
	}
	subCtx, cancel := context.WithTimeout(ctx, codexSubQueryTimeout)
	defer cancel()

	var meta proto.SubscriptionMeta
	if checkURL := strings.TrimSpace(p.CheckURL); checkURL != "" {
		if raw, ok := p.doReadOnlySubGET(subCtx, appendTimezoneOffsetQuery(checkURL), accessToken, chatgptAccountID, "/backend-api/accounts/check/v4-2023-04-27", 256*1024); ok {
			meta = proto.ParseAccountCheckMeta(raw, chatgptAccountID, preferredOrgID, time.Now().UnixMilli())
		}
	}
	if meta.FreeWithoutActiveSub {
		return meta
	}
	subAccID := spi.NonEmptyOr(meta.AccountID, strings.TrimSpace(chatgptAccountID))
	subURL := strings.TrimSpace(p.SubscriptionsURL)
	if subAccID == "" || subURL == "" {
		return meta
	}
	if parsed, err := url.Parse(subURL); err == nil {
		q := parsed.Query()
		if q.Get("account_id") == "" {
			q.Set("account_id", subAccID)
			parsed.RawQuery = q.Encode()
			subURL = parsed.String()
		}
	}
	if raw, ok := p.doReadOnlySubGET(subCtx, subURL, accessToken, subAccID, "/backend-api/subscriptions", 128*1024); ok {
		sub := proto.ParseWorkspaceSubscriptionMeta(raw, subAccID)
		if sub.SubscriptionActiveUntil != "" {
			meta.SubscriptionActiveUntil = sub.SubscriptionActiveUntil
		}
		if meta.PlanType == "" {
			meta.PlanType = sub.PlanType
		}
	}
	return meta
}

func (p *Plugin) doReadOnlySubGET(ctx context.Context, rawURL, accessToken, accountID, targetPath string, maxBytes int64) ([]byte, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(accessToken))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Referer", codexWebReferer)
	req.Header.Set("User-Agent", codexWebUserAgent)
	req.Header.Set("x-openai-target-path", targetPath)
	req.Header.Set("x-openai-target-route", targetPath)
	if strings.TrimSpace(accountID) != "" {
		req.Header.Set("ChatGPT-Account-Id", strings.TrimSpace(accountID))
	}
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	return raw, err == nil && len(raw) > 0
}

func appendTimezoneOffsetQuery(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	q := parsed.Query()
	if q.Get("timezone_offset_min") == "" {
		_, offsetSec := time.Now().Zone()
		q.Set("timezone_offset_min", strconv.Itoa(-offsetSec/60))
		parsed.RawQuery = q.Encode()
		return parsed.String()
	}
	return rawURL
}
