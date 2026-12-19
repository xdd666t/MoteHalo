package meter

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
)

// 同一轮可能同时出现在本机 rollout 和网关。按模型、输入/输出与完成时间一对一配对，
// 保留会话、项目、时延与人工归属，只有缺失的轮次才补成独立事件。
func (l *Log) MergeEvents(events []spi.UsageEvent, manual map[string]string, resolveKey func(accountID, accountLabel string) string) []spi.UsageEvent {
	db, err := l.open()
	if err != nil {
		return events
	}
	rs, err := db.Query("SELECT data FROM requests WHERE outcome='ok' AND account!='' AND ts>=? ORDER BY ts", time.Now().AddDate(0, 0, -30).UnixMilli())
	if err != nil {
		return events
	}
	defer rs.Close()
	var rows []RequestLogRecord
	for rs.Next() {
		var data []byte
		var r RequestLogRecord
		if rs.Scan(&data) != nil || json.Unmarshal(data, &r) != nil {
			return events
		}
		rows = append(rows, r)
	}
	if rs.Err() != nil {
		return events
	}
	return mergeRows(rows, events, manual, resolveKey)
}

func resolveRowAccountKey(r RequestLogRecord, resolveKey func(accountID, accountLabel string) string) string {
	if resolveKey != nil {
		return strings.ToLower(strings.TrimSpace(resolveKey(r.AccountID, r.AccountLabel)))
	}
	return strings.ToLower(strings.TrimSpace(r.AccountLabel))
}

func mergeRows(rows []RequestLogRecord, events []spi.UsageEvent, manual map[string]string, resolveKey func(accountID, accountLabel string) string) []spi.UsageEvent {
	if len(rows) == 0 {
		return events
	}
	type tokenKey struct {
		model         string
		input, output int64
	}
	candidates := make(map[tokenKey][]int)
	rowKeys := make([]string, len(rows))
	var oldest int64
	for i, r := range rows {
		if r.AccountID == "" || r.AccountLabel == "" || r.InputTokens+r.OutputTokens == 0 || r.Outcome != "ok" {
			continue
		}
		key := resolveRowAccountKey(r, resolveKey)
		if key == "" {
			continue
		}
		rowKeys[i] = key
		k := tokenKey{usage.NormalizeModelID(r.Model), r.InputTokens, r.OutputTokens}
		candidates[k] = append(candidates[k], i)
		if oldest == 0 || r.TimestampMs < oldest {
			oldest = r.TimestampMs
		}
	}
	if len(candidates) == 0 {
		return events
	}
	const slack = 15_000
	matched := make([]bool, len(rows))
	for i := range events {
		e := &events[i]
		if e.TimestampMs < oldest-slack || e.Status == "error" {
			continue
		}
		k := tokenKey{usage.NormalizeModelID(e.Model), e.InputTokens + e.CacheReadTokens, e.OutputTokens}
		best, dist := -1, int64(slack+1)
		for _, idx := range candidates[k] {
			r := rows[idx]
			delta := max(e.TimestampMs-r.TimestampMs, r.TimestampMs-e.TimestampMs)
			if matched[idx] || delta >= dist || (r.CachedTokens != 0 && r.CachedTokens != e.CacheReadTokens) {
				continue
			}
			best, dist = idx, delta
		}
		if best < 0 {
			continue
		}
		matched[best] = true
		bare := strings.ToLower(strings.TrimSpace(rows[best].AccountLabel))
		if manual[e.ConversationID] == "" && (e.AccountEmail == "" || (rowKeys[best] != bare && strings.EqualFold(e.AccountEmail, bare))) {
			e.AccountEmail = rowKeys[best]
		}
	}
	from := len(events)
	for _, indexes := range candidates {
		for _, i := range indexes {
			if !matched[i] {
				events = append(events, rows[i].usageEvent(rowKeys[i]))
			}
		}
	}
	if len(events) > from {
		slices.SortStableFunc(events, func(a, b spi.UsageEvent) int {
			return cmp.Or(cmp.Compare(b.TimestampMs, a.TimestampMs), strings.Compare(a.ID, b.ID))
		})
	}
	return events
}

func (r RequestLogRecord) usageEvent(accountKey string) spi.UsageEvent {
	id := "codex:proxy:" + r.ID
	duration := float64(r.LatencyMs)
	ev := spi.UsageEvent{ID: id, ConversationID: id, TimestampMs: r.TimestampMs, Model: r.Model,
		AccountEmail: accountKey, Kind: "revproxy", Status: "success",
		InputTokens: max(0, r.InputTokens-r.CachedTokens), CacheReadTokens: r.CachedTokens,
		OutputTokens: r.OutputTokens, DurationMs: &duration}
	if r.InputTokens > 0 {
		hit := 100 * float64(r.CachedTokens) / float64(r.InputTokens)
		ev.CacheHitPercent = &hit
	}
	return ev
}
