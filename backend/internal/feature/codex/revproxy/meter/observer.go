package meter

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/feature/codex/revproxy/policy"
)

const (
	maxInspectReqBodyBytes  = 64 * 1024
	maxInspectRespBufBytes  = 256 * 1024
	maxSSELineExtractBytes  = 128 * 1024
	observerReadHeaderGrace = 30 * time.Second
)

// RequestLogRecord 描述单次反代请求的完整追踪记录。
type RequestLogRecord struct {
	ClientID         string  `json:"clientId,omitempty"`
	RequestModel     string  `json:"requestModel,omitempty"`
	ResponseModel    string  `json:"responseModel,omitempty"`
	Reasoning        string  `json:"reasoning,omitempty"`
	ReasoningTokens  int64   `json:"reasoningTokens,omitempty"`
	Tier             string  `json:"tier,omitempty"`
	TTFTMs           int64   `json:"ttftMs,omitempty"`
	SavedUSD         float64 `json:"savedUsd,omitempty"`
	ID               string  `json:"id"`
	TimestampMs      int64   `json:"timestampMs"`
	Method           string  `json:"method"`
	Path             string  `json:"path"`
	Model            string  `json:"model"`
	AccountID        string  `json:"accountId,omitempty"`
	AccountLabel     string  `json:"accountLabel,omitempty"`
	StatusCode       int     `json:"statusCode"`
	Outcome          string  `json:"outcome"` // ok | rate_limit | auth_error | canceled | error
	LatencyMs        int64   `json:"latencyMs"`
	InputTokens      int64   `json:"inputTokens"`
	OutputTokens     int64   `json:"outputTokens"`
	CachedTokens     int64   `json:"cachedTokens"`
	TotalTokens      int64   `json:"totalTokens"`
	EstimatedCostUSD float64 `json:"estimatedCostUsd"`
	Stream           bool    `json:"stream"`
	ErrorMessage     string  `json:"errorMessage,omitempty"`
}

type Observer struct {
	mu       sync.Mutex
	server   *http.Server
	listener net.Listener
	port     int
	target   atomic.Pointer[url.URL]
	apiKey   string
	clients  map[string]string
	guard    *policy.Guard
	active   map[string]RequestLogRecord
	changed  func()
	onRecord func(rec RequestLogRecord)
	estCost  func(model string, inTok, cachedTok, outTok int64) float64
}

func StartObserver(
	port int,
	upstreamURL string,
	apiKey string,
	estCost func(model string, inTok, cachedTok, outTok int64) float64,
	onRecord func(rec RequestLogRecord),
) (*Observer, error) {
	parsed, err := url.Parse(upstreamURL)
	if err != nil {
		return nil, err
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("codex.meterListenPortFailed", addr), err)
	}
	obs := &Observer{
		listener: ln,
		port:     ln.Addr().(*net.TCPAddr).Port,
		apiKey:   apiKey,
		onRecord: onRecord,
		estCost:  estCost,
	}
	obs.target.Store(parsed)
	rp := &httputil.ReverseProxy{
		Transport: newLoopbackTransport(),
		Rewrite: func(pr *httputil.ProxyRequest) {
			cur := obs.target.Load()
			pr.SetURL(cur)
			pr.Out.Host = cur.Host
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, pErr error) {
			if errors.Is(pErr, context.Canceled) || r.Context().Err() != nil {
				w.WriteHeader(499)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":{"message":"local CLIProxyAPI upstream unavailable","type":"proxy_error"}}`))
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		obs.handleRequest(rp, w, r)
	})
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: observerReadHeaderGrace,
	}
	obs.server = srv
	go func() {
		_ = srv.Serve(ln)
	}()
	return obs, nil
}

func (o *Observer) Port() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.port
}

func (o *Observer) Close(ctx context.Context) error {
	o.mu.Lock()
	srv := o.server
	o.server = nil
	o.mu.Unlock()
	if srv == nil {
		return nil
	}
	return srv.Shutdown(ctx)
}

