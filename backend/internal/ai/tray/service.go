package tray

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
)

const (
	trayMaxAccounts      = 8
	traySwitchTimeout    = 60 * time.Second
	trayRefreshTimeout   = 45 * time.Second
	ActionSwitchPrefix   = "ai:switch:"
	ActionRefreshPrefix  = "ai:refresh:"
	TabFilterTracePfx    = "ai.tab_filter_"
	CurrentFirstTracePfx = "ai.current_first_"
)

// ActionHandler 抽象系统托盘对微内核运行时快照、切号与刷新的回调端口（完全零平台硬编码）。
type ActionHandler interface {
	BuildOverview(ctx context.Context) spi.OverviewSnapshot
	SwitchAccountFromTray(ctx context.Context, platformID, accountID string) error
	RefreshFromTray(ctx context.Context, scope string) error
}

// Service 实现 contract.TrayContributor、contract.TraceAwareTrayContributor 与任务栏额度快照构建。
type Service struct {
	repo        *store.Repository
	handler     ActionHandler
	switchMuMap sync.Mutex
	switchSems  map[string]chan struct{}
}

var (
	_ contract.TrayContributor           = (*Service)(nil)
	_ contract.TraceAwareTrayContributor = (*Service)(nil)
)

func NewService(repo *store.Repository, handler ActionHandler) *Service {
	return &Service{repo: repo, handler: handler}
}

func (s *Service) TrayRefreshTracePrefixes() []string {
	return []string{TabFilterTracePfx, CurrentFirstTracePfx}
}

func (s *Service) TrayContribution() contract.TrayContribution {
	if s == nil || s.handler == nil {
		return contract.TrayContribution{}
	}
	var ov spi.OverviewSnapshot
	if fast, ok := s.handler.(interface {
		BuildOverviewFast(ctx context.Context) spi.OverviewSnapshot
	}); ok {
		ov = fast.BuildOverviewFast(context.Background())
	} else {
		ov = s.handler.BuildOverview(context.Background())
	}
	filters := make(map[string]string, len(ov.Platforms))
	currentFirstByPlatform := make(map[string]bool, len(ov.Platforms))
	if s.repo != nil {
		for _, card := range ov.Platforms {
			pid := card.Descriptor.ID
			if raw := s.repo.ReadTrace(TabFilterTracePfx + pid); raw != "" {
				filters[pid] = raw
			}
			if rawCF := strings.ToLower(strings.TrimSpace(s.repo.ReadTrace(CurrentFirstTracePfx + pid))); rawCF == "false" || rawCF == "0" {
				currentFirstByPlatform[pid] = false
			}
		}
	}
	return BuildTrayContributionWithPlatformOptions(ov, filters, currentFirstByPlatform)
}

