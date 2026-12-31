package appserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/proto"
)

// TurnIdleTimeoutForEffort 根据推理强度返回匹配官方 CLI stream_idle_timeout_ms 量级的空闲无输出超时。
func TurnIdleTimeoutForEffort(effort string) time.Duration {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "max", "ultra":
		return 300 * time.Second
	case "xhigh":
		return 240 * time.Second
	case "high":
		return 180 * time.Second
	default:
		return DefaultTurnIdleTimeout
	}
}

func (s *stdioSession) RunTurn(ctx context.Context, req TurnRequest) (TurnResult, error) {
	idleTimeout := req.IdleTimeout
	if idleTimeout <= 0 {
		idleTimeout = TurnIdleTimeoutForEffort(req.Effort)
	}
	if req.OnProgress != nil {
		req.OnProgress(TurnProgress{Stage: "connecting"})
	}
	threadID, startedModel, err := s.startEphemeralThread(ctx, req)
	if err != nil {
		return TurnResult{}, err
	}
	turnID, err := s.startTurn(ctx, threadID, req)
	if err != nil {
		return TurnResult{}, err
	}
	return s.waitTurnLoop(ctx, threadID, turnID, startedModel, idleTimeout, req.OnProgress)
}

func (s *stdioSession) startEphemeralThread(ctx context.Context, req TurnRequest) (string, string, error) {
	params := map[string]any{
		"cwd":            req.WorkspaceDir,
		"ephemeral":      true,
		"sandbox":        "read-only",
		"approvalPolicy": "never",
		"config":         map[string]any{"web_search": "disabled"},
	}
	if m := strings.TrimSpace(req.Model); m != "" {
		params["model"] = m
	}
	if di := strings.TrimSpace(req.DeveloperInstructions); di != "" {
		params["developerInstructions"] = di
	}
	raw, err := s.call(ctx, "thread/start", params, DefaultCallTimeout, nil)
	if err != nil {
		return "", "", err
	}
	var resp struct {
		Model  string `json:"model"`
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil || strings.TrimSpace(resp.Thread.ID) == "" {
		return "", "", errors.New(i18n.T("codex.turnStartMissingThreadID"))
	}
	return strings.TrimSpace(resp.Thread.ID), strings.TrimSpace(resp.Model), nil
}

func (s *stdioSession) startTurn(ctx context.Context, threadID string, req TurnRequest) (string, error) {
	params := map[string]any{
		"threadId":       threadID,
		"cwd":            req.WorkspaceDir,
		"approvalPolicy": "never",
		"input":          []map[string]any{{"type": "text", "text": req.Prompt}},
	}
	if m := strings.TrimSpace(req.Model); m != "" {
		params["model"] = m
	}
	if ef := strings.TrimSpace(req.Effort); ef != "" {
		params["effort"] = ef
	}
	raw, err := s.call(ctx, "turn/start", params, DefaultCallTimeout, nil)
	if err != nil {
		return "", err
	}
	var resp struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("codex.turnStartParseFailed"), err)
	}
	return strings.TrimSpace(resp.Turn.ID), nil
}

type turnLoopState struct {
	threadID      string
	turnID        string
	responseModel string
	reroutedFrom  string
	deltaBuf      strings.Builder
	fallbackMsg   string
	usage         *TokenUsage
	rateLimits    *RateLimitsResult
	lastStage     string
	lastErr       *RPCError
	onProgress    func(TurnProgress)
}

