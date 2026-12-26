package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store/schema"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/persistence"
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
	if err = repo.SetProxyBinding(ctx, "platform:beta", &spi.ProxyBindingConfig{Mode: spi.ProxyModeProfile, ProfileID: "p1", FailClosed: true}); err != nil {
		t.Fatalf("SetProxyBinding platform fail-closed failed: %v", err)
	}
	if err = repo.SetProxyBinding(ctx, "account:beta:a2", &spi.ProxyBindingConfig{Mode: spi.ProxyModeProfile, ProfileID: "p1", FailClosed: true}); err != nil {
		t.Fatalf("SetProxyBinding account fail-closed failed: %v", err)
	}
	if err = repo.DeleteProxyProfile(ctx, "p1"); err != nil {
		t.Fatalf("DeleteProxyProfile failed: %v", err)
	}
	if _, ok := repo.GetProxyBinding(ctx, "account:alpha:a1"); ok {
		t.Fatalf("expected cascade removal of proxy binding")
	}
	if platCfg, ok := repo.GetProxyBinding(ctx, "platform:beta"); !ok || platCfg.Mode != spi.ProxyModeProfile || !platCfg.FailClosed || platCfg.ProfileID != "" {
		t.Fatalf("expected fail-closed platform binding retained with empty profileId, got ok=%v cfg=%+v", ok, platCfg)
	}
	if accCfg, ok := repo.GetProxyBinding(ctx, "account:beta:a2"); !ok || accCfg.Mode != spi.ProxyModeProfile || !accCfg.FailClosed || accCfg.ProfileID != "" {
		t.Fatalf("expected fail-closed account binding retained with empty profileId, got ok=%v cfg=%+v", ok, accCfg)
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

func TestUpsertGroupAndTagPreserveExplicitIDAndRebindOrphan(t *testing.T) {
	ctx := context.Background()
	repo, err := NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	g, err := repo.UpsertGroup(ctx, "alpha", "grp_remote_1", "A组")
	if err != nil || g.ID != "grp_remote_1" || g.Name != "A组" {
		t.Fatalf("expected explicit group id preserved, got %+v err=%v", g, err)
	}
	tag, err := repo.UpsertTag(ctx, "alpha", "tag_remote_1", "vip")
	if err != nil || tag.ID != "tag_remote_1" || tag.Name != "vip" {
		t.Fatalf("expected explicit tag id preserved, got %+v err=%v", tag, err)
	}
	dup, err := repo.UpsertGroup(ctx, "alpha", "grp_other", "a组")
	if err != nil || dup.ID != "grp_remote_1" {
		t.Fatalf("expected same-name dedupe returning existing id, got %+v err=%v", dup, err)
	}
	crossPlat, err := repo.UpsertGroup(ctx, "beta", "grp_remote_1", "Beta组")
	if err != nil || crossPlat.ID == "grp_remote_1" || crossPlat.Platform != "beta" {
		t.Fatalf("expected cross-platform id collision to allocate fresh id, got %+v err=%v", crossPlat, err)
	}

	if _, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "acc_orphan", Platform: "alpha", Identity: "orphan@test", GroupID: "grp_orphan_old",
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "acc_valid", Platform: "alpha", Identity: "valid@test", GroupID: "grp_remote_1",
	}); err != nil {
		t.Fatal(err)
	}
	rebound, err := repo.RebindOrphanGroupID(ctx, "alpha", "grp_orphan_old", "grp_remote_1")
	if err != nil || rebound != 1 {
		t.Fatalf("expected 1 orphan rebound, got %d err=%v", rebound, err)
	}
	gotOrphan, ok, _ := repo.GetAccount(ctx, "alpha", "acc_orphan")
	if !ok || gotOrphan.GroupID != "grp_remote_1" {
		t.Fatalf("expected orphan account rebound to grp_remote_1, got %+v", gotOrphan)
	}
	// Rebinding a valid existing group ID must be a no-op
	if rebound2, err := repo.RebindOrphanGroupID(ctx, "alpha", "grp_remote_1", crossPlat.ID); err != nil || rebound2 != 0 {
		t.Fatalf("expected valid group id NOT rebound, got %d err=%v", rebound2, err)
	}
}

func TestRenameAndDeleteGroupRules(t *testing.T) {
	ctx := context.Background()
	repo, err := NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	g1, err := repo.UpsertGroup(ctx, "alpha", "", "Team")
	if err != nil {
		t.Fatal(err)
	}
	g2, err := repo.UpsertGroup(ctx, "alpha", "", "Backup")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "acc_g1", Platform: "alpha", Identity: "g1@test", GroupID: g1.ID,
	}); err != nil {
		t.Fatal(err)
	}

	// Renaming to another group's name (case-insensitive) must fail
	if _, err := repo.UpsertGroup(ctx, "alpha", g2.ID, "team"); err == nil {
		t.Fatal("expected duplicate rename to fail")
	}

	// Case-only self rename succeeds and preserves group ID
	renamed, err := repo.UpsertGroup(ctx, "alpha", g1.ID, "team")
	if err != nil || renamed.ID != g1.ID || renamed.Name != "team" {
		t.Fatalf("expected case-only self rename to succeed, got %+v err=%v", renamed, err)
	}

	// Same-name no-op succeeds
	noop, err := repo.UpsertGroup(ctx, "alpha", g1.ID, "team")
	if err != nil || noop.ID != g1.ID || noop.Name != "team" {
		t.Fatalf("expected no-op rename to succeed, got %+v err=%v", noop, err)
	}

	// Deleting g1 clears account group assignment
	if err := repo.DeleteGroup(ctx, g1.ID); err != nil {
		t.Fatalf("DeleteGroup failed: %v", err)
	}
	acc, ok, err := repo.GetAccount(ctx, "alpha", "acc_g1")
	if err != nil || !ok || acc.GroupID != "" {
		t.Fatalf("expected deleted group cleared from account, got %+v ok=%v err=%v", acc, ok, err)
	}
}

