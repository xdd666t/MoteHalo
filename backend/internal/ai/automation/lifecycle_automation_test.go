package automation

import (
	"context"
	"testing"
	"time"

	"motehalo/backend/internal/ai/spi"
)

type auditPlug struct {
	*resetPlugin
	during func()
}

func (p *auditPlug) WakeupAccount(context.Context, spi.StoredAccount, string) error {
	p.during()
	return nil
}

type auditHost struct {
	*v2TestHost
	plug *auditPlug
}

func (h *auditHost) Plugin(string) (spi.PlatformPlugin, bool) { return h.plug, true }
func TestAuditWake(t *testing.T) {
	for _, scenario := range []string{"delete", "disable", "missing", "adjacent", "edit"} {
		t.Run(scenario, func(t *testing.T) {
			c, r, b, h := newV2TestHarness(t)
			ctx := context.Background()
			p := &auditPlug{&resetPlugin{v2TestPlugin: b}, func() {}}
			c.host = &auditHost{h, p}
			if _, _, e := r.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "a", Platform: b.id, Identity: "a@test"}); e != nil {
				t.Fatal(e)
			}
			now := time.Now()
			w := spi.WakeupTask{ID: "t", Name: "old", Platform: b.id, Enabled: true, Mode: "schedule", Times: []string{now.Add(-time.Minute).Format("15:04"), now.Format("15:04")}, LastRunAt: now.Add(-time.Minute).UnixMilli(), AccountIDs: []string{"a"}}
			if scenario == "missing" {
				w.AccountIDs = []string{"gone"}
			}
			if e := r.SaveWakeupTask(ctx, w); e != nil {
				t.Fatal(e)
			}
			edit := func() {
				_, e := c.UpsertWakeupTask(ctx, spi.WakeupTaskInput{ID: w.ID, Name: "new", Platform: b.id, Enabled: false, Times: w.Times, AccountIDs: w.AccountIDs})
				if e != nil {
					t.Fatal(e)
				}
			}
			switch scenario {
			case "delete":
				p.during = func() {
					if e := c.DeleteWakeupTask(ctx, w.ID); e != nil {
						t.Fatal(e)
					}
				}
			case "disable":
				p.during = edit
			case "adjacent":
				c.TickWakeupTasks(ctx, func(_ string, run func()) { run() })
				entries, _ := r.ListWakeupHistory(ctx, b.id)
				if len(entries) == 0 {
					t.Error("next minute skipped")
				}
				return
			case "edit":
				edit()
				a, _ := r.ListWakeupTasks(ctx, b.id)
				if a[0].LastRunAt == 0 {
					t.Error("edit cleared last run")
				}
				return
			}
			entry, e := c.RunWakeupTaskNow(ctx, w.ID)
			if e != nil {
				t.Fatal(e)
			}
			a, _ := r.ListWakeupTasks(ctx, b.id)
			if scenario == "delete" && len(a) > 0 {
				t.Error("deleted task restored")
			}
			if scenario == "disable" && a[0].Enabled {
				t.Error("disabled task reenabled")
			}
			if scenario == "missing" && a[0].LastStatus == "ok" {
				t.Errorf("ok for %d targets", entry.Total)
			}
		})
	}
}
