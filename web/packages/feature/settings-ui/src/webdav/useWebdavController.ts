import { useCallback, useEffect, useRef, useState } from "react";
import {
  MoteQueryKeys,
  useAppEnvironment,
  useQueryClient,
  useRpcQuery,
  useTraceBool,
  useTraceState,
} from "@mote/app-desktop-ipc";
import { OperationTraceKeys } from "@mote/core-persistence";
import {
  DefaultWebdavStatusSnapshot,
  normalizeWebdavSnapshot,
  type WebdavBackupItem,
  type WebdavRestorePreviewResult,
  type WebdavStatusSnapshot,
} from "@mote/domain";
import { showMoteToast } from "@mote/core-design-system";

export interface UseWebdavControllerOptions {
  readonly onRestored?: () => Promise<void> | void;
}

const EMPTY_WEBDAV_BACKUPS: readonly WebdavBackupItem[] = [];
const WEBDAV_LIST_BACKUPS_KEY = MoteQueryKeys.rpc("webdav.listBackups", {});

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
    remoteDir: (overrides?.remoteDir ?? draft.remoteDir).trim() || "MoteBackups",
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

export function useWebdavController(options: UseWebdavControllerOptions = {}) {
  const env = useAppEnvironment();
  const queryClient = useQueryClient();
  const [snapshot, setSnapshot] = useState<WebdavStatusSnapshot>(DefaultWebdavStatusSnapshot);

  // 本地输入草稿态（防 SSE 广播覆盖用户正在输入的文本）
  const [enabled, setEnabled] = useState(false);
  const [autoSync, setAutoSync] = useState(false);
  const [url, setUrl] = useState("");
  const [username, setUsername] = useState("");
  const [passwordDraft, setPasswordDraft] = useState("");
  const [syncPassDraft, setSyncPassDraft] = useState("");
  const [remoteDir, setRemoteDir] = useState("MoteBackups");
  const [retentionDays, setRetentionDays] = useState(30);

  const [showBackups, setShowBackups] = useTraceBool(OperationTraceKeys.settingsWebdavShowBackups);
  const [previewLatestLoading, setPreviewLatestLoading] = useState(false);
  const [confirmDeleteFile, setConfirmDeleteFile] = useState<string | null>(null);

  const backupsQuery = useRpcQuery("webdav.listBackups", {}, {
    queryKey: WEBDAV_LIST_BACKUPS_KEY,
    enabled: showBackups && Boolean(url.trim()),
    staleTime: 5_000,
    select: (res) => (res.items as WebdavBackupItem[]) ?? [],
  });
  const backups = backupsQuery.data ?? EMPTY_WEBDAV_BACKUPS;
  const listLoading = backupsQuery.isFetching || previewLatestLoading;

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

  const hydratedRef = useRef(false);
  const dirtyTextRef = useRef(false);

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

  const persistConfig = useCallback(
    async (overrides?: WebdavConfigOverrides): Promise<WebdavStatusSnapshot> => {
      const nextPayload = buildWebdavConfigPayload(
        { enabled, autoSync, url, username, passwordDraft, syncPassDraft, remoteDir, retentionDays },
        overrides,
      );
      const raw = await env.backend.call("webdav.updateConfig", nextPayload);
      const norm = normalizeWebdavSnapshot(raw);
      dirtyTextRef.current = false;
      syncDraftFromSnapshot(norm, true);
      if (nextPayload.password) setPasswordDraft("");
      if (nextPayload.syncPassphrase) setSyncPassDraft("");
      return norm;
    },
    [autoSync, enabled, env, passwordDraft, remoteDir, retentionDays, syncDraftFromSnapshot, syncPassDraft, url, username],
  );

  const busy = snapshot.operation !== "idle" || previewBusy || applyBusy;

  const handleToggleEnabled = async (next: boolean) => {
    setEnabled(next);
    try {
      await persistWebdavToggleWithFallback(persistConfig, snapshot.config, { enabled: next }, !next);
      showMoteToast(next ? "已启用 WebDAV 云端同步" : "已停用 WebDAV 云端同步");
    } catch (err) {
      setEnabled(!next);
      showMoteToast(err instanceof Error ? err.message : "保存 WebDAV 开关失败");
    }
  };

  const handleToggleAutoSync = async (next: boolean) => {
    if (next && !snapshot.config.hasSyncPassphrase && !syncPassDraft.trim()) {
      showMoteToast("请先设置「同步加密主密码」后再开启 24 小时自动备份");
      return;
    }
    setAutoSync(next);
    try {
      await persistWebdavToggleWithFallback(persistConfig, snapshot.config, { autoSync: next }, !next);
      showMoteToast(next ? "已开启 24 小时后台静默加密备份" : "已关闭 24 小时自动备份");
    } catch (err) {
      setAutoSync(!next);
      showMoteToast(err instanceof Error ? err.message : "更新自动备份策略失败");
    }
  };

  const handleRefreshList = useCallback(async () => {
    const res = await backupsQuery.refetch();
    if (res.error) {
      showMoteToast(res.error instanceof Error ? res.error.message : "拉取远端快照列表失败");
    }
  }, [backupsQuery]);

  const handleToggleBackups = () => {
    const next = !showBackups;
    setShowBackups(next);
    if (next && url.trim() && !busy) {
      void queryClient.invalidateQueries({ queryKey: WEBDAV_LIST_BACKUPS_KEY });
    }
  };

  const handleSaveAndTest = async () => {
    if (busy) return;
    try {
      await persistConfig({ enabled: true });
      const res = await env.backend.call("webdav.testConnection", {});
      await loadSnapshot();
      showMoteToast(res.message || "WebDAV 连接校验成功");
      if (showBackups) {
        void handleRefreshList();
      }
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "连接测试失败");
    }
  };

  const handleUploadNow = async (force = false) => {
    if (busy) return;
    if (!snapshot.config.hasSyncPassphrase && !syncPassDraft.trim()) {
      showMoteToast("请先设置「同步加密主密码」后再执行云端上传（Mote 严禁明文凭据上云）");
      return;
    }
    try {
      const saved = await persistConfig({ enabled: true });
      if (!saved.config.hasSyncPassphrase) {
        showMoteToast("请先设置「同步加密主密码」后再执行云端上传（Mote 严禁明文凭据上云）");
        return;
      }
      const res = await env.backend.call("webdav.uploadNow", { force });
      await loadSnapshot();
      showMoteToast(res.message);
      if (!res.skipped) {
        setShowBackups(true);
        void queryClient.invalidateQueries({ queryKey: WEBDAV_LIST_BACKUPS_KEY });
      }
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "云端加密上传失败");
    }
  };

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
      if (res.decryptError) {
        showMoteToast(res.decryptError);
      }
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "拉取快照预览失败");
    } finally {
      setPreviewBusy(false);
    }
  };

  const handlePreviewLatest = async () => {
    if (busy) return;
    setPreviewLatestLoading(true);
    try {
      await persistConfig({ enabled: true });
      const res = await queryClient.fetchQuery({
        queryKey: WEBDAV_LIST_BACKUPS_KEY,
        queryFn: () => env.backend.call("webdav.listBackups", {}),
        staleTime: 0,
      });
      const items = (res.items as WebdavBackupItem[]) ?? [];
      if (items.length === 0) {
        showMoteToast("远端目录中暂无可恢复的加密快照");
        return;
      }
      await handlePreviewRestore(items[0].fileName);
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "获取最新快照失败");
    } finally {
      setPreviewLatestLoading(false);
    }
  };

  const handleApplyRestore = async () => {
    if (!restorePreview || applyBusy) return;
    const usingVault = restorePreview.unlocked && restorePreview.autoUnlockedVault && !useCustomDecryptPwd;
    const effectivePwd = usingVault ? undefined : customDecryptPwd.trim();
    if (!usingVault && !effectivePwd) {
      showMoteToast("请先输入该快照的同步加密主密码并解密预览");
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
      await options.onRestored?.();
      showMoteToast(
        `已${res.mode === "replace" ? "覆盖" : "合并"}恢复：新增 ${res.diff.totalAdded} · 更新 ${res.diff.totalUpdated}`,
      );
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "云端恢复失败");
    } finally {
      setApplyBusy(false);
    }
  };

  const handleDeleteBackup = async (item: WebdavBackupItem) => {
    if (busy) return;
    if (confirmDeleteFile !== item.fileName) {
      setConfirmDeleteFile(item.fileName);
      return;
    }
    setConfirmDeleteFile(null);
    try {
      await env.backend.call("webdav.deleteBackup", { fileName: item.fileName });
      queryClient.setQueryData<{ items: unknown[] }>(WEBDAV_LIST_BACKUPS_KEY, (prev) => ({
        items: ((prev?.items as WebdavBackupItem[]) ?? []).filter(
          (x) => x.fileName !== item.fileName,
        ),
      }));
      showMoteToast(`已删除云端快照：${item.fileName}`);
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "删除远端快照失败");
    }
  };

  const handleExportDecryptor = async (fileName: string) => {
    if (decryptorExportingFile) return;
    setDecryptorExportingFile(fileName);
    try {
      const res = await env.backend.call("webdav.exportDecryptor", { fileName });
      showMoteToast(`已生成离线单文件解密器：${res.htmlPath}`);
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "导出离线解密器失败");
    } finally {
      setDecryptorExportingFile(null);
    }
  };

  const handleDismissNotice = async () => {
    try {
      const raw = await env.backend.call("webdav.dismissNotice", {});
      syncDraftFromSnapshot(normalizeWebdavSnapshot(raw), false);
    } catch {
      // ignore
    }
  };

  const markDirty = () => {
    dirtyTextRef.current = true;
  };

  return {
    snapshot,
    busy,
    enabled,
    autoSync,
    url,
    setUrl: (v: string) => {
      markDirty();
      setUrl(v);
    },
    username,
    setUsername: (v: string) => {
      markDirty();
      setUsername(v);
    },
    passwordDraft,
    setPasswordDraft,
    syncPassDraft,
    setSyncPassDraft,
    remoteDir,
    setRemoteDir: (v: string) => {
      markDirty();
      setRemoteDir(v);
    },
    retentionDays,
    setRetentionDays: (v: number) => {
      markDirty();
      setRetentionDays(v);
    },
    applyPreset: (presetUrl: string, presetDir: string) => {
      markDirty();
      setUrl(presetUrl);
      if (!remoteDir.trim() || remoteDir === "MoteBackups") {
        setRemoteDir(presetDir);
      }
    },
    showBackups,
    backups,
    listLoading,
    confirmDeleteFile,
    setConfirmDeleteFile,
    restorePreview,
    setRestorePreview,
    restoreMode,
    setRestoreMode,
    customDecryptPwd,
    setCustomDecryptPwd,
    useCustomDecryptPwd,
    setUseCustomDecryptPwd,
    previewBusy,
    applyBusy,
    decryptorExportingFile,
    persistConfig,
    handleToggleEnabled,
    handleToggleAutoSync,
    handleSaveAndTest,
    handleUploadNow,
    handlePreviewLatest,
    handlePreviewRestore,
    handleApplyRestore,
    handleToggleBackups,
    handleRefreshList,
    handleDeleteBackup,
    handleExportDecryptor,
    handleDismissNotice,
  };
}
