package telemetry

import (
	"context"
	"maps"
	"strings"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/feature/codex/proto"
)

func baseCodexAccountKey(acc spi.StoredAccount) string {
	pl := proto.DecodePayload(acc)
	return strings.ToLower(strings.TrimSpace(spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(pl.AccountID, acc.ID))))
}

func shortCodexScope(plAccountID, accID string) string {
	if id := strings.ToLower(strings.TrimSpace(plAccountID)); id != "" {
		if len(id) > 8 {
			return id[:8]
		}
		return id
	}
	return strings.ToLower(strings.TrimSpace(accID))
}

func buildCodexAccountKeys(accs []spi.StoredAccount) (map[string]string, map[string]bool) {
	counts := make(map[string]int, len(accs))
	bases := make(map[string]string, len(accs))
	for _, acc := range accs {
		base := baseCodexAccountKey(acc)
		bases[acc.ID] = base
		if base != "" {
			counts[base]++
		}
	}
	byID := make(map[string]string, len(accs))
	dupEmails := make(map[string]bool)
	usedKeys := make(map[string]int, len(accs))
	candidates := make(map[string]string, len(accs))
	for _, acc := range accs {
		base := bases[acc.ID]
		if counts[base] <= 1 {
			candidates[acc.ID] = base
			usedKeys[base]++
			continue
		}
		dupEmails[base] = true
		pl := proto.DecodePayload(acc)
		cand := base + "#" + shortCodexScope(pl.AccountID, acc.ID)
		candidates[acc.ID] = cand
		usedKeys[cand]++
	}
	for _, acc := range accs {
		cand := candidates[acc.ID]
		if usedKeys[cand] <= 1 {
			byID[acc.ID] = cand
			continue
		}
		pl := proto.DecodePayload(acc)
		full := bases[acc.ID] + "#" + strings.ToLower(strings.TrimSpace(spi.NonEmptyOr(pl.AccountID, acc.ID)))
		if usedKeys[full] > 0 && full != cand {
			byID[acc.ID] = bases[acc.ID] + "#" + strings.ToLower(strings.TrimSpace(acc.ID))
			continue
		}
		byID[acc.ID] = full
		usedKeys[full]++
	}
	resolveRemainingCollisions(accs, bases, byID)
	return byID, dupEmails
}

func resolveRemainingCollisions(accs []spi.StoredAccount, bases, byID map[string]string) {
	seen := make(map[string]int, len(byID))
	for _, k := range byID {
		seen[k]++
	}
	for _, acc := range accs {
		if seen[byID[acc.ID]] > 1 && strings.TrimSpace(acc.ID) != "" {
			byID[acc.ID] = bases[acc.ID] + "#" + strings.ToLower(strings.TrimSpace(acc.ID))
		}
	}
}

func (e *Engine) refreshAccountKeyCache(ctx context.Context) {
	if e.deps.Svc.Store == nil {
		return
	}
	accs, err := e.deps.Svc.Store.ListAccounts(ctx)
	if err != nil {
		return
	}
	byID, dupEmails := buildCodexAccountKeys(accs)
	legacyByScoped := buildCodexLegacyCalibrationKeys(accs, byID)
	e.keyMu.Lock()
	changed := !e.keyLoaded || !maps.Equal(e.keyByID, byID) || !maps.Equal(e.dupEmails, dupEmails) || !maps.Equal(e.legacyByScoped, legacyByScoped)
	e.keyByID = byID
	e.dupEmails = dupEmails
	e.legacyByScoped = legacyByScoped
	e.keyLoaded = true
	e.keyMu.Unlock()
	if changed {
		e.liveCache.epoch.Add(1)
	}
}

func buildCodexLegacyCalibrationKeys(accs []spi.StoredAccount, byID map[string]string) map[string]string {
	tierCounts := make(map[string]int, len(accs))
	type accMeta struct {
		base   string
		scoped string
		tier   string
	}
	metas := make([]accMeta, 0, len(accs))
	for _, acc := range accs {
		base := baseCodexAccountKey(acc)
		scoped := byID[acc.ID]
		if base == "" || scoped == "" || scoped == base {
			continue
		}
		tier := CodexNormTier(proto.DecodePayload(acc).PlanType)
		tierCounts[base+"|"+tier]++
		metas = append(metas, accMeta{base: base, scoped: scoped, tier: tier})
	}
	out := make(map[string]string, len(metas))
	for _, m := range metas {
		if tierCounts[m.base+"|"+m.tier] == 1 {
			out[m.scoped+"|"+m.tier] = m.base
		}
	}
	return out
}

func (e *Engine) legacyCalibrationAccountKey(key, tier string) string {
	normKey := strings.ToLower(strings.TrimSpace(key))
	if !strings.Contains(normKey, "#") {
		return ""
	}
	e.ensureAccountKeyCacheLoaded()
	e.keyMu.RLock()
	legacy := e.legacyByScoped[normKey+"|"+CodexNormTier(tier)]
	e.keyMu.RUnlock()
	return legacy
}

func (e *Engine) invalidateAccountKeyCache() {
	e.keyMu.Lock()
	e.keyLoaded = false
	e.keyMu.Unlock()
}

func (e *Engine) ensureAccountKeyCacheLoaded() {
	e.keyMu.RLock()
	loaded := e.keyLoaded
	e.keyMu.RUnlock()
	if !loaded && e.deps.Svc.Store != nil {
		e.refreshAccountKeyCache(context.Background())
	}
}

func (e *Engine) UsageAccountKey(acc spi.StoredAccount) string {
	e.ensureAccountKeyCacheLoaded()
	e.keyMu.RLock()
	key, ok := e.keyByID[acc.ID]
	e.keyMu.RUnlock()
	if ok && key != "" {
		return key
	}
	return baseCodexAccountKey(acc)
}

func (e *Engine) ResolveRevProxyAccountKey(accountID, accountLabel string) string {
	e.ensureAccountKeyCacheLoaded()
	labelKey := strings.ToLower(strings.TrimSpace(accountLabel))
	e.keyMu.RLock()
	key, ok := e.keyByID[strings.TrimSpace(accountID)]
	ambiguous := e.dupEmails[labelKey]
	e.keyMu.RUnlock()
	if ok && key != "" {
		return key
	}
	if ambiguous {
		return ""
	}
	return labelKey
}