func (s *stdioSession) waitTurnLoop(ctx context.Context, threadID, turnID, startedModel string, idleTimeout time.Duration, onProgress func(TurnProgress)) (TurnResult, error) {
	st := &turnLoopState{
		threadID: threadID, turnID: turnID, responseModel: startedModel,
		lastStage: "waiting", onProgress: onProgress,
	}
	st.emitProgress("waiting", "")
	timer := time.NewTimer(idleTimeout)
	defer timer.Stop()
	resetIdle := func() {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(idleTimeout)
	}
	for {
		select {
		case <-ctx.Done():
			return TurnResult{ResponseModel: st.responseModel, ReroutedFrom: st.reroutedFrom, Usage: st.usage, RateLimits: st.rateLimits}, ctx.Err()
		case <-timer.C:
			return TurnResult{ResponseModel: st.responseModel, ReroutedFrom: st.reroutedFrom, Usage: st.usage, RateLimits: st.rateLimits}, st.idleTimeoutErr(idleTimeout)
		case line, ok := <-s.proc.Stdout():
			if !ok {
				return TurnResult{ResponseModel: st.responseModel, ReroutedFrom: st.reroutedFrom, Usage: st.usage, RateLimits: st.rateLimits}, s.eofError("turn/start")
			}
			resetIdle()
			var env rpcEnvelope
			if json.Unmarshal([]byte(line), &env) != nil {
				continue
			}
			if env.ID != nil && env.Method != "" {
				s.rejectServerRequest(env.ID)
				continue
			}
			done, res, err := st.handleNotification(env.Method, env.Params)
			if done {
				return res, err
			}
		}
	}
}

func (st *turnLoopState) idleTimeoutErr(d time.Duration) error {
	stageLabel := i18n.T("codex.turnStageWaiting")
	switch st.lastStage {
	case "reconnecting":
		stageLabel = i18n.T("codex.turnStageReconnecting")
	case "thinking":
		stageLabel = i18n.T("codex.turnStageThinking")
	case "streaming":
		stageLabel = i18n.T("codex.turnStageStreaming", len([]rune(st.deltaBuf.String())))
	}
	msg := i18n.T("codex.turnIdleTimeout", d.Round(time.Second), stageLabel)
	if st.lastErr != nil && strings.TrimSpace(st.lastErr.Error()) != "" {
		msg += i18n.T("codex.turnLastErrorSuffix", strings.TrimSpace(st.lastErr.Error()))
	}
	return &RPCError{Method: "turn/start", Message: msg, IsIdleTimeout: true}
}

func (st *turnLoopState) handleNotification(method string, params json.RawMessage) (bool, TurnResult, error) {
	switch method {
	case "turn/started":
		st.emitProgress("waiting", "")
	case "item/reasoning/summaryTextDelta", "item/reasoning/textDelta":
		st.lastErr = nil
		st.emitProgress("thinking", "")
	case "item/agentMessage/delta":
		var n struct {
			Delta string `json:"delta"`
		}
		if json.Unmarshal(params, &n) == nil && n.Delta != "" {
			st.lastErr = nil
			st.deltaBuf.WriteString(n.Delta)
			st.emitProgress("streaming", n.Delta)
		}
	case "item/completed":
		st.captureCompletedItem(params)
	case "thread/tokenUsage/updated":
		st.captureTokenUsage(params)
	case "model/rerouted":
		st.captureRerouted(params)
	case "account/rateLimits/updated":
		st.captureRateLimits(params)
	case "error":
		var n struct {
			WillRetry bool         `json:"willRetry"`
			Error     *turnWireErr `json:"error"`
		}
		if json.Unmarshal(params, &n) == nil && n.Error != nil {
			rpcErr := classifyTurnWireError(n.Error)
			st.lastErr = rpcErr
			if !n.WillRetry {
				return true, st.buildResult(), rpcErr
			}
			st.emitProgress("reconnecting", "")
		}
	case "turn/completed":
		return st.handleTurnCompleted(params)
	}
	return false, TurnResult{}, nil
}

func (st *turnLoopState) captureRerouted(params json.RawMessage) {
	var n struct {
		FromModel string `json:"fromModel"`
		ToModel   string `json:"toModel"`
	}
	if json.Unmarshal(params, &n) != nil {
		return
	}
	if s := strings.TrimSpace(n.FromModel); s != "" {
		st.reroutedFrom = s
	}
	if s := strings.TrimSpace(n.ToModel); s != "" {
		st.responseModel = s
	}
}

