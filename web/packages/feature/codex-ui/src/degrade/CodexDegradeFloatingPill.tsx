import "../locales/zh-CN";
import React, { useEffect, useState } from "react";
import { AlertTriangle, CheckCircle2, Loader2, ShieldCheck, X } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloConfirmDialog, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { countCodexDegradeCompleted, isCodexDegradeRunning } from "../types";
import {
  dismissDegradeBatch,
  openDegradeFromFloating,
  useCodexDegradeStore,
} from "./useCodexDegradeStore";

export const CodexDegradeFloatingPill: React.FC = () => {
  useAppLocale();
  const env = useAppEnvironment();
  const visible = useCodexDegradeStore((s) => s.visible);
  const active = useCodexDegradeStore((s) => s.active);
  const [confirmStopOpen, setConfirmStopOpen] = useState(false);
  const [dismissing, setDismissing] = useState(false);
  // @ephemeral-state: 监测顶层模态层打开态以自动避让遮罩
  const [modalOpen, setModalOpen] = useState(false);

  useEffect(() => {
    if (visible || !active || typeof document === "undefined") {
      setModalOpen(false);
      return;
    }
    const sync = () => {
      setModalOpen(
        Boolean(document.querySelector('[data-motehalo-overlay-layer="true"][aria-modal="true"]:not([data-state="closed"])')),
      );
    };
    sync();
    const obs = new MutationObserver(sync);
    obs.observe(document.body, {
      childList: true,
      subtree: true,
      attributes: true,
      attributeFilter: ["aria-modal", "data-state"],
    });
    return () => obs.disconnect();
  }, [visible, active]);

  if (visible || !active) return null;

  const running = isCodexDegradeRunning(active);
  const done = countCodexDegradeCompleted(active);
  const total = active.items.length;
  const pct = total > 0 ? Math.round((done / total) * 100) : 0;
  const failedCount = active.items.filter(
    (it) => it.status === "failed" || it.status === "cancelled" || it.status === "interrupted",
  ).length;

  const toneColor = running
    ? "var(--motehalo-accent)"
    : failedCount > 0 || active.status === "cancelled"
      ? "var(--motehalo-warning)"
      : "var(--motehalo-success)";

  const statusText = running
    ? active.status === "cancelling"
      ? t("codex:degrade.pill.cancelling")
      : t("codex:degrade.pill.running")
    : active.status === "cancelled"
      ? t("codex:degrade.pill.cancelled")
      : failedCount > 0
        ? t("codex:degrade.pill.failedCount", { count: failedCount })
        : t("codex:degrade.pill.completed");

  const executeDismiss = async () => {
    if (dismissing) return;
    setDismissing(true);
    try {
      await dismissDegradeBatch(env.backend, active.id);
      setConfirmStopOpen(false);
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("codex:degrade.pill.dismissFailed"));
    } finally {
      setDismissing(false);
    }
  };

  return (
    <>
      <div
        data-testid="codex-degrade-floating-container"
        aria-hidden={modalOpen || undefined}
        className={`pointer-events-none absolute bottom-3 left-3 z-20 transition-[opacity,transform] duration-200 ease-[cubic-bezier(0.22,1,0.36,1)] ${
          modalOpen ? "translate-y-2 scale-[0.97] opacity-0" : "translate-y-0 scale-100 opacity-100"
        }`}
      >
        <div
          className={`motehalo-animate-panel relative flex items-center overflow-hidden rounded-[12px] backdrop-blur-md transition-colors hover:border-[var(--motehalo-accent)] ${
            modalOpen ? "pointer-events-none" : "pointer-events-auto"
          }`}
          style={{
            backgroundColor: "var(--motehalo-surface)",
            border: "1px solid var(--motehalo-border-strong)",
            boxShadow: "var(--motehalo-shadow-float)",
          }}
        >
          <button
            type="button"
            tabIndex={modalOpen ? -1 : undefined}
            data-testid="codex-degrade-floating-pill"
            onClick={openDegradeFromFloating}
            title={t("codex:degrade.pill.restoreTitle")}
            className={`motehalo-focus-ring flex cursor-pointer items-center gap-2 text-left transition-colors hover:bg-[var(--motehalo-surface-subtle)] ${
              running ? "py-2 pr-2 pl-3" : "py-1.5 pr-1.5 pl-2.5"
            }`}
          >
            <span
              className={`inline-flex shrink-0 items-center justify-center rounded-[7px] ${running ? "h-6 w-6" : "h-5 w-5"}`}
              style={{
                backgroundColor: running
                  ? "var(--motehalo-accent-soft)"
                  : failedCount > 0
                    ? "var(--motehalo-warning-soft)"
                    : "var(--motehalo-success-soft)",
                color: toneColor,
              }}
            >
              {running ? (
                <Loader2 size={13} className="animate-spin" />
              ) : failedCount > 0 ? (
                <AlertTriangle size={12} className="motehalo-animate-icon-pop" />
              ) : active.status === "completed" ? (
                <CheckCircle2 size={12} className="motehalo-animate-icon-pop" />
              ) : (
                <ShieldCheck size={12} className="motehalo-animate-icon-pop" />
              )}
            </span>

            {running ? (
              <div className="flex flex-col leading-tight">
                <div className="flex items-center gap-1.5">
                  <span className="text-[11.5px] font-semibold whitespace-nowrap tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
                    {t("codex:degrade.pill.heading", { done, total })}
                  </span>
                  <span
                    className="rounded-full px-1.5 py-[1px] font-mono text-[9.5px] font-semibold tabular-nums"
                    style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent-text)" }}
                  >
                    {pct}%
                  </span>
                </div>
                <span className="text-[10px] whitespace-nowrap" style={{ color: toneColor }}>
                  {t("codex:degrade.pill.statusHint", { status: statusText })}
                </span>
              </div>
            ) : (
              <div className="flex items-center gap-1.5 leading-none">
                <span className="text-[11px] font-semibold whitespace-nowrap tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
                  {t("codex:degrade.pill.heading", { done, total })}
                </span>
                <span className="text-[10px] whitespace-nowrap" style={{ color: toneColor }}>
                  {statusText}
                </span>
              </div>
            )}
          </button>

          <button
            type="button"
            tabIndex={modalOpen ? -1 : undefined}
            data-testid="codex-degrade-floating-dismiss"
            aria-label={t("codex:degrade.pill.dismissAria")}
            title={running ? t("codex:degrade.pill.dismissRunningTitle") : t("codex:degrade.pill.dismissIdleTitle")}
            disabled={dismissing}
            onClick={() => {
              if (running) {
                setConfirmStopOpen(true);
              } else {
                void executeDismiss();
              }
            }}
            className="motehalo-focus-ring mr-1.5 inline-flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded-[6px] transition-colors hover:bg-[var(--motehalo-surface-subtle)] disabled:opacity-50"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            <X size={12} />
          </button>

          {/* 底部极细进度指示光带 */}
          <div
            className="pointer-events-none absolute right-0 bottom-0 left-0 h-[2px]"
            style={{ backgroundColor: "var(--motehalo-border)" }}
          >
            <div
              className="h-full transition-[width,background-color] duration-300"
              style={{ width: `${pct}%`, backgroundColor: toneColor }}
            />
          </div>
        </div>
      </div>

      <MoteHaloConfirmDialog
        open={confirmStopOpen}
        title={t("codex:degrade.pill.confirmTitle")}
        description={t("codex:degrade.pill.confirmDesc")}
        confirmLabel={t("codex:degrade.pill.confirmBtn")}
        danger
        busy={dismissing}
        onCancel={() => setConfirmStopOpen(false)}
        onConfirm={() => void executeDismiss()}
      />
    </>
  );
};
