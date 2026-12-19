package session

import (
	"fmt"
	"math"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/feature/workbuddy/codec"
)

type wbParsedTokens struct {
	uncachedIn int64
	cacheRead  int64
	outTok     int64
	thinking   int64
	response   int64
}

type wbTimingInfo struct {
	ttftMs      *float64
	streamingMs *float64
	durationMs  *float64
	tpsDurMs    *float64
	tps         *float64
	wholeTPS    *float64
	tpsMode     string
	model       string
	retries     int
	retryErrors []string
	allFailed   bool
	lastError   string
}

func parseWBTokenTuple(rawUsage, msgUsage map[string]any) wbParsedTokens {
	primary := rawUsage
	hasFallback := rawUsage != nil && msgUsage != nil
	if primary == nil {
		primary = msgUsage
	}
	promptRaw := firstPosInt64(primary, "prompt_tokens", "input_tokens")
	if promptRaw == 0 && hasFallback {
		promptRaw = firstPosInt64(msgUsage, "input_tokens", "prompt_tokens")
	}
	outRaw := firstPosInt64(primary, "completion_tokens", "output_tokens")
	if outRaw == 0 && hasFallback {
		outRaw = firstPosInt64(msgUsage, "output_tokens", "completion_tokens")
	}
	totalRaw := firstPosInt64(primary, "total_tokens")
	if totalRaw == 0 && hasFallback {
		totalRaw = firstPosInt64(msgUsage, "total_tokens")
	}

	cacheRead := extractCacheReadTokens(rawUsage, msgUsage)
	cacheCreate := extractCacheCreateTokens(rawUsage, msgUsage)
	cacheMiss, hasCacheMiss := extractOptionalInt64(rawUsage, "prompt_cache_miss_tokens")
	thinking := extractThinkingTokens(rawUsage, msgUsage)

	uncachedIn := resolveUncachedInput(
		promptRaw, cacheRead, cacheCreate, cacheMiss, hasCacheMiss, outRaw, totalRaw, isOpenAIUsageFormat(primary),
	)
	var responseTok int64
	if thinking > 0 && thinking <= outRaw {
		responseTok = outRaw - thinking
	}
	return wbParsedTokens{
		uncachedIn: uncachedIn, cacheRead: cacheRead, outTok: outRaw,
		thinking: thinking, response: responseTok,
	}
}

func extractCacheReadTokens(rawUsage, msgUsage map[string]any) int64 {
	if rawUsage != nil {
		if v := firstPosInt64(rawUsage, "prompt_cache_hit_tokens", "cache_read_input_tokens", "cached_tokens"); v > 0 {
			return v
		}
		if det, ok := rawUsage["prompt_tokens_details"].(map[string]any); ok {
			if v := firstPosInt64(det, "cached_tokens", "cache_read_tokens"); v > 0 {
				return v
			}
		}
	}
	if msgUsage != nil {
		if v := firstPosInt64(msgUsage, "cache_read_input_tokens", "prompt_cache_hit_tokens", "cached_tokens"); v > 0 {
			return v
		}
		if det, ok := msgUsage["prompt_tokens_details"].(map[string]any); ok {
			if v := firstPosInt64(det, "cached_tokens", "cache_read_tokens"); v > 0 {
				return v
			}
		}
	}
	return 0
}

func extractCacheCreateTokens(rawUsage, msgUsage map[string]any) int64 {
	if v := firstPosInt64(rawUsage, "cache_creation_input_tokens", "prompt_cache_write_tokens"); v > 0 {
		return v
	}
	return firstPosInt64(msgUsage, "cache_creation_input_tokens", "prompt_cache_write_tokens")
}

