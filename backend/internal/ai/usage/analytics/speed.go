package analytics

import "math"

const (
	DefaultMinRequestDurationMs int64 = 50
	DefaultMaxRequestDurationMs int64 = 10 * 60 * 1000
)

// ResolvedSpeed 描述单次模型请求的标准化耗时与输出速率结果。
type ResolvedSpeed struct {
	DurationMs    *float64
	TPSDurationMs *float64
	TPS           *float64
	WholeTPS      *float64
	TPSMode       string
}

// ResolveRequestSpeed 按统一口径计算单次请求的流式/整步速率，并过滤缓冲尾包伪流式异常。
func ResolveRequestSpeed(outTok int64, ttftMs, streamingMs, durationMs *float64) ResolvedSpeed {
	resDur := positiveFloatPtr(durationMs)
	ttft := positiveFloatPtr(ttftMs)
	stream := positiveFloatPtr(streamingMs)

	if resDur == nil && ttft != nil && stream != nil {
		v := math.Round(*ttft + *stream)
		resDur = &v
	}
	if stream == nil && resDur != nil && ttft != nil && *resDur-*ttft >= 20 {
		v := math.Round(*resDur - *ttft)
		stream = &v
	}

	bufferedTail := resDur != nil && *resDur > 0 && stream != nil && *stream < 1500 && (*stream / *resDur) < 0.06 && outTok >= 500
	isStreamed := stream != nil && *stream >= 500 && outTok >= 20 && !bufferedTail
	tpsDur := resDur
	if isStreamed {
		tpsDur = stream
	}

	var tps, wholeTps *float64
	if outTok > 0 && tpsDur != nil && *tpsDur > 0 {
		v := math.Round((float64(outTok)*1000.0 / *tpsDur)*10) / 10
		tps = &v
	}
	if outTok > 0 && resDur != nil && *resDur > 0 {
		v := math.Round((float64(outTok)*1000.0 / *resDur)*10) / 10
		wholeTps = &v
	}

	mode := ""
	if tps != nil {
		if isStreamed {
			mode = "stream"
		} else {
			mode = "whole"
		}
	}
	return ResolvedSpeed{DurationMs: resDur, TPSDurationMs: tpsDur, TPS: tps, WholeTPS: wholeTps, TPSMode: mode}
}

// ResolveWallClockSpeed 基于日志相邻锚点时间戳推算整步端到端耗时与速率，并应用合理上下界保护。
func ResolveWallClockSpeed(outTok int64, startMs, endMs, minMs, maxMs int64) ResolvedSpeed {
	if startMs <= 0 || endMs <= startMs {
		return ResolvedSpeed{}
	}
	if minMs <= 0 {
		minMs = DefaultMinRequestDurationMs
	}
	if maxMs <= 0 {
		maxMs = DefaultMaxRequestDurationMs
	}
	diff := endMs - startMs
	if diff < minMs || diff > maxMs {
		return ResolvedSpeed{}
	}
	dur := float64(diff)
	return ResolveRequestSpeed(outTok, nil, nil, &dur)
}

func positiveFloatPtr(v *float64) *float64 {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) || *v <= 0 {
		return nil
	}
	cp := *v
	return &cp
}
