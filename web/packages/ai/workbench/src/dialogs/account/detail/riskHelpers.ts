import { formatShortDateTime, type PublicAccountEnvelope } from "@motehalo/ai-sdk";

export interface RiskKindVisual {
  readonly label: string;
  readonly tone: "danger" | "warning" | "success" | "neutral";
  readonly dotColor: string;
}

export function getRiskKindVisual(kind: string): RiskKindVisual {
  switch (kind) {
    case "banned":
      return { label: "封禁 / 停用", tone: "danger", dotColor: "var(--motehalo-danger)" };
    case "risk_triggered":
      return { label: "风控受限", tone: "danger", dotColor: "var(--motehalo-danger)" };
    case "reauth_required":
      return { label: "需重新授权", tone: "warning", dotColor: "var(--motehalo-warning)" };
    case "recovered":
      return { label: "解除风控 / 恢复", tone: "success", dotColor: "var(--motehalo-success)" };
    default:
      return { label: "手动备注", tone: "neutral", dotColor: "var(--motehalo-text-tertiary)" };
  }
}

export function getRiskSourceLabel(source: string): string {
  switch (source) {
    case "baseline":
      return "首次观测（基线）";
    case "manual":
      return "手动记录";
    default:
      return "自动捕获";
  }
}

export function formatDurationZh(ms?: number): string {
  if (!ms || ms <= 0) return "";
  const totalSec = Math.floor(ms / 1000);
  if (totalSec < 60) return "< 1分钟";
  const totalMin = Math.floor(totalSec / 60);
  if (totalMin < 60) return `${totalMin}分钟`;
  const totalHours = Math.floor(totalMin / 60);
  const remMin = totalMin % 60;
  if (totalHours < 24) {
    return remMin > 0 ? `${totalHours}小时 ${remMin}分` : `${totalHours}小时`;
  }
  const days = Math.floor(totalHours / 24);
  const remHours = totalHours % 24;
  return remHours > 0 ? `${days}天 ${remHours}小时` : `${days}天`;
}

export function formatRelativeAgo(tsMs?: number, nowMs = Date.now()): string {
  if (!tsMs || tsMs <= 0) return "--";
  const diff = nowMs - tsMs;
  if (diff < 60_000) return "刚刚";
  return `${formatDurationZh(diff)}前`;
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
