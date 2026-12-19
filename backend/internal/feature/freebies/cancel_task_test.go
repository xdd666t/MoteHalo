package freebies

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"motehalo/backend/internal/core/contract"
)

type blockingCheckinProvider struct {
	started chan struct{}
	once    sync.Once
}

func (b *blockingCheckinProvider) SummarizeCheckins(_ context.Context) []contract.AICheckinPlatformSummary {
	return []contract.AICheckinPlatformSummary{{PlatformID: "p1", DisplayName: "P1", TotalAccounts: 2, PendingCount: 2}}
}

func (b *blockingCheckinProvider) TriggerPlatformCheckinAll(ctx context.Context, platformID, _ string) (contract.AICheckinPlatformSummary, error) {
	b.once.Do(func() { close(b.started) })
	<-ctx.Done()
	return contract.AICheckinPlatformSummary{PlatformID: platformID}, ctx.Err()
}

func waitSignal(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatalf("%s never started", what)
	}
}

func waitDone(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatalf("%s did not stop after CancelTask", what)
	}
}

func TestCancelTaskStopsRunAllDueCheckins(t *testing.T) {
	prov := &blockingCheckinProvider{started: make(chan struct{})}
	rt := newTestRuntime(t, prov)

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = rt.RunAllDueCheckins(context.Background(), "manual")
	}()
	waitSignal(t, prov.started, "checkin trigger")
	if !rt.CancelTask(TaskRunAllDueCheckins) {
		t.Fatal("CancelTask should report a running task")
	}
	waitDone(t, done, "RunAllDueCheckins")
	if rt.CancelTask(TaskRunAllDueCheckins) {
		t.Fatal("finished task must be unregistered")
	}
}

func TestCancelTaskStopsProbeAllWithoutPersistingError(t *testing.T) {
	hit := make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(hit) })
		<-r.Context().Done()
	}))
	defer srv.Close()

	rt := newTestRuntime(t, nil)
	ctx := context.Background()
	vk, err := rt.UpsertVaultKey(ctx, VaultKeyUpsertInput{
		Name: "hang", Provider: "P", APIStyle: "openai", BaseURL: srv.URL, APIKey: "sk-test-123456",
	})
	if err != nil {
		t.Fatalf("upsert vault key: %v", err)
	}
	before := vk.Status

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _, _ = rt.ProbeAllVaultKeys(ctx)
	}()
	waitSignal(t, hit, "probe request")
	if !rt.CancelTask(TaskProbeAllVaultKeys) {
		t.Fatal("CancelTask should report a running probe")
	}
	waitDone(t, done, "ProbeAllVaultKeys")

	snap, err := rt.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	for _, k := range snap.VaultKeys {
		if k.ID == vk.ID && k.Status != before {
			t.Fatalf("cancelled probe must not persist a status change: before=%q after=%q", before, k.Status)
		}
	}
}
