package degrade

import (
	"encoding/json"
	"fmt"
	"strings"

	"mote/backend/internal/core/logging"
	"mote/backend/internal/feature/codex/proto"
)

func redactDegradeError(creds proto.Credentials, raw string) string {
	safe := logging.RedactSecrets(raw)
	for _, secret := range []string{creds.AccessToken, creds.IDToken, creds.RefreshToken, creds.APIKey} {
		if s := strings.TrimSpace(secret); len(s) >= 8 {
			safe = strings.ReplaceAll(safe, s, "[REDACTED]")
		}
	}
	return proto.TruncateRunes(safe, 800)
}

// ExtractDegradeHTML 严格提取完整闭合的 HTML 或 SVG 文档；永不修补截断或未闭合标签。
func ExtractDegradeHTML(reply string) string {
	var fence, eligible bool
	var block strings.Builder
	for _, rawLine := range strings.Split(strings.ReplaceAll(reply, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if !strings.HasPrefix(trimmed, "```") {
			if fence {
				block.WriteString(rawLine)
				block.WriteByte('\n')
			}
			continue
		}
		if !fence {
			lang := strings.ToLower(strings.TrimSpace(strings.TrimLeft(trimmed, "`")))
			eligible = lang == "html" || lang == "svg" || lang == "xml" || lang == ""
			fence = true
			continue
		}
		if doc := closeEligibleHTMLFence(eligible, &block); doc != "" {
			return doc
		}
		fence, eligible = false, false
	}
	if fence {
		return ""
	}
	return extractHTMLOrSVGDocument(strings.TrimSpace(reply))
}

func closeEligibleHTMLFence(eligible bool, block *strings.Builder) string {
	text := strings.TrimSpace(block.String())
	block.Reset()
	if !eligible {
		return ""
	}
	return extractHTMLOrSVGDocument(text)
}

func hasHTMLTagBoundary(suffix string) bool {
	if suffix == "" {
		return false
	}
	ch := suffix[0]
	return ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == '>'
}

func extractHTMLOrSVGDocument(text string) string {
	if text == "" {
		return ""
	}
	lower := strings.ToLower(text)
	if idx := strings.Index(lower, "<html"); idx >= 0 && hasHTMLTagBoundary(lower[idx+5:]) {
		if end := strings.LastIndex(lower, "</html>"); end > idx {
			start := idx
			if docIdx := strings.LastIndex(lower[:idx], "<!doctype html"); docIdx >= 0 {
				start = docIdx
			}
			return text[start : end+7]
		}
		return ""
	}
	if idx := strings.Index(lower, "<svg"); idx >= 0 && hasHTMLTagBoundary(lower[idx+4:]) {
		if end := strings.LastIndex(lower, "</svg>"); end > idx {
			return text[idx : end+6]
		}
	}
	return ""
}

// ParseDegradeCLIJSONL 从 codex exec --json 的 JSONL 标准输出中提取回复文本、响应模型与 Token 用量。
func ParseDegradeCLIJSONL(stdout []byte) (reply string, responseModel string, usage *DegradeTokenUsage) {
	lines := strings.Split(strings.ReplaceAll(string(stdout), "\r\n", "\n"), "\n")
	var msgParts []string
	var total DegradeTokenUsage
	hasUsage := false

	for _, line := range lines {
		ev := decodeJSONLLine(line)
		if ev == nil {
			continue
		}
		if m := firstJSONString(ev, "model", "response_model", "responseModel"); m != "" {
			responseModel = m
		}
		if uMap, ok := ev["usage"].(map[string]any); ok && addUsageTuple(&total, uMap) {
			hasUsage = true
		}
		if txt := extractAgentMessageFromEvent(ev); txt != "" {
			msgParts = append(msgParts, txt)
		}
		if respObj, ok := ev["response"].(map[string]any); ok {
			if m := firstJSONString(respObj, "model"); m != "" {
				responseModel = m
			}
			if uMap, ok := respObj["usage"].(map[string]any); ok && addUsageTuple(&total, uMap) {
				hasUsage = true
			}
		}
	}
	if hasUsage {
		if total.TotalTokens == 0 {
			total.TotalTokens = total.InputTokens + total.OutputTokens
		}
		usage = &total
	}
	return strings.TrimSpace(strings.Join(msgParts, "\n")), responseModel, usage
}

func decodeJSONLLine(line string) map[string]any {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
		return nil
	}
	var ev map[string]any
	if json.Unmarshal([]byte(trimmed), &ev) != nil {
		return nil
	}
	return ev
}

