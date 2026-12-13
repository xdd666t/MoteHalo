import React, { useEffect, useMemo } from "react";
import { AlertTriangle, CheckCircle2, Download, RefreshCw, Sparkles, X } from "lucide-react";
import { useScopedStore, useStore } from "@mote/core-foundation";
import { MoteBadge, MoteButton } from "@mote/core-design-system";
import type { UpdatePromptCallbacks, UpdaterPromptInfo } from "@mote/domain";
import {
  createUpdatePromptStore,
  deriveUpdatePromptView,
  type UpdatePromptInput,
} from "./UpdatePromptStore";
import { renderReleaseNotesMarkdown } from "./releaseNotesMarkdown";

export type UpdatePromptLiveUpdate = UpdatePromptInput;

export interface UpdatePromptModalContentProps {
  readonly info: UpdaterPromptInfo;
  readonly primaryLabel?: string;
  readonly width?: number | string;
  readonly nudging?: boolean;
  readonly onInstall: () => void;
  readonly onClose: () => void;
  readonly callbacks?: UpdatePromptCallbacks;
}

export const UpdatePromptModalContent: React.FC<UpdatePromptModalContentProps> = ({
  info,
  primaryLabel = "",
  width,
  nudging = false,
  onInstall,
  onClose,
  callbacks,
}) => {
  const store = useScopedStore(() =>
    createUpdatePromptStore({
      info,
      primaryLabel,
      onInstall,
      onClose,
      callbacks,
    }),
  );

  useEffect(() => {
    store.getState().updatePrompt({ info, primaryLabel, onInstall, onClose, callbacks });
  }, [store, info, primaryLabel, onInstall, onClose, callbacks]);

  const current = useStore(store, (s) => s.info);
  const currentPrimaryLabel = useStore(store, (s) => s.primaryLabel);
  const view = useMemo(
    () => deriveUpdatePromptView(current, currentPrimaryLabel),
    [current, currentPrimaryLabel],
  );
  const statusKind = view.statusKind;
  const notesHtml = useMemo(
    () => renderReleaseNotesMarkdown(view.notesMarkdown),
    [view.notesMarkdown],
  );

  const bannerStyle: React.CSSProperties =
    statusKind === "failed"
      ? { backgroundColor: "var(--mote-danger-soft)", color: "var(--mote-danger)" }
      : statusKind === "ready"
        ? { backgroundColor: "var(--mote-success-soft)", color: "var(--mote-success)" }
        : { backgroundColor: "var(--mote-accent-soft)", color: "var(--mote-accent)" };

  const statusIcon =
    statusKind === "failed" ? (
      <AlertTriangle size={15} className="shrink-0" />
    ) : statusKind === "ready" ? (
      <CheckCircle2 size={15} className="shrink-0" />
    ) : statusKind === "installing" ? (
      <RefreshCw size={15} className="shrink-0 animate-spin" />
    ) : (
      <Download size={15} className="shrink-0" />
    );

  return (
    <div
      data-modal-surface="true"
      data-nudging={nudging ? "true" : undefined}
      data-testid="mote-updater-modal"
      className="mote-overlay-surface flex flex-col overflow-hidden rounded-[16px]"
      style={{
        width: width ?? "min(500px, 92vw)",
        maxHeight: "min(620px, 86vh)",
        backgroundColor: "var(--mote-surface)",
        color: "var(--mote-text-primary)",
        border: "1px solid var(--mote-border)",
        boxShadow: "var(--mote-shadow-float)",
      }}
    >
      {/* 头部：标题 + 版本跃迁徽标 */}
      <div
        className="flex items-start justify-between gap-3 px-5 py-4 shrink-0"
        style={{ borderBottom: "1px solid var(--mote-border)" }}
      >
        <div className="flex min-w-0 flex-col gap-1.5">
          <div className="flex flex-wrap items-center gap-2">
            <span
              className="inline-flex h-6 w-6 items-center justify-center rounded-[8px]"
              style={{ backgroundColor: "var(--mote-accent-soft)", color: "var(--mote-accent)" }}
            >
              <Sparkles size={13} />
            </span>
            <h2 className="text-[15px] font-semibold tracking-tight">{view.titleText}</h2>
            {current.forceUpdate && <MoteBadge tone="danger">强制更新</MoteBadge>}
          </div>
          <div className="flex flex-wrap items-center gap-2 text-xs">
            <span className="font-mono" style={{ color: "var(--mote-text-tertiary)" }}>
              当前 v{current.currentVersion || "-"}
            </span>
            <span style={{ color: "var(--mote-text-tertiary)" }}>→</span>
            <MoteBadge tone="accent">最新 v{current.latestVersion || "-"}</MoteBadge>
          </div>
        </div>

        {!current.forceUpdate && (
          <button
            type="button"
            aria-label="关闭弹窗"
            data-testid="updater-close-btn"
            onClick={() => store.getState().closeFromHeader()}
            className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-[8px] cursor-pointer transition-colors hover:bg-[var(--mote-surface-subtle)]"
            style={{ color: "var(--mote-text-secondary)" }}
          >
            <X size={16} />
          </button>
        )}
      </div>

      {/* 主体：实时状态横幅 + 更新日志 */}
      <div className="flex flex-1 flex-col gap-3.5 overflow-y-auto px-5 py-4">
        <div
          data-testid={`updater-phase-${statusKind}`}
          className="flex items-center justify-between gap-3 rounded-[11px] px-3.5 py-2.5 text-xs font-medium leading-5"
          style={bannerStyle}
        >
          <div className="flex min-w-0 flex-1 items-center gap-2">
            {statusIcon}
            <span className="min-w-0 break-words">{view.statusBannerText}</span>
          </div>
          {statusKind === "downloading" && (
            <div data-testid="updater-progress" className="flex shrink-0 items-center gap-2">
              <div
                className="h-1.5 w-16 overflow-hidden rounded-full"
                style={{ backgroundColor: "var(--mote-accent-soft-strong)" }}
              >
                <div
                  data-testid="updater-progress-bar"
                  className="h-full rounded-full transition-[width] duration-200"
                  style={{
                    width: `${view.progressPercent}%`,
                    backgroundColor: "var(--mote-accent)",
                  }}
                />
              </div>
              <span
                data-testid="updater-progress-text"
                className="min-w-[3.4ch] text-right font-mono text-[11px] font-semibold leading-none tabular-nums"
              >
                {view.progressPercent}%
              </span>
            </div>
          )}
        </div>

        <div className="flex flex-col gap-1.5">
          <div className="text-xs font-semibold" style={{ color: "var(--mote-text-secondary)" }}>
            更新内容
          </div>
          <div
            className="max-h-[240px] overflow-y-auto rounded-[11px] p-3.5 text-[13px] leading-6"
            style={{
              backgroundColor: "var(--mote-surface-subtle)",
              color: "var(--mote-text-primary)",
            }}
          >
            {notesHtml ? (
              <div
                data-testid="updater-release-notes"
                className="mote-markdown break-words"
                dangerouslySetInnerHTML={{ __html: notesHtml }}
              />
            ) : (
              <div style={{ color: "var(--mote-text-tertiary)" }}>常规体验优化与问题修复</div>
            )}
          </div>
        </div>
      </div>

      {/* 底部动作栏 */}
      <div
        className="flex flex-wrap items-center justify-end gap-2 px-5 py-3 shrink-0"
        style={{
          borderTop: "1px solid var(--mote-border)",
          backgroundColor: "var(--mote-app-bg)",
        }}
      >
        {!current.forceUpdate && (
          <>
            {view.showSkipButton && (
              <MoteButton
                size="sm"
                variant="ghost"
                data-testid="updater-skip-btn"
                onClick={() => store.getState().skipVersion()}
              >
                跳过此版本
              </MoteButton>
            )}
            <MoteButton
              size="sm"
              variant="secondary"
              data-testid="updater-later-btn"
              onClick={() => store.getState().snooze()}
            >
              稍后更新
            </MoteButton>
          </>
        )}
        <MoteButton
          size="sm"
          variant={view.canRetry ? "danger" : "primary"}
          disabled={view.isPrimaryDisabled}
          className="min-w-[104px]"
          data-testid="updater-primary-btn"
          onClick={() => store.getState().triggerPrimary()}
        >
          {view.primaryButtonText}
        </MoteButton>
      </div>
    </div>
  );
};
