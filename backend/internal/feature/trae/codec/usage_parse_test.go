package codec

import "testing"

func TestTraeParseSessionUsageConservationAndStableID(t *testing.T) {
	// 1. Inclusive input_token (Trae OpenAI style)
	ev1, ok := ParseSessionUsageItem(map[string]any{
		"usage_time": 1796392590,
		"model_name": "deepseek-v4",
		"extra_info": map[string]any{
			"input_token":      10000,
			"cache_read_token": 8000,
			"output_token":     300,
			"total_token":      10300,
			"reasoning_token":  120,
		},
	}, "acc1", "trae_cn", true, "dev@trae.cn", 1, 0, 1796392600000)
	if !ok || ev1.InputTokens != 2000 || ev1.CacheReadTokens != 8000 || ev1.ThinkingTokens != 120 {
		t.Fatalf("expected inclusive split (2000, 8000, 120), got ok=%v ev=%+v", ok, ev1)
	}

	// Same item shifted to page 2 idx 7 (without session_id) MUST produce identical stable ID!
	ev1Shifted, ok := ParseSessionUsageItem(map[string]any{
		"usage_time": 1796392590,
		"model_name": "deepseek-v4",
		"extra_info": map[string]any{
			"input_token":      10000,
			"cache_read_token": 8000,
			"output_token":     300,
			"total_token":      10300,
		},
	}, "acc1", "trae_cn", true, "dev@trae.cn", 2, 7, 1796392600000)
	if !ok || ev1Shifted.ID != ev1.ID {
		t.Fatalf("expected page-shift stable ID %q, got %q", ev1.ID, ev1Shifted.ID)
	}

	// 2. Exclusive Anthropic style with total_tokens must NOT subtract cache_read from input_tokens
	ev2, ok := ParseSessionUsageItem(map[string]any{
		"session_id": "s2",
		"usage_time": 1796392600,
		"model_name": "claude-sonnet-4-6",
		"extra_info": map[string]any{
			"input_tokens":            1200,
			"cache_read_input_tokens": 800,
			"output_tokens":           300,
			"total_tokens":            2300,
		},
	}, "acc1", "trae", false, "dev@trae.ai", 1, 0, 1796392600000)
	if !ok || ev2.InputTokens != 1200 || ev2.CacheReadTokens != 800 {
		t.Fatalf("expected Anthropic exclusive preserved (1200, 800), got ok=%v ev=%+v", ok, ev2)
	}
}
