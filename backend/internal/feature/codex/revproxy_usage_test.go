package codex

import (
	"encoding/json"
	"math"
	"path/filepath"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/codex/revproxy/meter"
)

func TestProxyUsageProjectsBothWindowsOnlyForRoutedAccount(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UnixMilli()
	log := meter.NewLog(filepath.Join(dir, "codex_revproxy"))
	defer log.Close()
	rec := meter.RequestLogRecord{ID: "one", TimestampMs: now - 2000, AccountID: "pool", AccountLabel: "pool@example.com", Model: "gpt-5.3-codex",
		Outcome: "ok", InputTokens: 10000, CachedTokens: 5000, OutputTokens: 400000, TotalTokens: 410000}
	if _, err := log.Merge([]meter.RequestLogRecord{rec}, true); err != nil {
		t.Fatal(err)
	}
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	plug := New()
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	estimate := plug.Telemetry().ProxyCostEstimator()
	if cost := estimate("gpt-6.3-astra", 300000, 100000, 10000); math.Abs(cost-3.88) > 1e-8 {
		t.Fatalf("long-context estimate with cached input: got %v, want 3.88", cost)
	}
	ctx := t.Context()
	rt.Usage.Timeline.Record(PlatformID, "direct@example.com", now-60000, 2)
	acc := spi.StoredAccount{ID: "pool", Identity: "pool@example.com", Platform: PlatformID,
		Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", PlanType: "plus"}),
		Quota: hostenv.MustMarshalJSON(Quota{HourlyPresent: true, HourlyPercentage: 95, HourlyResetAt: now + 3600000,
			WeeklyPresent: true, WeeklyPercentage: 99, WeeklyResetAt: now + 4*86400000, UpdatedAt: now - 60000})}
	raw, changed := plug.ProjectLiveQuota(ctx, acc, now)
	var q Quota
	if !changed || json.Unmarshal(raw, &q) != nil || q.HourlyPercentage >= 95 || q.WeeklyPercentage >= 99 || q.HourlyLive == nil || q.WeeklyLive == nil ||
		q.HourlyLive.DeltaRequests != 1 || q.WeeklyLive.DeltaRequests != 1 {
		t.Fatalf("expected both windows to reflect one request: %s", raw)
	}
	acc.ID, acc.Identity = "direct", "direct@example.com"
	if raw, changed := plug.ProjectLiveQuota(ctx, acc, now); changed {
		t.Fatalf("billed previous direct account: %s", raw)
	}
}
