package appserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process/stdio"
	"motehalo/backend/internal/feature/codex/proto"
)

type stdioSession struct {
	proc       *stdio.Session
	cliVersion string
	nextID     atomic.Int64
	mu         sync.Mutex
	closed     bool
}

func buildAppServerArgs() []string {
	return []string{
		"app-server",
		"--listen", "stdio://",
		"-c", `cli_auth_credentials_store="file"`,
		"--disable", "secret_auth_storage",
		"--disable", "daemon_auto_start",
		"--disable", "unbounded_connection_retries",
	}
}

// StartStdioSession 启动官方 `codex app-server --listen stdio://` 隔离进程会话。
func StartStdioSession(_ context.Context, cfg LaunchConfig) (Session, error) {
	execBin, prefixArgs := resolveNativeExecution(cfg.BinaryPath)
	args := append(prefixArgs, buildAppServerArgs()...)
	proc, err := stdio.Start(stdio.Options{
		Name:          "codex-app-server",
		Executable:    execBin,
		Args:          args,
		WorkDir:       cfg.WorkDir,
		ExtraEnv:      cfg.ExtraEnv,
		RemoveEnvKeys: cfg.RemoveEnv,
		MaxLineBytes:  8 * 1024 * 1024,
	})
	if err != nil {
		return nil, err
	}
	return &stdioSession{proc: proc, cliVersion: spi.NonEmptyOr(strings.TrimSpace(cfg.Version), "0.172.0")}, nil
}

func (s *stdioSession) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	return s.proc.Close(800 * time.Millisecond)
}

func (s *stdioSession) sendRequest(method string, params any) (int64, error) {
	id := s.nextID.Add(1)
	req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		req["params"] = params
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", i18n.T("codex.protoMarshalReqFailed", method), err)
	}
	if err := s.proc.WriteLine(raw); err != nil {
		return 0, fmt.Errorf("%s: %w", i18n.T("codex.protoSendReqFailed", method), err)
	}
	return id, nil
}

func (s *stdioSession) sendNotification(method string, params any) error {
	msg := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		msg["params"] = params
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return s.proc.WriteLine(raw)
}

func (s *stdioSession) rejectServerRequest(id any) {
	if id == nil {
		return
	}
	resp := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": -32601, "message": "non-interactive sandbox session rejects server requests"},
	}
	if raw, err := json.Marshal(resp); err == nil {
		_ = s.proc.WriteLine(raw)
	}
}

type rpcEnvelope struct {
	ID     any             `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *rpcWireError   `json:"error,omitempty"`
}

type rpcWireError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func matchRPCID(rawID any, want int64) bool {
	switch v := rawID.(type) {
	case float64:
		return int64(v) == want
	case int64:
		return v == want
	case json.Number:
		n, err := v.Int64()
		return err == nil && n == want
	default:
		return false
	}
}

func (s *stdioSession) call(ctx context.Context, method string, params any, idleTimeout time.Duration, onNotify func(string, json.RawMessage)) (json.RawMessage, error) {
	if idleTimeout <= 0 {
		idleTimeout = DefaultCallTimeout
	}
	reqID, err := s.sendRequest(method, params)
	if err != nil {
		return nil, err
	}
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
			return nil, ctx.Err()
		case <-timer.C:
			return nil, &RPCError{Method: method, Message: i18n.T("codex.protoRespTimeout", method), IsIdleTimeout: true}
		case line, ok := <-s.proc.Stdout():
			if !ok {
				return nil, s.eofError(method)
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
			if env.Method != "" && env.ID == nil {
				if onNotify != nil {
					onNotify(env.Method, env.Params)
				}
				continue
			}
			if !matchRPCID(env.ID, reqID) {
				continue
			}
			if env.Error != nil {
				return nil, classifyWireError(method, env.Error)
			}
			return env.Result, nil
		}
	}
}

func (s *stdioSession) eofError(method string) error {
	stderr := strings.TrimSpace(s.proc.StderrRecent())
	code, _ := s.proc.ExitStatus()
	detail := lastNonNoiseLine(stderr)
	msg := i18n.T("codex.protoExitedEarly", code, method)
	if detail != "" {
		msg = i18n.T("codex.protoExitedAbnormal", method, proto.TruncateRunes(detail, 260))
	}
	return classifyErrorMessage(method, 0, msg, "", stderr)
}

func (s *stdioSession) Initialize(ctx context.Context) error {
	params := map[string]any{
		"clientInfo":   map[string]any{"name": "codex_cli_rs", "version": s.cliVersion},
		"capabilities": map[string]any{"experimentalApi": true},
	}
	if _, err := s.call(ctx, "initialize", params, 20*time.Second, nil); err != nil {
		return err
	}
	return s.sendNotification("initialized", map[string]any{})
}

func (s *stdioSession) ReadAccount(ctx context.Context, refreshToken bool) (AccountReadResult, error) {
	raw, err := s.call(ctx, "account/read", map[string]any{"refreshToken": refreshToken}, DefaultCallTimeout, nil)
	if err != nil {
		return AccountReadResult{}, err
	}
	var resp struct {
		Account *struct {
			Type          string `json:"type"`
			Email         string `json:"email"`
			PlanType      string `json:"planType"`
			WorkspaceName string `json:"workspaceName"`
		} `json:"account"`
		UserID             string `json:"userId"`
		RequiresOpenAIAuth bool   `json:"requiresOpenaiAuth"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return AccountReadResult{}, fmt.Errorf("%s: %w", i18n.T("codex.protoParseAccountReadFailed"), err)
	}
	out := AccountReadResult{UserID: strings.TrimSpace(resp.UserID), RequiresOpenAI: resp.RequiresOpenAIAuth}
	if resp.Account != nil {
		out.AccountType = strings.TrimSpace(resp.Account.Type)
		out.Email = strings.TrimSpace(resp.Account.Email)
		out.PlanType = strings.TrimSpace(resp.Account.PlanType)
		out.WorkspaceName = strings.TrimSpace(resp.Account.WorkspaceName)
		out.RawWorkspaceName = resp.Account.WorkspaceName
	}
	return out, nil
}

