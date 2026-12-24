import { createStore, type StoreApi } from "@motehalo/core-foundation";
import { t } from "@motehalo/core-i18n";
import "./locales/zh-CN";
import {
  snoozeUpdaterVersion,
  type UpdatePromptCallbacks,
  type UpdaterPromptInfo,
} from "@motehalo/domain";

export type UpdatePromptStatusKind = "available" | "downloading" | "ready" | "installing" | "failed";

export interface UpdatePromptInput {
  readonly info: UpdaterPromptInfo;
  readonly primaryLabel?: string;
  readonly onInstall: () => void;
  readonly onClose: () => void;
  readonly callbacks?: UpdatePromptCallbacks;
}

export interface UpdatePromptDerivedView {
  readonly statusKind: UpdatePromptStatusKind;
  readonly progressPercent: number;
  readonly titleText: string;
  readonly statusBannerText: string;
  readonly notesMarkdown: string;
  readonly noteLines: readonly string[];
  readonly canRetry: boolean;
  readonly isPrimaryDisabled: boolean;
  readonly showSkipButton: boolean;
  readonly primaryButtonText: string;
}

export function deriveUpdatePromptView(
  info: UpdaterPromptInfo,
  primaryLabel = "",
): UpdatePromptDerivedView {
  const phase = (info.phase ?? "").toLowerCase();
  const statusKind: UpdatePromptStatusKind =
    phase === "failed"
      ? "failed"
      : phase === "installing"
        ? "installing"
        : phase === "ready" || info.readyToInstall
          ? "ready"
          : phase === "downloading" || phase === "checking"
            ? "downloading"
            : "available";

  const rawPct = info.progressPercent;
  const progressPercent =
    typeof rawPct !== "number" || !Number.isFinite(rawPct)
      ? statusKind === "ready"
        ? 100
        : 0
      : Math.max(0, Math.min(100, Math.round(rawPct)));

  const titleText = info.forceUpdate
    ? t("updater:dialog.titleForce")
    : statusKind === "ready"
      ? t("updater:dialog.titleReady")
      : statusKind === "failed"
        ? t("updater:dialog.titleFailed")
        : t("updater:dialog.titleAvailable");

  let statusBannerText = info.message?.trim() ?? "";
  if (!statusBannerText) {
    switch (statusKind) {
      case "failed":
        statusBannerText = t("updater:banner.failed");
        break;
      case "installing":
        statusBannerText = t("updater:banner.installing");
        break;
      case "ready":
        statusBannerText = t("updater:banner.ready");
        break;
      case "available":
        statusBannerText = t("updater:banner.available");
        break;
      default:
        statusBannerText = t("updater:banner.downloading");
        break;
    }
  }

  const rawNotes = (info.releaseNotes ?? "").replace(/\r\n/g, "\n").trim();
  const noteLines = rawNotes
    ? rawNotes
        .split("\n")
        .map((line) => line.trim())
        .filter(Boolean)
    : [];

  const canRetry = statusKind === "failed";
  const isPrimaryDisabled = statusKind === "downloading" || statusKind === "installing";
  const showSkipButton =
    !info.forceUpdate && Boolean(info.latestVersion) && statusKind !== "installing";

  let primaryButtonText = primaryLabel;
  if (!primaryButtonText) {
    switch (statusKind) {
      case "failed":
        primaryButtonText = t("updater:buttons.retry");
        break;
      case "installing":
        primaryButtonText = t("updater:buttons.restarting");
        break;
      case "downloading":
        primaryButtonText = t("updater:buttons.downloading");
        break;
      case "available":
        primaryButtonText = t("updater:buttons.downloadNow");
        break;
      default:
        primaryButtonText = t("updater:buttons.installNow");
        break;
    }
  }

  return {
    statusKind,
    progressPercent,
    titleText,
    statusBannerText,
    notesMarkdown: rawNotes,
    noteLines,
    canRetry,
    isPrimaryDisabled,
    showSkipButton,
    primaryButtonText,
  };
}

export interface UpdatePromptStoreState {
  readonly info: UpdaterPromptInfo;
  readonly primaryLabel: string;
  readonly onInstall: () => void;
  readonly onClose: () => void;
  readonly callbacks?: UpdatePromptCallbacks;
  readonly updatePrompt: (input: UpdatePromptInput) => void;
  readonly closeFromHeader: () => void;
  readonly snooze: () => void;
  readonly skipVersion: () => void;
  readonly triggerPrimary: () => void;
}

export type UpdatePromptStoreApi = StoreApi<UpdatePromptStoreState>;

export function createUpdatePromptStore(initial: UpdatePromptInput): UpdatePromptStoreApi {
  return createStore<UpdatePromptStoreState>()((set, get) => ({
    info: initial.info,
    primaryLabel: initial.primaryLabel ?? "",
    onInstall: initial.onInstall,
    onClose: initial.onClose,
    callbacks: initial.callbacks,

    updatePrompt: (input) =>
      set({
        info: input.info,
        primaryLabel: input.primaryLabel ?? "",
        onInstall: input.onInstall,
        onClose: input.onClose,
        callbacks: input.callbacks,
      }),

    closeFromHeader: () => {
      const s = get();
      if (s.info.forceUpdate) return;
      s.onClose();
    },

    snooze: () => {
      const s = get();
      if (s.info.forceUpdate) return;
      if (s.info.latestVersion) {
        snoozeUpdaterVersion(s.info.latestVersion);
      }
      s.onClose();
    },

    skipVersion: () => {
      const s = get();
      if (s.info.forceUpdate) return;
      const ver = s.info.latestVersion ?? "";
      if (ver) {
        s.callbacks?.onSkipVersion?.(ver);
      }
      s.onClose();
    },

    triggerPrimary: () => {
      const s = get();
      const view = deriveUpdatePromptView(s.info, s.primaryLabel);
      if (view.isPrimaryDisabled) return;
      if (view.canRetry) {
        s.callbacks?.onRetry?.();
        return;
      }
      if (view.statusKind === "available") {
        if (s.callbacks?.onRetry) {
          s.callbacks.onRetry();
        } else {
          s.onInstall();
        }
        return;
      }
      s.onInstall();
    },
  }));
}