func (s *Service) acquirePlatformSwitch(ctx context.Context, platformID string) (func(), error) {
	key := strings.ToLower(strings.TrimSpace(platformID))
	s.switchMuMap.Lock()
	if s.switchSems == nil {
		s.switchSems = make(map[string]chan struct{})
	}
	sem := s.switchSems[key]
	if sem == nil {
		sem = make(chan struct{}, 1)
		s.switchSems[key] = sem
	}
	s.switchMuMap.Unlock()
	select {
	case sem <- struct{}{}:
		return func() { <-sem }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Service) HandleTrayAction(ctx context.Context, actionID string) (bool, error) {
	if s == nil || s.handler == nil {
		return false, nil
	}
	if strings.HasPrefix(actionID, ActionSwitchPrefix) {
		rest := strings.TrimPrefix(actionID, ActionSwitchPrefix)
		parts := strings.SplitN(rest, ":", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			return true, fmt.Errorf("%s", i18n.T("ai.tray.invalidSwitchAction", i18n.Vars{"action": actionID}))
		}
		platID, accID := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		release, err := s.acquirePlatformSwitch(ctx, platID)
		if err != nil {
			return true, err
		}
		defer release()
		switchCtx, cancel := context.WithTimeout(ctx, traySwitchTimeout)
		defer cancel()
		return true, s.handler.SwitchAccountFromTray(switchCtx, platID, accID)
	}
	if strings.HasPrefix(actionID, ActionRefreshPrefix) {
		scope := strings.TrimSpace(strings.TrimPrefix(actionID, ActionRefreshPrefix))
		if scope == "" {
			scope = "all"
		}
		refCtx, cancel := context.WithTimeout(ctx, trayRefreshTimeout)
		defer cancel()
		return true, s.handler.RefreshFromTray(refCtx, scope)
	}
	return false, nil
}

// BuildTaskbarQuotaSnapshot 纯函数式消费 OverviewSnapshot + AccountProjection 构建任务栏微仪表数据，零平台分支。
func BuildTaskbarQuotaSnapshot(ov spi.OverviewSnapshot) contract.TaskbarAIQuotaSnapshot {
	return BuildTaskbarQuotaSnapshotWith(ov, nil)
}

// BuildTaskbarQuotaSnapshotWith 支持通过可选解析器向实现 spi.TaskbarQuotaCapable 的平台插件委派定制胶囊排版。
func BuildTaskbarQuotaSnapshotWith(
	ov spi.OverviewSnapshot,
	resolveActive func(platformID, accountID string) (spi.PlatformPlugin, spi.StoredAccount, bool),
) contract.TaskbarAIQuotaSnapshot {
	nowMs := ov.UpdatedAtMs
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	privacy := ov.GlobalSettings.PrivacyMode
	out := make([]contract.TaskbarAIPlatformQuota, 0, len(ov.Platforms))

	for _, card := range ov.Platforms {
		if len(card.Accounts) == 0 {
			continue
		}
		out = append(out, buildTaskbarPlatformQuotaItem(card, privacy, nowMs, resolveActive))
	}
	catalog := make([]contract.TaskbarAIPlatformCatalogEntry, 0, len(ov.Catalog))
	for _, d := range ov.Catalog {
		catalog = append(catalog, contract.TaskbarAIPlatformCatalogEntry{
			Platform:        d.ID,
			DisplayName:     d.DisplayName,
			ShortName:       spi.NonEmptyOr(d.ShortName, d.DisplayName),
			MicroCode:       d.MicroCode,
			BrandColorLight: d.BrandColorLight,
			BrandColorDark:  d.BrandColorDark,
			GlyphKind:       d.GlyphKind,
			GlyphLayers:     d.GlyphLayers,
			GlyphScale:      d.GlyphScale,
		})
	}
	return contract.TaskbarAIQuotaSnapshot{
		Catalog:   catalog,
		Platforms: out,
		UpdatedAt: nowMs,
	}
}

func buildTaskbarPlatformQuotaItem(
	card spi.OverviewPlatformCard,
	privacy bool,
	nowMs int64,
	resolveActive func(platformID, accountID string) (spi.PlatformPlugin, spi.StoredAccount, bool),
) contract.TaskbarAIPlatformQuota {
	active := card.Summary.ActiveAccount
	if active == nil {
		for i := range card.Accounts {
			if card.Accounts[i].ID == card.ActiveAccountID {
				active = &card.Accounts[i]
				break
			}
		}
	}
	if active == nil {
		active = &card.Accounts[0]
	}
	d := card.Descriptor
	lbl := compactTaskbarShortName(spi.NonEmptyOr(active.Title, active.Subtitle), privacy)
	plan := strings.ToUpper(strings.TrimSpace(active.PlanLabel))
	item := contract.TaskbarAIPlatformQuota{
		Platform:        d.ID,
		ShortName:       spi.NonEmptyOr(d.ShortName, d.DisplayName),
		MicroCode:       d.MicroCode,
		BrandColorLight: d.BrandColorLight,
		BrandColorDark:  d.BrandColorDark,
		GlyphKind:       d.GlyphKind,
		GlyphLayers:     d.GlyphLayers,
		GlyphScale:      d.GlyphScale,
		AccountID:       active.ID,
		AccountLabel:    lbl,
		PlanBadge:       plan,
		PrimaryLabel:    spi.NonEmptyOr(d.MicroCode, "AI"),
		PrimaryPct:      -1,
		PrimaryText:     spi.NonEmptyOr(active.PrimaryMetric, "--"),
		SecondaryPct:    -1,
		SecondaryText:   spi.NonEmptyOr(active.SecondaryMetric, spi.NonEmptyOr(plan, lbl)),
		Unlimited:       active.Unlimited,
		AccountCount:    len(card.Accounts),
		HasAlert:        active.Health == "abnormal" || active.ExpiringSoon,
	}
	if active.RemainingPct != nil {
		item.PrimaryPct = *active.RemainingPct
		if *active.RemainingPct < 20 {
			item.HasAlert = true
		}
	}
	applyQuotaChipsToTaskbarItem(&item, active.QuotaChips)
	if resolveActive != nil {
		if plug, storedAcc, ok := resolveActive(d.ID, active.ID); ok {
			if customizer := spi.ResolveCapabilities(plug).Meta.TaskbarQuota; customizer != nil {
				item = customizer.FormatTaskbarQuota(item, storedAcc, *active, nowMs)
			}
		}
	}
	return item
}

func applyQuotaChipsToTaskbarItem(item *contract.TaskbarAIPlatformQuota, chips []spi.QuotaChip) {
	if len(chips) == 0 {
		return
	}
	c0 := chips[0]
	item.PrimaryLabel = compactChipLabel(c0.Label, item.PrimaryLabel)
	item.PrimaryPct = c0.Percentage
	item.PrimaryText = chipDisplayValue(c0)
	if c0.Percentage >= 0 && c0.Percentage < 20 {
		item.HasAlert = true
	}
	if len(chips) > 1 {
		c1 := chips[1]
		item.SecondaryLabel = compactChipLabel(c1.Label, "")
		item.SecondaryPct = c1.Percentage
		item.SecondaryText = chipDisplayValue(c1)
		if c1.Percentage >= 0 && c1.Percentage < 20 {
			item.HasAlert = true
		}
	} else if c0.ResetHint != "" {
		item.SecondaryLabel = "RST"
		item.SecondaryText = c0.ResetHint
	}
}

// BuildTrayContribution 基于 OverviewSnapshot + AccountProjection 纯函数生成托盘悬停摘要与各平台子菜单（零平台硬编码）。
func BuildTrayContribution(ov spi.OverviewSnapshot, tabFilters map[string]string) contract.TrayContribution {
	return BuildTrayContributionWithOptions(ov, tabFilters, true)
}

// BuildTrayContributionWithOptions 生成托盘菜单（为所有平台统一指定置顶偏好）。
func BuildTrayContributionWithOptions(ov spi.OverviewSnapshot, tabFilters map[string]string, currentFirst bool) contract.TrayContribution {
	byPlat := make(map[string]bool, len(ov.Platforms))
	for _, card := range ov.Platforms {
		byPlat[card.Descriptor.ID] = currentFirst
	}
	return BuildTrayContributionWithPlatformOptions(ov, tabFilters, byPlat)
}

// BuildTrayContributionWithPlatformOptions 生成托盘菜单，按平台独立应用 ai.current_first_<platform> 置顶偏好（缺省 true）。
func BuildTrayContributionWithPlatformOptions(
	ov spi.OverviewSnapshot,
	tabFilters map[string]string,
	currentFirstByPlatform map[string]bool,
) contract.TrayContribution {
	privacy := ov.GlobalSettings.PrivacyMode
	nowMs := ov.UpdatedAtMs
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	var fragments []string
	var items []contract.TrayMenuItemSpec

	for _, card := range ov.Platforms {
		if len(card.Accounts) == 0 {
			continue
		}
		short := spi.NonEmptyOr(card.Descriptor.ShortName, card.Descriptor.DisplayName)
		if act := card.Summary.ActiveAccount; act != nil && act.PrimaryMetric != "" {
			fragments = append(fragments, fmt.Sprintf("%s %s", short, act.PrimaryMetric))
		}
		currentFirst := true
		if v, exists := currentFirstByPlatform[card.Descriptor.ID]; exists {
			currentFirst = v
		}
		items = append(items, buildPlatformTrayMenuItem(card, parseTabFilter(tabFilters[card.Descriptor.ID]), privacy, currentFirst, nowMs))
	}
	return contract.TrayContribution{
		TooltipFragments: fragments,
		Items:            items,
	}
}

func buildPlatformTrayMenuItem(
	card spi.OverviewPlatformCard,
	flt tabFilterState,
	privacy, currentFirst bool,
	nowMs int64,
) contract.TrayMenuItemSpec {
	d := card.Descriptor
	visible := filterAndSortProjections(card.Accounts, flt, card.ActiveAccountID, currentFirst, nowMs)
	scoped := flt.active()
	activeProj := findEffectiveActiveProjection(card, nowMs)

	header := formatHeaderCount(d.DisplayName, len(visible), len(card.Accounts), scoped)
	if act := card.Summary.ActiveAccount; act != nil {
		lbl := compactShortName(spi.NonEmptyOr(act.Title, act.Subtitle), privacy)
		countSuffix := ""
		if scoped {
			countSuffix = fmt.Sprintf(" (%d/%d)", len(visible), len(card.Accounts))
		}
		if act.PrimaryMetric != "" {
			header = fmt.Sprintf("%s%s · %s (%s)", d.DisplayName, countSuffix, lbl, act.PrimaryMetric)
		} else {
			header = fmt.Sprintf("%s%s · %s", d.DisplayName, countSuffix, lbl)
		}
	}

	var sub []contract.TrayMenuItemSpec
	if rec := pickRecommendedProjection(visible, card.ActiveAccountID, activeProj); rec != nil {
		recLbl := compactShortName(spi.NonEmptyOr(rec.Title, rec.Subtitle), privacy)
		prefix := i18n.T("ai.tray.switchRecommended")
		if scoped {
			prefix += i18n.T("ai.tray.scopedSuffix")
		}
		reason := spi.NonEmptyOr(strings.TrimSpace(rec.RecommendReason), strings.TrimSpace(rec.PrimaryMetric))
		label := fmt.Sprintf("★ %s: %s", prefix, recLbl)
		if reason != "" {
			label = fmt.Sprintf("★ %s: %s (%s)", prefix, recLbl, reason)
		}
		sub = append(sub, contract.TrayMenuItemSpec{
			ID:       "tray_rec_" + d.ID + "_" + rec.ID,
			Label:    label,
			ActionID: ActionSwitchPrefix + d.ID + ":" + rec.ID,
		})
	}
	sub = append(sub, contract.TrayMenuItemSpec{
		ID:       "tray_refresh_" + d.ID,
		Label:    i18n.T("ai.tray.refreshPlatformQuota", i18n.Vars{"name": d.DisplayName}),
		ActionID: ActionRefreshPrefix + d.ID,
	})
	if len(visible) > 0 {
		sub = append(sub, contract.TrayMenuItemSpec{Separator: true})
		limit := min(len(visible), trayMaxAccounts)
		for i := 0; i < limit; i++ {
			acc := visible[i]
			lbl := compactShortName(spi.NonEmptyOr(acc.Title, acc.Subtitle), privacy)
			if acc.PrimaryMetric != "" {
				lbl = fmt.Sprintf("%s  [%s]", lbl, acc.PrimaryMetric)
			}
			sub = append(sub, contract.TrayMenuItemSpec{
				ID:       "tray_" + d.ID + "_" + acc.ID,
				Label:    lbl,
				Checked:  acc.ID == card.ActiveAccountID,
				ActionID: ActionSwitchPrefix + d.ID + ":" + acc.ID,
			})
		}
	}
	return contract.TrayMenuItemSpec{ID: "tray_group_" + d.ID, Label: header, Submenu: sub}
}

func findEffectiveActiveProjection(card spi.OverviewPlatformCard, nowMs int64) *spi.AccountProjection {
	if card.ActiveAccountID != "" {
		for i := range card.Accounts {
			if card.Accounts[i].ID == card.ActiveAccountID {
				eff := resolveEffectiveProjection(card.Accounts[i], nowMs)
				return &eff
			}
		}
	}
	if card.Summary.ActiveAccount != nil {
		eff := resolveEffectiveProjection(*card.Summary.ActiveAccount, nowMs)
		return &eff
	}
	return nil
}

func pickRecommendedProjection(visible []spi.AccountProjection, activeID string, activeProj *spi.AccountProjection) *spi.AccountProjection {
	var best *spi.AccountProjection
	for i := range visible {
		a := &visible[i]
		if a.ID == activeID || !a.CanSwitch || !a.EligibleForAuto {
			continue
		}
		if a.Health == "abnormal" {
			continue
		}
		if best == nil || isBetterRecommendation(a, best) {
			best = a
		}
	}
	if best == nil {
		return nil
	}
	if activeProj != nil && activeProj.Health != "abnormal" && best.Score <= activeProj.Score {
		return nil
	}
	return best
}

func isBetterRecommendation(a, b *spi.AccountProjection) bool {
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	if a.SecondaryScore != b.SecondaryScore {
		return a.SecondaryScore > b.SecondaryScore
	}
	ta := genericTierRank(a.TierKey, a.PlanLabel)
	tb := genericTierRank(b.TierKey, b.PlanLabel)
	if ta != tb {
		return ta > tb
	}
	return a.Priority < b.Priority
}

func genericTierRank(tierKey, planLabel string) int {
	raw := strings.ToLower(strings.TrimSpace(tierKey + " " + planLabel))
	switch {
	case strings.Contains(raw, "ultra"), strings.Contains(raw, "max"), strings.Contains(raw, "enterprise"), strings.Contains(raw, "flagship"):
		return 5
	case strings.Contains(raw, "team"), strings.Contains(raw, "business"), strings.Contains(raw, "pro_plus"), strings.Contains(raw, "pro+"):
		return 4
	case strings.Contains(raw, "pro"), strings.Contains(raw, "plus"):
		return 3
	case strings.Contains(raw, "api"):
		return 2
	case strings.Contains(raw, "free"):
		return 1
	default:
		return 0
	}
}

func compactTaskbarShortName(raw string, privacy bool) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "--"
	}
	if idx := strings.IndexByte(s, '@'); idx > 0 {
		s = s[:idx]
	}
	r := []rune(s)
	if privacy {
		if len(r) <= 2 {
			return "***"
		}
		return string(r[:2]) + "***"
	}
	if len(r) > 7 {
		return string(r[:6]) + "…"
	}
	return s
}

