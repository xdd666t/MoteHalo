package store

import (
	"context"
	"encoding/json"
	"testing"

	"motehalo/backend/internal/ai/spi"
)

func TestRepositoryReadCacheCoherence(t *testing.T) {
	repo, err := NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("NewRepository failed: %v", err)
	}
	defer func() { _ = repo.Close() }()
	ctx := context.Background()

	// 1. Prime empty cache, then upsert and verify immediate visibility
	if list, err := repo.ListAccounts(ctx, "nova"); err != nil || len(list) != 0 {
		t.Fatalf("expected 0 initial accounts, got %d err=%v", len(list), err)
	}
	acc, isNew, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a1", Platform: "nova", Identity: "u1@example.com", SetActive: true,
	})
	if err != nil || !isNew {
		t.Fatalf("UpsertAccount failed: err=%v isNew=%v", err, isNew)
	}
	if got, found, err := repo.GetAccount(ctx, "nova", acc.ID); err != nil || !found || got.Identity != "u1@example.com" {
		t.Fatalf("cached GetAccount mismatch: found=%v got=%+v err=%v", found, got, err)
	}
	if active := repo.GetActiveAccountID(ctx, "nova"); active != "a1" {
		t.Fatalf("expected active=a1, got %q", active)
	}

	// 2. Group cache invalidation
	g, err := repo.UpsertGroup(ctx, "nova", "", "Team")
	if err != nil {
		t.Fatalf("UpsertGroup failed: %v", err)
	}
	if gs, err := repo.ListGroups(ctx, "nova"); err != nil || len(gs) != 1 || gs[0].ID != g.ID {
		t.Fatalf("cached ListGroups mismatch: %+v err=%v", gs, err)
	}
	if err = repo.DeleteGroup(ctx, g.ID); err != nil {
		t.Fatalf("DeleteGroup failed: %v", err)
	}
	if gs, err := repo.ListGroups(ctx, "nova"); err != nil || len(gs) != 0 {
		t.Fatalf("expected 0 groups after delete, got %+v", gs)
	}

	// 3. Recycle count cache invalidation
	if n := repo.CountRecycled(ctx); n != 0 {
		t.Fatalf("expected 0 recycled, got %d", n)
	}
	if moved, err := repo.DeleteAccountsToRecycle(ctx, "nova", []string{"a1"}, nil); err != nil || moved != 1 {
		t.Fatalf("DeleteAccountsToRecycle failed: moved=%d err=%v", moved, err)
	}
	if n := repo.CountRecycled(ctx); n != 1 {
		t.Fatalf("expected 1 recycled after delete, got %d", n)
	}
	if active := repo.GetActiveAccountID(ctx, "nova"); active != "" {
		t.Fatalf("expected active cleared after delete, got %q", active)
	}

	// 4. Platform settings cache invalidation
	if err = repo.SavePlatformSettings(ctx, "nova", json.RawMessage(`{"x":1}`)); err != nil {
		t.Fatalf("SavePlatformSettings failed: %v", err)
	}
	if raw := string(repo.GetPlatformSettings(ctx, "nova")); raw != `{"x":1}` {
		t.Fatalf("expected cached settings {\"x\":1}, got %q", raw)
	}
}

func BenchmarkRepositoryListAccountsCached(b *testing.B) {
	repo, err := NewRepository(nil, nil)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	ctx := context.Background()
	for i := 0; i < 20; i++ {
		_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
			Platform: "nova", Identity: "user@example.com",
		})
	}
	_, _ = repo.ListAccounts(ctx, "nova")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = repo.ListAccounts(ctx, "nova")
	}
}
