import { t } from "@motehalo/core-i18n";
import type { ProgressEvent, SwitchOptions, SwitchProgressStep, SwitchResult, SwitchSessionState } from "../types";
import type { AIStoreState } from "./aiStoreTypes";

export function isManualSwitchModalTrigger(trigger?: string): boolean {
  const norm = (trigger ?? "").trim().toLowerCase();
  return norm === "" || norm === "manual";
}

function buildInitialSwitchSteps(expectRestart: boolean): readonly SwitchProgressStep[] {
  const rest: SwitchProgressStep["status"] = expectRestart ? "pending" : "skipped";
  return [
    { key: "prepare", title: t("aiSdk:switchSession.stepPrepareTitle"), status: "running", detail: t("aiSdk:switchSession.stepPrepareDetail") },
    { key: "stop_client", title: t("aiSdk:switchSession.stepStopTitle"), status: rest },
    { key: "write_creds", title: t("aiSdk:switchSession.stepWriteTitle"), status: "pending" },
    { key: "cooldown", title: t("aiSdk:switchSession.stepCooldownTitle"), status: rest },
    { key: "launch_client", title: t("aiSdk:switchSession.stepLaunchTitle"), status: rest },
    { key: "verify", title: t("aiSdk:switchSession.stepVerifyTitle"), status: "pending" },
  ];
}

export function createInitialSwitchSession(state: AIStoreState, opts: SwitchOptions): SwitchSessionState {
  const plat = opts.platform.trim().toLowerCase();
  const snap = state.platforms[plat];
  const card = state.overview?.platforms.find((p) => p.descriptor.id.toLowerCase() === plat);
  const desc = snap?.descriptor ?? card?.descriptor;
  const platformLabel = desc?.displayName || opts.platform;
  const envAcc = snap?.accounts.find((a) => a.id === opts.id);
  const projAcc = card?.accounts.find((a) => a.id === opts.id);
  const accountLabel =
    envAcc?.projection.title || envAcc?.identity || projAcc?.title || opts.id;
  const target = (opts.target ?? "").trim().toLowerCase();
  const expectRestart = target !== "cli";
  const steps = buildInitialSwitchSteps(expectRestart);

  return {
    platform: plat,
    platformLabel,
    accountId: opts.id,
    accountLabel,
    trigger: (opts.trigger ?? "manual").trim() || "manual",
    minimized: false,
    status: "running",
    phase: "prepare",
    message: steps[0]?.detail,
    detail: steps[0]?.detail,
    startedAtMs: Date.now(),
    steps,
    retryOpts: opts,
  };
}

export function mergeSwitchProgressEvent(
  cur: SwitchSessionState | null,
  ev: ProgressEvent,
): SwitchSessionState | null {
  if (!cur) return null;
  if (ev.trigger === "auto") return null;
  const sameTask = Boolean(cur.taskId && ev.taskId && cur.taskId === ev.taskId);
  const sameTarget =
    (!ev.platform || ev.platform.toLowerCase() === cur.platform) &&
    (!ev.accountId || ev.accountId === cur.accountId);
  if (!sameTask && !(cur.status === "running" && sameTarget)) {
    return null;
  }
  const nextSteps = ev.steps && ev.steps.length > 0 ? ev.steps : cur.steps;
  const nextStatus: SwitchSessionState["status"] =
    ev.status === "completed" ? "completed" : ev.status === "failed" ? "failed" : cur.status;
  const warnStep = nextSteps.find((st) => st.status === "warning");
  const nextWarning = warnStep ? (warnStep.detail || ev.detail || ev.message || cur.warning) : cur.warning;
  return {
    ...cur,
    taskId: ev.taskId || cur.taskId,
    accountLabel: ev.label || cur.accountLabel,
    status: nextStatus,
    phase: ev.phase || cur.phase,
    detail: ev.detail || ev.message || cur.detail,
    message: ev.message || ev.currentLabel || cur.message,
    cooldownMs: ev.cooldownMs ?? cur.cooldownMs,
    steps: nextSteps,
    finishedAtMs: nextStatus !== "running" ? (cur.finishedAtMs ?? Date.now()) : cur.finishedAtMs,
    warning: nextWarning,
    error: nextStatus === "failed" ? (ev.message || cur.error) : cur.error,
  };
}

export function finalizeSwitchSessionSuccess(
  cur: SwitchSessionState | null,
  res: SwitchResult,
): SwitchSessionState | null {
  if (!cur) return null;
  const warning = res.restartWarn?.trim() || undefined;
  const message = res.message || t("aiSdk:switchSession.switchedTo", { label: res.accountLabel || cur.accountLabel });
  const steps = cur.steps.map((st, idx) => {
    const isLast = idx === cur.steps.length - 1;
    if (st.status === "skipped") return st;
    if (isLast && warning) {
      return { ...st, status: "warning" as const, detail: warning };
    }
    if (st.status === "running" || st.status === "pending") {
      return { ...st, status: "done" as const, detail: isLast ? message : st.detail };
    }
    return st;
  });
  return {
    ...cur,
    taskId: res.operationId || cur.taskId,
    accountLabel: res.accountLabel || cur.accountLabel,
    status: "completed",
    phase: "verify",
    message,
    detail: warning || message,
    warning,
    error: undefined,
    finishedAtMs: Date.now(),
    steps,
  };
}

export function finalizeSwitchSessionFailure(
  cur: SwitchSessionState | null,
  errMsg: string,
): SwitchSessionState | null {
  if (!cur) return null;
  const hasFailed = cur.steps.some((s) => s.status === "failed");
  let marked = hasFailed;
  const steps = cur.steps.map((st, idx) => {
    if (!marked && st.status === "running") {
      marked = true;
      return { ...st, status: "failed" as const, detail: errMsg };
    }
    if (!marked && idx === cur.steps.length - 1) {
      marked = true;
      return { ...st, status: "failed" as const, detail: errMsg };
    }
    return st;
  });
  return {
    ...cur,
    status: "failed",
    message: errMsg,
    detail: errMsg,
    error: errMsg,
    finishedAtMs: Date.now(),
    steps,
  };
}
