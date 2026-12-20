package meter

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/codex/locales"
)

// 客户端标识仅在内存匹配。引擎返回的密钥、请求头、响应头和失败正文一律不进入流水。
type Usage struct {
	ResponseHeaders http.Header `json:"response_headers"`
	Timestamp       time.Time   `json:"timestamp"`
	TTFT            int64       `json:"ttft_ms"`
	ResponseModel   string      `json:"response_model"`
	Alias           string      `json:"alias"`
	Reasoning       string      `json:"reasoning_effort"`
	Tier            string      `json:"effective_service_tier"`
	ClientKey       string      `json:"api_key"`
	Latency         int64       `json:"latency_ms"`
	Model           string      `json:"model"`
	Endpoint        string      `json:"endpoint"`
	AuthID          string      `json:"auth_id"`
	AuthIndex       string      `json:"auth_index"`
	Source          string      `json:"source"`
	Trace           string      `json:"trace_id"`
	Request         string      `json:"request_id"`
	Execution       string      `json:"execution_id"`
	Stream          bool        `json:"stream"`
	Failed          bool        `json:"failed"`
	Fail            struct {
		Code      int  `json:"status_code"`
		StateOnly bool `json:"state_only"`
	} `json:"fail"`
	Tokens struct {
		Reasoning int64 `json:"reasoning_tokens"`
		Input     int64 `json:"input_tokens"`
		Cached    int64 `json:"cached_tokens"`
		Read      int64 `json:"cache_read_tokens"`
		Output    int64 `json:"output_tokens"`
		Total     int64 `json:"total_tokens"`
	} `json:"tokens"`
}

type AuthFile struct {
	NextRetry     time.Time `json:"next_retry_after"`
	Name          string    `json:"name"`
	Index         string    `json:"auth_index"`
	Status        string    `json:"status"`
	StatusMessage string    `json:"status_message"`
	Unavailable   bool      `json:"unavailable"`
}

var localClient = &http.Client{
	Timeout:       3 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func readManagement(ctx context.Context, port int, key, path string, dst any) error {
	target := fmt.Sprintf("http://127.0.0.1:%d/v0/management/%s", port, path)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := localClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("CLIProxyAPI %s: HTTP %d", path, resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(dst)
}

func FetchAuthFiles(ctx context.Context, port int, key string) ([]AuthFile, error) {
	var payload struct {
		Files []AuthFile `json:"files"`
	}
	err := readManagement(ctx, port, key, "auth-files", &payload)
	return payload.Files, err
}

func PopUsage(ctx context.Context, port int, key string) ([]Usage, error) {
	var items []Usage
	err := readManagement(ctx, port, key, "usage-queue?count=64", &items)
	return items, err
}

func traceKey(id string) string {
	if strings.TrimSpace(id) == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(id))
	return fmt.Sprintf("req_%x", sum[:16])
}

func (u Usage) Record(estimate func(string, int64, int64, int64) float64) (RequestLogRecord, bool) {
	method, path, ok := strings.Cut(strings.TrimSpace(u.Endpoint), " ")
	if !ok {
		method, path = "POST", method
	}
	path, _, _ = strings.Cut(path, "?")
	if u.Fail.StateOnly || !isTrackedAPIPath(path) {
		return RequestLogRecord{}, false
	}
	id := u.Trace
	if id == "" {
		id = u.Request
	}
	// 一个 WebSocket 握手对应多轮执行，不能用连接级 trace_id 去重。
	if method == "GET" || method == "WS" {
		id = u.Execution
		if id == "" {
			id = fmt.Sprintf("%s:%d", u.Request, u.Timestamp.UnixNano())
		}
	}
	status := u.Fail.Code
	if status <= 0 {
		status = 200
	}
	if u.Failed && status < 400 {
		status = 502
	}
	t := u.Tokens
	rec := RequestLogRecord{
		TTFTMs: max(0, u.TTFT), RequestModel: u.Alias, ResponseModel: u.ResponseModel, Reasoning: u.Reasoning, Tier: u.Tier, ReasoningTokens: t.Reasoning,
		ID: traceKey(id), Method: method, Path: path, Model: strings.TrimSpace(u.Model),
		TimestampMs: u.Timestamp.UnixMilli() + max(0, u.Latency), LatencyMs: max(0, u.Latency),
		StatusCode: status, Outcome: classifyOutcome(status, false), Stream: u.Stream || method == "GET" || method == "WS",
		InputTokens: max(0, t.Input), OutputTokens: max(0, t.Output),
	}
	if rec.Model == "" {
		rec.Model = "codex"
	}
	rec.CachedTokens = min(rec.InputTokens, max(0, t.Cached, t.Read))
	rec.TotalTokens = max(t.Total, rec.InputTokens+rec.OutputTokens)
	if estimate != nil && rec.TotalTokens > 0 {
		rec.EstimatedCostUSD = estimate(rec.Model, rec.InputTokens, rec.CachedTokens, rec.OutputTokens)
	}
	if estimate != nil && rec.CachedTokens > 0 {
		rec.SavedUSD = max(0, estimate(rec.Model, rec.InputTokens, 0, rec.OutputTokens)-rec.EstimatedCostUSD)
	}
	return rec, true
}

// Health 保留结构化重置时间，绝不把上游错误正文传入卡片。
func (f AuthFile) Health() (string, int64, bool) {
	var body struct {
		Error struct {
			Type    string
			Code    string
			Message string
			Resets  int64 `json:"resets_at"`
		}
		Detail struct {
			Code    string
			Message string
		}
	}
	_ = json.Unmarshal([]byte(f.StatusMessage), &body)
	reason := strings.ToLower(strings.Join([]string{
		body.Error.Type,
		body.Error.Code,
		body.Error.Message,
		body.Detail.Code,
		body.Detail.Message,
		f.StatusMessage,
	}, " "))
	until := max(0, f.NextRetry.UnixMilli())
	if untilMs := body.Error.Resets; untilMs > 0 {
		until = untilMs
		if untilMs < 100000000000 {
			until *= 1000
		}
	}
	if until <= time.Now().UnixMilli() {
		until = 0
	}
	switch {
	case strings.Contains(reason, "usage_limit_reached") || strings.Contains(reason, "usage limit has been reached"):
		return i18n.T("codex.meterExhausted"), until, true
	case strings.Contains(reason, "rate_limit") || strings.Contains(reason, "429"):
		return i18n.T("codex.meterRateLimited"), until, true
	case isReauthStatusReason(reason):
		return i18n.T("codex.reauthRequired"), 0, false
	case until > 0:
		return i18n.T("codex.meterCooling"), until, true
	}
	return i18n.T("codex.meterUnavailable"), 0, false
}

func isReauthStatusReason(reason string) bool {
	if strings.Contains(reason, "unsupported_country_region") || strings.Contains(reason, "refresh_token_reused") {
		return false
	}
	for _, kw := range []string{
		"401",
		"unauthorized",
		"invalid_token",
		"token_expired",
		"refresh_token_expired",
		"refresh_token_invalidated",
		"token_revoked",
		"token_invalidated",
		"invalid_grant",
		"invalid_refresh_token",
		"session_expired",
		"authentication token is expired",
		"authentication token has been invalidated",
		"signing in again",
		"reauth",
	} {
		if strings.Contains(reason, kw) {
			return true
		}
	}
	return false
}
