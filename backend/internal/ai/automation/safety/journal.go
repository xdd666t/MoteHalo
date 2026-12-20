package safety

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
)

type GuardStore interface {
	LocalSwitchGuards(context.Context) (map[string]string, error)
	SaveLocalSwitchGuard(context.Context, string, string) error
}

// Execution tracks one unresolved incident, even when a different candidate is chosen on retry.
type Execution struct {
	Source, Target, Detail, Phase string
	Attempt                       int
	RetryAt                       int64
	Pending, Paused, Restart      bool
}

type checkpoint struct {
	Unconfirmed                string
	Execution                  Execution
	Last, Until, StormAt, Wake int64
	Level                      int
	Reason                     string
	Restarts                   []int64
	Failed, Departed           map[string]int64
}

func (g *GuardTracker) Restore(store GuardStore) {
	g.journal = store
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rows, err := store.LocalSwitchGuards(ctx)
	if err != nil {
		g.loadFailed = true
		return
	}
	for p, raw := range rows {
		var cp checkpoint
		if json.Unmarshal([]byte(raw), &cp) != nil {
			g.executions[p] = Execution{Paused: true, Detail: i18n.T("ai.automation.journalCorrupt")}
			continue
		}
		x := cp.Execution
		if x.Pending {
			x.Pending = false
			x.Paused = x.Attempt >= 2
			x.Detail = i18n.T("ai.automation.journalInterrupted")
			if x.Phase == "confirming" {
				x.Detail = i18n.T("ai.automation.journalConfirmInterrupted")
			}
		}
		g.executions[p] = x
		g.unconfirmed[p] = cp.Unconfirmed
		g.lastSwitch[p], g.stormUntil[p], g.lastStormAt[p] = cp.Last, cp.Until, cp.StormAt
		g.stormLevel[p], g.stormReason[p], g.restartTimes[p] = cp.Level, cp.Reason, cp.Restarts
		g.wakeAt[p] = cp.Wake
		for k, v := range cp.Failed {
			g.failUntil[p+":"+k] = v
		}
		for k, v := range cp.Departed {
			g.departUntil[p+":"+k] = v
		}
	}
}

func remainingEntries(m map[string]int64, p string, now int64) map[string]int64 {
	out := map[string]int64{}
	for k, v := range m {
		if v <= now {
			delete(m, k)
			continue
		}
		if id, ok := strings.CutPrefix(k, p+":"); ok {
			out[id] = v
		}
	}
	return out
}

func (g *GuardTracker) saveLocked(p string) bool {
	if g.loadFailed || g.journal == nil {
		return false
	}
	now := time.Now().UnixMilli()
	cp := checkpoint{Unconfirmed: g.unconfirmed[p], Execution: g.executions[p], Last: g.lastSwitch[p], Until: g.stormUntil[p], StormAt: g.lastStormAt[p],
		Level: g.stormLevel[p], Reason: g.stormReason[p], Restarts: g.restartTimes[p], Wake: g.wakeAt[p],
		Failed: remainingEntries(g.failUntil, p, now), Departed: remainingEntries(g.departUntil, p, now)}
	raw, err := json.Marshal(cp)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err != nil || g.journal.SaveLocalSwitchGuard(ctx, p, string(raw)) != nil {
		g.executions[p] = Execution{Paused: true, Detail: i18n.T("ai.automation.journalSaveErr")}
		return false
	}
	return true
}

func (g *GuardTracker) Status(p string) (Execution, string, uint64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.loadFailed {
		return Execution{Paused: true, Detail: i18n.T("ai.automation.journalLoadErr")}, "", 0
	}
	return g.executions[p], g.phases[p], g.epochs[p]
}
func (g *GuardTracker) Phase(p, phase string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.phases[p] = phase
	if x := g.executions[p]; x.Pending && phase == "confirming" {
		x.Phase = phase
		g.executions[p] = x
		g.saveLocked(p)
	}
}
func (g *GuardTracker) Current(p string, epoch uint64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.epochs[p] == epoch && g.manual[p] == 0
}

func (g *GuardTracker) BeginManual(p string) func() {
	g.mu.Lock()
	g.epochs[p]++
	g.manual[p]++
	g.mu.Unlock()
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.manual[p]--
		g.epochs[p]++
	}
}

// Reserve persists the budget before the first external operation, including a failed stop.
func (g *GuardTracker) Reserve(p, source, target string, epoch uint64, restart bool, now int64) (int, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	x := g.executions[p]
	if x.Paused || x.Pending || g.loadFailed || x.RetryAt > now || x.Attempt >= 2 || g.manual[p] > 0 || g.epochs[p] != epoch {
		return 0, false
	}
	x = Execution{Phase: "switching", Source: source, Target: target, Attempt: x.Attempt + 1, Pending: true, Restart: restart, RetryAt: now + AutoRestartStormWindowMs}
	g.executions[p] = x
	if restart {
		g.restartTimes[p] = append(pruneTimestamps(g.restartTimes[p], now-AutoRestartStormWindowMs), now)
	}
	g.wakeAt[p] = x.RetryAt
	return x.Attempt, g.saveLocked(p)
}

func (g *GuardTracker) Finish(p, detail string, now int64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	x := g.executions[p]
	if detail == "" {
		delete(g.executions, p)
		delete(g.unconfirmed, p)
		g.nextWakeLocked(p, now)
	} else {
		x.Pending = false
		x.Phase = "retry_wait"
		x.Paused = x.Attempt >= 2
		if x.Paused {
			x.Phase = "paused"
		}
		x.Detail = detail
		x.RetryAt = now + AutoRestartStormWindowMs
		g.wakeAt[p] = x.RetryAt
		g.executions[p] = x
	}
	return g.saveLocked(p)
}

func (g *GuardTracker) Schedule(p string, at int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if prev := g.wakeAt[p]; prev > 0 && prev <= at {
		return
	}
	g.wakeAt[p] = at
	g.saveLocked(p)
}
func (g *GuardTracker) Due(now int64) []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []string
	for p, at := range g.wakeAt {
		if x := g.executions[p]; x.RetryAt > now && at < x.RetryAt {
			g.wakeAt[p] = x.RetryAt
			continue
		}
		if at <= 0 || at > now || g.executions[p].Paused || g.inFlight[p] || g.manual[p] > 0 {
			continue
		}
		g.nextWakeLocked(p, now)
		out = append(out, p)
	}
	return out
}

func (g *GuardTracker) nextWakeLocked(p string, now int64) {
	delete(g.wakeAt, p)
	for _, entries := range []map[string]int64{g.failUntil, g.departUntil} {
		for k, until := range entries {
			if strings.HasPrefix(k, p+":") && until > now && (g.wakeAt[p] == 0 || until < g.wakeAt[p]) {
				g.wakeAt[p] = until
			}
		}
	}
}

func (g *GuardTracker) ManualResult(p, id string, ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now().UnixMilli()
	g.lastSwitch[p] = now
	if ok {
		delete(g.unconfirmed, p)
		if !g.executions[p].Paused {
			delete(g.executions, p)
			g.nextWakeLocked(p, now)
		}
	} else {
		g.unconfirmed[p] = id
	}
	g.saveLocked(p)
}

func (g *GuardTracker) HoldReconcile(p, id string, running bool) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	x := g.executions[p]
	return id != "" && (x.Target == id && x.Attempt > 0 || !running && g.unconfirmed[p] == id)
}

func (g *GuardTracker) Invalidate(p string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.epochs[p]++
}
