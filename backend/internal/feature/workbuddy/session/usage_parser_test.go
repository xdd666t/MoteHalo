package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseJSONLRealWorkBuddySchemaAndConservationLaw(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "C-Users-demo-WorkBuddy-2026-12-15", "sess-real.jsonl")
	_ = os.MkdirAll(filepath.Dir(p), 0o700)

	lines := []string{
		`{"type":"session-meta","id":"meta-1","sessionId":"sess-real","timestamp":1796392586437,"meta":{"codebuddy.ai/hostKind":"unopted"}}`,
		`{"id":"u1","timestamp":1796392585381,"type":"message","role":"user","sessionId":"sess-real","cwd":"c:\\Users\\demo\\WorkBuddy\\my-project"}`,
		// Real WorkBuddy format: rawUsage + message.usage where prompt_tokens/input_tokens ALREADY include cache_read_input_tokens
		`{"id":"l10","timestamp":1796392593639,"type":"function_call","sessionId":"sess-real","cwd":"c:\\Users\\demo\\WorkBuddy\\my-project","providerData":{"conversationRequestId":"req1","messageId":"mid-1","stepSeq":2,"model":"deepseek-v4.1-flash","requestModelId":"deepseek-v4.1-flash","agent":"cli","rawUsage":{"prompt_tokens":33801,"completion_tokens":245,"total_tokens":34046,"completion_tokens_details":{"reasoning_tokens":123},"prompt_tokens_details":{"cached_tokens":32640},"prompt_cache_hit_tokens":32640,"prompt_cache_miss_tokens":1161,"cache_read_input_tokens":0,"completion_thinking_tokens":123,"model_calls":[{"attempt_no":1,"duration_ms":6855,"result":"success","time_to_first_token_ms":1794,"finish_reason":"stop","model":"deepseek-v4.1-flash","output_tokens":245}]}},"message":{"usage":{"input_tokens":33801,"output_tokens":245,"total_tokens":34046,"cache_read_input_tokens":32640}}}`,
		// Message.usage-only WorkBuddy inclusive format (screenshot case: 146K input == 146K cache_read + small miss, total = input + output)
		`{"id":"l11","timestamp":1796392600000,"type":"message","role":"assistant","sessionId":"sess-real","providerData":{"messageId":"mid-2","model":"hy4-flash-free"},"message":{"usage":{"input_tokens":146500,"output_tokens":2200,"total_tokens":148700,"cache_read_input_tokens":146000}}}`,
		// Pure Anthropic exclusive format without total_tokens (backward compat)
		`{"timestamp":"2026-12-06T10:00:00Z","message":{"id":"anth-1","model":"claude-sonnet-4-6","usage":{"input_tokens":1200,"cache_read_input_tokens":800,"cache_creation_input_tokens":100,"output_tokens":300}}}`,
		// Pure Anthropic exclusive format WITH total_tokens
		`{"timestamp":"2026-12-06T10:01:00Z","message":{"id":"anth-2","model":"claude-opus-4-6","usage":{"input_tokens":1200,"cache_read_input_tokens":800,"output_tokens":300,"total_tokens":2300}}}`,
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	evs := ParseJSONL(p)
	if len(evs) != 4 {
		t.Fatalf("expected 4 events, got %d: %+v", len(evs), evs)
	}

	e0 := evs[0]
	if e0.Model != "deepseek-v4.1-flash" {
		t.Fatalf("expected model deepseek-v4.1-flash, got %q", e0.Model)
	}
	if e0.ProjectName != "my-project" || e0.ProjectPath != `c:\Users\demo\WorkBuddy\my-project` {
		t.Fatalf("unexpected project info: name=%q path=%q", e0.ProjectName, e0.ProjectPath)
	}
	if e0.InputTokens != 1161 || e0.CacheReadTokens != 32640 || e0.OutputTokens != 245 {
		t.Fatalf("unexpected token breakdown: in=%d cache=%d out=%d", e0.InputTokens, e0.CacheReadTokens, e0.OutputTokens)
	}
	if e0.ThinkingTokens != 123 || e0.ResponseTokens != 122 {
		t.Fatalf("unexpected thinking/response tokens: think=%d resp=%d", e0.ThinkingTokens, e0.ResponseTokens)
	}
	if e0.CacheHitPercent == nil || *e0.CacheHitPercent != 96.6 {
		t.Fatalf("expected cache hit 96.6%%, got %v", e0.CacheHitPercent)
	}
	if e0.TTFTMs == nil || *e0.TTFTMs != 1794 || e0.DurationMs == nil || *e0.DurationMs != 6855 || e0.TPSMode != "stream" || e0.TPS == nil || *e0.TPS <= 40 {
		t.Fatalf("unexpected timing metrics: ttft=%v dur=%v mode=%q tps=%v", e0.TTFTMs, e0.DurationMs, e0.TPSMode, e0.TPS)
	}

	e1 := evs[1]
	if e1.Model != "hy4-flash-free" || e1.InputTokens != 500 || e1.CacheReadTokens != 146000 {
		t.Fatalf("expected inclusive conservation split (in=500, cache=146000), got %+v", e1)
	}
	if e1.CacheHitPercent == nil || *e1.CacheHitPercent != 99.7 {
		t.Fatalf("expected 99.7%% cache hit (not 49.9%%!), got %v", e1.CacheHitPercent)
	}

	e2 := evs[2]
	if e2.Model != "claude-sonnet-4-6" || e2.InputTokens != 1300 || e2.CacheReadTokens != 800 {
		t.Fatalf("expected Anthropic exclusive in=1300 cache=800, got %+v", e2)
	}

	e3 := evs[3]
	if e3.Model != "claude-opus-4-6" || e3.InputTokens != 1200 || e3.CacheReadTokens != 800 {
		t.Fatalf("expected Anthropic exclusive with total_tokens in=1200 cache=800, got %+v", e3)
	}
}

