import React, { useEffect, useMemo, useState } from "react";
import { FileArchive, FolderInput, Globe, KeyRound } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloDialogFrame, MoteHaloSegmentedTabs, showMoteHaloToast } from "@motehalo/core-design-system";
import {
  AITraceKeys,
  PlatformBrandIcon,
  getAIPlatformPlugin,
  getAllAIPlatformPlugins,
  useAIStore,
  type ImportPreviewResult,
  type OAuthSessionView,
  type PlatformSnapshot,
} from "@motehalo/ai-sdk";
import { ImportWizardOAuthTab, ImportWizardTokenTab } from "./ImportWizardAuthTabs";
import { ImportWizardFileTab, ImportWizardLocalTab } from "./ImportWizardFileAndLocalTabs";

export type ImportWizardTab = "file" | "local" | "oauth" | "token";

export interface ImportWizardDialogProps {
  readonly open: boolean;
  readonly platform: string;
  readonly initialTab?: ImportWizardTab | string;
  readonly snapshot?: PlatformSnapshot;
  readonly onClose: () => void;
}

interface PreviewRequest {
  readonly filePaths?: string[];
  readonly fileName?: string;
  readonly fileBytesBase64?: string;
  readonly rawText?: string;
  readonly passphrase?: string;
}

async function fileToBase64(file: File): Promise<string> {
  const buf = await file.arrayBuffer();
  const bytes = new Uint8Array(buf);
  let bin = "";
  const chunk = 0x8000;
  for (let i = 0; i < bytes.length; i += chunk) {
    bin += String.fromCharCode(...bytes.subarray(i, i + chunk));
  }
  return btoa(bin);
}

function normalizeImportTab(raw?: string): ImportWizardTab {
  if (raw === "local" || raw === "oauth" || raw === "token" || raw === "file") return raw;
  return "file";
}