func (o *Observer) authorize(r *http.Request) string {
	o.mu.Lock()
	expected, clients := o.apiKey, o.clients
	o.mu.Unlock()
	if expected == "" || r.URL.Path == "/health" || r.URL.Path == "/healthz" {
		return "default"
	}
	token := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(token), "bearer ") {
		token = strings.TrimSpace(token[7:])
	} else if xk := strings.TrimSpace(r.Header.Get("X-API-Key")); xk != "" {
		token = xk
	}
	if token == "" {
		return ""
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(expected)) == 1 {
		return "default"
	}
	for id, key := range clients {
		if subtle.ConstantTimeCompare([]byte(token), []byte(key)) == 1 {
			return id
		}
	}
	return ""
}

func (o *Observer) handleRequest(rp *httputil.ReverseProxy, w http.ResponseWriter, r *http.Request) {
	clientID := o.authorize(r)
	if clientID == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid local proxy api key","type":"authentication_error"}}`))
		return
	}
	if r.URL.Path == "/health" || r.URL.Path == "/healthz" {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
		return
	}

	origModel, effModel, isStream, deny := o.inspectAndGuardRequest(clientID, r)
	if deny != nil {
		writePolicyDeny(w, deny)
		return
	}
	isTracked := isTrackedAPIPath(r.URL.Path)
	start := time.Now()
	if isTracked {
		defer o.track(RequestLogRecord{
			ClientID:     clientID,
			TimestampMs:  start.UnixMilli(),
			Method:       r.Method,
			Path:         r.URL.Path,
			Model:        effModel,
			RequestModel: origModel,
			Stream:       isStream,
			Outcome:      "active",
		})()
	}
	rw := &inspectResponseWriter{
		ResponseWriter: w,
		statusCode:     http.StatusOK,
		capture:        isTracked,
		startAt:        start,
	}
	// 升级连接由引擎按轮上报。普通流即使因断开而被 ReverseProxy 中止也保留记录。
	if isTracked && o.onRecord != nil && !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		defer func() {
			rec := buildRequestLogRecord(r, rw, origModel, effModel, isStream, time.Since(start), o.estCost)
			rec.ClientID = clientID
			o.onRecord(rec)
		}()
	}
	rp.ServeHTTP(rw, r)
}

func isTrackedAPIPath(p string) bool {
	low := strings.ToLower(strings.TrimSpace(p))
	return strings.HasPrefix(low, "/v1/responses") ||
		strings.HasPrefix(low, "/v1/chat/completions") ||
		strings.HasPrefix(low, "/v1/completions") ||
		strings.HasPrefix(low, "/v1/messages") ||
		strings.HasPrefix(low, "/responses")
}

func peekRequestMeta(r *http.Request) (model string, stream bool) {
	if r.Body == nil || r.Method == http.MethodGet || r.Method == http.MethodHead {
		return "", false
	}
	prefix, err := io.ReadAll(io.LimitReader(r.Body, maxInspectReqBodyBytes))
	if err != nil {
		return "", false
	}
	origBody := r.Body
	r.Body = struct {
		io.Reader
		io.Closer
	}{
		Reader: io.MultiReader(bytes.NewReader(prefix), origBody),
		Closer: origBody,
	}
	var meta struct {
		Model  string `json:"model"`
		Stream bool   `json:"stream"`
	}
	if json.Unmarshal(prefix, &meta) == nil {
		return strings.TrimSpace(meta.Model), meta.Stream
	}
	// 大体量请求被截断在 64KB 时，降级提取开头的 "model" 字段
	if idx := bytes.Index(prefix, []byte(`"model"`)); idx >= 0 {
		sub := string(prefix[idx:])
		if colon := strings.IndexByte(sub, ':'); colon >= 0 {
			rest := strings.TrimSpace(sub[colon+1:])
			if len(rest) > 1 && rest[0] == '"' {
				if end := strings.IndexByte(rest[1:], '"'); end > 0 && end < 120 {
					model = strings.TrimSpace(rest[1 : 1+end])
				}
			}
		}
	}
	stream = bytes.Contains(prefix, []byte(`"stream":true`)) || bytes.Contains(prefix, []byte(`"stream": true`))
	return model, stream
}

