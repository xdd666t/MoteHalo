import { useCallback, useEffect, useRef, useState } from "react";
import {
  MoteHaloQueryKeys,
  useAppEnvironment,
  useQueryClient,
  useRpcQuery,
  useTraceBool,
  useTraceState,
} from "@motehalo/app-desktop-ipc";
import { OperationTraceKeys } from "@motehalo/core-persistence";
import { t } from "@motehalo/core-i18n";
import "../locales/zh-CN";
import {
  DefaultWebdavStatusSnapshot,
  normalizeWebdavSnapshot,
  type WebdavBackupItem,
  type WebdavRestorePreviewResult,
  type WebdavStatusSnapshot,
} from "@motehalo/domain";
import { showMoteHaloToast } from "@motehalo/core-design-system";

export interface UseWebdavControllerOptions {
  readonly onRestored?: () => Promise<void> | void;
}

const EMPTY_WEBDAV_BACKUPS: readonly WebdavBackupItem[] = [];
const WEBDAV_LIST_BACKUPS_KEY = MoteHaloQueryKeys.rpc("webdav.listBackups", {});

const normalizeRestoreMode = (raw: string): "merge" | "replace" =>
  raw === "replace" ? "replace" : "merge";

interface WebdavDraftFields {
  readonly enabled: boolean;
  readonly autoSync: boolean;
  readonly url: string;
  readonly username: string;
  readonly passwordDraft: string;
  readonly syncPassDraft: string;
  readonly remoteDir: string;
  readonly retentionDays: number;
}

interface WebdavConfigOverrides {
  enabled?: boolean;
  autoSync?: boolean;
  url?: string;
  username?: string;
  password?: string;
  syncPassphrase?: string;
  remoteDir?: string;
  retentionDays?: number;
}

function buildWebdavConfigPayload(
  draft: WebdavDraftFields,
  overrides?: WebdavConfigOverrides,
) {
  const rawRetention = overrides?.retentionDays ?? draft.retentionDays;
  return {
    enabled: overrides?.enabled ?? draft.enabled,
    autoSync: overrides?.autoSync ?? draft.autoSync,
    url: (overrides?.url ?? draft.url).trim(),
    username: (overrides?.username ?? draft.username).trim(),
    password: (overrides?.password ?? draft.passwordDraft).trim(),
    syncPassphrase: (overrides?.syncPassphrase ?? draft.syncPassDraft).trim(),
    remoteDir: (overrides?.remoteDir ?? draft.remoteDir).trim() || "MoteHaloBackups",
    retentionDays: Number.isFinite(rawRetention)
      ? Math.max(0, Math.min(3650, Math.round(rawRetention)))
      : 30,
    intervalHours: 24,
  };
}

async function persistWebdavToggleWithFallback(
  persistConfig: (overrides?: WebdavConfigOverrides) => Promise<WebdavStatusSnapshot>,
  snapshotConfig: WebdavStatusSnapshot["config"],
  patch: { enabled?: boolean; autoSync?: boolean },
  disabling: boolean,
): Promise<void> {
  try {
    await persistConfig(patch);
  } catch (err) {
    if (!disabling) throw err;
    // 停用开关不应被未保存的无效草稿字段卡死，回退使用已落盘的有效配置。
    await persistConfig({
      ...patch,
      url: snapshotConfig.url,
      username: snapshotConfig.username,
      password: "",
      syncPassphrase: "",
      remoteDir: snapshotConfig.remoteDir,
      retentionDays: snapshotConfig.retentionDays,
    });
  }
}

