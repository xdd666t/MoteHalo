package codec

import (
	"fmt"
	"math"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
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

func ParseSessionUsageItem(item map[string]any, accID, variant string, isCN bool, acctKey string, page, idx int, nowMs int64) (spi.UsageEvent, bool) {
	extra, _ := item["extra_info"].(map[string]any)
	if extra == nil {
		extra = item
	}
	inRaw, _ := hostenv.AnyFloat(extra["input_token"])
	if inRaw == 0 {
		inRaw, _ = hostenv.AnyFloat(extra["input_tokens"])
	}
	cReadRaw, _ := hostenv.AnyFloat(extra["cache_read_token"])
	if cReadRaw == 0 {
		cReadRaw, _ = hostenv.AnyFloat(extra["cache_read_tokens"])
	}
	outRaw, _ := hostenv.AnyFloat(extra["output_token"])
	if outRaw == 0 {
		outRaw, _ = hostenv.AnyFloat(extra["output_tokens"])
	}
	inN, cRead, outN := max(int64(0), int64(inRaw)), max(int64(0), int64(cReadRaw)), max(int64(0), int64(outRaw))
	uncachedIn := inN
	if cRead > 0 && cRead <= inN {
		uncachedIn = inN - cRead
	}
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
	evID := fmt.Sprintf("trae:%s:%s:%d:%s:%d", accID, spi.NonEmptyOr(sessID, fmt.Sprintf("p%d_%d", page, idx)), tsMs, modelName, outN)
	var hitPct, costPtr *float64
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
		role = fmt.Sprintf("%.2f Cr", creditsVal)
	}
	return spi.UsageEvent{
		ID: evID, ConversationID: spi.NonEmptyOr(sessID, evID), StepIndex: idx + 1, TimestampMs: tsMs,
		Model: modelName, Role: role, Kind: variant, AccountEmail: acctKey,
		InputTokens: uncachedIn, CacheReadTokens: cRead, OutputTokens: outN, CacheHitPercent: hitPct, CostUsd: costPtr, Status: "success",
	}, true
}
