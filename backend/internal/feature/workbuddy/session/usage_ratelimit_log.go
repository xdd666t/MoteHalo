package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/feature/workbuddy/codec"
)

const (
	maxRateLogReadBytes  = 2 * 1024 * 1024
	rateLimitDedupeWinMs = 2000
)

var (
	reWBLogTS        = regexp.MustCompile(`(20\d{2}[-/]\d{2}[-/]\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?)`)
	reWBLogModel     = regexp.MustCompile(`(?i)\bmodel["'=:\s]+([a-z0-9][a-z0-9._/-]{1,63})`)
	reWBStripBracket = regexp.MustCompile(`\[(?:pid=\d+|\d{3,7})\]`)
	reWBStrict429    = regexp.MustCompile(`(?i)(?:http|status(?:[_\s-]?code)?|response|api|err(?:or)?|code)\s*[:= ]\s*429\b|\b429\s+too\s+many\s+requests\b|\btoo\s+many\s+requests\b|\brate[_\s-]?limit(?:ed|\s+exceeded|\s+error)\b|\bquota[_\s-]?exceeded\b|\boverloaded_error\b`)
	reWBInfoLevel    = regexp.MustCompile(`(?i)\[(?:info|debug|trace|i|d)\]|\blevel["'=:\s]+(?:info|debug|trace)\b`)
)

// ParseRateLimitLog 严格解析 WorkBuddy 日志中的真实 HTTP 429 / 上游 API 限频错误，彻底屏蔽时间戳毫秒(.429)、PID 与常规 Info/UI 噪声。
func ParseRateLimitLog(path string) []spi.UsageEvent {
	if shouldSkipNonLLMLogPath(path) {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	if len(raw) > maxRateLogReadBytes {
		raw = raw[len(raw)-maxRateLogReadBytes:]
	}
	var out []spi.UsageEvent
	base := filepath.Base(path)
	seenBurst := make(map[string]int64)

	for i, line := range strings.Split(string(raw), "\n") {
		ev, ok := parseStrictRateLimitLine(line, base, i+1, seenBurst)
		if ok {
			out = append(out, ev)
		}
	}
	return out
}

func shouldSkipNonLLMLogPath(path string) bool {
	slashed := "/" + strings.ToLower(filepath.ToSlash(path))
	for _, seg := range []string{"/update/", "/sandbox/", "/startup/", "/perf/", "/telemetry/"} {
		if strings.Contains(slashed, seg) {
			return true
		}
	}
	base := strings.ToLower(filepath.Base(path))
	return strings.HasPrefix(base, "renderer") ||
		strings.HasPrefix(base, "vendor-extract") ||
		strings.HasPrefix(base, "sandbox_") ||
		strings.HasPrefix(base, "update-") ||
		base == "operation.log"
}

func parseStrictRateLimitLine(line, base string, lineNo int, seenBurst map[string]int64) (spi.UsageEvent, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return spi.UsageEvent{}, false
	}
	tsMs, msgBody, ok := extractRateLimitLineBody(trimmed)
	if !ok || tsMs <= 0 || isBenignLogNoise(msgBody) {
		return spi.UsageEvent{}, false
	}
	cleaned := reWBLogTS.ReplaceAllString(msgBody, " ")
	cleaned = reWBStripBracket.ReplaceAllString(cleaned, " ")
	if !reWBStrict429.MatchString(cleaned) {
		return spi.UsageEvent{}, false
	}
	modelName := "workbuddy"
	if mm := reWBLogModel.FindStringSubmatch(cleaned); len(mm) == 2 {
		modelName = mm[1]
	}
	burstKey := fmt.Sprintf("%s|%d", modelName, tsMs/rateLimitDedupeWinMs)
	if prev, dup := seenBurst[burstKey]; dup && tsMs-prev < rateLimitDedupeWinMs {
		return spi.UsageEvent{}, false
	}
	seenBurst[burstKey] = tsMs

	return spi.UsageEvent{
		ID: fmt.Sprintf("wb:log:%s:%d:%d", base, tsMs, lineNo), ConversationID: "log:" + base,
		StepIndex: lineNo, TimestampMs: tsMs, Model: modelName,
		Kind: "rate_limit", Status: "error", Error: truncateErrMsg(msgBody, 260),
	}, true
}

func extractRateLimitLineBody(trimmed string) (int64, string, bool) {
	if trimmed[0] == '{' {
		var rec struct {
			Timestamp any    `json:"timestamp"`
			Level     string `json:"level"`
			Scope     string `json:"scope"`
			Message   any    `json:"message"`
		}
		if json.Unmarshal([]byte(trimmed), &rec) == nil {
			lvl := strings.ToLower(strings.TrimSpace(rec.Level))
			if lvl == "info" || lvl == "debug" || lvl == "trace" || lvl == "log" {
				return 0, "", false
			}
			sc := strings.ToLower(strings.TrimSpace(rec.Scope))
			if sc == "renderer" || sc == "updater" || strings.HasPrefix(sc, "sandbox") || sc == "startup" {
				return 0, "", false
			}
			tsMs := hostenv.ParseTimestampMs(rec.Timestamp)
			if tsMs <= 0 {
				tsMs = codec.ParseDateMs(rec.Timestamp)
			}
			return tsMs, flattenLogMessage(rec.Message), tsMs > 0
		}
	}
	if reWBInfoLevel.MatchString(trimmed) {
		return 0, "", false
	}
	m := reWBLogTS.FindStringSubmatch(trimmed)
	if len(m) != 2 {
		return 0, "", false
	}
	tsStr := strings.ReplaceAll(m[1], "/", "-")
	tsMs := codec.ParseDateMs(tsStr)
	if tsMs <= 0 {
		tsMs = hostenv.ParseTimestampMs(tsStr)
	}
	return tsMs, trimmed, tsMs > 0
}

func flattenLogMessage(raw any) string {
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v)
	case []any:
		parts := make([]string, 0, len(v))
		for _, it := range v {
			if s, ok := it.(string); ok {
				parts = append(parts, s)
			} else if b, err := json.Marshal(it); err == nil {
				parts = append(parts, string(b))
			}
		}
		return strings.TrimSpace(strings.Join(parts, " "))
	default:
		if b, err := json.Marshal(v); err == nil {
			return strings.TrimSpace(string(b))
		}
		return ""
	}
}

func isBenignLogNoise(msg string) bool {
	low := strings.ToLower(msg)
	for _, noise := range []string{
		"model-rate-limit-cap",
		"wb:storage.user",
		"diagnostic-summary",
		"runtime-safety",
		"resolvedproductsnapshot",
		"lock.release",
		"state changed: downloading",
		"sandbox-core",
		"sandbox-center",
		"[render-diag]",
	} {
		if strings.Contains(low, noise) {
			return true
		}
	}
	return false
}
