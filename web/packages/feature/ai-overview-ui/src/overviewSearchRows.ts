import { t } from "@motehalo/core-i18n";
import {
  DefaultAccountTabFilterState,
  filterAccountProjections,
  maskIdentity,
  type OverviewSnapshot,
  type UnifiedTableRow,
} from "@motehalo/ai-sdk";

export function buildOverviewSearchRows(
  overview: OverviewSnapshot,
  keyword: string,
  groupNameById: ReadonlyMap<string, string>,
  privacyMode: boolean,
  currentFirstByPlatform: Readonly<Record<string, boolean>> | boolean,
): UnifiedTableRow[] {
  const trimmed = keyword.trim();
  if (!trimmed) return [];

  const rows: UnifiedTableRow[] = [];
  for (const card of overview.platforms) {
    const pid = card.descriptor.id;
    const currentFirst =
      typeof currentFirstByPlatform === "boolean"
        ? currentFirstByPlatform
        : (currentFirstByPlatform[pid] ?? true);
    const filtered = filterAccountProjections(
      card.accounts,
      { ...DefaultAccountTabFilterState, query: trimmed },
      { activeAccountId: card.activeAccountId, currentFirst },
    );
    for (const acc of filtered) {
      const chips = (acc.quotaChips ?? []).map((c) => ({
        label: c.label,
        pct: c.percentage,
        hint: c.resetHint ?? c.valueText,
        tooltip: c.tooltip,
      }));
      const summary =
        chips.length > 0
          ? chips
              .slice(0, 2)
              .map((c) => `${c.label} ${c.hint || `${Math.round(c.pct)}%`}`)
              .join(" · ")
          : acc.primaryMetric || (acc.score >= 0 ? `${Math.round(acc.score)}%` : t("aiOverview:dashboard.pendingRefresh"));
      const tooltips = (acc.quotaChips ?? [])
        .map((c) => (c.tooltip ? `${c.label}: ${c.tooltip}` : ""))
        .filter(Boolean)
        .join("\n");

      rows.push({
        platform: pid,
        id: acc.id,
        title: maskIdentity(acc.title || acc.id, privacyMode),
        rawIdentity: acc.title || acc.id,
        planLabel: (acc.planLabel || card.descriptor.shortName).toUpperCase(),
        isActive: card.activeAccountId === acc.id,
        groupName: acc.groupId ? groupNameById.get(acc.groupId) : undefined,
        tags: acc.tags,
        notes: acc.notes,
        quotaSummary: summary,
        quotaTooltip: tooltips || undefined,
        quotaPercent:
          typeof acc.remainingPct === "number"
            ? acc.remainingPct
            : chips[0]
              ? chips[0].pct
              : acc.score >= 0
                ? acc.score
                : undefined,
        primaryMetric: acc.primaryMetric,
        secondaryMetric: acc.secondaryMetric,
        resetHint: acc.resetHint,
        statusWarn: acc.statusWarning,
        statusWarning: acc.statusWarning,
        chips,
        canRefresh: acc.canRefresh,
        canSwitch: acc.canSwitch,
        canCheckin: acc.canCheckin,
        checkedInToday: acc.checkedInToday,
      });
    }
  }
  return rows;
}