func TestParseJSONLStreamingDedupLastRichestWinsAndRetriesAndErrors(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "proj", "sess-stream.jsonl")
	_ = os.MkdirAll(filepath.Dir(p), 0o700)

	lines := []string{
		// Streaming chunk 1 (partial output=12, no latency)
		`{"timestamp":1796392590000,"type":"message","role":"assistant","sessionId":"sess-stream","providerData":{"messageId":"mid-dup","model":"deepseek-v4.1-flash"},"message":{"usage":{"input_tokens":5000,"output_tokens":12,"total_tokens":5012,"cache_read_input_tokens":4000}}}`,
		// Streaming chunk 2 (final output=540, with retry + latency) -> MUST replace chunk 1!
		`{"timestamp":1796392595000,"type":"message","role":"assistant","sessionId":"sess-stream","providerData":{"messageId":"mid-dup","model":"deepseek-v4.1-flash","rawUsage":{"prompt_tokens":5000,"completion_tokens":540,"total_tokens":5540,"prompt_cache_hit_tokens":4000,"prompt_cache_miss_tokens":1000,"model_calls":[{"attempt_no":1,"duration_ms":400,"result":"error","status_code":429,"error_message":"429 Too Many Requests"},{"attempt_no":2,"duration_ms":3000,"result":"success","time_to_first_token_ms":500,"model":"deepseek-v4.1-flash","output_tokens":540}]}},"message":{"usage":{"input_tokens":5000,"output_tokens":540,"total_tokens":5540,"cache_read_input_tokens":4000}}}`,
		// Failed model call with 0 tokens -> genuine error event
		`{"timestamp":1796392600000,"type":"message","role":"assistant","sessionId":"sess-stream","providerData":{"messageId":"mid-fail","model":"deepseek-v4.1-flash","rawUsage":{"prompt_tokens":0,"completion_tokens":0,"total_tokens":0,"model_calls":[{"attempt_no":1,"duration_ms":900,"result":"failed","status_code":429,"error_message":"upstream 429 rate limit exceeded"}]}}}`,
		// Tool call error must NOT be treated as LLM error
		`{"timestamp":1796392605000,"type":"function_call_result","name":"Bash","status":"error","error":"command exited 1"}`,
		// User cancel must NOT be treated as API error
		`{"timestamp":1796392606000,"type":"error","error":"Request aborted by user"}`,
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	evs := ParseJSONL(p)
	if len(evs) != 2 {
		t.Fatalf("expected 2 events (1 merged success + 1 real API error), got %d: %+v", len(evs), evs)
	}
	if evs[0].OutputTokens != 540 || evs[0].Retries != 1 || len(evs[0].RetryErrors) != 1 || evs[0].TTFTMs == nil {
		t.Fatalf("expected final streaming chunk with retries+timing to win, got %+v", evs[0])
	}
	if evs[1].Status != "error" || evs[1].Model != "deepseek-v4.1-flash" || !strings.Contains(evs[1].Error, "429") {
		t.Fatalf("expected structured failed model_call error event, got %+v", evs[1])
	}
}