function useWebdavDraftConfig(env: ReturnType<typeof useAppEnvironment>) {
  const [snapshot, setSnapshot] = useState<WebdavStatusSnapshot>(DefaultWebdavStatusSnapshot);
  const [enabled, setEnabled] = useState(false);
  const [autoSync, setAutoSync] = useState(false);
  const [url, setUrl] = useState("");
  const [username, setUsername] = useState("");
  const [passwordDraft, setPasswordDraft] = useState("");
  const [syncPassDraft, setSyncPassDraft] = useState("");
  const [remoteDir, setRemoteDir] = useState("MoteHaloBackups");
  const [retentionDays, setRetentionDays] = useState(30);

  const hydratedRef = useRef(false);
  const dirtyTextRef = useRef(false);
  const markDirty = () => {
    dirtyTextRef.current = true;
  };

  const syncDraftFromSnapshot = useCallback((norm: WebdavStatusSnapshot, forceOverwrite = false) => {
    setSnapshot(norm);
    if (!hydratedRef.current || forceOverwrite || !dirtyTextRef.current) {
      hydratedRef.current = true;
      setEnabled(norm.config.enabled);
      setAutoSync(norm.config.autoSync);
      setUrl(norm.config.url);
      setUsername(norm.config.username);
      setRemoteDir(norm.config.remoteDir);
      setRetentionDays(norm.config.retentionDays);
    }
  }, []);

  const loadSnapshot = useCallback(async () => {
    try {
      const raw = await env.backend.call("webdav.snapshot", {});
      syncDraftFromSnapshot(normalizeWebdavSnapshot(raw), true);
    } catch {
      // 忽略离屏首帧错误
    }
  }, [env, syncDraftFromSnapshot]);

  useEffect(() => {
    void loadSnapshot();
    const unsub = env.backend.subscribe("webdav.updated", (raw) => {
      syncDraftFromSnapshot(normalizeWebdavSnapshot(raw), false);
    });
    return () => unsub();
  }, [env, loadSnapshot, syncDraftFromSnapshot]);

  const buildDraftPayload = useCallback(
    (overrides?: WebdavConfigOverrides) =>
      buildWebdavConfigPayload(
        { enabled, autoSync, url, username, passwordDraft, syncPassDraft, remoteDir, retentionDays },
        overrides,
      ),
    [autoSync, enabled, passwordDraft, remoteDir, retentionDays, syncPassDraft, url, username],
  );

  const persistConfig = useCallback(
    async (overrides?: WebdavConfigOverrides): Promise<WebdavStatusSnapshot> => {
      const nextPayload = buildDraftPayload(overrides);
      const raw = await env.backend.call("webdav.updateConfig", nextPayload);
      const norm = normalizeWebdavSnapshot(raw);
      dirtyTextRef.current = false;
      syncDraftFromSnapshot(norm, true);
      if (nextPayload.password) setPasswordDraft("");
      if (nextPayload.syncPassphrase) setSyncPassDraft("");
      return norm;
    },
    [buildDraftPayload, env, syncDraftFromSnapshot],
  );

  return {
    snapshot,
    enabled,
    setEnabled,
    autoSync,
    setAutoSync,
    url,
    setUrl: (v: string) => { markDirty(); setUrl(v); },
    username,
    setUsername: (v: string) => { markDirty(); setUsername(v); },
    passwordDraft,
    setPasswordDraft,
    syncPassDraft,
    setSyncPassDraft,
    remoteDir,
    setRemoteDir: (v: string) => { markDirty(); setRemoteDir(v); },
    retentionDays,
    setRetentionDays: (v: number) => { markDirty(); setRetentionDays(v); },
    applyPreset: (presetUrl: string, presetDir: string) => {
      markDirty();
      setUrl(presetUrl);
      if (!remoteDir.trim() || remoteDir === "MoteHaloBackups") setRemoteDir(presetDir);
    },
    syncDraftFromSnapshot,
    loadSnapshot,
    buildDraftPayload,
    persistConfig,
  };
}

