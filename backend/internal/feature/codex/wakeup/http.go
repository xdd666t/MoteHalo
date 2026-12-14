package wakeup

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/oauth"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/feature/codex/proto"
)

func (m *Manager) sendWakeupResponsesRequest(ctx context.Context, accountID, accessToken, chatgptAccountID, model, effort, prompt string) (string, int, time.Duration, error) {
	endpoint := proto.DefaultResponsesURL
	if m.deps.ResponsesURL != nil {
		if custom := strings.TrimSpace(m.deps.ResponsesURL()); custom != "" {
			endpoint = custom
		}
	}
	req, err := buildWakeupResponsesHTTPRequest(ctx, endpoint, accountID, accessToken, chatgptAccountID, model, effort, prompt)
	if err != nil {
		return "", 0, 0, err
	}
	httpClient := http.DefaultClient
	if m.deps.Svc.Host != nil && m.deps.Svc.Host.HTTPClient() != nil {
		httpClient = m.deps.Svc.Host.HTTPClient()
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", 0, 0, ctx.Err()
		}
		return "", 0, 0, fmt.Errorf("连接 Codex 官方对话服务失败，请检查网络或代理: %w", err)
	}
	defer resp.Body.Close()

	retryAfter := hostenv.ParseRetryAfterDuration(resp.Header)
	rawBody, readErr := io.ReadAll(io.LimitReader(resp.Body, codexWakeupMaxBodyBytes))
	if readErr != nil {
		return "", resp.StatusCode, retryAfter, fmt.Errorf("读取 Codex 唤醒响应失败: %w", readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if proto.IsDeviceLimitMessage(rawBody) {
			return "", resp.StatusCode, retryAfter, proto.ErrDeviceRestricted
		}
		msg := spi.NonEmptyOr(extractWakeupUpstreamError(rawBody), fmt.Sprintf("HTTP %d", resp.StatusCode))
		return "", resp.StatusCode, retryAfter, fmt.Errorf("API 直连唤醒失败 (%d): %s", resp.StatusCode, msg)
	}
	reply, parseErr := ParseWakeupResponsesReply(rawBody)
	if parseErr != nil {
		return "", resp.StatusCode, retryAfter, parseErr
	}
	return reply, resp.StatusCode, 0, nil
}

func buildWakeupResponsesHTTPRequest(ctx context.Context, endpoint, accountID, accessToken, chatgptAccountID, model, effort, prompt string) (*http.Request, error) {
	sessionID, turnID, reqID := randomUUIDv4(), randomUUIDv4(), randomUUIDv4()
	installID, windowID := stableInstallationUUID(accountID), sessionID+":0"
	turnMetaBytes, _ := json.Marshal(map[string]any{"session_id": sessionID, "turn_id": turnID})
	turnMeta := string(turnMetaBytes)

	payload := map[string]any{
		"model": model,
		"input": []map[string]any{{
			"type":    "message",
			"role":    "user",
			"content": []map[string]any{{"type": "input_text", "text": prompt}},
		}},
		"instructions":        "",
		"reasoning":           map[string]any{"effort": effort, "summary": "auto"},
		"include":             []string{"reasoning.encrypted_content"},
		"parallel_tool_calls": true,
		"store":               false,
		"stream":              true,
		"prompt_cache_key":    sessionID,
		"client_metadata": map[string]any{
			"x-codex-installation-id": installID,
			"x-codex-window-id":       windowID,
			"x-codex-turn-metadata":   turnMeta,
		},
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("构造唤醒请求体失败: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("创建唤醒请求失败: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", wakeupUserAgent())
	req.Header.Set("Originator", codexWakeupOriginator)
	req.Header.Set("Session-Id", sessionID)
	req.Header.Set("Thread-Id", sessionID)
	req.Header.Set("Conversation_id", sessionID)
	req.Header.Set("X-Client-Request-Id", reqID)
	req.Header.Set("X-Codex-Window-Id", windowID)
	req.Header.Set("X-Codex-Turn-Metadata", turnMeta)
	req.Header.Set("X-Codex-Installation-Id", installID)
	if chatgptAccountID != "" {
		req.Header.Set("ChatGPT-Account-Id", chatgptAccountID)
	}
	return req, nil
}

func ParseWakeupResponsesReply(raw []byte) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", errors.New("API 直连唤醒未返回任何内容")
	}
	if trimmed[0] == '{' {
		if reply, handled, err := parseWakeupJSONReply(trimmed); handled {
			return reply, err
		}
	}
	return parseWakeupSSEReply(string(trimmed))
}

