package meter

import (
	"encoding/json"
	"fmt"
	"motehalo/backend/internal/feature/codex/proto"
	"testing"
	"time"
)

func TestEngineQuotaAdvancesOnlyCompleteNewerAccountReading(t *testing.T) {
	at := time.Now().Truncate(time.Second)
	var usage Usage
	raw := fmt.Sprintf(`{"timestamp":%q,"response_headers":{"x-codex-primary-used-percent":["100"],"x-codex-primary-window-minutes":["300"],"x-codex-primary-reset-at":[%q],"x-codex-secondary-used-percent":["16"],"x-codex-secondary-window-minutes":["10080"],"x-codex-secondary-reset-at":[%q]}}`, at.Format(time.RFC3339), fmt.Sprint(at.Add(time.Hour).Unix()), fmt.Sprint(at.Add(24*time.Hour).Unix()))
	if err := json.Unmarshal([]byte(raw), &usage); err != nil {
		t.Fatal(err)
	}
	q := proto.Quota{HourlyPresent: true, WeeklyPresent: true, HourlyPercentage: 30, WeeklyPercentage: 88, ResetCreditsAvailable: 1}
	if !mergeEngineQuota(&q, usage, at.UnixMilli()) || q.HourlyPercentage != 0 || q.WeeklyPercentage != 84 || q.ResetCreditsAvailable != 1 || q.UpdatedAt != at.UnixMilli() {
		t.Fatalf("invalid engine reading: %+v", q)
	}
	if mergeEngineQuota(&q, usage, at.UnixMilli()) {
		t.Fatal("duplicate reading applied")
	}
	delete(usage.ResponseHeaders, "x-codex-secondary-used-percent")
	usage.Timestamp = at.Add(time.Second)
	if mergeEngineQuota(&q, usage, usage.Timestamp.UnixMilli()) || q.UpdatedAt != at.UnixMilli() {
		t.Fatal("partial reading replaced shared anchor")
	}
}
