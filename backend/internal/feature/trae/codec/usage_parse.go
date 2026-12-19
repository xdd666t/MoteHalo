package codec

import (
	"fmt"
	"math"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

func ExtractUsageSessionItems(resp map[string]any) ([]map[string]any, int) {
	if resp == nil {
		return nil, 0
	}
	root := resp
	if d, ok := resp["data"].(map[string]any); ok {
		root = d
	} else if d, ok := resp["Result"].(map[string]any); ok {
		root = d
	}
	total := 0
	if t, ok := hostenv.AnyFloat(root["total"]); ok {
		total = int(t)
	}
	for _, key := range []string{"user_usage_group_by_sessions", "usage_list", "sessions", "list", "items"} {
		if arr, ok := root[key].([]any); ok {
			out := make([]map[string]any, 0, len(arr))
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					out = append(out, m)
				}
			}
			return out, total
		}
	}
	return nil, total
}

func firstPosTok(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		if v, ok := hostenv.AnyFloat(m[k]); ok && v > 0 {
			return int64(v)
		}
	}
	return 0
}

func absTraeDiff(a, b int64) int64 {
	if a >= b {
		return a - b
	}
	return b - a
}

func resolveTraeUncachedInput(extra map[string]any, inN, cRead, cCreate, outN int64) int64 {
	totN := firstPosTok(extra, "total_token", "total_tokens")
	if totN > 0 && inN > 0 && cRead > 0 {
		diffInc := absTraeDiff(inN+outN, totN)
		diffExc := absTraeDiff(inN+cRead+cCreate+outN, totN)
		if diffInc < diffExc && cRead <= inN {
			return max(int64(0), inN-cRead)
		}
		if diffExc < diffInc {
			return max(int64(0), inN+cCreate)
		}
	}
	_, hasPrompt := extra["prompt_tokens"]
	_, hasInputTok := extra["input_token"]
	if (hasPrompt || hasInputTok) && cRead > 0 && cRead <= inN {
		return max(int64(0), inN-cRead)
	}
	return max(int64(0), inN+cCreate)
}

func ParseSessionUsageItem(item map[string]any, accID, variant string, isCN bool, acctKey string, page, idx int, nowMs int64) (spi.UsageEvent, bool) {
	extra, _ := item["extra_info"].(map[string]any)
	if extra == nil {
		extra = item
	}
	inN := firstPosTok(extra, "input_token", "input_tokens", "prompt_tokens")
	cRead := firstPosTok(extra, "cache_read_token", "cache_read_tokens", "cache_read_input_tokens", "cached_tokens")
	cCreate := firstPosTok(extra, "cache_creation_token", "cache_creation_input_tokens", "cache_write_token")
	outN := firstPosTok(extra, "output_token", "output_tokens", "completion_tokens")
	thinkN := firstPosTok(extra, "reasoning_token", "reasoning_tokens", "thinking_token", "thinking_tokens")
	uncachedIn := resolveTraeUncachedInput(extra, inN, cRead, cCreate, outN)

	dollarVal, _ := hostenv.AnyFloat(item["dollar_float"])
	creditsVal, _ := hostenv.AnyFloat(item["credits_float"])
	if uncachedIn == 0 && cRead == 0 && outN == 0 && dollarVal <= 0 && creditsVal <= 0 {
		return spi.UsageEvent{}, false
	}
	tsMs := hostenv.ParseTimestampMs(item["usage_time"])
	if tsMs <= 0 {
		tsMs = hostenv.ParseTimestampMs(item["create_time"])
	}
	if tsMs <= 0 {
		tsMs = nowMs
	}
	modelName := spi.NonEmptyOr(hostenv.FirstString(item, "model_name", "model"), "auto")
	sessID := hostenv.FirstString(item, "session_id", "id")
	stableKey := spi.NonEmptyOr(sessID, fmt.Sprintf("ts_%d_%d_%d", tsMs, uncachedIn, cRead))
	evID := fmt.Sprintf("trae:%s:%s:%d:%s:%d", accID, stableKey, tsMs, strings.ToLower(strings.TrimSpace(modelName)), outN)
	var hitPct, costPtr, creditsPtr *float64
	if tot := uncachedIn + cRead; tot > 0 {
		v := math.Round((float64(cRead)/float64(tot)*100)*10) / 10
		hitPct = &v
	}
	if !isCN && dollarVal > 0 {
		v := dollarVal
		costPtr = &v
	}
	role := spi.NonEmptyOr(hostenv.FirstString(item, "mode"), "session")
	if creditsVal > 0 {
		v := math.Round(creditsVal*100) / 100
		creditsPtr = &v
		role = fmt.Sprintf("%.2f Cr", creditsVal)
	}
	return spi.UsageEvent{
		ID: evID, ConversationID: spi.NonEmptyOr(sessID, evID), StepIndex: idx + 1, TimestampMs: tsMs,
		Model: modelName, Role: role, Kind: variant, AccountEmail: acctKey,
		InputTokens: uncachedIn, CacheReadTokens: cRead, OutputTokens: outN, ThinkingTokens: thinkN,
		CacheHitPercent: hitPct, CostUsd: costPtr, Credits: creditsPtr, Status: "success",
	}, true
}