func parseWakeupJSONReply(trimmed []byte) (string, bool, error) {
	var obj map[string]any
	if json.Unmarshal(trimmed, &obj) != nil {
		return "", false, nil
	}
	if errMsg := extractResponseFailedError(obj); errMsg != "" {
		return "", true, errors.New("API 直连唤醒失败: " + errMsg)
	}
	if status, _ := obj["status"].(string); status != "" && status != "completed" {
		return "", true, errors.New("API 直连唤醒未完成")
	}
	if text := extractResponseOutputText(obj); text != "" {
		return text, true, nil
	}
	if status, _ := obj["status"].(string); strings.EqualFold(status, "completed") {
		return "已完成唤醒", true, nil
	}
	return "", true, errors.New("API 直连唤醒未返回可读回复")
}

type sseReplyAccum struct {
	deltaBuf     strings.Builder
	doneText     string
	completedObj map[string]any
	sawCompleted bool
}

func parseWakeupSSEReply(raw string) (string, error) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	var acc sseReplyAccum
	for _, frame := range strings.Split(normalized, "\n\n") {
		if err := acc.consumeFrame(strings.TrimSpace(frame)); err != nil {
			return "", err
		}
	}
	if !acc.sawCompleted {
		return "", errors.New("API 直连唤醒响应中断，未收到完成事件")
	}
	if txt := strings.TrimSpace(acc.deltaBuf.String()); txt != "" {
		return txt, nil
	}
	if acc.doneText != "" {
		return acc.doneText, nil
	}
	if acc.completedObj != nil {
		if txt := extractResponseOutputText(acc.completedObj); txt != "" {
			return txt, nil
		}
	}
	return "已完成唤醒", nil
}

func (a *sseReplyAccum) consumeFrame(frame string) error {
	if frame == "" {
		return nil
	}
	eventName, dataStr := splitSSEFrame(frame)
	if dataStr == "[DONE]" {
		return nil
	}
	var ev map[string]any
	if json.Unmarshal([]byte(dataStr), &ev) != nil {
		return nil
	}
	evType, _ := ev["type"].(string)
	if evType == "" {
		evType = eventName
	}
	if evType == "error" || evType == "response.failed" || evType == "response.incomplete" {
		errMsg := spi.NonEmptyOr(extractResponseFailedError(ev), "上游返回 "+evType)
		return errors.New("API 直连唤醒失败: " + errMsg)
	}
	if errMsg := extractResponseFailedError(ev); errMsg != "" {
		return errors.New("API 直连唤醒失败: " + errMsg)
	}
	switch evType {
	case "response.output_text.delta":
		if d, _ := ev["delta"].(string); d != "" {
			a.deltaBuf.WriteString(d)
		}
	case "response.output_text.done":
		if a.doneText == "" {
			if t, _ := ev["text"].(string); strings.TrimSpace(t) != "" {
				a.doneText = strings.TrimSpace(t)
			}
		}
	case "response.completed", "response.done":
		a.sawCompleted = true
		if r, ok := ev["response"].(map[string]any); ok {
			if status, _ := r["status"].(string); status != "" && status != "completed" {
				return errors.New("API 直连唤醒未完成")
			}
			a.completedObj = r
		} else {
			a.completedObj = ev
		}
	}
	return nil
}