func extractThinkingTokens(rawUsage, msgUsage map[string]any) int64 {
	for _, m := range []map[string]any{rawUsage, msgUsage} {
		if m == nil {
			continue
		}
		if v := firstPosInt64(m, "completion_thinking_tokens", "reasoning_tokens", "thinking_tokens"); v > 0 {
			return v
		}
		if det, ok := m["completion_tokens_details"].(map[string]any); ok {
			if v := firstPosInt64(det, "reasoning_tokens", "thinking_tokens"); v > 0 {
				return v
			}
		}
	}
	return 0
}

func isOpenAIUsageFormat(m map[string]any) bool {
	if m == nil {
		return false
	}
	_, hasPrompt := m["prompt_tokens"]
	_, hasPromptDetails := m["prompt_tokens_details"]
	_, hasCacheHit := m["prompt_cache_hit_tokens"]
	return hasPrompt || hasPromptDetails || hasCacheHit
}

// resolveUncachedInput 按守恒定律与协议口径精确拆出非缓存输入，杜绝 OpenAI/WorkBuddy 双计与 50% 伪命中率。
func resolveUncachedInput(
	promptRaw, cacheRead, cacheCreate, cacheMiss int64,
	hasCacheMiss bool,
	outRaw, totalRaw int64,
	isOpenAI bool,
) int64 {
	if hasCacheMiss && promptRaw > 0 && (cacheMiss > 0 || cacheRead > 0) {
		if absInt64((cacheMiss+cacheRead+cacheCreate)-promptRaw) <= 4 || absInt64((cacheMiss+cacheRead)-promptRaw) <= 4 {
			return max(int64(0), cacheMiss+cacheCreate)
		}
	}
	if totalRaw > 0 && promptRaw > 0 && cacheRead > 0 {
		diffInclusive := absInt64((promptRaw + outRaw) - totalRaw)
		diffExclusive := absInt64((promptRaw + cacheRead + cacheCreate + outRaw) - totalRaw)
		if diffInclusive < diffExclusive && cacheRead <= promptRaw {
			return max(int64(0), promptRaw-cacheRead)
		}
		if diffExclusive < diffInclusive {
			return max(int64(0), promptRaw+cacheCreate)
		}
	}
	if isOpenAI && cacheRead > 0 && cacheRead <= promptRaw {
		return max(int64(0), promptRaw-cacheRead)
	}
	return max(int64(0), promptRaw+cacheCreate)
}

func parseWBModelCalls(rawUsage map[string]any, fallbackOutTok int64) wbTimingInfo {
	if rawUsage == nil {
		return wbTimingInfo{}
	}
	calls, ok := rawUsage["model_calls"].([]any)
	if !ok || len(calls) == 0 {
		return wbTimingInfo{}
	}
	var info wbTimingInfo
	var chosen map[string]any
	hasSuccess := false

	for _, item := range calls {
		call, ok := item.(map[string]any)
		if !ok {
			continue
		}
		res := strings.ToLower(strings.TrimSpace(hostenv.FirstString(call, "result", "status")))
		if res == "" || res == "success" || res == "ok" {
			hasSuccess = true
			chosen = call
			continue
		}
		info.retries++
		errStr := buildModelCallError(call, res)
		if errStr != "" {
			info.retryErrors = append(info.retryErrors, errStr)
			info.lastError = errStr
		}
		if !hasSuccess {
			chosen = call
		}
	}

	info.allFailed = !hasSuccess && info.retries > 0
	if chosen == nil {
		return info
	}
	info.model = hostenv.FirstString(chosen, "model", "model_id")
	applyModelCallTiming(&info, chosen, fallbackOutTok)
	return info
}

func buildModelCallError(call map[string]any, res string) string {
	errMsg := spi.NonEmptyOr(
		extractStructuredError(call["error"]),
		hostenv.FirstString(call, "error_message", "errorMessage", "message", "reason"),
	)
	if errMsg != "" {
		return truncateErrMsg(errMsg, 220)
	}
	if code := hostenv.FirstStringOrNumber(call, "status_code", "statusCode", "code"); code != "" {
		return fmt.Sprintf("%s (code=%s)", res, code)
	}
	return res
}