func (st *turnLoopState) captureRateLimits(params json.RawMessage) {
	var n struct {
		RateLimits json.RawMessage `json:"rateLimits"`
	}
	if json.Unmarshal(params, &n) != nil || len(n.RateLimits) == 0 {
		return
	}
	if rl, err := parseRateLimitSnapshot(n.RateLimits); err == nil {
		st.rateLimits = &rl
	}
}

func (st *turnLoopState) emitProgress(stage, delta string) {
	st.lastStage = stage
	if st.onProgress == nil {
		return
	}
	full := st.deltaBuf.String()
	st.onProgress(TurnProgress{
		Stage:            stage,
		Delta:            delta,
		AccumulatedChars: len([]rune(full)),
		Preview:          proto.TruncateRunes(full, 800),
	})
}

func (st *turnLoopState) captureCompletedItem(params json.RawMessage) {
	var n struct {
		Item map[string]any `json:"item"`
	}
	if json.Unmarshal(params, &n) != nil || n.Item == nil {
		return
	}
	t := strings.ToLower(hostenv.FirstString(n.Item, "type"))
	if t != "agentmessage" && t != "agent_message" && t != "message" {
		return
	}
	if txt := extractItemText(n.Item); txt != "" {
		st.fallbackMsg = txt
	}
}

func (st *turnLoopState) captureTokenUsage(params json.RawMessage) {
	var n struct {
		TokenUsage struct {
			Last  *tokenBreakdown `json:"last"`
			Total *tokenBreakdown `json:"total"`
		} `json:"tokenUsage"`
	}
	if json.Unmarshal(params, &n) != nil {
		return
	}
	src := n.TokenUsage.Total
	if src == nil {
		src = n.TokenUsage.Last
	}
	if src == nil {
		return
	}
	tot := src.TotalTokens
	if tot == 0 {
		tot = src.InputTokens + src.OutputTokens
	}
	st.usage = &TokenUsage{
		InputTokens: src.InputTokens, CachedInputTokens: src.CachedInputTokens,
		OutputTokens: src.OutputTokens, TotalTokens: tot,
	}
}

func (st *turnLoopState) handleTurnCompleted(params json.RawMessage) (bool, TurnResult, error) {
	var n struct {
		Turn struct {
			Status string           `json:"status"`
			Error  *turnWireErr     `json:"error"`
			Items  []map[string]any `json:"items"`
		} `json:"turn"`
	}
	if json.Unmarshal(params, &n) != nil {
		return true, st.buildResult(), errors.New(i18n.T("codex.turnCompletedParseFailed"))
	}
	for _, it := range n.Turn.Items {
		t := strings.ToLower(hostenv.FirstString(it, "type"))
		if t == "agentmessage" || t == "agent_message" || t == "message" {
			if txt := extractItemText(it); txt != "" {
				st.fallbackMsg = txt
			}
		}
	}
	if n.Turn.Error != nil {
		return true, st.buildResult(), classifyTurnWireError(n.Turn.Error)
	}
	status := strings.ToLower(strings.TrimSpace(n.Turn.Status))
	if status != "" && status != "completed" {
		if st.lastErr != nil {
			return true, st.buildResult(), st.lastErr
		}
		return true, st.buildResult(), &RPCError{Method: "turn/start", Message: i18n.T("codex.turnIncomplete", status)}
	}
	res := st.buildResult()
	if strings.TrimSpace(res.Reply) == "" {
		return true, res, &RPCError{Method: "turn/start", Message: i18n.T("codex.turnEmptyReply")}
	}
	return true, res, nil
}

