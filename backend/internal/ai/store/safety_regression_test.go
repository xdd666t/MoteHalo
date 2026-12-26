package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"motehalo/backend/internal/ai/spi"
)

func TestAccountUsagePrefsNormalizationAndRoundTrip(t *testing.T) {
	ctx := context.Background()
	repo, err := NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	// Missing entry falls back to canonical defaults
	def, found := repo.GetAccountUsagePref(ctx, "ALPHA", "")
	if found || def.Platform != "alpha" || def.AccountKey != "all" || def.Preset != "weeklyQuota" || def.ActiveTab != "overview" {
		t.Fatalf("unexpected default usage pref: found=%v pref=%+v", found, def)
	}

	// Patch normalizes legacy tab alias `pricing` -> `quota` and rejects invalid preset/metric
	presetBad := "invalid_preset"
	tabPricing := "PRICING"
	metricCost := "COST"
	modelFilter := "gpt-5"
	saved, err := repo.PatchAccountUsagePref(ctx, spi.AccountUsagePrefPatch{
		Platform:      "ALPHA",
		AccountKey:    "User@Demo.Com",
		Preset:        &presetBad,
		ActiveTab:     &tabPricing,
		HeatmapMetric: &metricCost,
		ModelFilter:   &modelFilter,
	})
	if err != nil {
		t.Fatalf("PatchAccountUsagePref failed: %v", err)
	}
	if saved.Preset != "weeklyQuota" || saved.ActiveTab != "quota" || saved.HeatmapMetric != "cost" || saved.ModelFilter != "gpt-5" {
		t.Fatalf("unexpected normalized usage pref: %+v", saved)
	}

	got, ok := repo.GetAccountUsagePref(ctx, "alpha", "user@demo.com")
	if !ok || got.ActiveTab != "quota" || got.HeatmapMetric != "cost" {
		t.Fatalf("usage pref reload mismatch: ok=%v got=%+v", ok, got)
	}
	all := repo.ListAccountUsagePrefs(ctx, "alpha")
	if len(all) != 1 || all["user@demo.com"].ModelFilter != "gpt-5" {
		t.Fatalf("ListAccountUsagePrefs mismatch: %+v", all)
	}
	exported := repo.ListAllAccountUsagePrefs(ctx)
	if len(exported) != 1 {
		t.Fatalf("ListAllAccountUsagePrefs mismatch: %+v", exported)
	}
}

func TestRecycleBinPurgeEmptyAndPriorityCompaction(t *testing.T) {
	ctx := context.Background()
	repo, err := NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	for _, id := range []string{"a1", "a2", "a3"} {
		if _, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: id, Platform: "alpha", Identity: id + "@demo.test"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "b1", Platform: "beta", Identity: "b1@demo.test"}); err != nil {
		t.Fatal(err)
	}

	// Delete middle account a2 -> remaining a1, a3 priorities must compact to 0, 1
	moved, err := repo.DeleteAccountsToRecycle(ctx, "alpha", []string{"a2"}, func(a spi.StoredAccount) (string, string) {
		return "Label-" + a.ID, "PRO"
	})
	if err != nil || moved != 1 {
		t.Fatalf("DeleteAccountsToRecycle failed: moved=%d err=%v", moved, err)
	}
	remaining, err := repo.ListAccounts(ctx, "alpha")
	if err != nil || len(remaining) != 2 || remaining[0].Priority != 0 || remaining[1].Priority != 1 {
		t.Fatalf("expected compacted priorities [0,1], got %+v err=%v", remaining, err)
	}

	if _, err := repo.DeleteAccountsToRecycle(ctx, "beta", []string{"b1"}, nil); err != nil {
		t.Fatal(err)
	}
	if cnt := repo.CountRecycled(ctx); cnt != 2 {
		t.Fatalf("expected 2 recycled accounts across platforms, got %d", cnt)
	}

	entries, err := repo.ListRecycledEntries(ctx, nil)
	if err != nil || len(entries) != 2 {
		t.Fatalf("ListRecycledEntries mismatch: len=%d err=%v", len(entries), err)
	}

	// Purge single alpha entry
	alphaRecycled, _ := repo.ListRecycled(ctx, "alpha")
	if len(alphaRecycled) != 1 || alphaRecycled[0].PlanLabel != "PRO" {
		t.Fatalf("unexpected alpha recycled view: %+v", alphaRecycled)
	}
	if err := repo.PurgeRecycled(ctx, []string{alphaRecycled[0].RecycleID}); err != nil {
		t.Fatalf("PurgeRecycled failed: %v", err)
	}
	if cnt := repo.CountRecycled(ctx); cnt != 1 {
		t.Fatalf("expected 1 recycled after purge, got %d", cnt)
	}

	// Empty remaining beta recycle bin
	if err := repo.EmptyRecycleBin(ctx, "beta"); err != nil {
		t.Fatalf("EmptyRecycleBin failed: %v", err)
	}
	if cnt := repo.CountRecycled(ctx); cnt != 0 {
		t.Fatalf("expected 0 recycled after empty, got %d", cnt)
	}
}