func applyModelCallTiming(info *wbTimingInfo, call map[string]any, fallbackOutTok int64) {
	durMs, _ := codec.ParseJSONFloat(call, "duration_ms", "durationMs", "latency_ms", "latencyMs")
	ttftMs, _ := codec.ParseJSONFloat(call, "time_to_first_token_ms", "ttft_ms", "ttftMs")
	outTok := firstPosInt64(call, "output_tokens", "completion_tokens")
	if outTok <= 0 {
		outTok = fallbackOutTok
	}
	var ttftPtr, durPtr *float64
	if ttftMs > 0 {
		v := math.Round(ttftMs)
		ttftPtr = &v
		info.ttftMs = ttftPtr
	}
	if durMs <= 0 {
		return
	}
	d := math.Round(durMs)
	durPtr = &d
	applyResolvedSpeedToWBTiming(info, ttftPtr, usage.ResolveRequestSpeed(outTok, ttftPtr, nil, durPtr))
}

func fillWBFallbackTiming(info *wbTimingInfo, doc, rawUsage map[string]any, outTok int64, explicitTs int64, dedupKey string, fctx *wbFileParseCtx) {
	for _, src := range []map[string]any{rawUsage, doc} {
		if src == nil {
			continue
		}
		durMs, _ := codec.ParseJSONFloat(src, "duration_ms", "durationMs", "latency_ms", "latencyMs")
		ttftMs, _ := codec.ParseJSONFloat(src, "time_to_first_token_ms", "ttft_ms", "ttftMs")
		if durMs > 0 || ttftMs > 0 {
			applyModelCallTiming(info, src, outTok)
			if info.durationMs != nil {
				return
			}
		}
	}
	if explicitTs <= 0 || fctx == nil {
		return
	}
	anchorMs := fctx.stepStartMs
	if fctx.lastUsageTsMs > anchorMs && dedupKey != fctx.lastUsageKey && explicitTs-fctx.lastUsageTsMs <= 120_000 {
		anchorMs = fctx.lastUsageTsMs
	}
	spd := usage.ResolveWallClockSpeed(outTok, anchorMs, explicitTs, 50, 600_000)
	if spd.DurationMs == nil {
		return
	}
	applyResolvedSpeedToWBTiming(info, nil, spd)
}

func applyResolvedSpeedToWBTiming(info *wbTimingInfo, ttftPtr *float64, spd usage.ResolvedSpeed) {
	if ttftPtr != nil {
		info.ttftMs = ttftPtr
	}
	info.durationMs = spd.DurationMs
	info.tpsDurMs = spd.TPSDurationMs
	info.tps = spd.TPS
	info.wholeTPS = spd.WholeTPS
	info.tpsMode = spd.TPSMode
	if ttftPtr != nil && spd.DurationMs != nil && *spd.DurationMs-*ttftPtr >= 20 {
		s := math.Round(*spd.DurationMs - *ttftPtr)
		info.streamingMs = &s
	}
}

func firstPosInt64(m map[string]any, keys ...string) int64 {
	if m == nil {
		return 0
	}
	for _, k := range keys {
		if v, ok := hostenv.AnyFloat(m[k]); ok && v > 0 {
			return int64(v)
		}
	}
	return 0
}

func extractOptionalInt64(m map[string]any, key string) (int64, bool) {
	if m == nil {
		return 0, false
	}
	raw, exists := m[key]
	if !exists || raw == nil {
		return 0, false
	}
	if v, ok := hostenv.AnyFloat(raw); ok && v >= 0 {
		return int64(v), true
	}
	return 0, false
}

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func round1(v float64) float64 {
	return math.Round(v*10.0) / 10.0
}

func truncateErrMsg(s string, maxLen int) string {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) <= maxLen {
		return trimmed
	}
	return trimmed[:maxLen] + "..."
}