type inspectResponseWriter struct {
	http.ResponseWriter
	statusCode  int
	wroteHeader bool
	capture     bool
	isSSE       bool
	startAt     time.Time
	ttftMs      int64
	bodyBuf     bytes.Buffer
	sseCarry    string
	terminal    bool
	usage       extractedUsage
	errText     string
	respModel   string
}

type extractedUsage struct {
	inputTokens  int64
	outputTokens int64
	cachedTokens int64
	totalTokens  int64
}

func (w *inspectResponseWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.statusCode = code
		w.wroteHeader = true
		ct := strings.ToLower(w.Header().Get("Content-Type"))
		w.isSSE = strings.Contains(ct, "text/event-stream")
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *inspectResponseWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if w.ttftMs == 0 && len(p) > 0 && !w.startAt.IsZero() {
		w.ttftMs = max(1, time.Since(w.startAt).Milliseconds())
	}
	if w.capture && len(p) > 0 {
		if w.isSSE {
			w.sniffSSEChunk(p)
		} else if w.bodyBuf.Len() < maxInspectRespBufBytes {
			rem := maxInspectRespBufBytes - w.bodyBuf.Len()
			if len(p) > rem {
				w.bodyBuf.Write(p[:rem])
			} else {
				w.bodyBuf.Write(p)
			}
		}
	}
	return w.ResponseWriter.Write(p)
}

func (w *inspectResponseWriter) Flush() {
	if fl, ok := w.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

func (w *inspectResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("underlying ResponseWriter does not implement http.Hijacker")
	}
	return hj.Hijack()
}

func (w *inspectResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *inspectResponseWriter) sniffSSEChunk(p []byte) {
	text := w.sseCarry + string(p)
	lines := strings.Split(text, "\n")
	if len(lines) == 0 {
		return
	}
	w.sseCarry = lines[len(lines)-1]
	if len(w.sseCarry) > maxSSELineExtractBytes {
		w.sseCarry = ""
	}
	for _, line := range lines[:len(lines)-1] {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
		w.checkTerminal(payload)
		if payload == "" || payload == "[DONE]" {
			continue
		}
		extractUsageFromJSON([]byte(payload), &w.usage, &w.respModel, &w.errText)
	}
}

func extractUsageFromJSON(raw []byte, out *extractedUsage, modelOut, errOut *string) {
	if len(raw) == 0 || raw[0] != '{' {
		return
	}
	var root map[string]any
	if json.Unmarshal(raw, &root) != nil {
		return
	}
	if m, ok := root["model"].(string); ok && strings.TrimSpace(m) != "" {
		*modelOut = strings.TrimSpace(m)
	}
	if respObj, ok := root["response"].(map[string]any); ok {
		if m, okM := respObj["model"].(string); okM && strings.TrimSpace(m) != "" {
			*modelOut = strings.TrimSpace(m)
		}
		if uObj, okU := respObj["usage"].(map[string]any); okU {
			applyUsageMap(uObj, out)
		}
	}
	if uObj, ok := root["usage"].(map[string]any); ok {
		applyUsageMap(uObj, out)
	}
	if errObj, ok := root["error"].(map[string]any); ok {
		if msg, okM := errObj["message"].(string); okM && strings.TrimSpace(msg) != "" {
			*errOut = strings.TrimSpace(msg)
		}
	}
}

func applyUsageMap(u map[string]any, out *extractedUsage) {
	if v := jsonInt64(u["input_tokens"]); v > 0 {
		out.inputTokens = v
	} else if v := jsonInt64(u["prompt_tokens"]); v > 0 {
		out.inputTokens = v
	}
	if v := jsonInt64(u["output_tokens"]); v > 0 {
		out.outputTokens = v
	} else if v := jsonInt64(u["completion_tokens"]); v > 0 {
		out.outputTokens = v
	}
	if det, ok := u["input_tokens_details"].(map[string]any); ok {
		if c := jsonInt64(det["cached_tokens"]); c > 0 {
			out.cachedTokens = c
		}
	}
	if det, ok := u["prompt_tokens_details"].(map[string]any); ok {
		if c := jsonInt64(det["cached_tokens"]); c > 0 {
			out.cachedTokens = c
		}
	}
	if v := jsonInt64(u["total_tokens"]); v > 0 {
		out.totalTokens = v
	}
	if out.totalTokens == 0 && (out.inputTokens > 0 || out.outputTokens > 0) {
		out.totalTokens = out.inputTokens + out.outputTokens
	}
}

