package meter

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPoolHealthDetails(t *testing.T) {
	reset := time.Now().Add(time.Hour).Unix()
	f := AuthFile{StatusMessage: fmt.Sprintf(`{"error":{"type":"usage_limit_reached","message":"upstream text","resets_at":%d}}`, reset)}
	if detail, until, cooling := f.Health(); detail != "额度用尽" || until != reset*1000 || !cooling {
		t.Fatal(detail, until, cooling)
	}
	f.StatusMessage = "401 unauthorized"
	f.NextRetry = time.Now().Add(time.Minute)
	if detail, until, cooling := f.Health(); detail != "需重新登录" || until != 0 || cooling {
		t.Fatal(detail, until, cooling)
	}
	f.StatusMessage = `{"detail":{"code":"token_expired","message":"Provided authentication token is expired. Please try signing in again."}}`
	if detail, until, cooling := f.Health(); detail != "需重新登录" || until != 0 || cooling {
		t.Fatal(detail, until, cooling)
	}
	f = AuthFile{StatusMessage: `{"error":{"code":"refresh_token_reused"}}`}
	if detail, _, cooling := f.Health(); detail == "需重新登录" || cooling {
		t.Fatal(detail, cooling)
	}
	f = AuthFile{StatusMessage: "arbitrary upstream error"}
	if detail, _, cooling := f.Health(); detail != "暂不可用" || cooling {
		t.Fatal(detail)
	}
}

func TestMigrateReconcilePageAndClear(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "request_logs.json")
	stamp := time.Now().Add(-time.Minute).UnixMilli()
	rows := make([]RequestLogRecord, 1001)
	for i := range rows {
		rows[i] = RequestLogRecord{ID: fmt.Sprintf("row%04d", i), Outcome: "ok", Model: "local", ClientID: "tool", TotalTokens: 2, TimestampMs: stamp}
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	log := NewLog(root)
	defer log.Close()
	p, err := log.Query(Filter{Limit: 500})
	if err != nil || p.Total != 1001 || !p.HasMore || len(p.Items) != 500 {
		t.Fatal(err, p.Total)
	}
	if err = log.Close(); err != nil {
		t.Fatal(err)
	}
	next := rows[0]
	next.TotalTokens = 5
	next.AccountID = "a"
	next.ClientID = ""
	next.TTFTMs = 125
	if _, err = log.Merge([]RequestLogRecord{next, next}, true); err != nil {
		t.Fatal(err)
	}
	report, err := log.Report(Filter{From: stamp - 60000, ClientID: "tool"}, false)
	if err != nil || report.Total.N != 1001 || report.Total.Tokens != 2005 || report.Total.P95 != 125 || report.Accounts["a"].N != 1 {
		t.Fatal(err, report.Total)
	}
	seen := map[string]bool{}
	for {
		for _, r := range p.Items {
			if seen[r.ID] {
				t.Fatal("duplicate item", r.ID)
			}
			seen[r.ID] = true
		}
		if !p.HasMore {
			break
		}
		last := p.Items[len(p.Items)-1]
		p, err = log.Query(Filter{Before: last.TimestampMs, BeforeID: last.ID, Limit: 500})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 1001 {
		t.Fatal(len(seen))
	}
	if err = log.Clear(); err != nil {
		t.Fatal(err)
	}
	if err = log.Close(); err != nil {
		t.Fatal(err)
	}
	report, err = log.Report(Filter{}, true)
	if err != nil || report.Total.N != 0 {
		t.Fatal(err, report.Total)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("migrated history left behind", err)
	}
}

func TestOldDayRetainsAggregateOnly(t *testing.T) {
	log := NewLog(t.TempDir())
	defer log.Close()
	now := time.Now()
	ts := now.AddDate(0, 0, -45)
	old := now.AddDate(0, 0, -400)
	if _, err := log.Merge([]RequestLogRecord{{ID: "keep", TimestampMs: ts.UnixMilli(), Outcome: "ok", TotalTokens: 8}, {ID: "expired", TimestampMs: old.UnixMilli(), Outcome: "ok", TotalTokens: 9}}, true); err != nil {
		t.Fatal(err)
	}
	p, err := log.Query(Filter{})
	if err != nil || p.Total != 0 {
		t.Fatal(err, p.Total)
	}
	start := dayStart(ts.UnixMilli())
	for _, f := range []Filter{{From: start, To: start + 86400000}, {}} {
		report, err := log.Report(f, false)
		if err != nil || report.Total.N != 1 || report.Total.Tokens != 8 {
			t.Fatal(err, report.Total)
		}
	}
}
