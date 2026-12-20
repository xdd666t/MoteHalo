import { formatShortDateTime, type PublicAccountEnvelope } from "@motehalo/ai-sdk";
import { t } from "@motehalo/core-i18n";

export interface RiskKindVisual {
  readonly label: string;
  readonly tone: "danger" | "warning" | "success" | "neutral";
  readonly dotColor: string;
}

export function getRiskKindVisual(kind: string): RiskKindVisual {
  switch (kind) {
    case "banned":
      return { label: t("aiWorkbench:risk.kindBanned"), tone: "danger", dotColor: "var(--motehalo-danger)" };
    case "risk_triggered":
      return { label: t("aiWorkbench:risk.kindRiskTriggered"), tone: "danger", dotColor: "var(--motehalo-danger)" };
    case "reauth_required":
      return { label: t("aiWorkbench:risk.kindReauth"), tone: "warning", dotColor: "var(--motehalo-warning)" };
    case "recovered":
      return { label: t("aiWorkbench:risk.kindRecovered"), tone: "success", dotColor: "var(--motehalo-success)" };
    default:
      return { label: t("aiWorkbench:risk.kindManualNote"), tone: "neutral", dotColor: "var(--motehalo-text-tertiary)" };
  }
}

export function getRiskSourceLabel(source: string): string {
  switch (source) {
    case "baseline":
      return t("aiWorkbench:risk.sourceBaseline");
    case "manual":
      return t("aiWorkbench:risk.sourceManual");
    default:
      return t("aiWorkbench:risk.sourceAuto");
  }
}

export function formatDurationZh(ms?: number): string {
  if (!ms || ms <= 0) return "";
  const totalSec = Math.floor(ms / 1000);
  if (totalSec < 60) return t("aiWorkbench:risk.durUnderMin");
  const totalMin = Math.floor(totalSec / 60);
  if (totalMin < 60) return t("aiWorkbench:risk.durMins", { m: totalMin });
  const totalHours = Math.floor(totalMin / 60);
  const remMin = totalMin % 60;
  if (totalHours < 24) {
    return remMin > 0
      ? t("aiWorkbench:risk.durHoursMins", { h: totalHours, m: remMin })
      : t("aiWorkbench:risk.durHours", { h: totalHours });
  }
  const days = Math.floor(totalHours / 24);
  const remHours = totalHours % 24;
  return remHours > 0
    ? t("aiWorkbench:risk.durDaysHours", { d: days, h: remHours })
    : t("aiWorkbench:risk.durDays", { d: days });
}

export function formatRelativeAgo(tsMs?: number, nowMs = Date.now()): string {
  if (!tsMs || tsMs <= 0) return "--";
  const diff = nowMs - tsMs;
  if (diff < 60_000) return t("aiWorkbench:risk.justNow");
  return t("aiWorkbench:risk.agoSuffix", { dur: formatDurationZh(diff) });
}

export function formatFullDateTime(tsMs?: number): string {
  if (!tsMs || tsMs <= 0) return "--";
  const d = new Date(tsMs);
  if (Number.isNaN(d.getTime())) return formatShortDateTime(tsMs);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

export function extractCurrentDiagnostic(account: PublicAccountEnvelope): string {
  const parts: string[] = [];
  const push = (val: unknown) => {
    if (typeof val !== "string") return;
    const clean = val.trim();
    if (clean && !parts.includes(clean)) {
      parts.push(clean);
    }
  };
  const payload = account.payload as Readonly<Record<string, unknown>> | undefined;
  if (payload && typeof payload === "object") {
    push(payload["agyError"]);
    push(payload["cliError"]);
    push(payload["diagnostic"]);
    push(payload["disabledReason"]);
    push(payload["statusReason"]);
  }
  push(account.quotaError);
  push(account.reauthReason);
  push(account.projection.statusWarning);
  return parts.join("\n");
}
