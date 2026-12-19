import {
  maskIdentity,
  type CompactAccountItem,
  type PublicAccountEnvelope,
  type UnifiedTableRow,
} from "@motehalo/ai-sdk";

export function toggleStringItem(list: readonly string[], item: string): string[] {
  return list.includes(item) ? list.filter((x) => x !== item) : [...list, item];
}

/**
 * 判断账号是否处于失效/报错状态（跨平台零硬编码）：
 * 覆盖异常健康态、需重新授权、禁用/封禁、配额刷新报错以及平台投影告警。
 */
export function isInvalidAccount(acc: PublicAccountEnvelope): boolean {
  if (acc.projection.health === "abnormal") return true;
  if (acc.requiresReauth) return true;
  if (acc.status === "disabled" || acc.status === "banned") return true;
  if (typeof acc.quotaError === "string" && acc.quotaError.trim().length > 0) return true;
  if (
    typeof acc.projection.statusWarning === "string" &&
    acc.projection.statusWarning.trim().length > 0
  ) {
    return true;
  }
  return false;
}

export function mergeVisibleReorder(
  allSortedIds: readonly string[],
  visibleOrder: readonly string[],
): string[] {
  const visSet = new Set(visibleOrder);
  const next: string[] = [];
  let vi = 0;
  for (const id of allSortedIds) {
    if (visSet.has(id)) {
      if (vi < visibleOrder.length) {
        next.push(visibleOrder[vi]);
        vi += 1;
      }
    } else {
      next.push(id);
    }
  }
  while (vi < visibleOrder.length) {
    next.push(visibleOrder[vi]);
    vi += 1;
  }
  return next;
}

export function defaultToCompactItem(
  acc: PublicAccountEnvelope,
  opts: { isActive: boolean; privacyMode: boolean; groupName?: string; refreshing: boolean },
): CompactAccountItem {
  const p = acc.projection;
  const chips = (p.quotaChips ?? []).map((c) => ({
    label: c.label,
    pct: c.percentage,
    hint: c.resetHint ?? c.valueText,
    tooltip: c.tooltip,
  }));
  return {
    platform: acc.platform,
    id: acc.id,
    title: maskIdentity(p.title || acc.identity || acc.id, opts.privacyMode),
    rawIdentity: p.title || acc.identity || acc.id,
    planLabel: p.planLabel || "",
    isActive: opts.isActive,
    chips,
    creditsText: p.secondaryMetric || (chips.length === 0 ? p.primaryMetric : undefined),
    warning: p.statusWarning,
    canRefresh: p.canRefresh,
    canCheckin: p.canCheckin,
    checkedInToday: p.checkedInToday,
  };
}

export function defaultToTableRow(
  acc: PublicAccountEnvelope,
  opts: { isActive: boolean; privacyMode: boolean; groupName?: string; refreshing: boolean },
): UnifiedTableRow {
  const p = acc.projection;
  const chips = (p.quotaChips ?? []).map((c) => ({
    label: c.label,
    pct: c.percentage,
    hint: c.resetHint ?? c.valueText,
    tooltip: c.tooltip,
  }));
  const summaryParts = (p.quotaChips ?? []).map(
    (c) => `${c.label} ${c.valueText || `${Math.round(c.percentage)}%`}`,
  );
  const summaryText =
    summaryParts.length > 0
      ? summaryParts.join(" · ")
      : p.primaryMetric || (p.score >= 0 ? `${Math.round(p.score)}%` : "—");
  const primaryPct =
    typeof p.remainingPct === "number"
      ? p.remainingPct
      : chips[0]
        ? chips[0].pct
        : p.score >= 0
          ? p.score
          : undefined;
  return {
    platform: acc.platform,
    id: acc.id,
    title: maskIdentity(p.title || acc.identity || acc.id, opts.privacyMode),
    rawIdentity: p.title || acc.identity || acc.id,
    planLabel: p.planLabel || "",
    isActive: opts.isActive,
    groupName: opts.groupName,
    tags: acc.tags,
    notes: acc.notes,
    quotaSummary: summaryText,
    quotaPercent: primaryPct,
    primaryMetric: p.primaryMetric,
    secondaryMetric: p.secondaryMetric,
    resetHint: p.resetHint,
    statusWarn: p.statusWarning,
    statusWarning: p.statusWarning,
    chips,
    canRefresh: p.canRefresh,
    canSwitch: p.canSwitch,
    canCheckin: p.canCheckin,
    checkedInToday: p.checkedInToday,
  };
}
