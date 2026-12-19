package degrade

import (
	"strings"

	"motehalo/backend/internal/feature/codex/proto"
)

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