func (s *stdioSession) ReadRateLimits(ctx context.Context) (RateLimitsResult, error) {
	raw, err := s.call(ctx, "account/rateLimits/read", map[string]any{}, DefaultCallTimeout, nil)
	if err != nil {
		return RateLimitsResult{}, err
	}
	return parseRateLimitsResponse(raw)
}

func (s *stdioSession) ListModels(ctx context.Context) ([]proto.CodexModelOption, error) {
	var all []proto.CodexModelOption
	var cursor *string
	for page := 0; page < 8; page++ {
		params := map[string]any{"limit": 100, "includeHidden": false}
		if cursor != nil && *cursor != "" {
			params["cursor"] = *cursor
		}
		raw, err := s.call(ctx, "model/list", params, DefaultCallTimeout, nil)
		if err != nil {
			return nil, err
		}
		var resp struct {
			Data []struct {
				ID                        string `json:"id"`
				Model                     string `json:"model"`
				DisplayName               string `json:"displayName"`
				Description               string `json:"description"`
				DefaultReasoningEffort    string `json:"defaultReasoningEffort"`
				IsDefault                 bool   `json:"isDefault"`
				Hidden                    bool   `json:"hidden"`
				SupportedReasoningEfforts []struct {
					ReasoningEffort string `json:"reasoningEffort"`
				} `json:"supportedReasoningEfforts"`
			} `json:"data"`
			NextCursor *string `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, fmt.Errorf("%s: %w", i18n.T("codex.protoParseModelListFailed"), err)
		}
		for _, item := range resp.Data {
			if item.Hidden {
				continue
			}
			slug := spi.NonEmptyOr(strings.TrimSpace(item.Model), strings.TrimSpace(item.ID))
			if slug == "" {
				continue
			}
			efforts := make([]string, 0, len(item.SupportedReasoningEfforts))
			for _, e := range item.SupportedReasoningEfforts {
				if ef := strings.ToLower(strings.TrimSpace(e.ReasoningEffort)); ef != "" {
					efforts = append(efforts, ef)
				}
			}
			if len(efforts) == 0 {
				efforts = []string{"low", "medium", "high", "xhigh"}
			}
			defEff := strings.ToLower(strings.TrimSpace(item.DefaultReasoningEffort))
			if defEff == "" {
				defEff = efforts[0]
			}
			all = append(all, proto.CodexModelOption{
				ID:               slug,
				DisplayName:      spi.NonEmptyOr(strings.TrimSpace(item.DisplayName), slug),
				Description:      strings.TrimSpace(item.Description),
				DefaultEffort:    defEff,
				SupportedEfforts: efforts,
				IsDefault:        item.IsDefault,
			})
		}
		if resp.NextCursor == nil || strings.TrimSpace(*resp.NextCursor) == "" {
			break
		}
		cursor = resp.NextCursor
	}
	return all, nil
}

func (s *stdioSession) ConsumeResetCredit(ctx context.Context, creditID, idempotencyKey string) (ConsumeResetResult, error) {
	params := map[string]any{"idempotencyKey": strings.TrimSpace(idempotencyKey)}
	if cid := strings.TrimSpace(creditID); cid != "" {
		params["creditId"] = cid
	}
	raw, err := s.call(ctx, "account/rateLimitResetCredit/consume", params, DefaultCallTimeout, nil)
	if err != nil {
		return ConsumeResetResult{}, err
	}
	var resp struct {
		Outcome string `json:"outcome"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return ConsumeResetResult{}, fmt.Errorf("%s: %w", i18n.T("codex.protoParseResetRespFailed"), err)
	}
	return ConsumeResetResult{Outcome: strings.TrimSpace(resp.Outcome)}, nil
}