func extractAgentMessageFromEvent(ev map[string]any) string {
	item, ok := ev["item"].(map[string]any)
	if !ok {
		return ""
	}
	itemType, _ := item["type"].(string)
	if itemType != "agent_message" && itemType != "message" {
		return ""
	}
	return extractCLIItemText(item)
}

func extractCLIItemText(item map[string]any) string {
	if t := firstJSONString(item, "text", "output_text"); t != "" {
		return t
	}
	rawList, ok := item["content"].([]any)
	if !ok {
		return ""
	}
	var parts []string
	for _, raw := range rawList {
		if part, _ := raw.(map[string]any); part != nil {
			if txt := firstJSONString(part, "text"); txt != "" {
				parts = append(parts, txt)
			}
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func firstJSONString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func jsonInt64Val(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		switch v := m[k].(type) {
		case float64:
			if v > 0 {
				return int64(v)
			}
		case int64:
			if v > 0 {
				return v
			}
		}
	}
	return 0
}

func addUsageTuple(dst *DegradeTokenUsage, u map[string]any) bool {
	in := jsonInt64Val(u, "input_tokens", "inputTokens")
	cached := jsonInt64Val(u, "cached_input_tokens", "cachedInputTokens")
	out := jsonInt64Val(u, "output_tokens", "outputTokens")
	tot := jsonInt64Val(u, "total_tokens", "totalTokens")
	if in == 0 && cached == 0 && out == 0 && tot == 0 {
		return false
	}
	dst.InputTokens += in
	dst.CachedInputTokens += cached
	dst.OutputTokens += out
	dst.TotalTokens += tot
	return true
}

func mergeTokenUsage(dst, src *DegradeTokenUsage) *DegradeTokenUsage {
	if src == nil {
		return dst
	}
	if dst == nil {
		cp := *src
		return &cp
	}
	dst.InputTokens += src.InputTokens
	dst.CachedInputTokens += src.CachedInputTokens
	dst.OutputTokens += src.OutputTokens
	dst.TotalTokens += src.TotalTokens
	return dst
}

func sameDegradeQuotaWindow(before, after *proto.Quota) bool {
	if before == nil || after == nil {
		return false
	}
	if before.HourlyWindowMinutes > 0 && after.HourlyWindowMinutes > 0 &&
		before.HourlyWindowMinutes != after.HourlyWindowMinutes {
		return false
	}
	if before.HourlyResetAt > 0 && after.HourlyResetAt > 0 {
		return after.HourlyResetAt+60_000 >= before.HourlyResetAt
	}
	return true
}

func buildDegradeQuotaSnapshot(before, after *proto.Quota) *DegradeQuotaSnapshot {
	if before == nil && after == nil {
		return nil
	}
	snap := &DegradeQuotaSnapshot{}
	if before != nil && before.HourlyPresent {
		v := before.HourlyPercentage
		snap.BeforeRemainingPercent = &v
		snap.WindowMinutes = before.HourlyWindowMinutes
		snap.ResetAt = before.HourlyResetAt
	}
	if after != nil && after.HourlyPresent {
		v := after.HourlyPercentage
		snap.RemainingPercent = &v
		if after.HourlyWindowMinutes > 0 {
			snap.WindowMinutes = after.HourlyWindowMinutes
		}
		if after.HourlyResetAt > 0 {
			snap.ResetAt = after.HourlyResetAt
		}
	}
	if snap.BeforeRemainingPercent != nil && snap.RemainingPercent != nil && sameDegradeQuotaWindow(before, after) {
		if consumed := float64(*snap.BeforeRemainingPercent - *snap.RemainingPercent); consumed >= 0 {
			snap.ConsumedPercent = &consumed
		}
	}
	return snap
}

func extractCLIEventErrorText(ev map[string]any) string {
	if msg := firstJSONString(ev, "message"); msg != "" {
		return msg
	}
	if errObj, ok := ev["error"].(map[string]any); ok {
		if msg := firstJSONString(errObj, "message", "detail"); msg != "" {
			return msg
		}
	}
	if errStr, ok := ev["error"].(string); ok && strings.TrimSpace(errStr) != "" {
		return strings.TrimSpace(errStr)
	}
	if item, ok := ev["item"].(map[string]any); ok {
		if itemType, _ := item["type"].(string); itemType == "error" {
			return extractCLIItemText(item)
		}
	}
	return ""
}

func lastMeaningfulStderrLine(stderr []byte) string {
	lines := strings.Split(strings.ReplaceAll(string(stderr), "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if strings.Contains(line, "Refusing to create helper binaries") ||
			strings.HasPrefix(line, "At line:") ||
			strings.HasPrefix(line, "+ ") ||
			strings.HasPrefix(line, "+CategoryInfo") ||
			strings.HasPrefix(line, "+FullyQualifiedErrorId") {
			continue
		}
		return proto.TruncateRunes(line, 240)
	}
	return ""
}

// SummarizeDegradeCLITimeout 生成阶段化诊断摘要：从超时前已捕获的 JSONL/stderr 提取最后阶段与错误摘要。
func SummarizeDegradeCLITimeout(stdout, stderr []byte, isIdle bool) string {
	header := "官方 Codex CLI 沙盒执行超时"
	if isIdle {
		header = "官方 Codex CLI 沙盒空闲无输出超时"
	}
	lastEvent, lastErr := scanTimeoutJSONLEvents(stdout)
	receivedBytes := len(stdout) + len(stderr)
	stderrLine := lastMeaningfulStderrLine(stderr)
	switch {
	case lastErr != "":
		stage := lastEvent
		if stage == "" {
			stage = "error"
		}
		return fmt.Sprintf("%s（阶段=%s; 最后状态=%s; 已接收=%dB）", header, stage, lastErr, receivedBytes)
	case lastEvent == "turn.started":
		return fmt.Sprintf("%s（阶段=模型思考或生成中(turn.started); 已接收=%dB）", header, receivedBytes)
	case lastEvent != "":
		return fmt.Sprintf("%s（阶段=%s; 已接收=%dB）", header, lastEvent, receivedBytes)
	case stderrLine != "":
		return fmt.Sprintf("%s（阶段=启动/连接; stderr=%s; 已接收=%dB）", header, stderrLine, receivedBytes)
	default:
		return fmt.Sprintf("%s（阶段=等待响应; 已接收=%dB，请检查网络代理或账号授权）", header, receivedBytes)
	}
}

func scanTimeoutJSONLEvents(stdout []byte) (lastEvent, lastErr string) {
	for _, line := range strings.Split(strings.ReplaceAll(string(stdout), "\r\n", "\n"), "\n") {
		ev := decodeJSONLLine(line)
		if ev == nil {
			continue
		}
		if evType := resolveTimeoutEventType(ev); evType != "" {
			lastEvent = evType
		}
		if errTxt := extractCLIEventErrorText(ev); errTxt != "" {
			lastErr = proto.TruncateRunes(errTxt, 240)
		}
	}
	return lastEvent, lastErr
}

func resolveTimeoutEventType(ev map[string]any) string {
	evType := firstJSONString(ev, "type")
	if evType != "item.completed" {
		return evType
	}
	if item, ok := ev["item"].(map[string]any); ok {
		if itemType := firstJSONString(item, "type"); itemType != "" {
			return evType + ":" + itemType
		}
	}
	return evType
}
