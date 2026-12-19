package automation

import (
	"context"
	"encoding/json"
	"testing"

	"motehalo/backend/internal/ai/spi"
)

type spyLiveQuotaPlugin struct {
	projectCalls int
	clearCalls   int
}

func (s *spyLiveQuotaPlugin) ProjectLiveQuota(_ context.Context, _ spi.StoredAccount, _ int64) (json.RawMessage, bool) {
	s.projectCalls++
	return json.RawMessage(`{"projected":true}`), true
}

func (s *spyLiveQuotaPlugin) EvaluateSmartRefresh(_ context.Context, _ spi.StoredAccount, _ int64) (bool, string) {
	return false, ""
}

func (s *spyLiveQuotaPlugin) ClearLiveQuota(_ context.Context, _ spi.StoredAccount) (json.RawMessage, bool) {
	s.clearCalls++
	return json.RawMessage(`{"cleared":true}`), true
}

func (s *spyLiveQuotaPlugin) FindResetDueWindow(_ context.Context, _ spi.StoredAccount, _, _ int64) (string, int64, bool) {
	return "", 0, false
}

func (s *spyLiveQuotaPlugin) NeedsLowQuotaPreGuardVerify(_ context.Context, _ spi.StoredAccount, _ int64) (string, bool) {
	return "", false
}

func TestProjectOrClearAccountLiveQuotaSkipsReauthAndDisabledAccounts(t *testing.T) {
	c := &Coordinator{}
	spy := &spyLiveQuotaPlugin{}
	ctx := context.Background()

	reauthAcc := spi.StoredAccount{ID: "a1", Platform: "alpha", RequiresReauth: true, Status: "active"}
	_, changed := c.projectOrClearAccountLiveQuota(ctx, spy, spy, "alpha", reauthAcc, true, 1000)
	if spy.projectCalls != 0 {
		t.Fatalf("requires_reauth account must not run ProjectLiveQuota, got %d calls", spy.projectCalls)
	}
	if spy.clearCalls != 1 || !changed {
		t.Fatalf("expected ClearLiveQuota to run on reauth account, clearCalls=%d changed=%v", spy.clearCalls, changed)
	}

	disabledAcc := spi.StoredAccount{ID: "a2", Platform: "alpha", Status: "disabled"}
	_, _ = c.projectOrClearAccountLiveQuota(ctx, spy, spy, "alpha", disabledAcc, true, 1000)
	if spy.projectCalls != 0 {
		t.Fatalf("disabled account must not run ProjectLiveQuota, got %d calls", spy.projectCalls)
	}

	healthyAcc := spi.StoredAccount{ID: "a3", Platform: "alpha", Status: "active"}
	_, _ = c.projectOrClearAccountLiveQuota(ctx, spy, spy, "alpha", healthyAcc, true, 1000)
	if spy.projectCalls != 1 {
		t.Fatalf("healthy account should run ProjectLiveQuota once, got %d", spy.projectCalls)
	}
}
