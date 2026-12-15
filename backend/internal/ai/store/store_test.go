package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/store/schema"
	"mote/backend/internal/core/contract"
	"mote/backend/internal/core/persistence"
)

func TestAccountMetadataMigrationKeepsExistingRows(t *testing.T) {
	ctx := context.Background()
	repo, err := NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "a1", Platform: "alpha", Notes: "saved note"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.db.Exec(`ALTER TABLE ai_accounts DROP COLUMN metadata_updated_at`); err != nil {
		t.Fatal(err)
	}
	if err := schema.InitSchema(repo.db); err != nil {
		t.Fatal(err)
	}
	accounts, err := repo.ListAllAccounts(ctx)
	if err != nil || len(accounts) != 1 || accounts[0].Notes != "saved note" || accounts[0].MetadataUpdatedAt != 0 {
		t.Fatalf("migration changed stored account: %+v err=%v", accounts, err)
	}
}

func TestRecordAccountSwitchRollsBackIfActiveAccountWriteFails(t *testing.T) {
	ctx := context.Background()
	repo, err := NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "old", Platform: "alpha", SetActive: true}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "new", Platform: "alpha"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.db.Exec(`CREATE TRIGGER reject_active_update BEFORE UPDATE ON ai_active_accounts
		BEGIN SELECT RAISE(ABORT, 'test write failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if err := repo.RecordAccountSwitch(ctx, "alpha", "new"); err == nil {
		t.Fatal("switch bookkeeping ignored the active account write failure")
	}
	target, found, err := repo.GetAccount(ctx, "alpha", "new")
	if err != nil || !found || target.LastSwitchedAt != 0 || repo.GetActiveAccountID(ctx, "alpha") != "old" {
		t.Fatalf("partial switch bookkeeping survived rollback: %+v err=%v", target, err)
	}
}

func TestRepositoryAccountsGroupsTagsRecycleAndRevisions(t *testing.T) {
	ctx := context.Background()
	repo, err := NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("NewRepository failed: %v", err)
	}
	defer repo.Close()

	// 1. 平台无关 Upsert + 标签自动同步 + 分片 Revision
	ps := repo.ForPlatform("alpha")
	a1, isNew, err := ps.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID:                "a1",
		Identity:          "one@example.com",
		DisplayName:       "One",
		Tags:              []string{"work", "vip"},
		CredentialsSealed: "enc_tok_1",
		Payload:           json.RawMessage(`{"tier":"pro"}`),
		SetActive:         true,
	})
	if err != nil || !isNew || a1.ID != "a1" {
		t.Fatalf("UpsertAccount a1 unexpected: err=%v isNew=%v id=%s", err, isNew, a1.ID)
	}
	a2, _, err := ps.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID:       "a2",
		Identity: "two@example.com",
	})
	if err != nil || a2.Priority != 1 {
		t.Fatalf("UpsertAccount a2 priority unexpected: err=%v prio=%d", err, a2.Priority)
	}
	if got := ps.GetActiveAccountID(ctx); got != "a1" {
		t.Fatalf("expected active a1, got %s", got)
	}
	tags, err := repo.ListTags(ctx, "alpha")
	if err != nil || len(tags) != 2 {
		t.Fatalf("expected 2 synced tags, got %v err=%v", tags, err)
	}

	// 2. 重排和原子记录切号
	if err = repo.ReorderAccounts(ctx, "alpha", []string{"a2", "a1"}); err != nil {
		t.Fatalf("ReorderAccounts failed: %v", err)
	}
	if err = repo.RecordAccountSwitch(ctx, "alpha", "a2"); err != nil {
		t.Fatalf("RecordAccountSwitch failed: %v", err)
	}
	list, err := repo.ListAccounts(ctx, "alpha")
	if err != nil || len(list) != 2 || list[0].ID != "a2" || list[0].LastSwitchedAt == 0 {
		t.Fatalf("reordered list unexpected: %+v err=%v", list, err)
	}

	// 3. 删除到回收站并恢复
	if got := ps.GetActiveAccountID(ctx); got != "a2" {
		t.Fatalf("expected active a2 after switch, got %s", got)
	}
	if err := ps.SetActiveAccountID(ctx, "a1"); err != nil {
		t.Fatal(err)
	}
	moved, err := repo.DeleteAccountsToRecycle(ctx, "alpha", []string{"a1"}, nil)
	if err != nil || moved != 1 {
		t.Fatalf("DeleteAccountsToRecycle failed: moved=%d err=%v", moved, err)
	}
	if got := ps.GetActiveAccountID(ctx); got != "" {
		t.Fatalf("expected active cleared after deleting active account, got %s", got)
	}
	recycled, err := repo.ListRecycled(ctx, "alpha")
	if err != nil || len(recycled) != 1 {
		t.Fatalf("expected 1 recycled item, got %+v err=%v", recycled, err)
	}
	restored, err := repo.RestoreRecycled(ctx, recycled[0].RecycleID)
	if err != nil || restored.ID != "a1" || restored.CredentialsSealed != "enc_tok_1" {
		t.Fatalf("RestoreRecycled unexpected: %+v err=%v", restored, err)
	}

	// 4. 平台设置与全局设置隔离读写
	if err = ps.SavePlatformSettings(ctx, json.RawMessage(`{"customFlag":true}`)); err != nil {
		t.Fatalf("SavePlatformSettings failed: %v", err)
	}
	if got := string(ps.GetPlatformSettings(ctx)); got != `{"customFlag":true}` {
		t.Fatalf("platform settings mismatch: %s", got)
	}
	if repo.PlatformRevision("beta") != 0 || repo.PlatformRevision("alpha") == 0 {
		t.Fatalf("revision isolation broken: alpha=%d beta=%d", repo.PlatformRevision("alpha"), repo.PlatformRevision("beta"))
	}
}

func TestRepositoryProxyFingerprintAndHistory(t *testing.T) {
	ctx := context.Background()
	repo, err := NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("NewRepository failed: %v", err)
	}
	defer repo.Close()

	if err = repo.SaveProxyProfile(ctx, spi.StoredProxyProfile{ID: "p1", Name: "US", Scheme: "http", Host: "1.2.3.4", Port: 8080}); err != nil {
		t.Fatalf("SaveProxyProfile failed: %v", err)
	}
	if err = repo.SetProxyBinding(ctx, "account:alpha:a1", &spi.ProxyBindingConfig{Mode: spi.ProxyModeProfile, ProfileID: "p1"}); err != nil {
		t.Fatalf("SetProxyBinding failed: %v", err)
	}
	if err = repo.DeleteProxyProfile(ctx, "p1"); err != nil {
		t.Fatalf("DeleteProxyProfile failed: %v", err)
	}
	if _, ok := repo.GetProxyBinding(ctx, "account:alpha:a1"); ok {
		t.Fatalf("expected cascade removal of proxy binding")
	}

	if err = repo.AppendSwitchHistory(ctx, spi.SwitchHistoryEntry{
		Platform: "alpha", AccountID: "a1", AccountLabel: "One", Trigger: "manual", SnapshotID: "snap1",
	}, "sealed_snap"); err != nil {
		t.Fatalf("AppendSwitchHistory failed: %v", err)
	}
	hist, err := repo.ListSwitchHistory(ctx, "alpha")
	if err != nil || len(hist) != 1 || !hist[0].CanRollback {
		t.Fatalf("ListSwitchHistory unexpected: %+v err=%v", hist, err)
	}
	if plat, sealed, ok := repo.GetSwitchSnapshotSealed(ctx, "snap1"); !ok || plat != "alpha" || sealed != "sealed_snap" {
		t.Fatalf("GetSwitchSnapshotSealed unexpected: ok=%v plat=%s sealed=%s", ok, plat, sealed)
	}
}

func TestRepositoryGlobalSettingsScheduledPollingOneTimeMigration(t *testing.T) {
	ctx := context.Background()
	repo, err := NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("NewRepository failed: %v", err)
	}
	defer repo.Close()

	// 1. 全新库默认两项定时刷新均关闭
	fresh := repo.GetGlobalSettings(ctx)
	if fresh.RefreshStrategy.ActiveRefreshMinutes != 0 || fresh.RefreshStrategy.AutoRefreshMinutes != 0 || !fresh.ScheduledPollingResetV1 {
		t.Fatalf("unexpected fresh global settings: %+v", fresh)
	}

	// 2. 模拟旧版数据库持久化（无 scheduledPollingResetV1 字段，且两项均已打开）
	legacyJSON := json.RawMessage(`{
		"privacyMode": true,
		"displayCurrency": "CNY",
		"pricingMode": "standard",
		"refreshStrategy": {
			"mode": "remote_first",
			"activeRefreshMinutes": 15,
			"autoRefreshMinutes": 30,
			"foregroundRefreshEnabled": true
		},
		"quotaRefreshCustomProfile": {
			"mode": "custom",
			"activeRefreshMinutes": 30,
			"autoRefreshMinutes": 60
		}
	}`)
	if err = repo.SavePlatformSettings(ctx, spi.GlobalSettingsPlatformKey, legacyJSON); err != nil {
		t.Fatalf("seed legacy settings failed: %v", err)
	}

	migrated := repo.GetGlobalSettings(ctx)
	if !migrated.ScheduledPollingResetV1 || migrated.RefreshStrategy.Mode != "hybrid" ||
		migrated.RefreshStrategy.ActiveRefreshMinutes != 0 || migrated.RefreshStrategy.AutoRefreshMinutes != 0 {
		t.Fatalf("expected one-time migration reset to hybrid with 0/0, got %+v", migrated)
	}
	if migrated.QuotaRefreshCustomProfile == nil ||
		migrated.QuotaRefreshCustomProfile.ActiveRefreshMinutes != 0 ||
		migrated.QuotaRefreshCustomProfile.AutoRefreshMinutes != 0 {
		t.Fatalf("expected custom profile intervals cleared once, got %+v", migrated.QuotaRefreshCustomProfile)
	}
	if !migrated.PrivacyMode || migrated.DisplayCurrency != "CNY" {
		t.Fatalf("expected unrelated global settings preserved during migration: %+v", migrated)
	}

	// 校验已将 scheduledPollingResetV1=true 回写 SQLite；清空缓存后重读，且后续显式开启不会被再次清空
	migrated.RefreshStrategy.Mode = "custom"
	migrated.RefreshStrategy.ActiveRefreshMinutes = 15
	migrated.RefreshStrategy.AutoRefreshMinutes = 60
	if err = repo.SaveGlobalSettings(ctx, migrated); err != nil {
		t.Fatalf("SaveGlobalSettings opt-in failed: %v", err)
	}
	repo.cacheMu.Lock()
	repo.globalSettingsCached = false
	repo.cacheMu.Unlock()

	reloaded := repo.GetGlobalSettings(ctx)
	if reloaded.RefreshStrategy.Mode != "custom" ||
		reloaded.RefreshStrategy.ActiveRefreshMinutes != 15 ||
		reloaded.RefreshStrategy.AutoRefreshMinutes != 60 {
		t.Fatalf("expected explicit opt-in after migration to persist across reload, got %+v", reloaded.RefreshStrategy)
	}
}

func TestMigrateLegacyGlobalTracesToPerPlatform(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy-trace.db")
	ps, err := persistence.OpenStore(dbPath)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	// 模拟旧版 SQLite 中遗留的全局共享操作痕迹行
	if _, err := ps.DB().Exec(`INSERT INTO operation_trace(key, value, updated_at) VALUES ('ai.view_mode', 'list', 1000), ('ai.current_first', 'false', 1000), ('ai.launch_dialog_workdir', 'D:\OldDir', 1000)`); err != nil {
		t.Fatalf("seed legacy traces: %v", err)
	}
	_ = ps.Close()

	reopened, err := persistence.OpenStore(dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer reopened.Close()
	if err := reopened.RegisterTraceNamespace(contract.TraceNamespace{
		Prefix: "ai",
		DynamicPrefixes: []string{
			"ai.view_mode_",
			"ai.current_first_",
			"ai.launch_dialog_workdir_",
		},
		NonPortablePrefixes: []string{"ai.launch_dialog_workdir_"},
	}); err != nil {
		t.Fatalf("RegisterTraceNamespace: %v", err)
	}

	catalog := []spi.PlatformDescriptor{{ID: "alpha"}, {ID: "beta"}}
	repo, err := NewRepository(reopened, nil, catalog...)
	if err != nil {
		t.Fatalf("NewRepository: %v", err)
	}
	defer repo.Close()

	for _, pid := range []string{"alpha", "beta"} {
		if got := reopened.ReadTrace("ai.view_mode_" + pid); got != "list" {
			t.Fatalf("expected migrated view_mode for %s='list', got %q", pid, got)
		}
		if got := reopened.ReadTrace("ai.current_first_" + pid); got != "false" {
			t.Fatalf("expected migrated current_first for %s='false', got %q", pid, got)
		}
		if got := reopened.ReadTrace("ai.launch_dialog_workdir_" + pid); got != `D:\OldDir` {
			t.Fatalf("expected migrated workdir for %s, got %q", pid, got)
		}
	}
	if got := reopened.ReadTrace("ai.view_mode"); got != "" {
		t.Fatalf("expected legacy global ai.view_mode cleaned up, got %q", got)
	}
	portable := reopened.PortableTraceSnapshot()
	if _, leaked := portable["ai.launch_dialog_workdir_alpha"]; leaked {
		t.Fatal("migrated per-platform workdir leaked into portable snapshot")
	}
}
