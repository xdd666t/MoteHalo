package automation

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
)

type fakeKeepalivePlugin struct {
	fakeAutoPlugin
	mu         sync.Mutex
	dueIDs     map[string]bool
	results    map[string]spi.TokenKeepaliveResult
	errors     map[string]error
	calledIDs  []string
	activeSeen map[string]bool
}

func (p *fakeKeepalivePlugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{ID: p.id, DisplayName: p.id, SupportsTokenKeepalive: true}
}

func (p *fakeKeepalivePlugin) IsTokenKeepaliveDue(_ context.Context, acc spi.StoredAccount, _ int64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dueIDs[acc.ID]
}

func (p *fakeKeepalivePlugin) KeepaliveToken(_ context.Context, acc spi.StoredAccount, isActive bool, _ int64) (spi.TokenKeepaliveResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calledIDs = append(p.calledIDs, acc.ID)
	if p.activeSeen == nil {
		p.activeSeen = make(map[string]bool)
	}
	p.activeSeen[acc.ID] = isActive
	res := p.results[acc.ID]
	err := p.errors[acc.ID]
	if err == nil && res.Status == spi.TokenKeepaliveUpdated {
		p.dueIDs[acc.ID] = false
	}
	return res, err
}

type keepaliveTestHost struct {
	fakeHostPort
	notified []string
}

func (h *keepaliveTestHost) NotifyPlatformChanged(plat string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.notified = append(h.notified, plat)
}

func newTestKeepaliveCoord(t *testing.T, plugins ...spi.PlatformPlugin) (*Coordinator, *store.Repository, *keepaliveTestHost) {
	t.Helper()
	var descs []spi.PlatformDescriptor
	for _, pl := range plugins {
		descs = append(descs, pl.Descriptor())
	}
	repo, err := store.NewRepository(nil, nil, descs...)
	if err != nil {
		t.Fatalf("NewRepository: %v", err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	host := &keepaliveTestHost{
		fakeHostPort: fakeHostPort{plugins: make(map[string]spi.PlatformPlugin)},
	}
	for _, pl := range plugins {
		host.plugins[pl.Descriptor().ID] = pl
	}
	env := &hostenv.Env{}
	coord := NewCoordinator(repo, env, host, context.Background(), nil)
	return coord, repo, host
}

func TestTokenKeeperRunsUnderManualOnlyAndQuietHoursAndRespectsToggle(t *testing.T) {
	ctx := context.Background()
	keeperPlug := &fakeKeepalivePlugin{
		fakeAutoPlugin: fakeAutoPlugin{id: "alpha"},
		dueIDs:         map[string]bool{"a1": true},
		results: map[string]spi.TokenKeepaliveResult{
			"a1": {
				Status:      spi.TokenKeepaliveUpdated,
				HasMutation: true,
				Mutation:    spi.AccountMutation{CredentialsSealed: hostenv.StrPtr("rotated-cred")},
			},
		},
	}
	nonKeeperPlug := &fakeAutoPlugin{id: "beta"}
	coord, repo, host := newTestKeepaliveCoord(t, keeperPlug, nonKeeperPlug)

	_, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a1", Platform: "alpha", Identity: "u1@example.com",
		CredentialsSealed: "old-cred", Payload: json.RawMessage(`{}`), SetActive: true,
	})
	if err != nil {
		t.Fatalf("UpsertAccount alpha: %v", err)
	}
	_, _, err = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "b1", Platform: "beta", Identity: "u2@example.com",
		CredentialsSealed: "old-beta", Payload: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("UpsertAccount beta: %v", err)
	}

	// 即使设为 manual_only + 全天静默时段，TokenKeepalive 默认开启仍应照常保活。
	_, err = repo.UpdateGlobalSettings(ctx, func(gs *spi.GlobalAISettings) {
		gs.PlatformStrategies = map[string]spi.PlatformQuotaStrategyEntry{
			"alpha": {
				Strategy: spi.QuotaRefreshStrategySettings{
					Mode:              "manual_only",
					QuietHoursEnabled: true,
					QuietHoursStart:   "00:00",
					QuietHoursEnd:     "23:59",
				},
			},
		}
	})
	if err != nil {
		t.Fatalf("UpdateGlobalSettings: %v", err)
	}

	if updated := coord.RunTokenKeepaliveCycle(ctx); !updated {
		t.Fatalf("expected token keeper to update alpha even under manual_only + quiet hours")
	}
	acc, found, _ := repo.GetAccount(ctx, "alpha", "a1")
	if !found || acc.CredentialsSealed != "rotated-cred" {
		t.Fatalf("expected rotated credentials persisted, got found=%v creds=%q", found, acc.CredentialsSealed)
	}
	if !keeperPlug.activeSeen["a1"] {
		t.Fatalf("expected isActive=true passed for active account")
	}
	if len(host.notified) == 0 || host.notified[0] != "alpha" {
		t.Fatalf("expected NotifyPlatformChanged(alpha), got %v", host.notified)
	}

	// 显式关闭该平台保活开关后，即使到期也必须跳过。
	keeperPlug.dueIDs["a1"] = true
	keeperPlug.calledIDs = nil
	coord.ResetTokenKeepaliveScanSchedule()
	off := false
	_, _ = repo.UpdateGlobalSettings(ctx, func(gs *spi.GlobalAISettings) {
		entry := gs.PlatformStrategies["alpha"]
		entry.Strategy.TokenKeepaliveEnabled = &off
		gs.PlatformStrategies["alpha"] = entry
	})
	if updated := coord.RunTokenKeepaliveCycle(ctx); updated {
		t.Fatalf("expected disabled platform skipped")
	}
	if len(keeperPlug.calledIDs) != 0 {
		t.Fatalf("expected 0 keepalive calls when disabled, got %v", keeperPlug.calledIDs)
	}
}