function useWebdavRestoreAndBackupActions(args: {
  readonly env: ReturnType<typeof useAppEnvironment>;
  readonly queryClient: ReturnType<typeof useQueryClient>;
  readonly snapshotOperation: WebdavStatusSnapshot["operation"];
  readonly persistConfig: (overrides?: WebdavConfigOverrides) => Promise<WebdavStatusSnapshot>;
  readonly loadSnapshot: () => Promise<void>;
  readonly onRestored?: () => Promise<void> | void;
}) {
  const { env, queryClient, snapshotOperation, loadSnapshot, onRestored } = args;
  const [previewLatestLoading, setPreviewLatestLoading] = useState(false);
  const [confirmDeleteFile, setConfirmDeleteFile] = useState<string | null>(null);
  const [restorePreview, setRestorePreview] = useState<WebdavRestorePreviewResult | null>(null);
  const [restoreMode, setRestoreMode] = useTraceState<"merge" | "replace">(
    OperationTraceKeys.settingsWebdavRestoreMode,
    normalizeRestoreMode,
  );
  const [customDecryptPwd, setCustomDecryptPwd] = useState("");
  const [useCustomDecryptPwd, setUseCustomDecryptPwd] = useState(false);
  const [previewBusy, setPreviewBusy] = useState(false);
  const [applyBusy, setApplyBusy] = useState(false);
  const [decryptorExportingFile, setDecryptorExportingFile] = useState<string | null>(null);
  const busy = snapshotOperation !== "idle" || previewBusy || applyBusy;

  const handlePreviewRestore = async (fileName: string, passphrase?: string) => {
    setPreviewBusy(true);
    try {
      const res = await env.backend.call("webdav.previewRestore", {
        fileName,
        passphrase: passphrase?.trim() || undefined,
      });
      setRestorePreview(res);
      if (!passphrase) {
        setRestoreMode("merge");
        setCustomDecryptPwd("");
        setUseCustomDecryptPwd(false);
      }
      if (res.decryptError) showMoteHaloToast(res.decryptError);
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("settings:webdav.toastPreviewFailed"));
    } finally {
      setPreviewBusy(false);
    }
  };

  const handlePreviewLatest = async () => {
    if (busy) return;
    setPreviewLatestLoading(true);
    try {
      const res = await queryClient.fetchQuery({
        queryKey: WEBDAV_LIST_BACKUPS_KEY,
        queryFn: () => env.backend.call("webdav.listBackups", {}),
        staleTime: 0,
      });
      const items = (res.items as WebdavBackupItem[]) ?? [];
      if (items.length === 0) {
        showMoteHaloToast(t("settings:webdav.toastNoRemoteSnapshot"));
        return;
      }
      await handlePreviewRestore(items[0].fileName);
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("settings:webdav.toastLatestFailed"));
    } finally {
      setPreviewLatestLoading(false);
    }
  };

  const handleApplyRestore = async () => {
    if (!restorePreview || applyBusy) return;
    const usingVault = restorePreview.unlocked && restorePreview.autoUnlockedVault && !useCustomDecryptPwd;
    const effectivePwd = usingVault ? undefined : customDecryptPwd.trim();
    if (!usingVault && !effectivePwd) {
      showMoteHaloToast(t("settings:webdav.toastNeedDecryptPass"));
      return;
    }
    setApplyBusy(true);
    try {
      const res = await env.backend.call("webdav.applyRestore", {
        fileName: restorePreview.fileName,
        mode: restoreMode,
        passphrase: effectivePwd,
      });
      setRestorePreview(null);
      setCustomDecryptPwd("");
      setUseCustomDecryptPwd(false);
      await loadSnapshot();
      await onRestored?.();
      showMoteHaloToast(
        t("settings:webdav.toastRestoreDone", {
          mode: res.mode === "replace" ? t("settings:webdav.modeReplace") : t("settings:webdav.modeMerge"),
          added: res.diff.totalAdded,
          updated: res.diff.totalUpdated,
        }),
      );
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("settings:webdav.toastRestoreFailed"));
    } finally {
      setApplyBusy(false);
    }
  };

  const handleDeleteBackup = async (item: WebdavBackupItem) => {
    if (busy) return;
    if (confirmDeleteFile !== item.fileName) { setConfirmDeleteFile(item.fileName); return; }
    setConfirmDeleteFile(null);
    try {
      await env.backend.call("webdav.deleteBackup", { fileName: item.fileName });
      queryClient.setQueryData<{ items: unknown[] }>(WEBDAV_LIST_BACKUPS_KEY, (prev) => ({
        items: ((prev?.items as WebdavBackupItem[]) ?? []).filter((x) => x.fileName !== item.fileName),
      }));
      showMoteHaloToast(t("settings:webdav.toastDeleted", { file: item.fileName }));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("settings:webdav.toastDeleteFailed"));
    }
  };

  const handleExportDecryptor = async (fileName: string) => {
    if (decryptorExportingFile) return;
    setDecryptorExportingFile(fileName);
    try {
      const res = await env.backend.call("webdav.exportDecryptor", { fileName });
      showMoteHaloToast(t("settings:webdav.toastDecryptorExported", { path: res.htmlPath }));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("settings:webdav.toastDecryptorFailed"));
    } finally {
      setDecryptorExportingFile(null);
    }
  };

  return {
    busy, previewLatestLoading, confirmDeleteFile, setConfirmDeleteFile,
    restorePreview, setRestorePreview, restoreMode, setRestoreMode,
    customDecryptPwd, setCustomDecryptPwd, useCustomDecryptPwd, setUseCustomDecryptPwd,
    previewBusy, applyBusy, decryptorExportingFile,
    handlePreviewLatest, handlePreviewRestore, handleApplyRestore,
    handleDeleteBackup, handleExportDecryptor,
  };
}