func TestMergeSyncedAccountMetadataAndRuntimeOrthogonal(t *testing.T) {
	ctx := context.Background()
	repo, err := NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	// Case A: local refreshed quota more recently (T=2000, MetaAt=0), incoming edited group/tags/notes at T=1500
	if _, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a1", Platform: "alpha", Identity: "a1@test",
		CreatedAt: 1000, LastRefreshedAt: 2000, Quota: json.RawMessage(`{"pct":90}`),
	}); err != nil {
		t.Fatal(err)
	}
	incomingGroup := spi.UpsertAccountCmd{
		ID: "a1", Platform: "alpha", Identity: "a1@test",
		GroupID: "grp_a", Notes: "from pc-a", Tags: []string{"vip"},
		CreatedAt: 1000, LastRefreshedAt: 1200, MetadataUpdatedAt: 1500,
		Quota: json.RawMessage(`{"pct":50}`),
	}
	localBefore, _, _ := repo.GetAccount(ctx, "alpha", "a1")
	if KeepLocalSyncAccount(localBefore, incomingGroup) {
		t.Fatal("expected KeepLocalSyncAccount=false when incoming has newer metadata")
	}
	if err := repo.MergeSyncedAccount(ctx, incomingGroup); err != nil {
		t.Fatal(err)
	}
	afterA, _, _ := repo.GetAccount(ctx, "alpha", "a1")
	if afterA.GroupID != "grp_a" || afterA.Notes != "from pc-a" || len(afterA.Tags) != 1 || afterA.Tags[0] != "vip" || afterA.MetadataUpdatedAt != 1500 {
		t.Fatalf("expected incoming metadata applied, got %+v", afterA)
	}
	if afterA.LastRefreshedAt != 2000 || string(afterA.Quota) != `{"pct":90}` {
		t.Fatalf("expected newer local runtime state preserved, got refreshed=%d quota=%s", afterA.LastRefreshedAt, string(afterA.Quota))
	}

	// Case B: incoming later clears group/notes/tags at MetaAt=2500 while local refreshed at 3000
	if err := repo.MergeSyncedAccount(ctx, spi.UpsertAccountCmd{
		ID: "a1", Platform: "alpha", Identity: "a1@test",
		GroupID: "", Notes: "", Tags: nil,
		CreatedAt: 1000, LastRefreshedAt: 1800, MetadataUpdatedAt: 2500,
	}); err != nil {
		t.Fatal(err)
	}
	afterB, _, _ := repo.GetAccount(ctx, "alpha", "a1")
	if afterB.GroupID != "" || afterB.Notes != "" || len(afterB.Tags) != 0 || afterB.MetadataUpdatedAt != 2500 {
		t.Fatalf("expected cleared metadata synced authoritatively, got %+v", afterB)
	}

	// Case C: local edits group at MetaAt=4000, incoming has newer runtime (5000) but older meta (2500)
	grpB := "grp_b"
	if err := repo.UpdateAccountMeta(ctx, "alpha", "a1", "local note", []string{"local"}, &grpB); err != nil {
		t.Fatal(err)
	}
	localC, _, _ := repo.GetAccount(ctx, "alpha", "a1")
	if err := repo.MergeSyncedAccount(ctx, spi.UpsertAccountCmd{
		ID: "a1", Platform: "alpha", Identity: "a1@test",
		GroupID: "grp_stale", Notes: "stale", Tags: []string{"stale"},
		CreatedAt: 1000, LastRefreshedAt: localC.MetadataUpdatedAt + 5000, MetadataUpdatedAt: 2500,
		Quota: json.RawMessage(`{"pct":99}`),
	}); err != nil {
		t.Fatal(err)
	}
	afterC, _, _ := repo.GetAccount(ctx, "alpha", "a1")
	if afterC.GroupID != "grp_b" || afterC.Notes != "local note" || string(afterC.Quota) != `{"pct":99}` {
		t.Fatalf("expected newer incoming quota + newer local metadata both kept, got %+v", afterC)
	}

	// Case D: legacy backup (both MetadataUpdatedAt==0) fills empty local GroupID while keeping newer runtime
	if _, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a_legacy", Platform: "alpha", Identity: "legacy@test",
		CreatedAt: 1000, LastRefreshedAt: 3000, Quota: json.RawMessage(`{"pct":88}`),
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.MergeSyncedAccount(ctx, spi.UpsertAccountCmd{
		ID: "a_legacy", Platform: "alpha", Identity: "legacy@test",
		GroupID: "grp_legacy", CreatedAt: 1000, LastRefreshedAt: 1500,
		Quota: json.RawMessage(`{"pct":40}`),
	}); err != nil {
		t.Fatal(err)
	}
	afterD, _, _ := repo.GetAccount(ctx, "alpha", "a_legacy")
	if afterD.GroupID != "grp_legacy" || afterD.LastRefreshedAt != 3000 || string(afterD.Quota) != `{"pct":88}` {
		t.Fatalf("expected legacy group backfilled while preserving newer runtime, got %+v", afterD)
	}
}
