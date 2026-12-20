package safety

import (
	"strings"
	"sync"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const (
	AutoSwitchDefaultCooldownMs   = 30_000
	AutoFailDefaultQuarantineMs   = 5 * 60 * 1000
	AutoDepartedDefaultCooldownMs = 10 * 60 * 1000
	AutoRestartUrgentFloorMs      = 30_000
	AutoRestartStormWindowMs      = 10 * 60 * 1000
	AutoRestartStormMaxCount      = 2
	StormLevelDecayMs             = 2 * 60 * 60 * 1000
)

var stormBackoffTiersMs = [...]int64{
	10 * 60 * 1000, // Level 1: 10 分钟
	30 * 60 * 1000, // Level 2: 30 分钟
	60 * 60 * 1000, // Level 3+: 60 分钟
}

// GuardTracker 集中管理按平台隔离的自动切号在途互斥、冷却、失败隔离、防乒乓、指数退避风暴熔断与最近决策事件。
type GuardTracker struct {
	mu           sync.Mutex
	journal      GuardStore
	loadFailed   bool
	executions   map[string]Execution
	epochs       map[string]uint64
	manual       map[string]int
	unconfirmed  map[string]string
	phases       map[string]string
	wakeAt       map[string]int64
	inFlight     map[string]bool
	lastSwitch   map[string]int64
	failUntil    map[string]int64
	departUntil  map[string]int64
	restartTimes map[string][]int64
	stormUntil   map[string]int64
	stormLevel   map[string]int
	stormReason  map[string]string
	lastStormAt  map[string]int64
	lastEvent    map[string]spi.AutoSwitchEventSummary
}

func NewGuardTracker() *GuardTracker {
	return &GuardTracker{
		unconfirmed: map[string]string{}, executions: map[string]Execution{}, epochs: map[string]uint64{}, manual: map[string]int{}, phases: map[string]string{}, wakeAt: map[string]int64{},
		inFlight:     make(map[string]bool),
		lastSwitch:   make(map[string]int64),
		failUntil:    make(map[string]int64),
		departUntil:  make(map[string]int64),
		restartTimes: make(map[string][]int64),
		stormUntil:   make(map[string]int64),
		stormLevel:   make(map[string]int),
		stormReason:  make(map[string]string),
		lastStormAt:  make(map[string]int64),
		lastEvent:    make(map[string]spi.AutoSwitchEventSummary),
	}
}

func normPlat(platformID string) string {
	return strings.ToLower(strings.TrimSpace(platformID))
}

func (g *GuardTracker) TryBeginSwitch(platformID string) bool {
	plat := normPlat(platformID)
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.inFlight[plat] || g.manual[plat] > 0 {
		return false
	}
	g.inFlight[plat] = true
	return true
}

func (g *GuardTracker) EndSwitch(platformID string) {
	plat := normPlat(platformID)
	g.mu.Lock()
	delete(g.inFlight, plat)
	delete(g.phases, plat)
	g.mu.Unlock()
}

func (g *GuardTracker) CanTriggerCooldown(platformID string, nowMs, cooldownMs int64) bool {
	if cooldownMs <= 0 {
		cooldownMs = AutoSwitchDefaultCooldownMs
	}
	plat := normPlat(platformID)
	g.mu.Lock()
	last := g.lastSwitch[plat]
	g.mu.Unlock()
	return last <= 0 || nowMs-last >= cooldownMs
}

func (g *GuardTracker) MarkAutoSwitch(platformID string, nowMs int64) {
	plat := normPlat(platformID)
	g.mu.Lock()
	g.lastSwitch[plat] = nowMs
	g.mu.Unlock()
}

func (g *GuardTracker) CooldownRemainingSeconds(platformID string, nowMs, cooldownMs int64) int {
	if cooldownMs <= 0 {
		cooldownMs = AutoSwitchDefaultCooldownMs
	}
	plat := normPlat(platformID)
	g.mu.Lock()
	last := g.lastSwitch[plat]
	g.mu.Unlock()
	if last <= 0 {
		return 0
	}
	remMs := cooldownMs - (nowMs - last)
	if remMs <= 0 {
		return 0
	}
	return int((remMs + 999) / 1000)
}

func (g *GuardTracker) IsFailQuarantined(platformID, accountID string, nowMs int64) bool {
	key := normPlat(platformID) + ":" + accountID
	g.mu.Lock()
	defer g.mu.Unlock()
	until, ok := g.failUntil[key]
	if !ok {
		return false
	}
	if nowMs >= until {
		delete(g.failUntil, key)
		return false
	}
	return true
}

func (g *GuardTracker) MarkFailQuarantine(platformID, accountID string, nowMs, quarantineMs int64) {
	if quarantineMs <= 0 {
		quarantineMs = AutoFailDefaultQuarantineMs
	}
	key := normPlat(platformID) + ":" + accountID
	g.mu.Lock()
	g.failUntil[key] = nowMs + quarantineMs
	p := normPlat(platformID)
	if g.wakeAt[p] == 0 || g.wakeAt[p] > g.failUntil[key] {
		g.wakeAt[p] = g.failUntil[key]
	}
	g.saveLocked(p)
	g.mu.Unlock()
}

func (g *GuardTracker) ClearFailQuarantine(platformID, accountID string) {
	key := normPlat(platformID) + ":" + accountID
	g.mu.Lock()
	delete(g.failUntil, key)
	g.mu.Unlock()
}

func (g *GuardTracker) QuarantineRemainingMinutes(platformID, accountID string, nowMs int64) (int, bool) {
	return g.remainingMinutes(g.failUntil, normPlat(platformID)+":"+accountID, nowMs)
}

func (g *GuardTracker) IsDeparted(platformID, accountID string, nowMs int64) bool {
	key := normPlat(platformID) + ":" + accountID
	g.mu.Lock()
	defer g.mu.Unlock()
	until, ok := g.departUntil[key]
	if !ok {
		return false
	}
	if nowMs >= until {
		delete(g.departUntil, key)
		return false
	}
	return true
}

func (g *GuardTracker) MarkDeparted(platformID, accountID string, nowMs, durationMs int64) {
	if durationMs <= 0 {
		durationMs = AutoDepartedDefaultCooldownMs
	}
	key := normPlat(platformID) + ":" + accountID
	g.mu.Lock()
	g.departUntil[key] = nowMs + durationMs
	g.mu.Unlock()
}

func (g *GuardTracker) ClearDeparted(platformID, accountID string) {
	key := normPlat(platformID) + ":" + accountID
	g.mu.Lock()
	delete(g.departUntil, key)
	g.mu.Unlock()
}

func (g *GuardTracker) DepartedRemainingMinutes(platformID, accountID string, nowMs int64) (int, bool) {
	return g.remainingMinutes(g.departUntil, normPlat(platformID)+":"+accountID, nowMs)
}

func (g *GuardTracker) remainingMinutes(store map[string]int64, key string, nowMs int64) (int, bool) {
	g.mu.Lock()
	until, ok := store[key]
	if ok && nowMs >= until {
		delete(store, key)
		ok = false
	}
	g.mu.Unlock()
	if !ok {
		return 0, false
	}
	mins := int((until - nowMs + 59_999) / 60_000)
	if mins < 1 {
		mins = 1
	}
	return mins, true
}

func (g *GuardTracker) tripStormLocked(plat, reason string, nowMs int64) (int, int) {
	prevLevel := g.stormLevel[plat]
	if last := g.lastStormAt[plat]; last > 0 && nowMs-last > StormLevelDecayMs {
		prevLevel = 0
	}
	level := prevLevel + 1
	tierIdx := min(level-1, len(stormBackoffTiersMs)-1)
	durMs := stormBackoffTiersMs[tierIdx]
	g.stormLevel[plat] = level
	g.lastStormAt[plat] = nowMs
	g.stormUntil[plat] = nowMs + durMs
	g.stormReason[plat] = spi.NonEmptyOr(strings.TrimSpace(reason), i18n.T("ai.automation.stormDefaultReason", i18n.Vars{"max": AutoRestartStormMaxCount}))
	delete(g.restartTimes, plat)
	g.wakeAt[plat] = nowMs + durMs
	g.saveLocked(plat)
	return int((durMs + 999) / 1000), level
}

// CheckAndTripRestartGuard 检查并必要时触发重启保护与指数退避风暴熔断（不可被 Urgent 旁路）。
func (g *GuardTracker) CheckAndTripRestartGuard(platformID string, nowMs int64) (remSec int, level int, reason string, justTripped bool, blocked bool) {
	plat := normPlat(platformID)
	g.mu.Lock()
	defer g.mu.Unlock()

	if until := g.stormUntil[plat]; until > nowMs {
		return int((until - nowMs + 999) / 1000), g.stormLevel[plat], g.stormReason[plat], false, true
	} else if until > 0 {
		delete(g.stormUntil, plat)
		delete(g.stormReason, plat)
	}

	kept := pruneTimestamps(g.restartTimes[plat], nowMs-AutoRestartStormWindowMs)
	if len(kept) == 0 {
		delete(g.restartTimes, plat)
		return 0, 0, "", false, false
	}
	g.restartTimes[plat] = kept

	last := kept[len(kept)-1]
	if rem := AutoRestartUrgentFloorMs - (nowMs - last); rem > 0 {
		return int((rem + 999) / 1000), 0, i18n.T("ai.automation.stormProtectionActive"), false, true
	}
	if len(kept) >= AutoRestartStormMaxCount {
		stormReason := i18n.T("ai.automation.stormTrippedReason", i18n.Vars{"count": len(kept)})
		sec, lvl := g.tripStormLocked(plat, stormReason, nowMs)
		return sec, lvl, g.stormReason[plat], true, true
	}
	return 0, 0, "", false, false
}

// RestartGuardStatus 返回只读的熔断/重启保护倒计时与原因，用于前端运行态展示与演练。
func (g *GuardTracker) RestartGuardStatus(platformID string, nowMs int64) (remSec int, stormActive bool, level int, reason string) {
	plat := normPlat(platformID)
	g.mu.Lock()
	defer g.mu.Unlock()

	if until := g.stormUntil[plat]; until > nowMs {
		return int((until - nowMs + 999) / 1000), true, g.stormLevel[plat], g.stormReason[plat]
	}
	kept := pruneTimestamps(g.restartTimes[plat], nowMs-AutoRestartStormWindowMs)
	if len(kept) == 0 {
		return 0, false, 0, ""
	}
	last := kept[len(kept)-1]
	if rem := AutoRestartUrgentFloorMs - (nowMs - last); rem > 0 {
		return int((rem + 999) / 1000), false, 0, i18n.T("ai.automation.stormProtectionActive")
	}
	if len(kept) >= AutoRestartStormMaxCount {
		nextTier := min(g.stormLevel[plat], len(stormBackoffTiersMs)-1)
		return int((stormBackoffTiersMs[nextTier] + 999) / 1000), true, g.stormLevel[plat] + 1,
			i18n.T("ai.automation.stormNextTripReason", i18n.Vars{"count": len(kept)})
	}
	return 0, false, 0, ""
}

// ResetPlatform is reserved for explicit user resets.
func (g *GuardTracker) ResetPlatform(platformID string) bool {
	plat := normPlat(platformID)
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.executions[plat].Pending {
		return false
	}
	g.epochs[plat]++
	delete(g.executions, plat)
	delete(g.unconfirmed, plat)
	delete(g.wakeAt, plat)
	delete(g.stormUntil, plat)
	delete(g.stormLevel, plat)
	delete(g.stormReason, plat)
	delete(g.lastStormAt, plat)
	delete(g.restartTimes, plat)
	delete(g.lastSwitch, plat)

	prefix := plat + ":"
	for k := range g.failUntil {
		if strings.HasPrefix(k, prefix) {
			delete(g.failUntil, k)
		}
	}
	for k := range g.departUntil {
		if strings.HasPrefix(k, prefix) {
			delete(g.departUntil, k)
		}
	}
	return g.saveLocked(plat)
}

func (g *GuardTracker) RecordEvent(platformID string, ev spi.AutoSwitchEventSummary) {
	plat := normPlat(platformID)
	g.mu.Lock()
	g.lastEvent[plat] = ev
	g.mu.Unlock()
}

func (g *GuardTracker) LastEvent(platformID string) *spi.AutoSwitchEventSummary {
	plat := normPlat(platformID)
	g.mu.Lock()
	ev, ok := g.lastEvent[plat]
	g.mu.Unlock()
	if !ok {
		return nil
	}
	cp := ev
	return &cp
}

func pruneTimestamps(raw []int64, cutoff int64) []int64 {
	if len(raw) == 0 {
		return nil
	}
	out := make([]int64, 0, len(raw))
	for _, ts := range raw {
		if ts > cutoff {
			out = append(out, ts)
		}
	}
	return out
}
