package runtime

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

type driftTestPlugin struct {
	fakePlugin
	reconcileID     string
	reconcileStatus spi.ClientStatus
}

func (d *driftTestPlugin) ReconcileClient(_ context.Context, _ []spi.StoredAccount, _ string) (spi.ClientStatus, string) {
	st := d.reconcileStatus
	st.Platform = d.id
	st.DisplayName = "Fake " + d.id
	st.DiskMatched = d.reconcileID != ""
	st.ActiveAccountID = d.reconcileID
	return st, d.reconcileID
}

func TestExternalDriftRecordsHistoryAndBroadcastsAlert(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	var mu sync.Mutex
	var driftEvents []spi.ExternalDriftEvent
	broadcast := func(topic string, payload any) {
		if topic == "ai.externalDrift" {
			if ev, ok := payload.(spi.ExternalDriftEvent); ok {
				mu.Lock()
				driftEvents = append(driftEvents, ev)
				mu.Unlock()
			}
		}
	}

	plug := &driftTestPlugin{fakePlugin: fakePlugin{id: "alpha", order: 1}}
	rt, err := NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, broadcast, plug)
	if err != nil {
		t.Fatalf("NewRuntimeWithHome: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	accOld, _, _ := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "acc_old", Platform: "alpha", Identity: "old@example.com"})
	accNew, _, _ := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "acc_new", Platform: "alpha", Identity: "new@example.com", SetActive: true})

	// Seed recent manual switch history: old -> new.
	_ = rt.Repo.AppendSwitchHistory(ctx, spi.SwitchHistoryEntry{
		ID: "sw_1", Platform: "alpha", AccountID: accOld.ID, AccountLabel: accOld.Identity,
		Trigger: "manual", Outcome: "ok", CreatedAt: time.Now().Add(-2 * time.Hour).UnixMilli(),
	}, "")
	_ = rt.Repo.AppendSwitchHistory(ctx, spi.SwitchHistoryEntry{
		ID: "sw_2", Platform: "alpha", AccountID: accNew.ID, AccountLabel: accNew.Identity,
		Trigger: "manual", Outcome: "ok", CreatedAt: time.Now().Add(-30 * time.Minute).UnixMilli(),
	}, "")

	// Simulate external ACP reverting disk credentials back to accOld.
	plug.reconcileID = accOld.ID
	plug.reconcileStatus = spi.ClientStatus{
		CredentialPath: "Windows 凭据管理器 (gemini:antigravity)",
		SyncWarning:    "检测到凭据脑裂",
		Detail:         "外部 ACP/CLI 进程: studio64.exe → cli_windows_x64.exe (4个)",
	}

	rt.ReconcilePlatform(ctx, "alpha")

	if got := rt.Repo.GetActiveAccountID(ctx, "alpha"); got != accOld.ID {
		t.Fatalf("expected active account updated to %s, got %s", accOld.ID, got)
	}
	hist, err := rt.Repo.ListSwitchHistory(ctx, "alpha")
	if err != nil || len(hist) < 3 {
		t.Fatalf("expected external_detected history entry appended, got len=%d err=%v", len(hist), err)
	}
	latest := hist[0]
	if latest.Trigger != "external_detected" || latest.AccountID != accOld.ID {
		t.Fatalf("unexpected latest history entry: %+v", latest)
	}
	if !strings.Contains(latest.Outcome, "回弹") || !strings.Contains(latest.Reason, "studio64.exe") {
		t.Fatalf("expected rebound outcome and process detail in history, got outcome=%q reason=%q", latest.Outcome, latest.Reason)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(driftEvents) != 1 {
		t.Fatalf("expected 1 ai.externalDrift broadcast, got %d", len(driftEvents))
	}
	ev := driftEvents[0]
	if !ev.Rebounded || ev.FromAccountID != accNew.ID || ev.ToAccountID != accOld.ID {
		t.Fatalf("unexpected drift event payload: %+v", ev)
	}
	now := time.Now().UnixMilli()
	if !rt.HasUsageDriftInWindow("alpha", now-60_000, now+60_000) {
		t.Fatal("expected external drift to record usage drift marker")
	}
}
