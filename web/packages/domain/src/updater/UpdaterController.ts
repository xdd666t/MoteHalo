import type { BackendClient } from "@motehalo/app-desktop-ipc";
import {
  isUpdaterVersionSnoozed,
  normalizeUpdaterStatus,
  type UpdatePromptCallbacks,
  type UpdatePromptDialogOptions,
  type UpdaterPromptDialogPresenter,
  type UpdaterPromptInfo,
  type UpdaterPromptSession,
} from "./UpdatePromptContracts";

let activePresenter: UpdaterPromptDialogPresenter | null = null;
const manualDispatchListeners = new Set<(info: UpdaterPromptInfo) => void>();

// registerUpdaterPromptPresenter 注册桌面端更新弹窗展示器，实现 domain 与 feature-updater-ui 的无头解耦。
export function registerUpdaterPromptPresenter(presenter: UpdaterPromptDialogPresenter | null): void {
  activePresenter = presenter;
}

// dispatchUpdaterPrompt 通过无头端口派发更新弹窗，不直接耦合 React 或 fe-smart-dialog。
export function dispatchUpdaterPrompt(
  info: UpdaterPromptInfo,
  onInstall: () => void,
  callbacks?: UpdatePromptCallbacks,
  options?: UpdatePromptDialogOptions,
): void {
  for (const listener of manualDispatchListeners) {
    listener(info);
  }
  if (activePresenter) {
    activePresenter(info, onInstall, callbacks, options);
  }
}

const FOREGROUND_CHECK_COOLDOWN_MS = 3_000;
const WINDOW_FOCUS_CHECK_COOLDOWN_MS = 15_000;

function buildUpdaterPromptKey(info: UpdaterPromptInfo): string {
  return [
    info.currentVersion ?? "",
    info.latestVersion ?? "",
    info.phase ?? "",
    info.progressPercent ?? "",
    info.forceUpdate ? "1" : "0",
    info.readyToInstall ? "1" : "0",
    info.message ?? "",
    info.releaseNotes ?? "",
  ].join("|");
}

function shouldSuppressNonForcePrompt(
  info: UpdaterPromptInfo,
  dismissedNonForceVersions: ReadonlySet<string>,
): boolean {
  if (info.forceUpdate) return false;
  const ver = info.latestVersion;
  return isUpdaterVersionSnoozed(ver ?? "") || Boolean(ver && dismissedNonForceVersions.has(ver));
}

function resolveIncomingProgressPrompt(
  activePrompt: UpdaterPromptInfo | null,
  progress: UpdaterPromptInfo,
  dismissedNonForceVersions: ReadonlySet<string>,
): UpdaterPromptInfo | null {
  if (!activePrompt) {
    const isPromptablePhase = progress.phase === "Downloading" || progress.phase === "Ready";
    if (!progress.hasUpdate || (!progress.forceUpdate && !isPromptablePhase)) {
      return null;
    }
    return shouldSuppressNonForcePrompt(progress, dismissedNonForceVersions) ? null : progress;
  }
  if (
    activePrompt.phase === "Ready" &&
    progress.phase !== "Ready" &&
    progress.phase !== "Installing" &&
    progress.phase !== "Failed"
  ) {
    return null;
  }
  return {
    ...activePrompt,
    ...progress,
    forceUpdate: Boolean(activePrompt.forceUpdate || progress.forceUpdate),
  };
}

function bindUpdaterForegroundListeners(
  backend: BackendClient,
  onTrigger: (reason: string) => void,
): () => void {
  const unsubHostForeground = backend.subscribe("host.appForeground", (payload) => {
    onTrigger(payload?.reason || "host_foreground");
  });

  let wasHidden = false;
  let wasBlurred = false;
  const onVisibilityChange = () => {
    if (typeof document === "undefined") return;
    if (document.visibilityState === "hidden") {
      wasHidden = true;
    } else if (document.visibilityState === "visible" && wasHidden) {
      wasHidden = false;
      onTrigger("visibility_visible");
    }
  };
  const onWindowBlur = () => {
    wasBlurred = true;
  };
  const onWindowFocus = () => {
    if (!wasBlurred) return;
    wasBlurred = false;
    onTrigger("window_focus");
  };

  if (typeof document !== "undefined") {
    document.addEventListener("visibilitychange", onVisibilityChange);
  }
  if (typeof window !== "undefined") {
    window.addEventListener("blur", onWindowBlur);
    window.addEventListener("focus", onWindowFocus);
  }

  return () => {
    unsubHostForeground();
    if (typeof document !== "undefined") {
      document.removeEventListener("visibilitychange", onVisibilityChange);
    }
    if (typeof window !== "undefined") {
      window.removeEventListener("blur", onWindowBlur);
      window.removeEventListener("focus", onWindowFocus);
    }
  };
}

