package appserver

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/codex/proto"
)

const modelCatalogCacheTTL = 30 * time.Minute

type wireRateLimitWindow struct {
	UsedPercent        *float64 `json:"usedPercent"`
	WindowDurationMins *int64   `json:"windowDurationMins"`
	ResetsAt           *int64   `json:"resetsAt"`
}

type wireRateLimitSnapshot struct {
	LimitID              string               `json:"limitId"`
	PlanType             string               `json:"planType"`
	Primary              *wireRateLimitWindow `json:"primary"`
	Secondary            *wireRateLimitWindow `json:"secondary"`
	RateLimitReachedType string               `json:"rateLimitReachedType"`
}

type wireResetCredit struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	ResetType string `json:"resetType"`
	GrantedAt int64  `json:"grantedAt"`
	ExpiresAt *int64 `json:"expiresAt"`
}

func parseRateLimitsResponse(raw json.RawMessage) (RateLimitsResult, error) {
	var resp struct {
		AccountID             string                           `json:"accountId"`
		OrdinaryUsageAllowed  *bool                            `json:"ordinaryUsageAllowed"`
		RateLimits            *wireRateLimitSnapshot           `json:"rateLimits"`
		RateLimitsByLimitID   map[string]wireRateLimitSnapshot `json:"rateLimitsByLimitId"`
		RateLimitResetCredits *struct {
			AvailableCount *int              `json:"availableCount"`
			Credits        []wireResetCredit `json:"credits"`
		} `json:"rateLimitResetCredits"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return RateLimitsResult{}, fmt.Errorf("%s: %w", i18n.T("codex.parseRateLimitsFailed"), err)
	}
	out := RateLimitsResult{
		AccountID:            strings.TrimSpace(resp.AccountID),
		OrdinaryUsageAllowed: resp.OrdinaryUsageAllowed,
	}
	if resp.RateLimits != nil {
		applySnapshotToResult(&out, *resp.RateLimits)
	}
	if len(resp.RateLimitsByLimitID) > 0 {
		for k, snap := range resp.RateLimitsByLimitID {
			lk := strings.ToLower(strings.TrimSpace(k))
			if lk == "codex" && out.Primary == nil && out.Secondary == nil {
				applySnapshotToResult(&out, snap)
			}
			if (strings.Contains(lk, "review") || strings.Contains(strings.ToLower(snap.LimitID), "review")) && snap.Primary != nil {
				out.CodeReview = convertWireWindow(snap.Primary)
			}
		}
	}
	if resp.RateLimitResetCredits != nil {
		out.ResetCredits = parseWireResetCredits(resp.RateLimitResetCredits.Credits)
		out.ResetCreditsAvailable = len(out.ResetCredits)
		if resp.RateLimitResetCredits.AvailableCount != nil {
			out.ResetCreditsAvailable = max(0, *resp.RateLimitResetCredits.AvailableCount)
		}
	}
	return out, nil
}

func parseRateLimitSnapshot(raw json.RawMessage) (RateLimitsResult, error) {
	var snap wireRateLimitSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return RateLimitsResult{}, err
	}
	var out RateLimitsResult
	applySnapshotToResult(&out, snap)
	return out, nil
}

func applySnapshotToResult(dst *RateLimitsResult, snap wireRateLimitSnapshot) {
	if dst.PlanType == "" {
		dst.PlanType = strings.TrimSpace(snap.PlanType)
	}
	if dst.RateLimitReachedType == "" {
		dst.RateLimitReachedType = strings.TrimSpace(snap.RateLimitReachedType)
	}
	if snap.Primary != nil {
		dst.Primary = convertWireWindow(snap.Primary)
	}
	if snap.Secondary != nil {
		dst.Secondary = convertWireWindow(snap.Secondary)
	}
}

func convertWireWindow(w *wireRateLimitWindow) *RateLimitWindow {
	if w == nil || w.UsedPercent == nil || math.IsNaN(*w.UsedPercent) || math.IsInf(*w.UsedPercent, 0) || *w.UsedPercent < 0 {
		return nil
	}
	out := &RateLimitWindow{UsedPercent: *w.UsedPercent}
	if w.WindowDurationMins != nil && *w.WindowDurationMins > 0 {
		out.WindowDurationMins = *w.WindowDurationMins
	}
	if w.ResetsAt != nil && *w.ResetsAt > 0 {
		out.ResetsAtSec = *w.ResetsAt
	}
	return out
}

func parseWireResetCredits(list []wireResetCredit) []ResetCreditRecord {
	var out []ResetCreditRecord
	for _, c := range list {
		if !strings.EqualFold(strings.TrimSpace(c.Status), "available") {
			continue
		}
		var expMs int64
		if c.ExpiresAt != nil && *c.ExpiresAt > 0 {
			expMs = normalizeEpochMs(*c.ExpiresAt)
		}
		out = append(out, ResetCreditRecord{
			ID:          strings.TrimSpace(c.ID),
			Status:      strings.TrimSpace(c.Status),
			ResetType:   strings.TrimSpace(c.ResetType),
			GrantedAtMs: normalizeEpochMs(c.GrantedAt),
			ExpiresAtMs: expMs,
		})
	}
	slices.SortStableFunc(out, func(a, b ResetCreditRecord) int {
		if a.ExpiresAtMs == b.ExpiresAtMs {
			return 0
		}
		if b.ExpiresAtMs == 0 || (a.ExpiresAtMs > 0 && a.ExpiresAtMs < b.ExpiresAtMs) {
			return -1
		}
		return 1
	})
	return out
}

func normalizeEpochMs(v int64) int64 {
	if v <= 0 {
		return 0
	}
	if v < 100_000_000_000 {
		return v * 1000
	}
	return v
}

// ToQuota 将 app-server 的 RateLimitsResult 转换为 MoteHalo 标准 proto.Quota 快照。
func (r RateLimitsResult) ToQuota() *proto.Quota {
	q := &proto.Quota{HourlyPercentage: 100, WeeklyPercentage: 100, UpdatedAt: time.Now().UnixMilli()}
	q.ResetCreditsAvailable = r.ResetCreditsAvailable
	if len(r.ResetCredits) > 0 && len(r.ResetCredits) <= r.ResetCreditsAvailable {
		q.ResetCredits = make([]proto.ResetCreditTime, 0, len(r.ResetCredits))
		for _, c := range r.ResetCredits {
			q.ResetCredits = append(q.ResetCredits, proto.ResetCreditTime{GrantedAt: c.GrantedAtMs, ExpiresAt: c.ExpiresAtMs})
		}
		slices.SortStableFunc(q.ResetCredits, func(a, b proto.ResetCreditTime) int {
			if a.ExpiresAt == b.ExpiresAt {
				return 0
			}
			if b.ExpiresAt == 0 || (a.ExpiresAt > 0 && a.ExpiresAt < b.ExpiresAt) {
				return -1
			}
			return 1
		})
	}
	if r.CodeReview != nil && isValidUsedPercent(r.CodeReview.UsedPercent) {
		q.CodeReviewPresent = true
		q.CodeReviewPercentage = remainingFromUsed(r.CodeReview.UsedPercent)
	}
	if r.Primary != nil && isValidUsedPercent(r.Primary.UsedPercent) {
		q.HourlyPresent = true
		q.HourlyPercentage = remainingFromUsed(r.Primary.UsedPercent)
		q.HourlyWindowMinutes = r.Primary.WindowDurationMins
		q.HourlyResetAt = normalizeEpochMs(r.Primary.ResetsAtSec)
	}
	if r.Secondary != nil && isValidUsedPercent(r.Secondary.UsedPercent) {
		q.WeeklyPresent = true
		q.WeeklyPercentage = remainingFromUsed(r.Secondary.UsedPercent)
		q.WeeklyUsedPercent = math.Min(100, r.Secondary.UsedPercent)
		q.WeeklyWindowMinutes = r.Secondary.WindowDurationMins
		q.WeeklyResetAt = normalizeEpochMs(r.Secondary.ResetsAtSec)
	}
	return q
}

func isValidUsedPercent(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0
}

func remainingFromUsed(used float64) int {
	if used <= 0 {
		return 100
	}
	if used >= 100 {
		return 0
	}
	return hostenv.ClampQuotaInt(int(math.Ceil(100.0 - used)))
}

// FallbackModelCatalog 提供未联机拉取 model/list 前的新一代默认模型预设。
func FallbackModelCatalog() proto.CodexModelCatalog {
	models := []proto.CodexModelOption{
		{ID: "gpt-6.3-astra", DisplayName: i18n.T("codex.modelGpt63AstraRec"), DefaultEffort: "medium", SupportedEfforts: []string{"low", "medium", "high", "xhigh", "max", "ultra"}, IsDefault: true},
		{ID: "gpt-6.2-astra", DisplayName: "GPT-6.2 Astra", DefaultEffort: "medium", SupportedEfforts: []string{"low", "medium", "high", "xhigh", "max", "ultra"}},
		{ID: "gpt-6.2-sol", DisplayName: "GPT-6.2 Sol", DefaultEffort: "low", SupportedEfforts: []string{"low", "medium", "high", "xhigh", "max", "ultra"}},
		{ID: "gpt-6.1-terra", DisplayName: "GPT-6.1 Terra", DefaultEffort: "medium", SupportedEfforts: []string{"low", "medium", "high", "xhigh", "max", "ultra"}},
		{ID: "gpt-6.1-sol", DisplayName: "GPT-6.1 Sol", DefaultEffort: "low", SupportedEfforts: []string{"low", "medium", "high", "xhigh", "max", "ultra"}},
		{ID: "gpt-6-astra", DisplayName: "GPT-6 Astra", DefaultEffort: "medium", SupportedEfforts: []string{"low", "medium", "high", "xhigh"}},
		{ID: "gpt-6-sol", DisplayName: "GPT-6 Sol", DefaultEffort: "medium", SupportedEfforts: []string{"low", "medium", "high", "xhigh"}},
		{ID: "gpt-6-luna", DisplayName: "GPT-6 Luna", DefaultEffort: "medium", SupportedEfforts: []string{"low", "medium", "high", "xhigh"}},
	}
	return proto.CodexModelCatalog{Models: models, DefaultModel: models[0].ID, Source: "fallback"}
}

func (m *Manager) modelCatalogCachePath() string {
	if m.deps.Svc.Host == nil || strings.TrimSpace(m.deps.Svc.Host.Paths().DataDir) == "" {
		return ""
	}
	return filepath.Join(m.deps.Svc.Host.Paths().DataDir, "codex_cli_homes", "models_catalog_cache.json")
}

// GetModelCatalog 优先返回有效缓存或通过官方 app-server `model/list` 实时拉取账号可用模型与思考强度。
func (m *Manager) GetModelCatalog(ctx context.Context, accountID string, forceRefresh bool) proto.CodexModelCatalog {
	if !forceRefresh {
		if cached, ok := m.loadCachedCatalog(); ok {
			return cached
		}
	}
	target, ok := m.pickModelListAccount(ctx, accountID)
	if !ok {
		if cached, ok2 := m.loadAnyCachedCatalog(); ok2 {
			return cached
		}
		return FallbackModelCatalog()
	}
	opened, err := m.OpenAccountSession(ctx, target, AccountSessionOptions{})
	if err != nil {
		if cached, ok2 := m.loadAnyCachedCatalog(); ok2 {
			return cached
		}
		return FallbackModelCatalog()
	}
	defer opened.Close(ctx)
	listCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	models, err := opened.Session.ListModels(listCtx)
	if err != nil {
		m.MarkIncompatibleIfMethodNotFound(opened.CLI.BinaryPath, err)
		if cached, ok2 := m.loadAnyCachedCatalog(); ok2 {
			return cached
		}
		return FallbackModelCatalog()
	}
	if len(models) == 0 {
		return FallbackModelCatalog()
	}
	defModel := models[0].ID
	for _, it := range models {
		if it.IsDefault {
			defModel = it.ID
			break
		}
	}
	cat := proto.CodexModelCatalog{Models: models, DefaultModel: defModel, Source: "live", UpdatedAt: time.Now().UnixMilli()}
	m.saveCachedCatalog(cat)
	return cat
}

func (m *Manager) pickModelListAccount(ctx context.Context, accountID string) (spi.StoredAccount, bool) {
	if m.deps.Svc.Store == nil {
		return spi.StoredAccount{}, false
	}
	if id := strings.TrimSpace(accountID); id != "" {
		if acc, found, err := m.deps.Svc.Store.GetAccount(ctx, id); err == nil && found && isUsableOAuthAccount(acc) {
			return acc, true
		}
	}
	accs, err := m.deps.Svc.Store.ListAccounts(ctx)
	if err != nil {
		return spi.StoredAccount{}, false
	}
	for _, acc := range accs {
		if isUsableOAuthAccount(acc) {
			return acc, true
		}
	}
	return spi.StoredAccount{}, false
}

func isUsableOAuthAccount(acc spi.StoredAccount) bool {
	pl := proto.DecodePayload(acc)
	return pl.AuthMode != "apikey" && !acc.RequiresReauth && acc.Status != "disabled" && acc.Status != "banned" && !pl.DeviceRestricted && !pl.TokenRevoked
}

func localizeModelCatalog(cat proto.CodexModelCatalog) proto.CodexModelCatalog {
	if len(cat.Models) == 0 {
		return cat
	}
	models := make([]proto.CodexModelOption, len(cat.Models))
	copy(models, cat.Models)
	for i := range models {
		name := strings.TrimSpace(models[i].DisplayName)
		// @i18n-ignore: 匹配历史缓存中的双语默认推荐模型名以便按当前语种实时归一化
		if models[i].ID == "gpt-6.3-astra" && (name == "" || name == "GPT-6.3 Astra（推荐）" || name == "GPT-6.3 Astra (Recommended)") {
			models[i].DisplayName = i18n.T("codex.modelGpt63AstraRec")
		}
	}
	cat.Models = models
	return cat
}

func (m *Manager) loadCachedCatalog() (proto.CodexModelCatalog, bool) {
	cat, ok := m.loadAnyCachedCatalog()
	if !ok {
		return proto.CodexModelCatalog{}, false
	}
	if time.Since(time.UnixMilli(cat.UpdatedAt)) > modelCatalogCacheTTL {
		return proto.CodexModelCatalog{}, false
	}
	cat.Source = "cache"
	return localizeModelCatalog(cat), true
}

func (m *Manager) loadAnyCachedCatalog() (proto.CodexModelCatalog, bool) {
	m.modelsMu.Lock()
	if m.cachedCatalog != nil && len(m.cachedCatalog.Models) > 0 {
		cp := *m.cachedCatalog
		m.modelsMu.Unlock()
		return localizeModelCatalog(cp), true
	}
	m.modelsMu.Unlock()

	p := m.modelCatalogCachePath()
	if p == "" {
		return proto.CodexModelCatalog{}, false
	}
	raw, err := os.ReadFile(p)
	if err != nil || len(raw) == 0 {
		return proto.CodexModelCatalog{}, false
	}
	var cat proto.CodexModelCatalog
	if json.Unmarshal(raw, &cat) != nil || len(cat.Models) == 0 {
		return proto.CodexModelCatalog{}, false
	}
	cat.Source = "cache"
	m.modelsMu.Lock()
	m.cachedCatalog = &cat
	m.modelsMu.Unlock()
	return localizeModelCatalog(cat), true
}

func (m *Manager) saveCachedCatalog(cat proto.CodexModelCatalog) {
	cp := cat
	m.modelsMu.Lock()
	m.cachedCatalog = &cp
	m.modelsMu.Unlock()
	p := m.modelCatalogCachePath()
	if p == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return
	}
	if raw, err := json.MarshalIndent(cat, "", "  "); err == nil {
		_ = persistence.AtomicWriteFile(p, raw, 0o600)
	}
}
