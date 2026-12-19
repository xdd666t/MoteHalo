package automation

import (
	"context"
	"sync"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/foundation"
)

// blockingRefreshHost 让指定账号的刷新一直阻塞到上下文被取消，用于验证终止刷新。
type blockingRefreshHost struct {
	mockAutoHost
	blockID string
	started chan struct{}
}

func (h *blockingRefreshHost) RefreshAccount(ctx context.Context, platformID, accountID string, force bool) error {
	if accountID != h.blockID {
		return h.mockAutoHost.RefreshAccount(ctx, platformID, accountID, force)
	}
	close(h.started)
	<-ctx.Done()
	return ctx.Err()
}

func TestCancelRefreshStopsPhasedRefreshAndBroadcastsCancelled(t *testing.T) {
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()

	var wg sync.WaitGroup
	host := &blockingRefreshHost{
		mockAutoHost: mockAutoHost{plugins: map[string]spi.PlatformPlugin{"nova": &mockAutoPlugin{id: "nova"}}},
		blockID:      "v2",
		started:      make(chan struct{}),
	}
	env := &hostenv.Env{AppPaths: foundation.AppPaths{DataDir: t.TempDir()}, Isolated: true}
	coord := NewCoordinator(repo, env, host, context.Background(), &wg)

	vis := []RefreshTarget{{Platform: "nova", AccountID: "v1"}, {Platform: "nova", AccountID: "v2"}}
	hid := []RefreshTarget{{Platform: "nova", AccountID: "h1"}}
	taskID := coord.LaunchPhasedRefresh("refresh_all", vis, hid, true)

	select {
	case <-host.started:
	case <-time.After(3 * time.Second):
		t.Fatal("blocking refresh never started")
	}
	if !coord.CancelRefresh(taskID) {
		t.Fatal("CancelRefresh should report a running task")
	}
	wg.Wait()

	host.mu.Lock()
	defer host.mu.Unlock()
	last := host.events[len(host.events)-1]
	if last.Status != "cancelled" || last.Completed != 1 || last.Failed != 0 || last.Total != 3 {
		t.Fatalf("unexpected final event: %+v", last)
	}
	if len(last.Tracks) != 2 || last.Tracks[0].Status != "cancelled" || last.Tracks[1].Status != "cancelled" {
		t.Fatalf("unfinished tracks should be cancelled: %+v", last.Tracks)
	}
	for _, id := range host.refreshed {
		if id == "nova:h1" {
			t.Fatalf("hidden target must not be refreshed after cancel: %v", host.refreshed)
		}
	}
	if coord.CancelRefresh(taskID) {
		t.Fatal("finished task should be unregistered")
	}
}