func jsonInt64(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	default:
		return 0
	}
}

// CLIProxyAPI v8 响应头带时间和路由索引前缀，队列只返回末尾的 trace_id。
func responseTraceID(header string) string {
	parts := strings.SplitN(strings.TrimSpace(header), "-", 3)
	if len(parts) == 3 && len(parts[0]) == 14 {
		return parts[2]
	}
	return header
}

func buildRequestLogRecord(
	r *http.Request,
	rw *inspectResponseWriter,
	origModel, effModel string,
	isStream bool,
	elapsed time.Duration,
	estCost func(model string, inTok, cachedTok, outTok int64) float64,
) RequestLogRecord {
	if !rw.isSSE && rw.bodyBuf.Len() > 0 {
		extractUsageFromJSON(rw.bodyBuf.Bytes(), &rw.usage, &rw.respModel, &rw.errText)
	}
	if rw.isSSE && strings.HasPrefix(strings.TrimSpace(rw.sseCarry), "data:") {
		payload := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rw.sseCarry), "data:"))
		extractUsageFromJSON([]byte(payload), &rw.usage, &rw.respModel, &rw.errText)
	}

	model := strings.TrimSpace(rw.respModel)
	if model == "" {
		model = strings.TrimSpace(effModel)
	}
	if model == "" {
		model = strings.TrimSpace(origModel)
	}
	if model == "" {
		model = "codex"
	}

	status := rw.statusCode
	outcome := classifyOutcome(status, r.Context().Err() != nil)
	if outcome == "ok" && rw.isSSE && !rw.terminal && rw.usage.totalTokens == 0 {
		outcome = "incomplete"
	}
	errMsg := logging.RedactSecrets(strings.TrimSpace(rw.errText))
	if len(errMsg) > 240 {
		errMsg = errMsg[:240] + "..."
	}
	cost := 0.0
	if estCost != nil && rw.usage.totalTokens > 0 {
		cost = estCost(model, rw.usage.inputTokens, rw.usage.cachedTokens, rw.usage.outputTokens)
	}
	acctHint := strings.TrimSpace(rw.Header().Get("X-CLIProxy-Auth"))
	if acctHint == "" {
		acctHint = strings.TrimSpace(rw.Header().Get("X-Upstream-Account"))
	}
	return RequestLogRecord{
		ID:          traceKey(responseTraceID(rw.Header().Get("X-Cpa-Trace-Id"))),
		TimestampMs: time.Now().UnixMilli(),
		Method:      r.Method,
		Path:        r.URL.Path,
		Model:       model, RequestModel: origModel, ResponseModel: rw.respModel,
		AccountLabel:     acctHint,
		StatusCode:       status,
		Outcome:          outcome,
		LatencyMs:        elapsed.Milliseconds(),
		TTFTMs:           rw.ttftMs,
		InputTokens:      rw.usage.inputTokens,
		OutputTokens:     rw.usage.outputTokens,
		CachedTokens:     rw.usage.cachedTokens,
		TotalTokens:      rw.usage.totalTokens,
		EstimatedCostUSD: cost,
		Stream:           isStream || rw.isSSE,
		ErrorMessage:     errMsg,
	}
}

func classifyOutcome(status int, ctxCanceled bool) string {
	if ctxCanceled || status == 499 {
		return "canceled"
	}
	if status >= 200 && status < 300 {
		return "ok"
	}
	if status == http.StatusTooManyRequests {
		return "rate_limit"
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return "auth_error"
	}
	return "error"
}
