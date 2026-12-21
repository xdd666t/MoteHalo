package riskstore

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/spi/risk"
	"motehalo/backend/internal/ai/store/schema"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "risk.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err = schema.InitSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestRiskTimelineTransitionsAndUnionMerge(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	// 1. Trigger risk -> dedup same risk -> recover -> trigger again
	sig1 := risk.Signal{AtRisk: true, Kind: spi.RiskKindTriggered, ReasonCode: "VALIDATION_REQUIRED", Summary: "需要验证", RawDetail: "full raw stack 1"}
	changed, err := RecordAutoTransition(ctx, db, "plat_a", "acc_1", sig1, 1000)
	if err != nil || !changed {
		t.Fatalf("first trigger failed: changed=%v err=%v", changed, err)
	}
	// Repeat poll with same risk -> must NOT append duplicate
	changed, err = RecordAutoTransition(ctx, db, "plat_a", "acc_1", sig1, 5000)
	if err != nil || changed {
		t.Fatalf("repeat poll should dedup: changed=%v err=%v", changed, err)
	}
	// Recover -> closes first risk and appends recovered event
	changed, err = RecordAutoTransition(ctx, db, "plat_a", "acc_1", risk.Signal{AtRisk: false}, 10000)
	if err != nil || !changed {
		t.Fatalf("recovery failed: changed=%v err=%v", changed, err)
	}
	// Trigger second time -> appends new episode
	changed, err = RecordAutoTransition(ctx, db, "plat_a", "acc_1", sig1, 20000)
	if err != nil || !changed {
		t.Fatalf("second trigger failed: changed=%v err=%v", changed, err)
	}

	events, err := ListEvents(ctx, db, "plat_a", "acc_1", 50)
	if err != nil || len(events) != 3 {
		t.Fatalf("expected 3 transition events, got len=%d err=%v", len(events), err)
	}
	sum := risk.ComputeSummary(events, 25000)
	if !sum.CurrentlyAtRisk || sum.TotalRiskCount != 2 || sum.RecoveredCount != 1 || sum.CurrentDurationMs != 5000 {
		t.Fatalf("unexpected risk summary: %+v", sum)
	}

	// 2. Manual event + note + delete guard
	man, err := AddManualEvent(ctx, db, spi.AddAccountRiskEventInput{
		Platform: "plat_a", AccountID: "acc_1", Kind: spi.RiskKindManualNote, Summary: "已提交申诉", Note: "表单已发",
	}, 26000)
	if err != nil {
		t.Fatal(err)
	}
	if err = DeleteManualEvent(ctx, db, "plat_a", "acc_1", events[0].ID); err == nil {
		t.Fatalf("deleting auto event should fail")
	}
	if err = DeleteManualEvent(ctx, db, "plat_a", "acc_1", man.ID); err != nil {
		t.Fatalf("deleting manual event should succeed: %v", err)
	}

	// 3. Multi-device union merge: semantic dedup within 5m + preserve distinct remote episode
	incoming := []spi.PortableRiskEvent{
		{ID: "remote_dup", Kind: spi.RiskKindTriggered, ReasonCode: "VALIDATION_REQUIRED", Summary: "需要验证", Source: spi.RiskSourceAuto, Note: "远端备注", OccurredAt: 20500, UpdatedAt: 27000},
		{ID: "remote_old", Kind: spi.RiskKindBanned, ReasonCode: "ACCOUNT_DISABLED", Summary: "早年封禁", Source: spi.RiskSourceAuto, OccurredAt: 100, UpdatedAt: 200},
	}
	if err = MergeSyncedEvents(ctx, db, "plat_a", "acc_1", incoming, false); err != nil {
		t.Fatal(err)
	}
	merged, _ := ListEvents(ctx, db, "plat_a", "acc_1", 50)
	if len(merged) != 4 {
		t.Fatalf("expected 4 events after semantic dedup + union merge, got %d", len(merged))
	}
	if merged[0].Note != "远端备注" {
		t.Fatalf("expected note merged into semantic match, got %q", merged[0].Note)
	}
}

func TestLocalEnvironmentNoiseFilteredAndCleaned(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	// Seed a stale false-positive auto event and a manual note mentioning the same code.
	if err := insertEventExec(ctx, db, spi.AccountRiskEvent{
		ID: "rk_noise_auto", Platform: "plat_a", AccountID: "acc_noise",
		Kind: spi.RiskKindTriggered, ReasonCode: "DEMO_CLI_ISOLATION_MISMATCH",
		Summary: "CLI 未确认使用隔离文件存储或运行身份与目标账号不一致，已拒绝写入以防串号",
		Source: spi.RiskSourceAuto, OccurredAt: 1000, LastObservedAt: 1000, UpdatedAt: 1000,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := AddManualEvent(ctx, db, spi.AddAccountRiskEventInput{
		Platform: "plat_a", AccountID: "acc_noise", Kind: spi.RiskKindManualNote,
		ReasonCode: "DEMO_CLI_ISOLATION_MISMATCH", Summary: "人工排查记录",
	}, 2000); err != nil {
		t.Fatal(err)
	}

	listed, err := ListEvents(ctx, db, "plat_a", "acc_noise", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].Source != spi.RiskSourceManual {
		t.Fatalf("expected only manual event visible, got %+v", listed)
	}
	portable, err := ListPortableByAccount(ctx, db, "plat_a", 50, false)
	if err != nil {
		t.Fatal(err)
	}
	if items := portable["plat_a\x00acc_noise"]; len(items) != 1 || items[0].Source != spi.RiskSourceManual {
		t.Fatalf("expected auto noise excluded from portable sync, got %+v", items)
	}
	// Syncing the same noise event from an older device must be ignored.
	if err = MergeSyncedEvents(ctx, db, "plat_a", "acc_noise", []spi.PortableRiskEvent{{
		ID: "rk_noise_remote", Kind: spi.RiskKindTriggered, ReasonCode: "DEMO_CLI_ISOLATION_MISMATCH",
		Summary: "已拒绝写入以防串号", Source: spi.RiskSourceAuto, OccurredAt: 3000, UpdatedAt: 3000,
	}}, false); err != nil {
		t.Fatal(err)
	}
	var totalRows int
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM ai_account_risk_events WHERE account_id = 'acc_noise' AND id = 'rk_noise_remote'`).Scan(&totalRows); err != nil {
		t.Fatal(err)
	}
	if totalRows != 0 {
		t.Fatalf("expected incoming remote noise event to be skipped")
	}
	// Next auto recovery transition must remove the stale noise row instead of appending a fake recovered event.
	changed, err := RecordAutoTransition(ctx, db, "plat_a", "acc_noise", risk.Signal{AtRisk: false}, 4000)
	if err != nil || !changed {
		t.Fatalf("expected stale noise deletion: changed=%v err=%v", changed, err)
	}
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM ai_account_risk_events WHERE account_id = 'acc_noise' AND source = ?`, spi.RiskSourceAuto).Scan(&totalRows); err != nil {
		t.Fatal(err)
	}
	if totalRows != 0 {
		t.Fatalf("expected 0 auto rows after cleanup, got %d", totalRows)
	}
}