func TestRestoreRecycledRejectsLiveIDConflictAndKeepsEntry(t *testing.T) {
	ctx := context.Background()
	repo, err := NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	if _, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "dup_1", Platform: "alpha", Identity: "old@demo.test", Notes: "old-note",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DeleteAccountsToRecycle(ctx, "alpha", []string{"dup_1"}, nil); err != nil {
		t.Fatal(err)
	}
	recycled, err := repo.ListRecycled(ctx, "alpha")
	if err != nil || len(recycled) != 1 {
		t.Fatalf("expected 1 recycled entry, got %+v err=%v", recycled, err)
	}
	// 同 ID 插入鲜活记录模拟冲突
	if _, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "dup_1", Platform: "alpha", Identity: "live@demo.test", Notes: "live-note",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RestoreRecycled(ctx, recycled[0].RecycleID); err == nil {
		t.Fatalf("expected conflict error when live account shares same ID")
	}
	live, found, err := repo.GetAccount(ctx, "alpha", "dup_1")
	if err != nil || !found || live.Identity != "live@demo.test" || live.Notes != "live-note" {
		t.Fatalf("live account must NOT be overwritten on restore conflict: found=%v err=%v live=%+v", found, err, live)
	}
	after, _ := repo.ListRecycled(ctx, "alpha")
	if len(after) != 1 || after[0].RecycleID != recycled[0].RecycleID {
		t.Fatalf("recycle entry must be preserved on restore conflict, got %+v", after)
	}
}

func TestInstanceStoragePreservesLocalOnlyFields(t *testing.T) {
	ctx := context.Background()
	repo, err := NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	inst := spi.ManagedInstance{
		ID:              "inst_1",
		Platform:        "ALPHA",
		Name:            "Work Profile",
		ProfileDir:      "/tmp/work-profile",
		LaunchIdentity:  "pid-token-12345",
		ProfilePrepared: true,
	}
	if err := repo.SaveInstance(ctx, inst); err != nil {
		t.Fatalf("SaveInstance failed: %v", err)
	}
	got, found, err := repo.GetInstance(ctx, "inst_1")
	if err != nil || !found {
		t.Fatalf("GetInstance failed: found=%v err=%v", found, err)
	}
	if got.Platform != "alpha" || got.LaunchIdentity != "pid-token-12345" || !got.ProfilePrepared {
		t.Fatalf("instance local-only fields lost: %+v", got)
	}
	list, err := repo.ListInstances(ctx, "alpha")
	if err != nil || len(list) != 1 || list[0].ID != "inst_1" {
		t.Fatalf("ListInstances mismatch: %+v err=%v", list, err)
	}
}

func TestConcurrentUpsertAndReadRaceFree(t *testing.T) {
	ctx := context.Background()
	repo, err := NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	var wg sync.WaitGroup
	for w := 0; w < 6; w++ {
		worker := w
		wg.Add(1)
		go func() {
			defer wg.Done()
			plat := fmt.Sprintf("plat%d", worker%2)
			for i := 0; i < 8; i++ {
				id := fmt.Sprintf("acc_%d_%d", worker, i)
				_, _, upErr := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
					ID:       id,
					Platform: plat,
					Identity: id + "@demo.test",
					Payload:  json.RawMessage(`{"n":1}`),
				})
				if upErr != nil {
					t.Errorf("concurrent upsert failed: %v", upErr)
					return
				}
				if _, listErr := repo.ListAccounts(ctx, plat); listErr != nil {
					t.Errorf("concurrent list failed: %v", listErr)
					return
				}
				_ = repo.PlatformRevision(plat)
			}
		}()
	}
	wg.Wait()

	all, err := repo.ListAllAccounts(ctx)
	if err != nil || len(all) != 48 {
		t.Fatalf("expected 48 accounts after concurrent writes, got %d err=%v", len(all), err)
	}
}
