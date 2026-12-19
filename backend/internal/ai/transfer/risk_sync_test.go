package transfer

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/spi/risk"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

func TestRestrainedRiskTimelineSync(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	repoA, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer repoA.Close()
	repoB, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer repoB.Close()

	env := &hostenv.Env{
		AppPaths:    foundation.AppPaths{DataDir: dir, BackupsDir: filepath.Join(dir, "backups")},
		Home:        dir,
		Isolated:    true,
		SecretVault: vault,
	}
	plug := &mockSanitizingPlugin{mockTransferPlugin: mockTransferPlugin{id: "alpha"}}
	svcA := NewService(repoA, env, &mockTransferHost{plugins: []spi.PlatformPlugin{plug}}, context.Background(), nil)
	svcB := NewService(repoB, env, &mockTransferHost{plugins: []spi.PlatformPlugin{plug}}, context.Background(), nil)
	ctx := context.Background()

	accA, _, err := repoA.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "acc_sync_1", Platform: "alpha", Identity: "sync@example.com",
		RequiresReauth: true, ReauthReason: "VALIDATION_REQUIRED", QuotaError: strings.Repeat("E", 300),
		LastRefreshedAt: 10000,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Seed >50 events + huge RawDetail on Device A (spaced 10s apart; alternating trigger/recover must NOT collapse)
	for i := 0; i < 60; i++ {
		ts := int64(10000 + i*10000)
		_, _ = repoA.RecordAccountRiskTransition(ctx, "alpha", accA.ID, risk.Signal{
			AtRisk: i%2 == 0, Kind: spi.RiskKindTriggered, ReasonCode: "VALIDATION_REQUIRED",
			Summary: "风控摘要", RawDetail: "VERBOSE_SECRET_LOCAL_STACK_TRACE",
		}, ts)
	}

	bundle := svcA.ExportSyncBundle(ctx)
	if len(bundle.Accounts) != 1 {
		t.Fatalf("expected 1 exported account, got %d", len(bundle.Accounts))
	}
	pa := bundle.Accounts[0]
	if len(pa.RiskEvents) != spi.MaxSyncRiskEventsPerAccount {
		t.Fatalf("expected sync capped at %d events, got %d", spi.MaxSyncRiskEventsPerAccount, len(pa.RiskEvents))
	}
	rawJSON, _ := json.Marshal(bundle)
	if strings.Contains(string(rawJSON), "VERBOSE_SECRET_LOCAL_STACK_TRACE") {
		t.Fatalf("raw local diagnostic stack must never be synced")
	}
	if len([]rune(pa.QuotaError)) > spi.MaxSyncQuotaErrorRunes+2 {
		t.Fatalf("expected quotaError truncated on sync, got len=%d", len([]rune(pa.QuotaError)))
	}

	// Device B has a newer local refresh timestamp AND its own manual event
	_, _, _ = repoB.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "acc_sync_1", Platform: "alpha", Identity: "sync@example.com", LastRefreshedAt: 999999,
	})
	_, _ = repoB.AddManualAccountRiskEvent(ctx, spi.AddAccountRiskEventInput{
		Platform: "alpha", AccountID: "acc_sync_1", Kind: spi.RiskKindManualNote, Summary: "B端手动记录", OccurredAt: 999999,
	}, 999999)

	// Merge mode MUST union-merge Device A's timeline with Device B's event even though B is newer!
	if err = svcB.ApplySyncBundle(ctx, bundle, "merge"); err != nil {
		t.Fatal(err)
	}
	mergedB, err := repoB.ListAccountRiskEvents(ctx, "alpha", "acc_sync_1", 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(mergedB) < 51 {
		t.Fatalf("expected union-merged >=51 events on B, got %d", len(mergedB))
	}

	// Replace mode MUST overwrite Device B's local-only event cleanly
	if err = svcB.ApplySyncBundle(ctx, bundle, "replace"); err != nil {
		t.Fatal(err)
	}
	replacedB, err := repoB.ListAccountRiskEvents(ctx, "alpha", "acc_sync_1", 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(replacedB) != spi.MaxSyncRiskEventsPerAccount {
		t.Fatalf("expected %d events after replace, got %d", spi.MaxSyncRiskEventsPerAccount, len(replacedB))
	}
}
