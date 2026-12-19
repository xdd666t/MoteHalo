package accountdetail

import (
	"context"
	"encoding/json"
	"testing"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
)

type stubDetailPlugin struct{}

func (stubDetailPlugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{ID: "plat_test", DisplayName: "TestPlat"}
}
func (stubDetailPlugin) Init(spi.RuntimeServices) {}
func (stubDetailPlugin) ProjectAccount(acc spi.StoredAccount, _ int64) spi.AccountProjection {
	health := "healthy"
	if acc.RequiresReauth || acc.Status == "banned" {
		health = "abnormal"
	}
	return spi.AccountProjection{ID: acc.ID, Platform: acc.Platform, Title: acc.Identity, Health: health, StatusWarning: acc.QuotaError}
}
func (stubDetailPlugin) ProjectSummary([]spi.StoredAccount, string, int64) spi.PlatformSummary {
	return spi.PlatformSummary{}
}
func (stubDetailPlugin) ImportLocal(context.Context, string) ([]spi.UpsertAccountCmd, error) {
	return nil, nil
}
func (stubDetailPlugin) RefreshAccount(context.Context, spi.StoredAccount, bool) (spi.AccountMutation, error) {
	return spi.AccountMutation{}, nil
}
func (stubDetailPlugin) SwitchAccount(context.Context, spi.StoredAccount, spi.SwitchOptions) (spi.SwitchResult, error) {
	return spi.SwitchResult{}, nil
}
func (stubDetailPlugin) ReconcileClient(context.Context, []spi.StoredAccount, string) (spi.ClientStatus, string) {
	return spi.ClientStatus{}, ""
}
func (stubDetailPlugin) ResolveExecutable(map[string]string) spi.ExecutableTarget {
	return spi.ExecutableTarget{}
}
func (stubDetailPlugin) StopClient(context.Context, string) error   { return nil }
func (stubDetailPlugin) LaunchClient(context.Context, string) error { return nil }

func TestAccountDetailBaselineAndLocalActivity(t *testing.T) {
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	ctx := context.Background()
	plug := stubDetailPlugin{}

	acc, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID:             "acc_risk",
		Platform:       "plat_test",
		Identity:       "user@example.com",
		Status:         "active",
		RequiresReauth: true,
		ReauthReason:   "VALIDATION_REQUIRED",
		QuotaError:     "Error: Eligibility check failed",
		Quota:          json.RawMessage(`{"isForbidden":true}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = repo.AppendSwitchHistory(ctx, spi.SwitchHistoryEntry{
		Platform: "plat_test", AccountID: acc.ID, AccountLabel: acc.Identity, Trigger: "manual",
	}, "")
	_ = repo.AppendCheckinLog(ctx, spi.CheckinLogRecord{
		Platform: "plat_test", Trigger: "manual",
		Entries: []spi.CheckinAccountLog{{AccountID: acc.ID, Label: acc.Identity, Status: "ok", Message: "已签"}},
	})

	SeedPlatformBaselines(ctx, repo, plug)
	detail, err := GetDetail(ctx, repo, nil, plug, acc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !detail.RiskSummary.CurrentlyAtRisk || len(detail.RiskTimeline) != 1 || detail.RiskTimeline[0].Source != spi.RiskSourceBaseline {
		t.Fatalf("expected seeded baseline event, got summary=%+v timeline=%+v", detail.RiskSummary, detail.RiskTimeline)
	}
	if len(detail.LocalActivity.SwitchHistory) != 1 || len(detail.LocalActivity.CheckinLogs) != 1 {
		t.Fatalf("expected local activity populated, got %+v", detail.LocalActivity)
	}

	// Simulate recovery persisted to store
	recovered, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID:             acc.ID,
		Platform:       acc.Platform,
		Identity:       acc.Identity,
		Status:         "active",
		RequiresReauth: false,
		ReauthReason:   "",
		QuotaError:     "",
		Quota:          json.RawMessage(`{"isForbidden":false}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	ObserveAccount(ctx, repo, plug, recovered, detail.RiskTimeline[0].OccurredAt+60000)

	after, err := GetDetail(ctx, repo, nil, plug, acc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.RiskSummary.CurrentlyAtRisk || after.RiskSummary.RecoveredCount != 1 || len(after.RiskTimeline) != 2 {
		t.Fatalf("expected recovery event recorded, got summary=%+v timeline=%+v", after.RiskSummary, after.RiskTimeline)
	}
}