// createUpdaterPromptSession 统一管理 updater.progress 订阅、启动与前台唤醒检查、进度原地刷新与防重弹策略。
export function createUpdaterPromptSession(options: {
  readonly backend: BackendClient;
  readonly onInstall: (info: UpdaterPromptInfo) => void;
  readonly dialogOptions?: UpdatePromptDialogOptions;
}): UpdaterPromptSession {
  let activePrompt: UpdaterPromptInfo | null = null;
  let lastDispatchedKey = "";
  let dispatchingFromSelf = false;
  const dismissedNonForceVersions = new Set<string>();
  let disposed = false;
  let checkInFlight = false;
  let lastCheckAt = 0;
  let detachForeground: (() => void) | null = null;

  const onExternalDispatch = (info: UpdaterPromptInfo): void => {
    if (dispatchingFromSelf || disposed) return;
    if (info.latestVersion) {
      dismissedNonForceVersions.delete(info.latestVersion);
    }
    activePrompt = info;
    lastDispatchedKey = buildUpdaterPromptKey(info);
  };
  manualDispatchListeners.add(onExternalDispatch);

  const openOrUpdatePrompt = (info: UpdaterPromptInfo): void => {
    if (disposed) return;
    const mergedInfo: UpdaterPromptInfo = activePrompt?.forceUpdate
      ? { ...info, forceUpdate: true }
      : info;
    const nextKey = buildUpdaterPromptKey(mergedInfo);
    if (activePrompt && nextKey === lastDispatchedKey) return;
    activePrompt = mergedInfo;
    lastDispatchedKey = nextKey;
    dispatchingFromSelf = true;
    try {
      dispatchUpdaterPrompt(
        mergedInfo,
        () => options.onInstall(mergedInfo),
        {
          onClose: () => {
            if (activePrompt?.forceUpdate) return;
            if (activePrompt?.latestVersion) {
              dismissedNonForceVersions.add(activePrompt.latestVersion);
            }
            activePrompt = null;
            lastDispatchedKey = "";
          },
          onRetry: () => {
            void options.backend.call("updater.check", { manual: true });
          },
          onSkipVersion: (ver) => {
            if (activePrompt?.forceUpdate) return;
            if (ver) dismissedNonForceVersions.add(ver);
            void options.backend.call("updater.skipVersion", { version: ver });
          },
        },
        options.dialogOptions,
      );
    } finally {
      dispatchingFromSelf = false;
    }
  };

  const unsubProgress = options.backend.subscribe("updater.progress", (raw) => {
    if (!raw || disposed) return;
    const next = resolveIncomingProgressPrompt(
      activePrompt,
      normalizeUpdaterStatus(raw),
      dismissedNonForceVersions,
    );
    if (next) openOrUpdatePrompt(next);
  });

  const runCheck = async (isCancelled?: () => boolean, cooldownMs = 0): Promise<void> => {
    if (disposed || isCancelled?.() || checkInFlight) return;
    const now = Date.now();
    if (cooldownMs > 0 && lastCheckAt > 0 && now - lastCheckAt < cooldownMs) return;
    checkInFlight = true;
    try {
      const raw = await options.backend.call("updater.check", { manual: false });
      lastCheckAt = Date.now();
      if (disposed || isCancelled?.()) return;
      const res = normalizeUpdaterStatus(raw);
      if (!res.hasUpdate || shouldSuppressNonForcePrompt(res, dismissedNonForceVersions)) return;
      openOrUpdatePrompt(res);
    } finally {
      checkInFlight = false;
    }
  };

  const checkOnStartup = (isCancelled?: () => boolean): Promise<void> => runCheck(isCancelled, 0);

  const checkOnForeground = (isCancelled?: () => boolean, reason?: string): Promise<void> => {
    const cooldown =
      reason === "window_focus" ? WINDOW_FOCUS_CHECK_COOLDOWN_MS : FOREGROUND_CHECK_COOLDOWN_MS;
    return runCheck(isCancelled, cooldown);
  };

  const attachForegroundListeners = (
    isCancelled?: () => boolean,
    shouldAutoCheck?: () => boolean,
  ): (() => void) => {
    detachForeground?.();
    const cleanup = bindUpdaterForegroundListeners(options.backend, (reason) => {
      if (disposed || isCancelled?.()) return;
      if (shouldAutoCheck && !shouldAutoCheck()) return;
      void checkOnForeground(isCancelled, reason).catch(() => {});
    });
    detachForeground = cleanup;
    return () => {
      cleanup();
      if (detachForeground === cleanup) detachForeground = null;
    };
  };

  const dispose = (): void => {
    if (disposed) return;
    disposed = true;
    activePrompt = null;
    lastDispatchedKey = "";
    manualDispatchListeners.delete(onExternalDispatch);
    detachForeground?.();
    detachForeground = null;
    unsubProgress();
  };

  return {
    openOrUpdatePrompt,
    checkOnStartup,
    checkOnForeground,
    attachForegroundListeners,
    dispose,
  };
}
