package meter

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/feature/codex/proto"
)

type quotaReading struct {
	used  float64
	reset int64
}

func engineWindow(h http.Header, prefix string, minutes int64, at int64) (quotaReading, bool) {
	used, e1 := strconv.ParseFloat(h.Get(prefix+"-Used-Percent"), 64)
	reset, e2 := strconv.ParseInt(h.Get(prefix+"-Reset-At"), 10, 64)
	duration, e3 := strconv.ParseInt(h.Get(prefix+"-Window-Minutes"), 10, 64)
	if e1 != nil || e2 != nil || e3 != nil || duration != minutes || math.IsNaN(used) || used < 0 || used > 100 || reset <= at/1000 || reset > at/1000+minutes*60+60 {
		return quotaReading{}, false
	}
	return quotaReading{used, reset * 1000}, true
}

// All stored windows share one projection anchor. Advance it only for a complete reading.
func mergeEngineQuota(q *proto.Quota, item Usage, now int64) bool {
	at := item.Timestamp.UnixMilli()
	if at <= q.UpdatedAt || at <= 0 || at > now {
		return false
	}
	headers := http.Header{}
	for key, values := range item.ResponseHeaders {
		if strings.HasPrefix(strings.ToLower(key), "x-codex-") {
			headers[http.CanonicalHeaderKey(key)] = values
		}
	}
	h, hasH := engineWindow(headers, "X-Codex-Primary", 300, at)
	w, hasW := engineWindow(headers, "X-Codex-Secondary", 10080, at)
	if (!hasH && !hasW) || (q.HourlyPresent && !hasH) || (q.WeeklyPresent && !hasW) {
		return false
	}
	if hasH {
		q.HourlyPresent, q.HourlyPercentage, q.HourlyWindowMinutes, q.HourlyResetAt = true, int(math.Ceil(100-h.used)), 300, h.reset
		q.HourlyLive, q.HourlyRemotePercentage = nil, nil
	}
	if hasW {
		q.WeeklyPresent, q.WeeklyPercentage, q.WeeklyWindowMinutes, q.WeeklyResetAt = true, int(math.Ceil(100-w.used)), 10080, w.reset
		q.WeeklyUsedPercent, q.WeeklyLive, q.WeeklyRemotePercentage = w.used, nil, nil
	}
	q.UpdatedAt = at
	return true
}

func ApplyEngineQuota(ctx context.Context, svc spi.RuntimeServices, id string, item Usage) (bool, error) {

	if id == "" || len(item.ResponseHeaders) == 0 || svc.Store == nil || svc.Host == nil {
		return false, nil
	}
	lock := svc.Host.LockForAccount(proto.PlatformID, id)
	lock.Lock()
	defer lock.Unlock()
	acc, found, err := svc.Store.GetAccount(ctx, id)
	if err != nil || !found {
		return false, err
	}
	q := proto.DecodeQuota(acc)
	if q == nil {
		q = &proto.Quota{}
	}
	if !mergeEngineQuota(q, item, time.Now().UnixMilli()) {
		return false, nil
	}
	_, err = svc.Store.ApplyAccountMutation(ctx, id, spi.AccountMutation{Quota: hostenv.MustMarshalJSON(q)})
	return err == nil, err
}