func splitSSEFrame(frame string) (eventName, dataStr string) {
	var dataLines []string
	for _, line := range strings.Split(frame, "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "event:"); ok {
			eventName = strings.TrimSpace(rest)
		} else if rest, ok := strings.CutPrefix(line, "data:"); ok {
			if d := strings.TrimSpace(rest); d != "" {
				dataLines = append(dataLines, d)
			}
		}
	}
	dataStr = strings.Join(dataLines, "\n")
	if dataStr == "" {
		dataStr = frame
	}
	return eventName, dataStr
}

func extractResponseOutputText(obj map[string]any) string {
	if obj == nil {
		return ""
	}
	if nested, ok := obj["response"].(map[string]any); ok {
		obj = nested
	}
	if s, _ := obj["output_text"].(string); strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s)
	}
	items, _ := obj["output"].([]any)
	var out strings.Builder
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		if item == nil {
			continue
		}
		if t, _ := item["type"].(string); t != "message" {
			continue
		}
		appendOutputTextParts(&out, item["content"])
	}
	return strings.TrimSpace(out.String())
}

func appendOutputTextParts(out *strings.Builder, rawContent any) {
	content, _ := rawContent.([]any)
	for _, partRaw := range content {
		part, _ := partRaw.(map[string]any)
		if part == nil {
			continue
		}
		pt, _ := part["type"].(string)
		if pt != "output_text" && pt != "text" {
			continue
		}
		if txt, _ := part["text"].(string); strings.TrimSpace(txt) != "" {
			if out.Len() > 0 {
				out.WriteByte('\n')
			}
			out.WriteString(strings.TrimSpace(txt))
		}
	}
}

func extractResponseFailedError(obj map[string]any) string {
	if obj == nil {
		return ""
	}
	if errVal, ok := obj["error"]; ok && errVal != nil {
		switch e := errVal.(type) {
		case string:
			if strings.TrimSpace(e) != "" {
				return strings.TrimSpace(e)
			}
		case map[string]any:
			if msg := spi.NonEmptyOr(hostenv.FirstString(e, "message", "detail"), hostenv.FirstString(e, "code", "type")); msg != "" {
				return msg
			}
		}
	}
	if respObj, ok := obj["response"].(map[string]any); ok {
		if st, _ := respObj["status"].(string); strings.EqualFold(st, "failed") {
			return spi.NonEmptyOr(extractResponseFailedError(respObj), "响应状态 failed")
		}
	}
	if st, _ := obj["status"].(string); strings.EqualFold(st, "failed") {
		return spi.NonEmptyOr(hostenv.FirstString(obj, "message", "detail"), "响应状态 failed")
	}
	return ""
}

func extractWakeupUpstreamError(body []byte) string {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return ""
	}
	var obj map[string]any
	if json.Unmarshal(body, &obj) == nil {
		if msg := extractResponseFailedError(obj); msg != "" {
			return msg
		}
		if detail := hostenv.FirstString(obj, "detail", "message"); detail != "" {
			return detail
		}
	}
	if code := oauth.ExtractJSONErrorCode(body); code != "" {
		return code
	}
	return proto.TruncateRunes(trimmed, 300)
}

func wakeupUserAgent() string {
	osLabel := "Windows 11"
	switch runtime.GOOS {
	case "darwin":
		osLabel = "Mac OS"
	case "linux":
		osLabel = "Linux"
	}
	archLabel := runtime.GOARCH
	if archLabel == "amd64" {
		archLabel = "x86_64"
	}
	return fmt.Sprintf("%s/%s (%s; %s) (%s; %s)", codexWakeupOriginator, codexWakeupClientVer, osLabel, archLabel, codexWakeupOriginator, codexWakeupClientVer)
}

func randomUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func stableInstallationUUID(accountID string) string {
	sum := sha256.Sum256([]byte("mote:codex:wakeup:install:v1:" + strings.TrimSpace(accountID)))
	var b [16]byte
	copy(b[:], sum[:16])
	b[6] = (b[6] & 0x0f) | 0x50
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
