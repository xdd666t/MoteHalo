import React from "react";
import { dismissMoteHaloDialog, showMoteHaloDialog } from "@motehalo/core-design-system";
import { t } from "@motehalo/core-i18n";
import "./locales/zh-CN";
import {
  registerUpdaterPromptPresenter,
  type UpdatePromptCallbacks,
  type UpdatePromptDialogOptions,
  type UpdaterPromptInfo,
} from "@motehalo/domain";
import { UpdatePromptModalContent } from "./UpdatePromptModal";

export const UPDATER_PROMPT_DIALOG_TAG = "motehalo-updater-prompt-modal";

export function showUpdatePromptDialog(
  info: UpdaterPromptInfo,
  onInstall: () => void,
  callbacks?: UpdatePromptCallbacks,
  options?: UpdatePromptDialogOptions,
): void {
  const isForce = Boolean(info.forceUpdate);
  const closeDialog = () => {
    if (isForce) return;
    void dismissMoteHaloDialog(UPDATER_PROMPT_DIALOG_TAG);
  };

  // 同 tag 重复调用由 showMoteHaloDialog 原地热更新，零动画重播与闪烁。
  void showMoteHaloDialog({
    tag: UPDATER_PROMPT_DIALOG_TAG,
    title: isForce ? t("updater:dialog.forceTitle") : t("updater:dialog.newVersionTitle"),
    bare: true,
    dismissible: !isForce,
    closeOnBackdrop: false,
    permanent: isForce,
    bindPage: false,
    onDismiss: () => {
      if (!isForce) {
        callbacks?.onClose?.();
      }
    },
    render: ({ nudging }) =>
      React.createElement(UpdatePromptModalContent, {
        info,
        primaryLabel: options?.primaryLabel ?? "",
        width: options?.width,
        nudging,
        onInstall,
        onClose: closeDialog,
        callbacks,
      }),
  });
}

export function registerDesktopUpdaterPresenter(): void {
  registerUpdaterPromptPresenter(showUpdatePromptDialog);
}