func (st *turnLoopState) buildResult() TurnResult {
	reply := strings.TrimSpace(st.deltaBuf.String())
	if reply == "" {
		reply = strings.TrimSpace(st.fallbackMsg)
	}
	return TurnResult{
		Reply: reply, ResponseModel: st.responseModel, ReroutedFrom: st.reroutedFrom,
		Usage: st.usage, RateLimits: st.rateLimits,
	}
}

type tokenBreakdown struct {
	InputTokens       int64 `json:"inputTokens"`
	CachedInputTokens int64 `json:"cachedInputTokens"`
	OutputTokens      int64 `json:"outputTokens"`
	TotalTokens       int64 `json:"totalTokens"`
}

type turnWireErr struct {
	Message           string `json:"message"`
	AdditionalDetails string `json:"additionalDetails"`
	CodexErrorInfo    any    `json:"codexErrorInfo"`
}

func extractItemText(item map[string]any) string {
	if s := hostenv.FirstString(item, "text", "outputText", "output_text"); s != "" {
		return s
	}
	rawList, ok := item["content"].([]any)
	if !ok {
		return ""
	}
	var parts []string
	for _, raw := range rawList {
		if m, ok := raw.(map[string]any); ok {
			if s := hostenv.FirstString(m, "text"); s != "" {
				parts = append(parts, s)
			}
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func classifyWireError(method string, w *rpcWireError) *RPCError {
	details := ""
	if len(w.Data) > 0 && string(w.Data) != "null" {
		details = strings.TrimSpace(string(w.Data))
	}
	return classifyErrorMessage(method, w.Code, w.Message, "", details)
}

func classifyTurnWireError(w *turnWireErr) *RPCError {
	infoStr, httpCode := extractCodexErrorInfo(w.CodexErrorInfo)
	err := classifyErrorMessage("turn/start", 0, w.Message, infoStr, w.AdditionalDetails)
	if httpCode > 0 {
		err.HTTPStatus = httpCode
	}
	return err
}

func extractCodexErrorInfo(raw any) (string, int) {
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v), 0
	case map[string]any:
		for k, sub := range v {
			if m, ok := sub.(map[string]any); ok {
				if code, ok := m["httpStatusCode"].(float64); ok && code > 0 {
					return k, int(code)
				}
			}
			return k, 0
		}
	}
	return "", 0
}

func classifyErrorMessage(method string, code int, msg, info, details string) *RPCError {
	combined := strings.ToLower(strings.TrimSpace(msg + " " + info + " " + details))
	err := &RPCError{
		Code: code, Method: method, Message: strings.TrimSpace(msg),
		CodexErrorInfo: strings.TrimSpace(info), AdditionalDetails: strings.TrimSpace(details),
	}
	if code == -32601 || strings.Contains(combined, "method not found") || strings.Contains(combined, "unknown variant") {
		err.IsMethodNotFound = true
	}
	if proto.IsDeviceLimitMessage([]byte(combined)) {
		err.IsDeviceLimited = true
	}
	if strings.Contains(combined, "429") || strings.Contains(combined, "ratelimitexceeded") || strings.Contains(combined, "usagelimitexceeded") || strings.Contains(combined, "too many requests") {
		err.IsRateLimited = true
	}
	if strings.Contains(combined, "401") || strings.Contains(combined, "unauthorized") || strings.Contains(combined, "invalid_grant") || strings.Contains(combined, "token_revoked") || strings.Contains(combined, "token_invalidated") || strings.Contains(combined, "token_expired") || strings.Contains(combined, "invalid_token") || strings.Contains(combined, "refresh_token_expired") || strings.Contains(combined, "refresh_token_invalidated") || strings.Contains(combined, "refresh_token_reused") {
		err.IsUnauthorized = true
	}
	return err
}

func lastNonNoiseLine(stderr string) string {
	lines := strings.Split(strings.ReplaceAll(stderr, "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.Contains(line, "Refusing to create helper binaries") {
			continue
		}
		return line
	}
	return ""
}
