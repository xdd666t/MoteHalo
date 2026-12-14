import React, { useEffect, useMemo, useRef, useState } from "react";
import {
  CheckCircle2,
  FileArchive,
  FolderInput,
  Globe,
  KeyRound,
  Loader2,
  Lock,
  Upload,
} from "lucide-react";
import { useAppEnvironment } from "@mote/app-desktop-ipc";
import {
  MoteBadge,
  MoteButton,
  MoteDialogFrame,
  MoteInlineFeedback,
  MoteInput,
  MoteSegmentedTabs,
  showMoteToast,
} from "@mote/core-design-system";
import {
  AITraceKeys,
  PlatformBrandIcon,
  getAIPlatformPlugin,
  getAllAIPlatformPlugins,
  useAIStore,
  type ImportCommitResult,
  type ImportPreviewResult,
  type OAuthSessionView,
  type PlatformSnapshot,
} from "@mote/ai-sdk";
import { ImportWizardOAuthTab, ImportWizardTokenTab } from "./ImportWizardAuthTabs";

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
  const [dragActive, setDragActive] = useState(false);
  const [localSession, setLocalSession] = useState<OAuthSessionView | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);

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
    // 仅在弹窗打开或外部显式切换目标平台/初始页签时重置表单，
    // 严禁依赖 catalogIds / overview，避免后台刷新配额推送 overview 时把预览结果与主密码输入框清空。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, initialPlatform, initialTab]);

  useEffect(() => {
    if (!open || platform) return;
    if (catalogIds[0]) {
      setPlatform(catalogIds[0]);
    }
  }, [open, platform, catalogIds]);

  const runPreview = async (params: PreviewRequest) => {
    setParsing(true);
    setPreviewError("");
    try {
      const rawRes = (await env.backend.call("ai.previewImport", {
        filePaths: params.filePaths,
        fileName: params.fileName,
        fileBytesBase64: params.fileBytesBase64,
        rawText: params.rawText,
        passphrase: params.passphrase,
      })) as unknown as ImportPreviewResult;
      const platforms = Array.isArray(rawRes?.platforms) ? rawRes.platforms : [];
      const res: ImportPreviewResult = { ...rawRes, platforms };
      setPendingParams(params);
      setPreview(res);
      const sel: Record<string, boolean> = {};
      for (const p of platforms) {
        if (p.count > 0) sel[p.platform] = true;
      }
      setSelectedPlatforms(sel);
    } catch (err) {
      if (!params.passphrase) {
        setPreview(null);
      }
      setPreviewError(err instanceof Error ? err.message : "解析导入文件失败");
    } finally {
      setParsing(false);
    }
  };

  const handlePickFiles = async () => {
    try {
      const res = await env.backend.call("host.pickFiles", {
        title: "选择 cockpit-tools 或 Mote 备份文件",
        extensions: ["zip", "json", "txt", "mote"],
      });
      if (!res || !Array.isArray(res.paths)) {
        fileInputRef.current?.click();
        return;
      }
      if (res.paths.length === 0) return;
      await runPreview({ filePaths: res.paths });
    } catch {
      fileInputRef.current?.click();
    }
  };

  const handleBrowserFile = async (file: File | undefined) => {
    if (!file) return;
    const b64 = await fileToBase64(file);
    await runPreview({ fileName: file.name, fileBytesBase64: b64 });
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
      const res = (await env.backend.call("ai.commitImport", {
        previewId: preview.previewId,
        platforms: chosen,
        importGroups,
        refreshAfter,
      })) as unknown as ImportCommitResult;
      await Promise.all([loadOverview(), ...chosen.map((p) => loadPlatform(p))]);
      showMoteToast(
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
  const registeredNames = plugins
    .map((p) => p.displayName)
    .filter(Boolean)
    .join("、");

  return (
    <MoteDialogFrame
      open={open}
      onClose={onClose}
      title="导入与添加"
      maxWidth="min(620px, 94vw)"
      fixedHeight="490px"
      scrollResetKey={tab}
      testId="ai-import-wizard-dialog"
      headerExtra={
        <MoteSegmentedTabs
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

        {/* Tab 1: 文件导入向导（预览 -> 无损落库 -> 后台同步） */}
        {tab === "file" && (
          <div className="flex flex-col gap-3">
            <div
              data-testid="import-dropzone"
              onDragOver={(e) => {
                e.preventDefault();
                setDragActive(true);
              }}
              onDragLeave={() => setDragActive(false)}
              onDrop={(e) => {
                e.preventDefault();
                setDragActive(false);
                void handleBrowserFile(e.dataTransfer.files[0]);
              }}
              className={`flex flex-col items-center justify-center gap-2 rounded-[12px] px-4 text-center transition-all duration-200 ${
                preview ? "py-4" : "py-9"
              }`}
              style={{
                backgroundColor: dragActive ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
                border: dragActive ? "1.5px dashed var(--mote-accent)" : "1.5px dashed var(--mote-border-strong)",
              }}
            >
              <Upload size={20} style={{ color: "var(--mote-accent)" }} />
              <div className="text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                拖拽 cockpit-tools 备份 (.zip / .json) 或 Mote 加密备份到此处
              </div>
              <div className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                全面兼容 {registeredNames || "全部已注册 AI 平台"} 全量备份并保留分组与标签
              </div>
              <div className="flex flex-wrap items-center justify-center gap-2 pt-1">
                <MoteButton
                  size="sm"
                  variant="primary"
                  data-testid="import-pick-file-btn"
                  disabled={parsing}
                  onClick={() => void handlePickFiles()}
                >
                  {parsing ? "解析中..." : "选择备份文件"}
                </MoteButton>
                <input
                  ref={fileInputRef}
                  data-testid="import-file-input"
                  type="file"
                  accept=".zip,.json,.txt,.mote"
                  className="hidden"
                  onChange={(e) => {
                    const f = e.target.files?.[0];
                    e.target.value = "";
                    void handleBrowserFile(f);
                  }}
                />
              </div>
            </div>

            {preview?.needsPassphrase && (
              <div
                className="flex flex-col gap-2 rounded-[11px] p-3.5"
                style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
              >
                <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                  <Lock size={13} style={{ color: "var(--mote-accent)" }} />
                  检测到口令加密备份（{preview.sourceLabel}），请输入主密码解密预览
                </div>
                <div className="flex items-center gap-2">
                  <MoteInput
                    data-testid="import-passphrase-input"
                    type="password"
                    value={passphrase}
                    onChange={(e) => setPassphrase(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" && !parsing && passphrase.trim()) {
                        e.preventDefault();
                        void handleDecryptPreview();
                      }
                    }}
                    placeholder="输入导出时设置的主密码"
                  />
                  <MoteButton
                    data-testid="import-decrypt-btn"
                    variant="primary"
                    disabled={parsing || !passphrase.trim()}
                    onClick={() => void handleDecryptPreview()}
                  >
                    解密预览
                  </MoteButton>
                </div>
              </div>
            )}

            {preview && !preview.needsPassphrase && (
              <div
                data-testid="import-preview-card"
                className="flex flex-col gap-3 rounded-[12px] p-3.5"
                style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
              >
                <div className="flex items-center justify-between gap-2 text-xs">
                  <div className="min-w-0">
                    <span className="font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                      {preview.sourceLabel}
                    </span>
                    <span className="ml-2 font-mono text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                      {preview.detectedFormat}
                    </span>
                  </div>
                  <MoteBadge tone="accent">共 {preview.totalAccounts} 账号</MoteBadge>
                </div>

                <div className="grid grid-cols-3 gap-2">
                  {(preview.platforms ?? []).map((p) => {
                    const pPlugin = getAIPlatformPlugin(p.platform);
                    const checked = Boolean(selectedPlatforms[p.platform]);
                    return (
                      <label
                        key={p.platform}
                        title={p.samples && p.samples.length > 0 ? p.samples.join(", ") : undefined}
                        className="flex cursor-pointer flex-col gap-1 rounded-[10px] p-2.5 text-xs"
                        style={{
                          backgroundColor: "var(--mote-surface)",
                          border: checked && p.count > 0 ? "1.5px solid var(--mote-accent)" : "1px solid var(--mote-border)",
                          opacity: p.count === 0 ? 0.55 : 1,
                        }}
                      >
                        <div className="flex items-center justify-between gap-1">
                          <span className="flex items-center gap-1.5 font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                            <PlatformBrandIcon platformId={p.platform} size={13} />
                            {pPlugin?.displayName ?? p.label ?? p.platform}
                          </span>
                          <input
                            type="checkbox"
                            disabled={p.count === 0}
                            checked={checked && p.count > 0}
                            onChange={(e) => setSelectedPlatforms((prev) => ({ ...prev, [p.platform]: e.target.checked }))}
                            className="h-3.5 w-3.5 cursor-pointer accent-[var(--mote-accent)]"
                          />
                        </div>
                        <div className="font-mono text-[11px] tabular-nums" style={{ color: "var(--mote-text-secondary)" }}>
                          新增 {p.newCount} · 更新 {p.mergeCount}
                        </div>
                      </label>
                    );
                  })}
                </div>

                {preview.skippedPlatforms && preview.skippedPlatforms.length > 0 && (
                  <div className="rounded-[8px] px-2.5 py-1.5 text-[11px]" style={{ backgroundColor: "var(--mote-surface)", color: "var(--mote-text-secondary)" }}>
                    已按范围自动跳过非目标平台：
                    {preview.skippedPlatforms.map((s) => `${s.platform} (${s.count})`).join("、")}
                  </div>
                )}

                {preview.warnings && preview.warnings.length > 0 && (
                  <div className="rounded-[8px] px-2.5 py-1.5 text-[11px]" style={{ backgroundColor: "var(--mote-warning-soft)", color: "var(--mote-warning)" }}>
                    {preview.warnings.join("；")}
                  </div>
                )}

                <div className="flex flex-wrap items-center justify-between gap-2 pt-1 text-xs">
                  <div className="flex flex-wrap items-center gap-3" style={{ color: "var(--mote-text-secondary)" }}>
                    {preview.groupCount > 0 && (
                      <label className="inline-flex cursor-pointer items-center gap-1.5">
                        <input
                          type="checkbox"
                          checked={importGroups}
                          onChange={(e) => setImportGroups(e.target.checked)}
                          className="h-3.5 w-3.5 accent-[var(--mote-accent)]"
                        />
                        同步分组 ({preview.groupCount})
                      </label>
                    )}
                    <label className="inline-flex cursor-pointer items-center gap-1.5">
                      <input
                        type="checkbox"
                        checked={refreshAfter}
                        onChange={(e) => setRefreshAfter(e.target.checked)}
                        className="h-3.5 w-3.5 accent-[var(--mote-accent)]"
                      />
                      入库后刷新导入账号配额
                    </label>
                  </div>
                  <MoteButton
                    variant="primary"
                    data-testid="import-commit-btn"
                    disabled={committing || chosenCount === 0}
                    icon={committing ? <Loader2 size={13} className="animate-spin" /> : <CheckCircle2 size={13} />}
                    onClick={() => void handleCommit()}
                  >
                    {committing ? "正在写入..." : `确认无损入库 (${chosenCount})`}
                  </MoteButton>
                </div>
              </div>
            )}

            <MoteInlineFeedback
              message={previewError}
              tone="danger"
              testId="import-preview-error"
            />
          </div>
        )}

        {/* 平台选择条（仅本机读取 / OAuth 模式显示；Token/Key 页签自动识别平台） */}
        {(tab === "local" || tab === "oauth") && (
          <div className="grid grid-cols-2 gap-1.5 sm:grid-cols-4">
            {catalogIds.map((pid) => {
              const pPlugin = getAIPlatformPlugin(pid);
              const selected = platform === pid;
              const softBg = pPlugin?.brandSoftBg ?? "var(--mote-accent-soft)";
              const accent = pPlugin?.brandColorLight ?? "var(--mote-accent)";
              return (
                <button
                  key={pid}
                  type="button"
                  data-testid={`add-platform-${pid}`}
                  onClick={() => {
                    setPlatform(pid);
                    setPartitionKey("");
                  }}
                  className="mote-focus-ring flex items-center gap-2 rounded-[10px] px-2.5 py-1.5 text-left transition-colors cursor-pointer"
                  style={{
                    backgroundColor: selected ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
                    border: selected ? "1.5px solid var(--mote-accent)" : "1px solid var(--mote-border)",
                    color: "var(--mote-text-primary)",
                  }}
                >
                  <span
                    className="flex h-6 w-6 shrink-0 items-center justify-center rounded-[7px]"
                    style={{ backgroundColor: softBg, color: accent }}
                  >
                    <PlatformBrandIcon platformId={pid} size={13} />
                  </span>
                  <div className="min-w-0">
                    <div className="truncate text-[11px] font-semibold">{pPlugin?.displayName ?? pid}</div>
                    {pPlugin?.shortHint && (
                      <div className="truncate text-[9px]" style={{ color: "var(--mote-text-tertiary)" }}>
                        {pPlugin.shortHint}
                      </div>
                    )}
                  </div>
                </button>
              );
            })}
          </div>
        )}

        {/* Tab 2: 本机一键读取 */}
        {tab === "local" && (
          <div
            className="flex flex-col gap-3 rounded-[12px] p-4"
            style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
          >
            <div className="flex items-center justify-between gap-2">
              <span className="text-[13px] font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                本机 {currentLabel} 登录态检测
              </span>
              <MoteBadge tone={clientStatus?.detected ? "success" : "neutral"} dot>
                {clientStatus?.detected ? "已检测到凭据" : "未检测到"}
              </MoteBadge>
            </div>
            {currentPlugin?.renderImportLocalExtras?.({
              platform,
              partitionKey,
              onChangePartitionKey: setPartitionKey,
              onDone: onClose,
            })}
            <div
              className="rounded-[9px] px-3 py-2 font-mono text-[11px] break-all"
              style={{ backgroundColor: "var(--mote-surface)", color: "var(--mote-text-secondary)" }}
            >
              {clientStatus?.credentialPath || "自动探测默认客户端凭据位置"}
            </div>
            <p className="text-xs leading-5" style={{ color: "var(--mote-text-secondary)" }}>
              {currentPlugin?.localImportDesc ??
                `自动读取本机已安装的 ${currentLabel} 登录态并安全纳入 Mote 托管，不会影响原有客户端运行状态。`}
            </p>
            <div className="flex flex-wrap items-center gap-2.5 pt-1">
              <MoteButton
                variant="primary"
                className="min-w-[232px]"
                disabled={isImportingLocal || importingAllLocal}
                icon={isImportingLocal ? <Loader2 size={14} className="animate-spin" /> : <FolderInput size={14} />}
                onClick={async () => {
                  try {
                    await importLocal(platform, partitionKey || undefined);
                    showMoteToast(`已导入本机 ${currentLabel} 账号`);
                    onClose();
                  } catch (err) {
                    showMoteToast(err instanceof Error ? err.message : "读取本机登录态失败");
                  }
                }}
              >
                {isImportingLocal ? "正在读取本机登录态..." : `一键导入本机 ${currentLabel} 账号`}
              </MoteButton>
              <MoteButton
                variant="secondary"
                className="min-w-[172px]"
                data-testid="import-all-local-btn"
                disabled={isImportingLocal || importingAllLocal}
                icon={importingAllLocal ? <Loader2 size={14} className="animate-spin" /> : <FolderInput size={14} />}
                onClick={async () => {
                  setImportingAllLocal(true);
                  try {
                    const res = await importAllLocal();
                    showMoteToast(
                      res.importedCount > 0
                        ? `已一键导入 ${res.importedCount} 个本机账号`
                        : "未检测到新的本机账号",
                    );
                    if (platform) await loadPlatform(platform);
                    if (res.importedCount > 0) onClose();
                  } catch (err) {
                    showMoteToast(err instanceof Error ? err.message : "一键导入失败");
                  } finally {
                    setImportingAllLocal(false);
                  }
                }}
              >
                {importingAllLocal ? "正在扫描全部客户端..." : "一键读取全部客户端"}
              </MoteButton>
            </div>
          </div>
        )}

        {/* Tab 3: 浏览器 OAuth / 设备码 */}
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
                showMoteToast(err instanceof Error ? err.message : "启动 OAuth 授权失败");
                return null;
              }
            }}
            onSubmitOAuthCallback={async (p, loginId, callbackUrl) => {
              try {
                await submitOAuthCallback(p, loginId, callbackUrl);
                await loadPlatform(p);
                showMoteToast("授权回调提交成功");
                return true;
              } catch (err) {
                showMoteToast(err instanceof Error ? err.message : "回调解析失败");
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
                .then(() => showMoteToast(`已复制${lbl || ""}`))
                .catch(() => showMoteToast("复制失败"));
            }}
            onClose={onClose}
          />
        )}

        {/* Tab 4: Token / Key（跨全平台自动识别 + 加密授权解密） */}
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
    </MoteDialogFrame>
  );
};
