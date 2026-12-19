package store

import (
	"context"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/spi/risk"
	"motehalo/backend/internal/ai/store/riskstore"
)

func (r *Repository) ListAccountRiskEvents(ctx context.Context, platform, accountID string, limit int) ([]spi.AccountRiskEvent, error) {
	r.mu.RLock()
	rdb := r.reader()
	r.mu.RUnlock()
	return riskstore.ListEvents(ctx, rdb, platform, accountID, limit)
}

func (r *Repository) ListPortableRiskEventsByAccount(ctx context.Context, platformFilter string, maxPerAccount int, stripNote bool) (map[string][]spi.PortableRiskEvent, error) {
	r.mu.RLock()
	rdb := r.reader()
	r.mu.RUnlock()
	return riskstore.ListPortableByAccount(ctx, rdb, platformFilter, maxPerAccount, stripNote)
}

func (r *Repository) SeedAccountRiskBaseline(ctx context.Context, platform, accountID string, sig risk.Signal, observedAt, nowMs int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return riskstore.SeedBaselineIfNeeded(ctx, r.db, platform, accountID, sig, observedAt, nowMs)
}

func (r *Repository) RecordAccountRiskTransition(ctx context.Context, platform, accountID string, sig risk.Signal, nowMs int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	changed, err := riskstore.RecordAutoTransition(ctx, r.db, platform, accountID, sig, nowMs)
	if err == nil && changed {
		r.bumpRevisionLocked(platform)
	}
	return changed, err
}

func (r *Repository) AddManualAccountRiskEvent(ctx context.Context, in spi.AddAccountRiskEventInput, nowMs int64) (spi.AccountRiskEvent, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ev, err := riskstore.AddManualEvent(ctx, r.db, in, nowMs)
	if err == nil {
		r.bumpRevisionLocked(in.Platform)
	}
	return ev, err
}

func (r *Repository) UpdateAccountRiskEventNote(ctx context.Context, platform, accountID, eventID, note string, nowMs int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	err := riskstore.UpdateEventNote(ctx, r.db, platform, accountID, eventID, note, nowMs)
	if err == nil {
		r.bumpRevisionLocked(platform)
	}
	return err
}

func (r *Repository) DeleteManualAccountRiskEvent(ctx context.Context, platform, accountID, eventID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	err := riskstore.DeleteManualEvent(ctx, r.db, platform, accountID, eventID)
	if err == nil {
		r.bumpRevisionLocked(platform)
	}
	return err
}

func (r *Repository) MergeSyncedAccountRiskEvents(ctx context.Context, platform, accountID string, incoming []spi.PortableRiskEvent, replace bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return riskstore.MergeSyncedEvents(ctx, r.db, platform, accountID, incoming, replace)
}
