package codec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQoderParseTokenInfoConservationAndDetails(t *testing.T) {
	// 1. Inclusive input_tokens with total_tokens (must subtract cache_read, not double count!)
	in, ca, out, th := parseTokenInfo(map[string]any{
		"input_tokens":               33801,
		"cache_read_input_tokens":    32640,
		"output_tokens":              245,
		"total_tokens":               34046,
		"completion_thinking_tokens": 123,
	})
	if in != 1161 || ca != 32640 || out != 245 || th != 123 {
		t.Fatalf("expected inclusive split (1161, 32640, 245, 123), got (%d, %d, %d, %d)", in, ca, out, th)
	}

	// 2. Pure Anthropic exclusive without total_tokens
	in, ca, out, th = parseTokenInfo(map[string]any{
		"input_tokens":                1200,
		"cache_read_input_tokens":     800,
		"cache_creation_input_tokens": 100,
		"output_tokens":               300,
	})
	if in != 1300 || ca != 800 || out != 300 || th != 0 {
		t.Fatalf("expected Anthropic exclusive (1300, 800, 300, 0), got (%d, %d, %d, %d)", in, ca, out, th)
	}

	// 3. Nested prompt_tokens_details / completion_tokens_details
	in, ca, out, th = parseTokenInfo(map[string]any{
		"prompt_tokens":             10000,
		"completion_tokens":         500,
		"prompt_tokens_details":     map[string]any{"cached_tokens": 9000},
		"completion_tokens_details": map[string]any{"reasoning_tokens": 200},
	})
	if in != 1000 || ca != 9000 || out != 500 || th != 200 {
		t.Fatalf("expected nested OpenAI details (1000, 9000, 500, 200), got (%d, %d, %d, %d)", in, ca, out, th)
	}
}

func TestQoderParseCLIJSONLStreamingDedupAndCwd(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "C-Users-demo-proj", "sess.jsonl")
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	lines := []string{
		`{"timestamp":1796392590000,"sessionId":"sess","cwd":"d:\\repo\\alpha","message":{"id":"m1","model":"qwen3-coder","usage":{"input_tokens":5000,"cache_read_input_tokens":4000,"output_tokens":10,"total_tokens":5010}}}`,
		`{"timestamp":1796392595000,"sessionId":"sess","cwd":"d:\\repo\\alpha","message":{"id":"m1","model":"qwen3-coder","usage":{"input_tokens":5000,"cache_read_input_tokens":4000,"output_tokens":420,"total_tokens":5420}}}`,
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	evs, ok := parseCLIJSONL(p, "qoder_cn")
	if !ok || len(evs) != 1 {
		t.Fatalf("expected 1 deduped event, ok=%v len=%d evs=%+v", ok, len(evs), evs)
	}
	if evs[0].OutputTokens != 420 || evs[0].InputTokens != 1000 || evs[0].CacheReadTokens != 4000 || evs[0].ProjectName != "alpha" {
		t.Fatalf("unexpected deduped Qoder CLI event: %+v", evs[0])
	}
}