function buildWebdavSyncActions(args: {
  readonly env: ReturnType<typeof useAppEnvironment>;
  readonly queryClient: ReturnType<typeof useQueryClient>;
  readonly draft: ReturnType<typeof useWebdavDraftConfig>;
  readonly busy: boolean;
  readonly showBackups: boolean;
  readonly setShowBackups: (next: boolean) => void;
  readonly handleRefreshList: () => Promise<void>;
}) {
  const { env, queryClient, draft, busy, showBackups, setShowBackups, handleRefreshList } = args;

  const handleToggleEnabled = async (next: boolean) => {
    draft.setEnabled(next);
    try {
      await persistWebdavToggleWithFallback(draft.persistConfig, draft.snapshot.config, { enabled: next }, !next);
      showMoteHaloToast(next ? t("settings:webdav.toastEnabled") : t("settings:webdav.toastDisabled"));
    } catch (err) {
      draft.setEnabled(!next);
      showMoteHaloToast(err instanceof Error ? err.message : t("settings:webdav.toastToggleFailed"));
    }
  };

  const handleToggleAutoSync = async (next: boolean) => {
    if (next && !draft.snapshot.config.hasSyncPassphrase && !draft.syncPassDraft.trim()) {
      showMoteHaloToast(t("settings:webdav.toastAutoNeedPass"));
      return;
    }
    draft.setAutoSync(next);
    try {
      await persistWebdavToggleWithFallback(draft.persistConfig, draft.snapshot.config, { autoSync: next }, !next);
      showMoteHaloToast(next ? t("settings:webdav.toastAutoEnabled") : t("settings:webdav.toastAutoDisabled"));
    } catch (err) {
      draft.setAutoSync(!next);
      showMoteHaloToast(err instanceof Error ? err.message : t("settings:webdav.toastAutoFailed"));
    }
  };

  const handleToggleBackups = () => {
    const next = !showBackups;
    setShowBackups(next);
    if (next && draft.url.trim() && !busy) {
      void queryClient.invalidateQueries({ queryKey: WEBDAV_LIST_BACKUPS_KEY });
    }
  };

  const handleSaveAndTest = async () => {
    if (busy) return;
    try {
      const candidate = draft.buildDraftPayload({ enabled: true });
      const res = await env.backend.call("webdav.testConnection", candidate);
      await draft.persistConfig({ enabled: true, remoteDir: res.remoteDir || candidate.remoteDir });
      showMoteHaloToast(res.message || t("settings:webdav.toastTestOk"));
      if (showBackups) void handleRefreshList();
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("settings:webdav.toastTestFailed"));
    }
  };

  const handleUploadNow = async (force = false) => {
    if (busy) return;
    if (!draft.snapshot.config.hasSyncPassphrase && !draft.syncPassDraft.trim()) {
      showMoteHaloToast(t("settings:webdav.toastUploadNeedPass"));
      return;
    }
    try {
      const candidate = draft.buildDraftPayload({ enabled: true });
      const testRes = await env.backend.call("webdav.testConnection", candidate);
      const saved = await draft.persistConfig({ enabled: true, remoteDir: testRes.remoteDir || candidate.remoteDir });
      if (!saved.config.hasSyncPassphrase) {
        showMoteHaloToast(t("settings:webdav.toastUploadNeedPass"));
        return;
      }
      const res = await env.backend.call("webdav.uploadNow", { force });
      await draft.loadSnapshot();
      showMoteHaloToast(res.message);
      if (!res.skipped) {
        setShowBackups(true);
        void queryClient.invalidateQueries({ queryKey: WEBDAV_LIST_BACKUPS_KEY });
      }
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("settings:webdav.toastUploadFailed"));
    }
  };

  const handleDismissNotice = async () => {
    try {
      const raw = await env.backend.call("webdav.dismissNotice", {});
      draft.syncDraftFromSnapshot(normalizeWebdavSnapshot(raw), false);
    } catch {
      // ignore
    }
  };

  return {
    handleToggleEnabled,
    handleToggleAutoSync,
    handleToggleBackups,
    handleSaveAndTest,
    handleUploadNow,
    handleDismissNotice,
  };
}

