import React, { useState } from "react";
import { AlertTriangle, CheckCircle2, Loader2, ShieldCheck, X } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloConfirmDialog, showMoteHaloToast } from "@motehalo/core-design-system";
import { countCodexDegradeCompleted, isCodexDegradeRunning } from "../types";
import {
  dismissDegradeBatch,
  openDegradeFromFloating,
  useCodexDegradeStore,
} from "./useCodexDegradeStore";

export const CodexDegradeFloatingPill: React.FC = () => {
  const env = useAppEnvironment();
  const visible = useCodexDegradeStore((s) => s.visible);
  const active = useCodexDegradeStore((s) => s.active);
  const [confirmStopOpen, setConfirmStopOpen] = useState(false);
  const [dismissing, setDismissing] = useState(false);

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
      ? "正在终止"
      : "检测中"
    : active.status === "cancelled"
      ? "已终止"
      : failedCount > 0
        ? `${failedCount} 项异常`
        : "已完成";

  const executeDismiss = async () => {
    if (dismissing) return;
    setDismissing(true);
    try {
      await dismissDegradeBatch(env.backend, active.id);
      setConfirmStopOpen(false);
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "收起浮窗失败");
    } finally {
      setDismissing(false);
    }
  };

  return (
    <>
      <div
        data-testid="codex-degrade-floating-container"
        className="pointer-events-none absolute bottom-4 left-4 z-40"
      >
        <div
          className="motehalo-animate-panel pointer-events-auto relative flex items-center overflow-hidden rounded-[12px] backdrop-blur-md"
          style={{
            backgroundColor: "var(--motehalo-surface)",
            border: "1px solid var(--motehalo-border-strong)",
            boxShadow: "var(--motehalo-shadow-float)",
          }}
        >
          <button
            type="button"
            data-testid="codex-degrade-floating-pill"
            onClick={openDegradeFromFloating}
            title="点击恢复 Codex 降智检测弹窗查看进度与结果"
            className="motehalo-focus-ring flex cursor-pointer items-center gap-2 py-2 pr-2 pl-3 text-left transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
          >
            <span
              className="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-[7px]"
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
                <AlertTriangle size={13} />
              ) : active.status === "completed" ? (
                <CheckCircle2 size={13} />
              ) : (
                <ShieldCheck size={13} />
              )}
            </span>

            <div className="flex flex-col leading-tight">
              <span className="text-[11.5px] font-semibold whitespace-nowrap" style={{ color: "var(--motehalo-text-primary)" }}>
                降智检测 · {done}/{total}
              </span>
              <span className="text-[10px] whitespace-nowrap" style={{ color: toneColor }}>
                {statusText} · 点击展开
              </span>
            </div>
          </button>

          <button
            type="button"
            data-testid="codex-degrade-floating-dismiss"
            aria-label="彻底关闭降智检测浮窗"
            title={running ? "终止并收起浮窗" : "收起浮窗（检测记录仍保留）"}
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
        title="终止并收起降智检测？"
        description="当前仍有账号正在只读沙盒检测中。确认后将立即中止尚未完成的账号，并收起左下角浮窗（已完成的结果保留在检测记录中）。"
        confirmLabel="终止并收起"
        danger
        busy={dismissing}
        onCancel={() => setConfirmStopOpen(false)}
        onConfirm={() => void executeDismiss()}
      />
    </>
  );
};