func formatHeaderCount(name string, vis, total int, scoped bool) string {
	if scoped {
		return fmt.Sprintf("%s (%d/%d)", name, vis, total)
	}
	return fmt.Sprintf("%s (%d)", name, total)
}

func compactShortName(raw string, privacy bool) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return i18n.T("ai.tray.unnamed")
	}
	if privacy {
		return maskEmailOrName(s)
	}
	if idx := strings.IndexByte(s, '@'); idx > 0 {
		s = s[:idx]
	}
	r := []rune(s)
	if len(r) > 16 {
		return string(r[:15]) + "…"
	}
	return s
}

func maskEmailOrName(s string) string {
	if idx := strings.IndexByte(s, '@'); idx > 1 {
		r := []rune(s[:idx])
		if len(r) <= 2 {
			return string(r[:1]) + "***"
		}
		return string(r[:2]) + "***"
	}
	r := []rune(s)
	if len(r) <= 2 {
		return string(r[:1]) + "**"
	}
	return string(r[:2]) + "***"
}

func compactChipLabel(label, fallback string) string {
	s := strings.TrimSpace(label)
	if s == "" {
		return fallback
	}
	r := []rune(s)
	if len(r) > 4 {
		return string(r[:4])
	}
	return s
}

func chipDisplayValue(c spi.QuotaChip) string {
	if strings.TrimSpace(c.ValueText) != "" {
		return strings.TrimSpace(c.ValueText)
	}
	if c.Percentage >= 0 {
		return fmt.Sprintf("%d%%", c.Percentage)
	}
	return "--"
}