export function useWebdavController(options: UseWebdavControllerOptions = {}) {
  const env = useAppEnvironment();
  const queryClient = useQueryClient();
  const draft = useWebdavDraftConfig(env);
  const [showBackups, setShowBackups] = useTraceBool(OperationTraceKeys.settingsWebdavShowBackups);

  const backupsQuery = useRpcQuery("webdav.listBackups", {}, {
    queryKey: WEBDAV_LIST_BACKUPS_KEY,
    enabled: showBackups && Boolean(draft.url.trim()),
    staleTime: 5_000,
    select: (res) => (res.items as WebdavBackupItem[]) ?? [],
  });
  const backups = backupsQuery.data ?? EMPTY_WEBDAV_BACKUPS;

  const restore = useWebdavRestoreAndBackupActions({
    env,
    queryClient,
    snapshotOperation: draft.snapshot.operation,
    persistConfig: draft.persistConfig,
    loadSnapshot: draft.loadSnapshot,
    onRestored: options.onRestored,
  });

  const handleRefreshList = useCallback(async () => {
    const res = await backupsQuery.refetch();
    if (res.error) {
      showMoteHaloToast(res.error instanceof Error ? res.error.message : t("settings:webdav.toastListFailed"));
    }
  }, [backupsQuery]);

  const syncActions = buildWebdavSyncActions({
    env,
    queryClient,
    draft,
    busy: restore.busy,
    showBackups,
    setShowBackups,
    handleRefreshList,
  });

  return {
    snapshot: draft.snapshot,
    busy: restore.busy,
    enabled: draft.enabled,
    autoSync: draft.autoSync,
    url: draft.url,
    setUrl: draft.setUrl,
    username: draft.username,
    setUsername: draft.setUsername,
    passwordDraft: draft.passwordDraft,
    setPasswordDraft: draft.setPasswordDraft,
    syncPassDraft: draft.syncPassDraft,
    setSyncPassDraft: draft.setSyncPassDraft,
    remoteDir: draft.remoteDir,
    setRemoteDir: draft.setRemoteDir,
    retentionDays: draft.retentionDays,
    setRetentionDays: draft.setRetentionDays,
    applyPreset: draft.applyPreset,
    showBackups,
    backups,
    listLoading: backupsQuery.isFetching || restore.previewLatestLoading,
    confirmDeleteFile: restore.confirmDeleteFile,
    setConfirmDeleteFile: restore.setConfirmDeleteFile,
    restorePreview: restore.restorePreview,
    setRestorePreview: restore.setRestorePreview,
    restoreMode: restore.restoreMode,
    setRestoreMode: restore.setRestoreMode,
    customDecryptPwd: restore.customDecryptPwd,
    setCustomDecryptPwd: restore.setCustomDecryptPwd,
    useCustomDecryptPwd: restore.useCustomDecryptPwd,
    setUseCustomDecryptPwd: restore.setUseCustomDecryptPwd,
    previewBusy: restore.previewBusy,
    applyBusy: restore.applyBusy,
    decryptorExportingFile: restore.decryptorExportingFile,
    persistConfig: draft.persistConfig,
    handleRefreshList,
    handlePreviewLatest: restore.handlePreviewLatest,
    handlePreviewRestore: restore.handlePreviewRestore,
    handleApplyRestore: restore.handleApplyRestore,
    handleDeleteBackup: restore.handleDeleteBackup,
    handleExportDecryptor: restore.handleExportDecryptor,
    ...syncActions,
  };
}
