package automation

import (
	"context"
	"slices"
	"testing"
	"time"

	"motehalo/backend/internal/ai/automation/tasks"
	"motehalo/backend/internal/ai/spi"
)

type resetHost struct {
	*v2TestHost
	plugin *resetPlugin
}

func (h *resetHost) Plugin(string) (spi.PlatformPlugin, bool) { return h.plugin, true }

type resetPlugin struct {
	*v2TestPlugin
	resets map[string]int64
	calls  []string
}

func (p *resetPlugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{ID: p.id, SupportsWakeup: true}
}
func (p *resetPlugin) ProjectAccount(a spi.StoredAccount, now int64) spi.AccountProjection {
	return spi.AccountProjection{ResetAtMs: now + 600000, QuotaChips: []spi.QuotaChip{{ResetAtMs: p.resets[a.ID]}, {ResetAtMs: now + 600000}}}
}
func (p *resetPlugin) WakeupAccount(_ context.Context, a spi.StoredAccount, _ string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, a.ID)
	return nil
}
func TestResetWakeupSelectedWindows(t *testing.T) {
	c, repo, base, h := newV2TestHarness(t)
	ctx := context.Background()
	now := time.Now().UnixMilli()
	p := &resetPlugin{v2TestPlugin: base, resets: map[string]int64{"a": now - 10, "b": now + 60000, "outside": now - 10, "old": now - 600000}}
	c.host = &resetHost{h, p}
	for id := range p.resets {
		if _, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: id, Platform: p.id, Identity: id + "@test"}); err != nil {
			t.Fatal(err)
		}
	}
	task := spi.WakeupTask{ID: "test", Platform: p.id, Mode: "on_reset", Enabled: true, CreatedAt: now - 1000, AccountIDs: []string{"a", "b", "old"}}
	if err := repo.SaveWakeupTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	if delay := c.TickWakeupTasks(ctx, func(_ string, run func()) { run() }); delay <= 0 || delay.Milliseconds() >= resetDueGraceMs {
		t.Fatalf("reset scan interval: %s", delay)
	}
	c.TickWakeupTasks(ctx, func(_ string, run func()) { run() })
	if !slices.Equal(p.calls, []string{"a"}) {
		t.Fatalf("expected only a once, got %v", p.calls)
	}
	tasks, err := repo.ListWakeupTasks(ctx, p.id)
	if err != nil || len(tasks) != 1 || len(tasks[0].AccountIDs) != 3 {
		t.Fatalf("selection changed: %v %v", tasks, err)
	}
	p.resets["b"] = tasks[0].LastRunAt + 1
	time.Sleep(3 * time.Millisecond)
	c.TickWakeupTasks(ctx, func(_ string, run func()) { run() })
	if !slices.Equal(p.calls, []string{"a", "b"}) {
		t.Fatalf("missed nearby reset: %v", p.calls)
	}
	history, err := repo.ListWakeupHistory(ctx, p.id)
	if err != nil || len(history) != 2 || history[0].Total != 1 {
		t.Fatalf("history %v %v", history, err)
	}
}

func TestScheduleDueAcrossSleepAndValidation(t *testing.T) {
	now := time.Date(2026, 1, 2, 8, 3, 0, 0, time.Local)
	task := spi.WakeupTask{Times: []string{"8:00"}}
	if !tasks.ScheduleDue(task, now) || tasks.ScheduleDue(task, now.Add(3*time.Minute)) {
		t.Fatal("unexpected recovery window")
	}
	task.LastRunAt = now.Add(-3 * time.Minute).UnixMilli()
	if tasks.ScheduleDue(task, now) {
		t.Fatal("repeated slot")
	}
	c, _, p, _ := newV2TestHarness(t)
	in := spi.WakeupTaskInput{Platform: p.id, Enabled: true, Times: []string{"8:00", "08:00", "8:01"}}
	saved, err := c.UpsertWakeupTask(context.Background(), in)
	if err != nil || !slices.Equal(saved.Times, []string{"08:00", "08:01"}) {
		t.Fatalf("normalized: %v %v", saved.Times, err)
	}
	for _, invalid := range [][]string{nil, {"25:99"}, {"08:00", "09:60"}} {
		in.Times = invalid
		if _, err = c.UpsertWakeupTask(context.Background(), in); err == nil {
			t.Errorf("accepted %v", invalid)
		}
	}
}
