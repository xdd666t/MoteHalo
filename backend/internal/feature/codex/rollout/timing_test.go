package rollout

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexRolloutMultiStepTimingExcludesToolExecAndComputesTTFT(t *testing.T) {
	dir := t.TempDir()
	sessDir := filepath.Join(dir, "sessions", "2026", "12", "15")
	if err := os.MkdirAll(sessDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Step 1: UserMessage(00:00.000) -> AgentMessage(start=00:02.000, end=00:03.000) -> custom_tool_call(00:04.000) -> token_usage_record(00:04.000)
	//         -> CommandExecution(12s local command!) -> custom_tool_call_output(00:16.000) -> token_count(00:16.001, out=200)
	//         Expected Step 1: TTFT=2000ms, Stream=2000ms, Duration=4000ms (excludes 12s command), TPS=100.0 (stream)
	// Step 2: starts at 00:16.001 -> custom_tool_call(00:20.001) -> token_usage_record(00:20.001) -> CommandExecution(3s) -> token_count(00:23.001, out=100)
	//         Expected Step 2: Duration=4000ms, WholeTPS=25.0 (whole), TTFT=nil
	lines := []string{
		`{"timestamp":"2026-12-15T10:00:00.000Z","type":"session_meta","payload":{"id":"sess-timing","cwd":"d:\\repo\\demo","model":"gpt-6.3-astra"}}`,
		`{"timestamp":"2026-12-15T09:59:57.000Z","type":"event_msg","payload":{"type":"task_started"}}`,
		`{"timestamp":"2026-12-15T10:00:00.000Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage"},"started_at_ms":1797328800000,"completed_at_ms":1797328800000}}`,
		`{"timestamp":"2026-12-15T10:00:03.000Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage"},"started_at_ms":1797328802000,"completed_at_ms":1797328803000}}`,
		`{"timestamp":"2026-12-15T10:00:04.000Z","type":"response_item","payload":{"type":"custom_tool_call","name":"exec_command"}}`,
		`{"timestamp":"2026-12-15T10:00:04.000Z","type":"token_usage_record","payload":{"model":"gpt-6.3-astra"}}`,
		`{"timestamp":"2026-12-15T10:00:15.900Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution"},"started_at_ms":1797328804100,"completed_at_ms":1797328815900}}`,
		`{"timestamp":"2026-12-15T10:00:16.000Z","type":"response_item","payload":{"type":"custom_tool_call_output","output":"ok"}}`,
		`{"timestamp":"2026-12-15T10:00:16.001Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":10000,"cached_input_tokens":9000,"output_tokens":200}}}}`,
		`{"timestamp":"2026-12-15T10:00:20.001Z","type":"response_item","payload":{"type":"custom_tool_call","name":"exec_command"}}`,
		`{"timestamp":"2026-12-15T10:00:20.001Z","type":"token_usage_record","payload":{"model":"gpt-6.3-astra"}}`,
		`{"timestamp":"2026-12-15T10:00:22.900Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution"},"started_at_ms":1797328820100,"completed_at_ms":1797328822900}}`,
		`{"timestamp":"2026-12-15T10:00:23.001Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":20000,"cached_input_tokens":18500,"output_tokens":300}}}}`,
	}
	p := filepath.Join(sessDir, "rollout-2026-12-15T10-00-00-sess-timing.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	sc := NewScanner(filepath.Join(dir, "cache"))
	evs := sc.Scan(context.Background(), []string{dir}, true)
	if len(evs) != 2 {
		t.Fatalf("expected 2 events, got %d: %+v", len(evs), evs)
	}
	// Events are sorted DESC by timestamp: evs[0] is step 2, evs[1] is step 1
	step1, step2 := evs[1], evs[0]
	if step1.TTFTMs == nil || *step1.TTFTMs != 2000 || step1.DurationMs == nil || *step1.DurationMs != 4000 {
		t.Fatalf("step1 timing mismatch (must exclude 12s tool exec): ttft=%v dur=%v", step1.TTFTMs, step1.DurationMs)
	}
	if step1.TPSMode != "stream" || step1.TPS == nil || *step1.TPS != 100.0 {
		t.Fatalf("step1 expected stream 100.0 tok/s, got mode=%q tps=%v", step1.TPSMode, step1.TPS)
	}
	if step2.TTFTMs != nil || step2.DurationMs == nil || *step2.DurationMs != 4000 || step2.TPSMode != "whole" || step2.TPS == nil || *step2.TPS != 25.0 {
		t.Fatalf("step2 expected whole 25.0 tok/s (4000ms), got ttft=%v dur=%v mode=%q tps=%v", step2.TTFTMs, step2.DurationMs, step2.TPSMode, step2.TPS)
	}
}

func TestCodexRolloutSingleStepTaskCompleteFallbackAndCacheUpgrade(t *testing.T) {
	dir := t.TempDir()
	sessDir := filepath.Join(dir, "sessions", "2026", "12", "15")
	_ = os.MkdirAll(sessDir, 0o700)
	// Legacy-style single-step turn without item_completed timestamps, falling back to task_complete
	lines := []string{
		`{"timestamp":"2026-12-15T11:00:00.000Z","type":"event_msg","payload":{"type":"task_started"}}`,
		`{"timestamp":"2026-12-15T11:00:00.010Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":500,"output_tokens":80}}}}`,
		`{"timestamp":"2026-12-15T11:00:03.000Z","type":"event_msg","payload":{"type":"task_complete","duration_ms":3000,"time_to_first_token_ms":1000}}`,
	}
	p := filepath.Join(sessDir, "rollout-2026-12-15T11-00-00-single.jsonl")
	_ = os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600)

	cacheDir := filepath.Join(dir, "cache")
	sc := NewScanner(cacheDir)
	evs := sc.Scan(context.Background(), []string{dir}, false)
	if len(evs) != 1 {
		t.Fatalf("expected 1 event, got %d", len(evs))
	}
	if evs[0].TTFTMs == nil || *evs[0].TTFTMs != 1000 || evs[0].DurationMs == nil || *evs[0].DurationMs != 3000 || evs[0].TPSMode != "stream" || evs[0].TPS == nil || *evs[0].TPS != 40.0 {
		t.Fatalf("expected task_complete fallback 40.0 tok/s (ttft=1000, dur=3000), got %+v", evs[0])
	}

	// Simulate pre-TimingV1 cache entry without timing metrics -> scanner must auto-reparse
	sc.mu.Lock()
	for k, f := range sc.files {
		f.TimingV1 = false
		for i := range f.Events {
			f.Events[i].TPS = nil
			f.Events[i].DurationMs = nil
			f.Events[i].TTFTMs = nil
		}
		sc.files[k] = f
	}
	sc.lastScanAt = 0
	sc.mu.Unlock()

	evs2 := sc.Scan(context.Background(), []string{dir}, false)
	if len(evs2) != 1 || evs2[0].TPS == nil || *evs2[0].TPS != 40.0 {
		t.Fatalf("expected cache auto-upgrade to repopulate timing, got %+v", evs2)
	}
}
