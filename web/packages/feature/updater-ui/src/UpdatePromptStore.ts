import { createStore, type StoreApi } from "@motehalo/core-foundation";
import {
  snoozeUpdaterVersion,
  type UpdatePromptCallbacks,
  type UpdaterPromptInfo,
} from "@motehalo/domain";

export type UpdatePromptStatusKind = "downloading" | "ready" | "installing" | "failed";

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
          : "downloading";

  const rawPct = info.progressPercent;
  const progressPercent =
    typeof rawPct !== "number" || !Number.isFinite(rawPct)
      ? statusKind === "ready"
        ? 100
        : 0
      : Math.max(0, Math.min(100, Math.round(rawPct)));

  const titleText = info.forceUpdate
    ? "发现重要版本更新"
    : statusKind === "ready"
      ? "新版本已准备就绪"
      : statusKind === "failed"
        ? "应用更新失败"
        : "发现新版本";

  let statusBannerText = info.message?.trim() ?? "";
  if (!statusBannerText) {
    switch (statusKind) {
      case "failed":
        statusBannerText = "更新包下载或签名校验失败，请重试。";
        break;
      case "installing":
        statusBannerText = "正在重启 MoteHalo 以应用新版...";
        break;
      case "ready":
        statusBannerText = "已完成 Ed25519 验签与本地热替换，重启即可生效。";
        break;
      default:
        statusBannerText = "正在后台下载并校验更新包...";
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
        primaryButtonText = "重试检查";
        break;
      case "installing":
        primaryButtonText = "正在重启...";
        break;
      case "downloading":
        primaryButtonText = "正在下载...";
        break;
      default:
        primaryButtonText = "立即重启更新";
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
      s.onInstall();
    },
  }));
}