func TestTokenKeeperCapDeferredAndFailureBackoff(t *testing.T) {
	ctx := context.Background()
	keeperPlug := &fakeKeepalivePlugin{
		fakeAutoPlugin: fakeAutoPlugin{id: "alpha"},
		dueIDs: map[string]bool{
			"d0": true,
			"u1": true,
			"u2": true,
			"f3": true,
			"u4": true,
		},
		results: map[string]spi.TokenKeepaliveResult{
			"d0": {Status: spi.TokenKeepaliveDeferred},
			"u1": {Status: spi.TokenKeepaliveUpdated},
			"u2": {Status: spi.TokenKeepaliveUpdated},
			"f3": {Status: spi.TokenKeepaliveUnchanged, BackoffAfter: 1 * time.Hour},
			"u4": {Status: spi.TokenKeepaliveUpdated},
		},
		errors: map[string]error{
			"f3": errors.New("temporary refresh error"),
		},
	}
	coord, repo, _ := newTestKeepaliveCoord(t, keeperPlug)
	for _, id := range []string{"d0", "u1", "u2", "f3", "u4"} {
		_, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
			ID: id, Platform: "alpha", Identity: id + "@example.com", Payload: json.RawMessage(`{}`),
		})
		if err != nil {
			t.Fatalf("upsert %s: %v", id, err)
		}
	}

	if updated := coord.RunTokenKeepaliveCycle(ctx); !updated {
		t.Fatalf("expected updated=true on first cycle")
	}
	// Deferred 不占每轮 3 个名额，因此 d0 + u1 + u2 + f3 被调用，u4 留到下一轮。
	if len(keeperPlug.calledIDs) != 4 {
		t.Fatalf("expected 4 calls (1 deferred + 3 counted), got %v", keeperPlug.calledIDs)
	}
	if keeperPlug.dueIDs["u4"] != true {
		t.Fatalf("expected u4 still due for next cycle")
	}

	// 立即重跑一轮应被平台扫描冷却挡住。
	keeperPlug.calledIDs = nil
	if coord.RunTokenKeepaliveCycle(ctx) {
		t.Fatalf("expected platform scan cooldown to skip immediate rerun")
	}

	// 重置平台扫描计划后，u4 应执行，而失败的 f3 仍在 1 小时退避期被跳过。
	coord.ResetTokenKeepaliveScanSchedule()
	if !coord.RunTokenKeepaliveCycle(ctx) {
		t.Fatalf("expected u4 refreshed on second cycle")
	}
	if len(keeperPlug.calledIDs) != 2 { // d0 (deferred) + u4 (updated); f3 skipped due to backoff
		t.Fatalf("expected d0 and u4 called while f3 backed off, got %v", keeperPlug.calledIDs)
	}
}
