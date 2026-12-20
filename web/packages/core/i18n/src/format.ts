import { getAppLocale, registerI18nNamespace, t } from "./runtime";
import { commonZhCN } from "./locales/zh-CN";

registerI18nNamespace({
  ns: "common",
  zhCN: commonZhCN,
  loadEnUS: () => import("./locales/en-US"),
});

export function formatLocaleDate(
  tsMs: number | undefined | null,
  options?: Intl.DateTimeFormatOptions,
): string {
  if (!tsMs || !Number.isFinite(tsMs)) return "--";
  try {
    return new Date(tsMs).toLocaleDateString(getAppLocale(), options);
  } catch {
    return "--";
  }
}

export function formatLocaleDateTime(
  tsMs: number | undefined | null,
  options?: Intl.DateTimeFormatOptions,
): string {
  if (!tsMs || !Number.isFinite(tsMs)) return "--";
  try {
    return new Date(tsMs).toLocaleString(getAppLocale(), options);
  } catch {
    return "--";
  }
}

export function formatLocaleNumber(
  value: number | undefined | null,
  options?: Intl.NumberFormatOptions,
): string {
  if (value == null || !Number.isFinite(value)) return "--";
  try {
    return value.toLocaleString(getAppLocale(), options);
  } catch {
    return String(value);
  }
}

export function formatLocaleRelativeTime(
  tsMs: number | undefined | null,
  nowMs = Date.now(),
): string {
  if (!tsMs || !Number.isFinite(tsMs)) return t("common:time.never");
  const diffSec = Math.floor((nowMs - tsMs) / 1000);
  if (diffSec < 60) return t("common:time.justNow");
  const mins = Math.floor(diffSec / 60);
  if (mins < 60) return t("common:time.minutesAgo", { count: mins });
  const hrs = Math.floor(mins / 60);
  if (hrs < 24) return t("common:time.hoursAgo", { count: hrs });
  const days = Math.floor(hrs / 24);
  if (days < 30) return t("common:time.daysAgo", { count: days });
  return formatLocaleDate(tsMs);
}