export const ImportWizardDialog: React.FC<ImportWizardDialogProps> = ({
  open,
  platform: initialPlatform,
  initialTab,
  onClose,
}) => {
  const env = useAppEnvironment();
  const overview = useAIStore((s) => s.overview);
  const platformsMap = useAIStore((s) => s.platforms);
  const importingPlatform = useAIStore((s) => s.importingPlatform);
  const importLocal = useAIStore((s) => s.importLocal);
  const importAllLocal = useAIStore((s) => s.importAllLocal);
  const importTokens = useAIStore((s) => s.importTokens);
  const startOAuth = useAIStore((s) => s.startOAuth);
  const submitOAuthCallback = useAIStore((s) => s.submitOAuthCallback);
  const cancelOAuth = useAIStore((s) => s.cancelOAuth);
  const loadOverview = useAIStore((s) => s.loadOverview);
  const loadPlatform = useAIStore((s) => s.loadPlatform);

  const plugins = getAllAIPlatformPlugins();
  const rawCatalogIds =
    overview?.catalog && overview.catalog.length > 0
      ? overview.catalog.map((c) => c.id)
      : plugins.map((p) => p.id);
  const catalogKey = rawCatalogIds.join(",");
  const catalogIds = useMemo(() => (catalogKey ? catalogKey.split(",") : []), [catalogKey]);

  const [platform, setPlatform] = useState<string>(initialPlatform || catalogIds[0] || "");
  const [tab, setTabState] = useState<ImportWizardTab>(() =>
    initialTab
      ? normalizeImportTab(initialTab)
      : normalizeImportTab(env.traceManager?.get(AITraceKeys.aiImportDialogActiveTab)),
  );
  const setTab = (next: ImportWizardTab) => {
    setTabState(next);
    env.traceManager?.set(AITraceKeys.aiImportDialogActiveTab, next);
  };
  const [partitionKey, setPartitionKey] = useState("");
  const [preview, setPreview] = useState<ImportPreviewResult | null>(null);
  const [pendingParams, setPendingParams] = useState<PreviewRequest | null>(null);
  const [passphrase, setPassphrase] = useState("");
  const [previewError, setPreviewError] = useState("");
  const [selectedPlatforms, setSelectedPlatforms] = useState<Record<string, boolean>>({});
  const [importGroups, setImportGroups] = useState(true);
  const [refreshAfter, setRefreshAfter] = useState(true);
  const [parsing, setParsing] = useState(false);
  const [committing, setCommitting] = useState(false);
  const [importingAllLocal, setImportingAllLocal] = useState(false);
  const [localSession, setLocalSession] = useState<OAuthSessionView | null>(null);

  useEffect(() => {
    if (!open) return;
    setPlatform(initialPlatform || catalogIds[0] || "");
    setTabState(
      initialTab
        ? normalizeImportTab(initialTab)
        : normalizeImportTab(env.traceManager?.get(AITraceKeys.aiImportDialogActiveTab)),
    );
    setPartitionKey("");
    setPreview(null);
    setPendingParams(null);
    setPassphrase("");
    setPreviewError("");
    setSelectedPlatforms({});
    setImportGroups(true);
    setRefreshAfter(true);
    setLocalSession(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, initialPlatform, initialTab]);

  useEffect(() => {
    if (!open || platform) return;
    if (catalogIds[0]) setPlatform(catalogIds[0]);
  }, [open, platform, catalogIds]);

  const runPreview = async (params: PreviewRequest) => {
    setParsing(true);
    setPreviewError("");
    try {
      const rawRes = await env.backend.call("ai.previewImport", {
        filePaths: params.filePaths,
        fileName: params.fileName,
        fileBytesBase64: params.fileBytesBase64,
        rawText: params.rawText,
        passphrase: params.passphrase,
      });
      const platforms = Array.isArray(rawRes?.platforms) ? rawRes.platforms : [];
      const res: ImportPreviewResult = { ...rawRes, platforms };
      setPendingParams(params);
      setPreview(res);
      const sel: Record<string, boolean> = {};
      for (const p of platforms) if (p.count > 0) sel[p.platform] = true;
      setSelectedPlatforms(sel);
    } catch (err) {
      if (!params.passphrase) setPreview(null);
      setPreviewError(err instanceof Error ? err.message : "解析导入文件失败");
    } finally {
      setParsing(false);
    }
  };

  const handlePickFiles = async (fallbackClick: () => void) => {
    try {
      const res = await env.backend.call("host.pickFiles", {
        title: "选择 cockpit-tools 或 MoteHalo 备份文件",
        extensions: ["zip", "json", "txt", "motehalo"],
      });
      if (!res || !Array.isArray(res.paths)) {
        fallbackClick();
        return;
      }
      if (res.paths.length === 0) return;
      await runPreview({ filePaths: res.paths });
    } catch {
      fallbackClick();
    }
  };

  const handleBrowserFile = async (file: File | undefined) => {
    if (!file) return;
    await runPreview({ fileName: file.name, fileBytesBase64: await fileToBase64(file) });
  };

  const handleDecryptPreview = async () => {
    if (!pendingParams || !passphrase.trim()) return;
    await runPreview({ ...pendingParams, passphrase: passphrase.trim() });
  };

  const handleCommit = async () => {
    if (!preview || !preview.previewId) return;
    const chosen = (preview.platforms ?? [])
      .filter((p) => p.count > 0 && selectedPlatforms[p.platform])
      .map((p) => p.platform);
    if (chosen.length === 0) return;
    setCommitting(true);
    try {
      const res = await env.backend.call("ai.commitImport", {
        previewId: preview.previewId,
        platforms: chosen,
        importGroups,
        refreshAfter,
      });
      await Promise.all([loadOverview(), ...chosen.map((p) => loadPlatform(p))]);
      showMoteHaloToast(
        `导入完成：新增 ${res.importedCount}，更新 ${res.updatedCount}${res.groupCount > 0 ? `，同步 ${res.groupCount} 个分组` : ""}`,
      );
      onClose();
    } catch (err) {
      setPreviewError(err instanceof Error ? err.message : "导入入库失败");
    } finally {
      setCommitting(false);
    }
  };

  const currentPlugin = getAIPlatformPlugin(platform);
  const currentLabel = currentPlugin?.displayName ?? platform;
  const currentSnap = platformsMap[platform];
  const overviewCard = overview?.platforms.find((p) => p.descriptor.id === platform);
  const clientStatus = currentSnap?.client ?? overviewCard?.client;
  const liveOAuth = currentSnap?.oauthSession ?? overview?.oauthSession;
  const activeOAuth =
    liveOAuth && liveOAuth.platform === platform
      ? liveOAuth
      : localSession && localSession.platform === platform
        ? localSession
        : undefined;
  const isImportingLocal = importingPlatform === platform;
  const chosenCount = preview
    ? (preview.platforms ?? []).reduce((sum, p) => (selectedPlatforms[p.platform] ? sum + p.count : sum), 0)
    : 0;
  const registeredNames = plugins.map((p) => p.displayName).filter(Boolean).join("、");

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={onClose}
      title="导入与添加"
      maxWidth="min(620px, 94vw)"
      fixedHeight="490px"
      scrollResetKey={tab}
      testId="ai-import-wizard-dialog"
      headerExtra={
        <MoteHaloSegmentedTabs
          variant="subtle"
          size="sm"
          value={tab}
          onChange={setTab}
          items={[
            { id: "file", label: "备份文件", icon: <FileArchive size={12} />, testId: "import-tab-file" },
            { id: "local", label: "本机读取", icon: <FolderInput size={12} />, testId: "import-tab-local" },
            { id: "oauth", label: "OAuth", icon: <Globe size={12} />, testId: "import-tab-oauth" },
            { id: "token", label: "Token / Key", icon: <KeyRound size={12} />, testId: "import-tab-token" },
          ]}
        />
      }
    >
      <div className="flex flex-col gap-3.5">
        {tab === "file" && (
          <ImportWizardFileTab
            registeredNames={registeredNames}
            preview={preview}
            passphrase={passphrase}
            previewError={previewError}
            selectedPlatforms={selectedPlatforms}
            importGroups={importGroups}
            refreshAfter={refreshAfter}
            parsing={parsing}
            committing={committing}
            chosenCount={chosenCount}
            onChangePassphrase={setPassphrase}
            onTogglePlatform={(pid, checked) => setSelectedPlatforms((prev) => ({ ...prev, [pid]: checked }))}
            onChangeImportGroups={setImportGroups}
            onChangeRefreshAfter={setRefreshAfter}
            onPickFiles={(fallback) => void handlePickFiles(fallback)}
            onBrowserFile={(f) => void handleBrowserFile(f)}
            onDecryptPreview={() => void handleDecryptPreview()}
            onCommit={() => void handleCommit()}
          />
        )}

        {(tab === "local" || tab === "oauth") && (
          <div className="grid grid-cols-2 gap-1.5 sm:grid-cols-4">
            {catalogIds.map((pid) => {
              const pPlugin = getAIPlatformPlugin(pid);
              const selected = platform === pid;
              return (
                <button
                  key={pid}
                  type="button"
                  data-testid={`add-platform-${pid}`}
                  onClick={() => {
                    setPlatform(pid);
                    setPartitionKey("");
                  }}
                  className="motehalo-focus-ring flex items-center gap-2 rounded-[10px] px-2.5 py-1.5 text-left transition-colors cursor-pointer"
                  style={{
                    backgroundColor: selected ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                    border: selected ? "1.5px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                    color: "var(--motehalo-text-primary)",
                  }}
                >
                  <span
                    className="flex h-6 w-6 shrink-0 items-center justify-center rounded-[7px]"
                    style={{
                      backgroundColor: pPlugin?.brandSoftBg ?? "var(--motehalo-accent-soft)",
                      color: pPlugin?.brandColorLight ?? "var(--motehalo-accent)",
                    }}
                  >
                    <PlatformBrandIcon platformId={pid} size={13} />
                  </span>
                  <div className="min-w-0">
                    <div className="truncate text-[11px] font-semibold">{pPlugin?.displayName ?? pid}</div>
                    {pPlugin?.shortHint && (
                      <div className="truncate text-[9px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                        {pPlugin.shortHint}
                      </div>
                    )}
                  </div>
                </button>
              );
            })}
          </div>
        )}

        {tab === "local" && (
          <ImportWizardLocalTab
            platform={platform}
            currentLabel={currentLabel}
            currentPlugin={currentPlugin}
            clientStatus={clientStatus}
            partitionKey={partitionKey}
            isImportingLocal={isImportingLocal}
            importingAllLocal={importingAllLocal}
            onChangePartitionKey={setPartitionKey}
            onImportLocal={() => {
              void importLocal(platform, partitionKey || undefined)
                .then(() => {
                  showMoteHaloToast(`已导入本机 ${currentLabel} 账号`);
                  onClose();
                })
                .catch((err) => showMoteHaloToast(err instanceof Error ? err.message : "读取本机登录态失败"));
            }}
            onImportAllLocal={() => {
              setImportingAllLocal(true);
              void importAllLocal()
                .then(async (res) => {
                  showMoteHaloToast(
                    res.importedCount > 0 ? `已一键导入 ${res.importedCount} 个本机账号` : "未检测到新的本机账号",
                  );
                  if (platform) await loadPlatform(platform);
                  if (res.importedCount > 0) onClose();
                })
                .catch((err) => showMoteHaloToast(err instanceof Error ? err.message : "一键导入失败"))
                .finally(() => setImportingAllLocal(false));
            }}
            onClose={onClose}
          />
        )}

        {tab === "oauth" && (
          <ImportWizardOAuthTab
            open={open}
            platform={platform}
            partitionKey={partitionKey}
            onChangePartitionKey={setPartitionKey}
            activeOAuth={activeOAuth}
            onStartOAuth={async (p, mode, extra, options) => {
              try {
                const sess = await startOAuth(p, { mode, extra });
                setLocalSession(sess);
                if (
                  options?.autoOpenBrowser !== false &&
                  sess.authUrl &&
                  !sess.builtinWindow &&
                  sess.mode !== "qr" &&
                  !sess.authUrl.startsWith("data:image/")
                ) {
                  await env.backend.call("host.openExternal", { url: sess.authUrl }).catch(() => {});
                }
                return sess;
              } catch (err) {
                showMoteHaloToast(err instanceof Error ? err.message : "启动 OAuth 授权失败");
                return null;
              }
            }}
            onSubmitOAuthCallback={async (p, loginId, callbackUrl) => {
              try {
                await submitOAuthCallback(p, loginId, callbackUrl);
                await loadPlatform(p);
                showMoteHaloToast("授权回调提交成功");
                return true;
              } catch (err) {
                showMoteHaloToast(err instanceof Error ? err.message : "回调解析失败");
                return false;
              }
            }}
            onCancelOAuth={async (loginId) => {
              await cancelOAuth(loginId);
              setLocalSession(null);
            }}
            onOpenExternal={(url) => void env.backend.call("host.openExternal", { url }).catch(() => {})}
            onCopyText={(text, lbl) => {
              void env.backend
                .call("host.writeClipboard", { text })
                .then(() => showMoteHaloToast(`已复制${lbl || ""}`))
                .catch(() => showMoteHaloToast("复制失败"));
            }}
            onClose={onClose}
          />
        )}

        {tab === "token" && (
          <ImportWizardTokenTab
            open={open}
            platform={platform}
            catalogIds={catalogIds}
            partitionKey={partitionKey}
            onChangePartitionKey={setPartitionKey}
            onImportTokens={(p, raw, opts) =>
              importTokens(p, raw, {
                partitionKey: opts?.partitionKey,
                passphrase: opts?.passphrase,
                forcePlatform: opts?.forcePlatform,
                refreshAfter: true,
              })
            }
            onClose={onClose}
          />
        )}
      </div>
    </MoteHaloDialogFrame>
  );
};
