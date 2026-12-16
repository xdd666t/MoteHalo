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
)

// 只读取计量字段。引擎返回的密钥、请求头、响应头和失败正文一律不进入流水。
type Usage struct {
	Timestamp time.Time `json:"timestamp"`
	Latency   int64     `json:"latency_ms"`
	Model     string    `json:"model"`
	Endpoint  string    `json:"endpoint"`
	AuthID    string    `json:"auth_id"`
	AuthIndex string    `json:"auth_index"`
	Source    string    `json:"source"`
	Trace     string    `json:"trace_id"`
	Request   string    `json:"request_id"`
	Execution string    `json:"execution_id"`
	Stream    bool      `json:"stream"`
	Failed    bool      `json:"failed"`
	Fail      struct {
		Code      int  `json:"status_code"`
		StateOnly bool `json:"state_only"`
	} `json:"fail"`
	Tokens struct {
		Input  int64 `json:"input_tokens"`
		Cached int64 `json:"cached_tokens"`
		Read   int64 `json:"cache_read_tokens"`
		Output int64 `json:"output_tokens"`
		Total  int64 `json:"total_tokens"`
	} `json:"tokens"`
}

type AuthFile struct {
	Name          string `json:"name"`
	Index         string `json:"auth_index"`
	Status        string `json:"status"`
	StatusMessage string `json:"status_message"`
	Unavailable   bool   `json:"unavailable"`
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
	return rec, true
}