func TestParseJSONLOversizedLineDoesNotAbortFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "proj", "huge.jsonl")
	_ = os.MkdirAll(filepath.Dir(p), 0o700)

	// 5MB valid usage line + normal line after it (previously >4MB aborted bufio.Scanner!)
	bigPad := strings.Repeat("x", 5*1024*1024)
	content := `{"timestamp":1796392590000,"type":"message","sessionId":"huge","pad":"` + bigPad + `","providerData":{"messageId":"m1","model":"glm-5"},"message":{"usage":{"input_tokens":1000,"output_tokens":100,"total_tokens":1100}}}` + "\n" +
		`{"timestamp":1796392595000,"type":"message","sessionId":"huge","providerData":{"messageId":"m2","model":"glm-5"},"message":{"usage":{"input_tokens":2000,"output_tokens":200,"total_tokens":2200}}}` + "\n"
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	evs := ParseJSONL(p)
	if len(evs) != 2 {
		t.Fatalf("expected 2 events across >4MB line, got %d", len(evs))
	}
}

func TestParseRateLimitLogEliminatesAllFalsePositivesAndCatchesReal429(t *testing.T) {
	dir := t.TempDir()

	// 1. Real-world false positives from WorkBuddy logs (milliseconds .429Z, PID 44292, info storage keys, renderer diagnostics)
	noiseLog := filepath.Join(dir, "daemon.log")
	noiseLines := []string{
		`{"timestamp":"2026-09-26T02:47:59.429Z","level":"info","scope":"renderer","message":["[perf] [tick] elapsed=60007ms"]}`,
		`{"timestamp":"2026-12-14T15:33:11.858Z","level":"info","scope":"daemon-server:WBBridge","message":["[MethodCh] begin #62 wb:storage.user:has arg=\"model-rate-limit-cap\""]}`,
		`{"timestamp":"2026-12-04T13:56:06.010Z","level":"warn","scope":"daemon-server:WBBridge","message":["[MethodCh] end #62 wb:storage.user:has elapsedMs=1539 SLOW arg=\"model-rate-limit-cap\""]}`,
		`{"timestamp":"2026-12-14T15:33:52.112Z","level":"warn","scope":"renderer","message":["[runtime-safety] {\"operation\":\"diagnostic-summary\",\"reason\":\"rate-limit\"}"]}`,
		`[2026/12/14 23:33:12.429][12396][sandbox-core][I] MultiplexState: pipe_name=WorkBuddy_SandboxCenter_12064`,
		`[2026/12/14 23:33:51.116][44292][sandbox-core][I] accept_loop: listening`,
		`[2026-12-14T15:34:23.429Z] [INFO ] State changed: downloading | progress=39.2%`,
		`[2026/12/14 23:34:16.983] [Info] [pid=8612] [WorkbuddyAuthProductCoordinator] [ResolvedProductSnapshot] changedPaths=["$.agents[0].rate_limit"]`,
		`2026-09-26T01:58:11.429Z [INFO] node: lock.release ownerId=abc`,
		// Real API 429 error (plus burst duplicate 200ms later)
		`{"timestamp":"2026-12-15T11:30:10.100Z","level":"error","scope":"llm-gateway","message":["LLM request failed: HTTP status=429 Too Many Requests model=deepseek-v4.1-flash"]}`,
		`{"timestamp":"2026-12-15T11:30:10.300Z","level":"error","scope":"llm-gateway","message":["LLM request failed: HTTP status=429 Too Many Requests model=deepseek-v4.1-flash"]}`,
	}
	if err := os.WriteFile(noiseLog, []byte(strings.Join(noiseLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	evs := ParseRateLimitLog(noiseLog)
	if len(evs) != 1 {
		t.Fatalf("expected exactly 1 genuine 429 event (0 false positives, burst deduped), got %d: %+v", len(evs), evs)
	}
	if evs[0].Model != "deepseek-v4.1-flash" || evs[0].Status != "error" || evs[0].Kind != "rate_limit" {
		t.Fatalf("unexpected rate limit event: %+v", evs[0])
	}

	// 2. Non-LLM log paths (update/, sandbox/, renderer.log) must be skipped outright
	for _, rel := range []string{"update/update-20261214.log", "sandbox/sandbox_center_1.log", "renderer.log"} {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(full), 0o700)
		_ = os.WriteFile(full, []byte("2026-12-15T11:30:10Z [ERROR] status=429 too many requests\n"), 0o600)
		if got := ParseRateLimitLog(full); len(got) != 0 {
			t.Fatalf("expected non-LLM log %s skipped, got %+v", rel, got)
		}
	}
}

func TestUsageScannerCacheV2AndBoundInstanceAttribution(t *testing.T) {
	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "cache")
	_ = os.MkdirAll(cacheDir, 0o700)
	// Seed a stale v1 cache file to ensure v2 ignores it cleanly
	_ = os.WriteFile(filepath.Join(cacheDir, "wb_usage_cache_v1.json"), []byte(`{"stale":{"stamp":"1:1","events":[{"id":"bad","status":"error"}]}}`), 0o600)

	instProj := filepath.Join(dir, "inst1", ".workbuddy", "projects", "p1")
	_ = os.MkdirAll(instProj, 0o700)
	_ = os.WriteFile(filepath.Join(instProj, "s1.jsonl"), []byte(`{"timestamp":1796392593639,"type":"message","sessionId":"s1","providerData":{"messageId":"m1","model":"glm-5"},"message":{"usage":{"input_tokens":1000,"output_tokens":200,"total_tokens":1200,"cache_read_input_tokens":800}}}`+"\n"), 0o600)

	sc := NewUsageScanner(cacheDir)
	evs, found := sc.ScanRoots([]BoundUsageRoot{{
		JSONLDirs:  []string{filepath.Join(dir, "inst1", ".workbuddy", "projects")},
		AccountKey: "inst-user@tencent.com",
		Partition:  "cn",
	}}, true)
	if !found || len(evs) != 1 {
		t.Fatalf("expected 1 bound instance event, found=%v len=%d", found, len(evs))
	}
	if evs[0].Partition != "cn" || evs[0].Event.AccountEmail != "inst-user@tencent.com" || evs[0].Event.InputTokens != 200 || evs[0].Event.CacheReadTokens != 800 {
		t.Fatalf("unexpected bound event: %+v", evs[0])
	}
	if _, err := os.Stat(filepath.Join(cacheDir, wbUsageCacheFile)); err != nil {
		t.Fatalf("expected cache file persisted: %v", err)
	}
}

func TestParseJSONLWallClockFallbackWithoutModelCalls(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "proj-real", "sess-real.jsonl")
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	// Mirrors real WorkBuddy JSONL where providerData.rawUsage has no model_calls field
	lines := []string{
		`{"timestamp":1796392585000,"type":"message","role":"user","sessionId":"sess-real","cwd":"d:\\work"}`,
		`{"timestamp":1796392590000,"type":"function_call","sessionId":"sess-real","providerData":{"messageId":"m1","model":"deepseek-v4.1-flash","rawUsage":{"prompt_tokens":32662,"completion_tokens":150,"total_tokens":32812,"prompt_cache_hit_tokens":30000,"prompt_cache_miss_tokens":2662}}}`,
		`{"timestamp":1796392591000,"type":"function_call_result","sessionId":"sess-real"}`,
		`{"timestamp":1796392594000,"type":"message","role":"assistant","sessionId":"sess-real","providerData":{"messageId":"m2","model":"deepseek-v4.1-flash","rawUsage":{"prompt_tokens":34000,"completion_tokens":300,"total_tokens":34300,"prompt_cache_hit_tokens":33000,"prompt_cache_miss_tokens":1000}}}`,
		// 15 minutes later without user anchor -> must NOT fabricate speed
		`{"timestamp":1796393494000,"type":"message","role":"assistant","sessionId":"sess-real","providerData":{"messageId":"m3","model":"deepseek-v4.1-flash","rawUsage":{"prompt_tokens":35000,"completion_tokens":200,"total_tokens":35200}}}`,
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	evs := ParseJSONL(p)
	if len(evs) != 3 {
		t.Fatalf("expected 3 events, got %d: %+v", len(evs), evs)
	}
	if evs[0].DurationMs == nil || *evs[0].DurationMs != 5000 || evs[0].TPSMode != "whole" || evs[0].TPS == nil || *evs[0].TPS != 30.0 {
		t.Fatalf("step 1 expected whole 30.0 tok/s (5000ms), got %+v", evs[0])
	}
	if evs[1].DurationMs == nil || *evs[1].DurationMs != 3000 || evs[1].TPSMode != "whole" || evs[1].TPS == nil || *evs[1].TPS != 100.0 {
		t.Fatalf("step 2 expected whole 100.0 tok/s (3000ms), got %+v", evs[1])
	}
	if evs[2].DurationMs != nil || evs[2].TPS != nil {
		t.Fatalf("step 3 (>10m gap) must not fabricate speed, got dur=%v tps=%v", evs[2].DurationMs, evs[2].TPS)
	}
}
