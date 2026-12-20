import React, { useState } from "react";
import { useStore } from "zustand";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { MoteHaloButton } from "../controls";
import "../locales/zh-CN";
import {
  closeImperativeEntry,
  imperativeOverlayStore,
  showMoteHaloDialog,
  type ImperativeDialogEntry,
  type MoteHaloDialogRenderActions,
} from "./imperativeOverlayStore";
import { MoteHaloDialogSurface } from "./modal/MoteHaloDialogSurface";
import { MoteHaloOverlayPortal } from "./MoteHaloOverlayPortal";
import { MoteHaloToaster } from "./motehaloToast";
import { MoteHaloGlobalTooltipHost } from "./popover/MoteHaloTooltip";
import { MoteHaloDismissShieldHost, useRetainedValue } from "./overlayStack";

const ImperativeDialogRenderer: React.FC<{ readonly entry: ImperativeDialogEntry }> = ({
  entry,
}) => {
  useAppLocale();
  const [nudging, setNudging] = useState(false);
  const retainedOptions = useRetainedValue(entry.options, entry.open);
  const dismissible = retainedOptions.dismissible !== false && !retainedOptions.permanent;

  const actions: MoteHaloDialogRenderActions = {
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
    <MoteHaloOverlayPortal
      open={entry.open}
      onClose={handleClose}
      ariaLabel={retainedOptions.title || t("designSystem:overlay.dialogAriaLabel")}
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
        <MoteHaloDialogSurface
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
        </MoteHaloDialogSurface>
      )}
    </MoteHaloOverlayPortal>
  );
};

const MoteHaloImperativeDialogHost: React.FC = () => {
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
 * - 统一托管基于 Radix MoteHaloOverlayPortal 的命令式弹窗队列
 * - 挂载全局防穿透透明护盾 MoteHaloDismissShieldHost
 * - 挂载全局原生 [title] 视觉托管宿主 MoteHaloGlobalTooltipHost
 * - 挂载 Sonner 全局轻提示宿主 MoteHaloToaster（z=5340）
 */
export const MoteHaloOverlayProvider: React.FC<{ readonly children: React.ReactNode }> = ({
  children,
}) => (
  <>
    {children}
    <MoteHaloImperativeDialogHost />
    <MoteHaloDismissShieldHost />
    <MoteHaloGlobalTooltipHost />
    <MoteHaloToaster />
  </>
);

export interface ShowMoteHaloConfirmOptions {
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
export async function showMoteHaloConfirm(options: ShowMoteHaloConfirmOptions): Promise<boolean> {
  const result = await showMoteHaloDialog<boolean>({
    tag: options.tag,
    title: options.title,
    size: "sm",
    footer: ({ dismiss }) => (
      <>
        <MoteHaloButton variant="secondary" onClick={() => void dismiss(false)}>
          {options.cancelLabel ?? t("designSystem:overlay.cancel")}
        </MoteHaloButton>
        <MoteHaloButton
          variant={options.danger ? "danger" : "primary"}
          onClick={() => void dismiss(true)}
        >
          {options.confirmLabel ?? t("designSystem:overlay.confirm")}
        </MoteHaloButton>
      </>
    ),
    render: () => (
      <p className="text-[13px] leading-6" style={{ color: "var(--motehalo-text-secondary)" }}>
        {options.description}
      </p>
    ),
  });
  return result === true;
}
