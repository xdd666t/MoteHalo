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

func TestProxyUsageIsolatesSameEmailTeamAndFreeAccounts(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UnixMilli()
	log := meter.NewLog(filepath.Join(dir, "codex_revproxy"))
	defer log.Close()
	rec := meter.RequestLogRecord{
		ID: "team-req", TimestampMs: now - 2000, AccountID: "codex_team", AccountLabel: "xsa@example.com",
		Model: "gpt-5.3-codex", Outcome: "ok", InputTokens: 10000, CachedTokens: 5000, OutputTokens: 1_500_000, TotalTokens: 1_510_000,
	}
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
	ctx := t.Context()
	teamAcc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "codex_team", Platform: PlatformID, Identity: "xsa@example.com",
		Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "cacdb6a8-1cd7-4200-0000-000000000001", PlanType: "team"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			HourlyPresent: true, HourlyPercentage: 80, HourlyResetAt: now + 3600000,
			WeeklyPresent: true, WeeklyPercentage: 80, WeeklyResetAt: now + 4*86400000, UpdatedAt: now - 60000,
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	freeAcc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "codex_free", Platform: PlatformID, Identity: "xsa@example.com",
		Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "5c7c3a31-4aa9-4b00-0000-000000000002", PlanType: "free"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			HourlyPresent: true, HourlyPercentage: 100, HourlyResetAt: now + 3600000,
			WeeklyPresent: true, WeeklyPercentage: 100, WeeklyResetAt: now + 4*86400000, UpdatedAt: now - 60000,
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	plug.Telemetry().InvalidateUsageIndex()
	teamKey := plug.UsageAccountKey(teamAcc)
	freeKey := plug.UsageAccountKey(freeAcc)
	if teamKey == freeKey || teamKey != "xsa@example.com#cacdb6a8" || freeKey != "xsa@example.com#5c7c3a31" {
		t.Fatalf("expected distinct disambiguated keys, got team=%q free=%q", teamKey, freeKey)
	}
	if _, changed := plug.ProjectLiveQuota(ctx, freeAcc, now); changed {
		t.Fatal("unused FREE account with same email must not be drained by TEAM revproxy traffic")
	}
	rawTeam, changed := plug.ProjectLiveQuota(ctx, teamAcc, now)
	var qTeam Quota
	if !changed || json.Unmarshal(rawTeam, &qTeam) != nil || qTeam.HourlyLive == nil || qTeam.HourlyLive.DeltaRequests != 1 {
		t.Fatalf("expected TEAM account to reflect its revproxy request: changed=%v raw=%s", changed, rawTeam)
	}
	res, err := plug.ScanOrFetchEvents(ctx, spi.UsageScanReq{BypassThrottle: true})
	if err != nil {
		t.Fatal(err)
	}
	rates := plug.PricingRates()
	freeSum := plug.BuildAccountUsageSummary(ctx, freeAcc, res.Events, rates, "standard", now)
	teamSum := plug.BuildAccountUsageSummary(ctx, teamAcc, res.Events, rates, "standard", now)
	if freeSum.RequestCount != 0 || freeSum.TotalTokens != 0 || freeSum.CostUsd != 0 {
		t.Fatalf("expected zero usage on unused FREE account, got %+v", freeSum)
	}
	if teamSum.RequestCount != 1 || teamSum.TotalTokens != 1_510_000 {
		t.Fatalf("expected TEAM account to own the revproxy request, got %+v", teamSum)
	}
}
