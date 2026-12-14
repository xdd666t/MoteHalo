import React, { useState } from "react";
import { useStore } from "zustand";
import { MoteButton } from "../controls";
import {
  closeImperativeEntry,
  imperativeOverlayStore,
  showMoteDialog,
  type ImperativeDialogEntry,
  type MoteDialogRenderActions,
} from "./imperativeOverlayStore";
import { MoteDialogSurface } from "./modal/MoteDialogSurface";
import { MoteOverlayPortal } from "./MoteOverlayPortal";
import { MoteToaster } from "./moteToast";
import { MoteGlobalTooltipHost } from "./popover/MoteTooltip";
import { MoteDismissShieldHost, useRetainedValue } from "./overlayStack";

const ImperativeDialogRenderer: React.FC<{ readonly entry: ImperativeDialogEntry }> = ({
  entry,
}) => {
  const [nudging, setNudging] = useState(false);
  const retainedOptions = useRetainedValue(entry.options, entry.open);
  const dismissible = retainedOptions.dismissible !== false && !retainedOptions.permanent;

  const actions: MoteDialogRenderActions = {
    dismiss: async (result) => {
      closeImperativeEntry(entry.instanceId, result, false);
    },
    nudging,
  };

  const handleClose = () => {
    if (!dismissible) return;
    closeImperativeEntry(entry.instanceId, undefined, false);
  };

  const usesDefaultHeader = !retainedOptions.bare && !retainedOptions.customHeader;
  const resolvedFooter =
    typeof retainedOptions.footer === "function"
      ? retainedOptions.footer(actions)
      : retainedOptions.footer;

  return (
    <MoteOverlayPortal
      open={entry.open}
      onClose={handleClose}
      ariaLabel={retainedOptions.title || "弹窗"}
      tier="imperative"
      motion={retainedOptions.motion ?? "modal"}
      dismissible={dismissible}
      closeOnBackdrop={retainedOptions.closeOnBackdrop ?? true}
      closeOnEscape={retainedOptions.closeOnEscape ?? true}
      srOnlyTitle={!usesDefaultHeader}
      testId={retainedOptions.bare ? retainedOptions.testId : undefined}
      onNudgeChange={setNudging}
    >
      {retainedOptions.bare ? (
        retainedOptions.render(actions)
      ) : (
        <MoteDialogSurface
          title={retainedOptions.title ?? ""}
          subtitle={retainedOptions.subtitle}
          icon={retainedOptions.icon}
          headerExtra={retainedOptions.headerExtra}
          customHeader={retainedOptions.customHeader}
          size={retainedOptions.size ?? "md"}
          maxWidth={retainedOptions.maxWidth}
          fixedHeight={retainedOptions.fixedHeight}
          maxHeight={retainedOptions.maxHeight}
          dismissible={dismissible}
          asRadixTitle={usesDefaultHeader}
          nudging={nudging}
          footer={resolvedFooter}
          testId={retainedOptions.testId}
          onClose={handleClose}
        >
          {retainedOptions.render(actions)}
        </MoteDialogSurface>
      )}
    </MoteOverlayPortal>
  );
};

const MoteImperativeDialogHost: React.FC = () => {
  const entries = useStore(imperativeOverlayStore, (state) => state.entries);
  if (entries.length === 0) return null;
  return (
    <>
      {entries.map((entry) => (
        <ImperativeDialogRenderer key={entry.instanceId} entry={entry} />
      ))}
    </>
  );
};

/**
 * 应用根唯一弹层与反馈宿主：
 * - 统一托管基于 Radix MoteOverlayPortal 的命令式弹窗队列
 * - 挂载全局防穿透透明护盾 MoteDismissShieldHost
 * - 挂载全局原生 [title] 视觉托管宿主 MoteGlobalTooltipHost
 * - 挂载 Sonner 全局轻提示宿主 MoteToaster（z=5340）
 */
export const MoteOverlayProvider: React.FC<{ readonly children: React.ReactNode }> = ({
  children,
}) => (
  <>
    {children}
    <MoteImperativeDialogHost />
    <MoteDismissShieldHost />
    <MoteGlobalTooltipHost />
    <MoteToaster />
  </>
);

export interface ShowMoteConfirmOptions {
  readonly title: string;
  readonly description: string;
  readonly confirmLabel?: string;
  readonly cancelLabel?: string;
  readonly danger?: boolean;
  readonly tag?: string;
}

/**
 * 供 Store Action / Service 直接 await 的命令式二次确认弹窗。
 */
export async function showMoteConfirm(options: ShowMoteConfirmOptions): Promise<boolean> {
  const result = await showMoteDialog<boolean>({
    tag: options.tag,
    title: options.title,
    size: "sm",
    footer: ({ dismiss }) => (
      <>
        <MoteButton variant="secondary" onClick={() => void dismiss(false)}>
          {options.cancelLabel ?? "取消"}
        </MoteButton>
        <MoteButton
          variant={options.danger ? "danger" : "primary"}
          onClick={() => void dismiss(true)}
        >
          {options.confirmLabel ?? "确认"}
        </MoteButton>
      </>
    ),
    render: () => (
      <p className="text-[13px] leading-6" style={{ color: "var(--mote-text-secondary)" }}>
        {options.description}
      </p>
    ),
  });
  return result === true;
}
