import React, { useEffect, useRef, useState } from "react";
import {
  AlertTriangle,
  Archive,
  Check,
  Copy,
  Download,
  Eye,
  EyeOff,
  FolderOpen,
  Lock,
  RotateCcw,
  ShieldCheck,
  Sparkles,
  Trash2,
} from "lucide-react";
import { useAppEnvironment } from "@mote/app-desktop-ipc";
import {
  MoteBadge,
  MoteButton,
  MoteDialogFrame,
  MoteIconButton,
  MoteInlineFeedback,
  MoteInput,
  MoteSegmentedTabs,
  MoteSwitch,
  showMoteToast,
} from "@mote/core-design-system";
import {
  AITraceKeys,
  DefaultGlobalAISettings,
  formatShortDateTime,
  getAIPlatformPlugin,
  getAllAIPlatformPlugins,
  useAIStore,
  type AutoBackupEntry,
  type ExportResult,
  type ImportPreviewResult,
} from "@mote/ai-sdk";

export interface BackupExportDialogProps {
  readonly open: boolean;
  readonly initialTab?: "export" | "backups";
  readonly platform?: string;
  readonly accountIds?: readonly string[];
  readonly singleAccountLabel?: string;
  readonly onClose: () => void;
}

type ExportMode = "encrypted" | "cockpit_json";

interface ExportTrackMeta {
  readonly id: ExportMode;
  readonly title: string;
  readonly desc: string;
  readonly singleDesc: string;
  readonly badge: string;
  readonly tone: "accent" | "success" | "neutral" | "warning";
}

const ExportTracks: readonly ExportTrackMeta[] = [
  {
    id: "encrypted",
    title: "Mote 加密压缩备份",
    desc: "内置 mote.ai.bundle.v2 完整结构 + gzip 压缩 + PBKDF2-SHA256 / AES-256-GCM 加密，体积小且零明文泄露。",
    singleDesc: "内置精简安全结构（不含个人分组/标签/备注）+ gzip 压缩与 AES-256-GCM 主密码加密，适合安全分享。",
    badge: "加密推荐",
    tone: "success",
  },
  {
    id: "cockpit_json",
    title: "Cockpit 通用迁移",
    desc: "导出兼容第三方 Cockpit 工具链的标准明文 JSON（含 Token 凭据），仅建议用于跨工具迁移。",
    singleDesc: "导出兼容第三方 Cockpit 工具链的单账号明文 JSON（含 Token 凭据），迁移后请妥善清理。",
    badge: "明文 JSON",
    tone: "warning",
  },
];

function normalizeBackupFormat(fmt: string | undefined): "vault" | "encrypted" {
  return fmt === "encrypted" ? "encrypted" : "vault";
}

export const BackupExportDialog: React.FC<BackupExportDialogProps> = ({
  open,
  initialTab,
  platform: initialPlatform,
  accountIds,
  singleAccountLabel,
  onClose,
}) => {
  const env = useAppEnvironment();
  const overview = useAIStore((s) => s.overview);
  const updateGlobalSettings = useAIStore((s) => s.updateGlobalSettings);
  const loadOverview = useAIStore((s) => s.loadOverview);
  const loadPlatform = useAIStore((s) => s.loadPlatform);

  const globalSettings = overview?.globalSettings ?? DefaultGlobalAISettings;
  const autoBackupSettings = globalSettings.autoBackup;
  const plugins = getAllAIPlatformPlugins();

  const normalizeBackupTab = (raw: string | undefined): "export" | "backups" =>
    raw === "backups" ? "backups" : "export";

  const normalizeExportMode = (raw: string | undefined): ExportMode =>
    raw === "cockpit_json" ? "cockpit_json" : "encrypted";

  const [tab, setTabState] = useState<"export" | "backups">(() =>
    initialTab ?? normalizeBackupTab(env.traceManager?.get(AITraceKeys.aiBackupDialogActiveTab)),
  );
  const setTab = (next: "export" | "backups") => {
    setTabState(next);
    setErrorText("");
    env.traceManager?.set(AITraceKeys.aiBackupDialogActiveTab, next);
  };
  const [mode, setModeState] = useState<ExportMode>(() =>
    normalizeExportMode(env.traceManager?.get(AITraceKeys.aiBackupExportMode)),
  );
  const setMode = (next: ExportMode) => {
    setModeState(next);
    env.traceManager?.set(AITraceKeys.aiBackupExportMode, next);
  };
  const [platform, setPlatform] = useState<string>(initialPlatform || "all");
  const [passphrase, setPassphrase] = useState("");
  const [showPassphrase, setShowPassphrase] = useState(false);
  const [cockpitRiskAck, setCockpitRiskAck] = useState(false);
  const [backupPassphrase, setBackupPassphrase] = useState("");
  const [showBackupPassphrase, setShowBackupPassphrase] = useState(false);
  const [activeAction, setActiveAction] = useState<
    null | "save_file" | "create_backup" | "restore_backup"
  >(null);
  const [copied, setCopied] = useState(false);
  const [errorText, setErrorText] = useState("");
  const copyingRef = useRef(false);
  const copiedTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const [backupDir, setBackupDir] = useState("");
  const [backups, setBackups] = useState<readonly AutoBackupEntry[]>([]);
  const [abEnabled, setAbEnabled] = useState(autoBackupSettings.enabled);
  const [abInterval, setAbInterval] = useState(autoBackupSettings.intervalHours);
  const [abRetDays, setAbRetDays] = useState(autoBackupSettings.retentionDays);
  const [abMaxCount, setAbMaxCount] = useState(autoBackupSettings.maxCount);
  const [abFormat, setAbFormat] = useState<"vault" | "encrypted">(normalizeBackupFormat(autoBackupSettings.format));
  const [restoreConfirm, setRestoreConfirm] = useState<AutoBackupEntry | null>(null);

  const loadBackups = async () => {
    try {
      const res = await env.backend.call("ai.listBackups", {});
      setBackupDir(res.backupDir || "");
      setBackups((res.items as unknown as AutoBackupEntry[]) ?? []);
    } catch {
      // ignore
    }
  };

  const clearCopiedState = () => {
    if (copiedTimerRef.current) {
      clearTimeout(copiedTimerRef.current);
      copiedTimerRef.current = null;
    }
    setCopied(false);
  };

  useEffect(() => () => {
    if (copiedTimerRef.current) {
      clearTimeout(copiedTimerRef.current);
      copiedTimerRef.current = null;
    }
  }, []);

  useEffect(() => {
    if (!open) return;
    setTabState(
      initialTab ?? normalizeBackupTab(env.traceManager?.get(AITraceKeys.aiBackupDialogActiveTab)),
    );
    setModeState(normalizeExportMode(env.traceManager?.get(AITraceKeys.aiBackupExportMode)));
    setPlatform(initialPlatform || "all");
    setPassphrase("");
    setShowPassphrase(false);
    setCockpitRiskAck(false);
    setBackupPassphrase("");
    setShowBackupPassphrase(false);
    clearCopiedState();
    setErrorText("");
    setRestoreConfirm(null);
    setAbEnabled(autoBackupSettings.enabled);
    setAbInterval(autoBackupSettings.intervalHours);
    setAbRetDays(autoBackupSettings.retentionDays);
    setAbMaxCount(autoBackupSettings.maxCount);
    setAbFormat(normalizeBackupFormat(autoBackupSettings.format));
    void loadBackups();
    // 仅在弹窗打开或外部切换初始参数时重置导出表单，
    // 避免后台推送 overview 更新 autoBackupSettings 引用时清空用户输入的主密码与确认项。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, initialTab, initialPlatform]);

  const scopedIds = accountIds && accountIds.length > 0 ? accountIds : undefined;
  const isSingleAccount = Boolean(singleAccountLabel && scopedIds?.length === 1);

  const validateExport = (): string | null => {
    if (mode === "encrypted") {
      if (passphrase.trim().length < 6) return "请设置至少 6 位主密码";
    }
    if (mode === "cockpit_json" && !cockpitRiskAck) {
      return "请先勾选确认明文凭据导出风险";
    }
    return null;
  };

  const writeClipboardText = async (text: string): Promise<void> => {
    try {
      await env.backend.call("host.writeClipboard", { text });
      return;
    } catch {
      if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text);
        return;
      }
      throw new Error("写入剪贴板失败，请改用「导出保存到文件」");
    }
  };

  const handleExport = async (toFile: boolean) => {
    const err = validateExport();
    if (err) {
      setErrorText(err);
      return;
    }
    if (!toFile) {
      if (copyingRef.current) return;
      copyingRef.current = true;
    } else {
      if (activeAction === "save_file") return;
      setActiveAction("save_file");
    }
    setErrorText("");
    try {
      let savePath: string | undefined;
      if (toFile) {
        const now = new Date();
        const pad = (n: number) => String(n).padStart(2, "0");
        const stamp = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}_${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`;
        const defName =
          mode === "encrypted"
            ? `mote_ai_encrypted_${stamp}.json`
            : `cockpit_${platform === "all" ? "all" : platform}_${stamp}.json`;
        const picked = await env.backend.call("host.pickSavePath", {
          title: "选择导出保存位置",
          defaultName: defName,
          extensions: ["json"],
        });
        if (!picked?.path) {
          return;
        }
        savePath = picked.path;
      }

      const res = (await env.backend.call("ai.exportData", {
        mode,
        platform: platform === "all" ? undefined : platform,
        accountIds: scopedIds ? [...scopedIds] : undefined,
        passphrase: mode === "encrypted" ? passphrase.trim() : undefined,
        savePath,
        stripPersonalMeta: isSingleAccount,
      })) as unknown as ExportResult;

      if (!toFile) {
        if (!res.content) {
          throw new Error("未生成可复制的导出内容");
        }
        await writeClipboardText(res.content);
        if (copiedTimerRef.current) clearTimeout(copiedTimerRef.current);
        setCopied(true);
        copiedTimerRef.current = setTimeout(() => {
          setCopied(false);
          copiedTimerRef.current = null;
        }, 2200);
        showMoteToast(
          mode === "encrypted"
            ? `已复制 ${res.accountCount} 个账号的加密文本到剪贴板`
            : `已复制 ${res.accountCount} 个账号导出内容到剪贴板`,
        );
      } else if (res.savedPath) {
        const decHint = res.decryptorPath ? "（已同目录生成离线解密器）" : "";
        showMoteToast(`已导出 ${res.accountCount} 个账号至 ${res.savedPath}${decHint}`);
      } else {
        showMoteToast(`已导出 ${res.accountCount} 个账号`);
      }
    } catch (e) {
      setErrorText(e instanceof Error ? e.message : "导出失败");
    } finally {
      if (!toFile) {
        copyingRef.current = false;
      } else {
        setActiveAction((cur) => (cur === "save_file" ? null : cur));
      }
    }
  };

  const handleCreateManagedBackup = async () => {
    if (abFormat === "encrypted" && backupPassphrase.trim().length < 6) {
      setErrorText("主密码加密备份需输入至少 6 位主密码（或切换为本机密钥库加密）");
      return;
    }
    setErrorText("");
    setActiveAction("create_backup");
    try {
      await env.backend.call("ai.createBackup", {
        format: abFormat,
        passphrase: abFormat === "encrypted" ? backupPassphrase.trim() : undefined,
      });
      await loadBackups();
      showMoteToast("加密托管备份已创建");
    } catch (e) {
      setErrorText(e instanceof Error ? e.message : "创建备份失败");
    } finally {
      setActiveAction((cur) => (cur === "create_backup" ? null : cur));
    }
  };

  const handleRestoreEntry = async (entry: AutoBackupEntry) => {
    setActiveAction("restore_backup");
    try {
      const prev = (await env.backend.call("ai.previewImport", {
        filePaths: [entry.filePath],
      })) as unknown as ImportPreviewResult;
      if (prev.needsPassphrase) {
        setErrorText("该备份为口令加密格式，请通过「导入备份文件」向导输入主密码还原");
        return;
      }
      await env.backend.call("ai.commitImport", {
        previewId: prev.previewId,
        importGroups: true,
        refreshAfter: true,
      });
      await loadOverview();
      if (initialPlatform && initialPlatform !== "all") {
        await loadPlatform(initialPlatform);
      }
      setRestoreConfirm(null);
      showMoteToast("已从托管备份无损还原");
      onClose();
    } catch (e) {
      setErrorText(e instanceof Error ? e.message : "还原备份失败");
    } finally {
      setActiveAction((cur) => (cur === "restore_backup" ? null : cur));
    }
  };

  const singlePlatformLabel =
    platform === "all"
      ? "全部平台"
      : (getAIPlatformPlugin(platform)?.displayName ?? platform);

  return (
    <MoteDialogFrame
      open={open}
      onClose={onClose}
      title={isSingleAccount ? "导出账号" : "备份与导出"}
      maxWidth="min(570px, 94vw)"
      fixedHeight={isSingleAccount ? undefined : "460px"}
      scrollResetKey={tab}
      testId="ai-backup-export-dialog"
      headerExtra={
        !isSingleAccount ? (
          <MoteSegmentedTabs
            variant="subtle"
            size="sm"
            value={tab}
            onChange={setTab}
            items={[
              { id: "export", label: "账号导出", icon: <ShieldCheck size={12} />, testId: "backup-tab-export" },
              { id: "backups", label: `托管备份 (${backups.length})`, icon: <Archive size={12} />, testId: "backup-tab-list" },
            ]}
          />
        ) : undefined
      }
    >
      <div className="flex min-h-full flex-col gap-3.5">
        {(isSingleAccount || tab === "export") && (
          <div className="flex flex-col gap-3">
            <div className="flex items-center justify-between gap-2 text-xs">
              <span className="font-medium" style={{ color: "var(--mote-text-secondary)" }}>导出范围</span>
              {isSingleAccount ? (
                <MoteBadge tone="accent">
                  {singleAccountLabel} · {singlePlatformLabel}
                </MoteBadge>
              ) : scopedIds ? (
                <MoteBadge tone="accent">已锁定勾选的 {scopedIds.length} 个账号</MoteBadge>
              ) : (
                <select
                  value={platform}
                  onChange={(e) => setPlatform(e.target.value)}
                  className="h-7 rounded-[8px] px-2.5 text-xs outline-none cursor-pointer"
                  style={{
                    backgroundColor: "var(--mote-surface-subtle)",
                    color: "var(--mote-text-primary)",
                    border: "1px solid var(--mote-border)",
                  }}
                >
                  <option value="all">全部平台（{plugins.length} 大 AI 平台）</option>
                  {plugins.map((p) => (
                    <option key={p.id} value={p.id}>
                      仅 {p.displayName}
                    </option>
                  ))}
                </select>
              )}
            </div>

            <div className="grid grid-cols-2 gap-2.5">
              {ExportTracks.map((tr) => {
                const selected = mode === tr.id;
                return (
                  <button
                    key={tr.id}
                    type="button"
                    data-testid={`export-mode-${tr.id}`}
                    onClick={() => {
                      setMode(tr.id);
                      setCockpitRiskAck(false);
                      clearCopiedState();
                      setErrorText("");
                    }}
                    className="mote-focus-ring flex flex-col gap-1 rounded-[11px] p-3 text-left cursor-pointer transition-colors"
                    style={{
                      backgroundColor: selected ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
                      border: selected ? "1.5px solid var(--mote-accent)" : "1px solid var(--mote-border)",
                    }}
                  >
                    <div className="flex items-center justify-between gap-1.5">
                      <span className="text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                        {tr.title}
                      </span>
                      <MoteBadge tone={tr.tone}>{tr.badge}</MoteBadge>
                    </div>
                    <p className="text-[11px] leading-4" style={{ color: "var(--mote-text-secondary)" }}>
                      {isSingleAccount ? tr.singleDesc : tr.desc}
                    </p>
                  </button>
                );
              })}
            </div>

            {mode === "encrypted" && (
              <div
                className="flex min-h-[90px] flex-col justify-center gap-1.5 rounded-[11px] p-3 mote-animate-fade"
                style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
              >
                <div className="flex items-center justify-between gap-2">
                  <label className="flex items-center gap-1 text-[11px] font-medium" style={{ color: "var(--mote-text-secondary)" }}>
                    <Lock size={11} />
                    主密码 *
                  </label>
                  <span className="text-[10px]" style={{ color: "var(--mote-text-tertiary)" }}>
                    用于加密导出文件或剪贴板密文（至少 6 位）
                  </span>
                </div>
                <div className="relative">
                  <MoteInput
                    data-testid="export-passphrase-input"
                    type={showPassphrase ? "text" : "password"}
                    value={passphrase}
                    onChange={(e) => {
                      setPassphrase(e.target.value);
                      if (copied) clearCopiedState();
                      if (errorText) setErrorText("");
                    }}
                    placeholder="至少 6 位加密口令"
                    className="pr-9"
                  />
                  <button
                    type="button"
                    data-testid="export-passphrase-toggle"
                    aria-label={showPassphrase ? "隐藏主密码" : "显示主密码"}
                    title={showPassphrase ? "隐藏主密码" : "显示主密码"}
                    onClick={() => setShowPassphrase((v) => !v)}
                    className="mote-focus-ring absolute right-2 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded-[6px] cursor-pointer transition-colors hover:bg-[var(--mote-surface)]"
                    style={{ color: "var(--mote-text-tertiary)" }}
                  >
                    {showPassphrase ? <EyeOff size={13} /> : <Eye size={13} />}
                  </button>
                </div>
              </div>
            )}

            {mode === "cockpit_json" && (
              <div
                data-testid="export-cockpit-warning"
                className="flex min-h-[90px] flex-col justify-center gap-2 rounded-[11px] p-3 text-xs mote-animate-fade"
                style={{
                  backgroundColor: "var(--mote-warning-soft, rgba(217, 119, 6, 0.1))",
                  border: "1px solid var(--mote-warning)",
                }}
              >
                <div className="flex items-start gap-2" style={{ color: "var(--mote-warning)" }}>
                  <AlertTriangle size={14} className="mt-0.5 shrink-0" />
                  <span className="leading-4">
                    高风险提示：Cockpit 通用迁移导出为未加密明文 JSON，包含账号 Access Token / Refresh Token 等敏感凭据。请仅在可信本机迁移时使用，并在完成后立即删除明文文件。
                  </span>
                </div>
                <label
                  className="flex cursor-pointer items-center gap-2 text-[11px] font-medium"
                  style={{ color: "var(--mote-text-primary)" }}
                >
                  <input
                    type="checkbox"
                    data-testid="export-cockpit-ack"
                    checked={cockpitRiskAck}
                    onChange={(e) => {
                      setCockpitRiskAck(e.target.checked);
                      if (e.target.checked) setErrorText("");
                    }}
                  />
                  <span>我已知晓此文件包含明文凭据，将自行妥善保管并在迁移完成后及时销毁</span>
                </label>
              </div>
            )}

            <div className="flex items-center gap-2.5 pt-1" data-testid="export-action-row">
              <div className="flex shrink-0 items-center gap-2">
                <MoteButton
                  variant="primary"
                  data-testid="export-save-file-btn"
                  disabled={activeAction === "save_file" || (mode === "cockpit_json" && !cockpitRiskAck)}
                  icon={<Download size={13} />}
                  onClick={() => void handleExport(true)}
                >
                  导出保存到文件
                </MoteButton>
                <MoteButton
                  variant="secondary"
                  data-testid="export-copy-btn"
                  disabled={mode === "cockpit_json" && !cockpitRiskAck}
                  icon={copied ? <Check size={13} /> : <Copy size={13} />}
                  className="min-w-[126px]"
                  style={
                    copied
                      ? {
                          border: "1px solid var(--mote-success)",
                          color: "var(--mote-success)",
                          backgroundColor: "var(--mote-success-soft)",
                        }
                      : undefined
                  }
                  onClick={() => void handleExport(false)}
                >
                  {copied ? "已复制" : "复制到剪贴板"}
                </MoteButton>
              </div>
              <MoteInlineFeedback
                message={errorText}
                tone="danger"
                testId="export-inline-error"
              />
            </div>
          </div>
        )}

        {!isSingleAccount && tab === "backups" && (
          <div className="flex flex-1 flex-col gap-3">
            <div
              className="flex flex-col gap-2.5 rounded-[11px] p-3"
              style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
            >
              <div className="flex items-center justify-between gap-2">
                <div>
                  <div className="text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>后台定时自动备份</div>
                  <div className="truncate font-mono text-[10px]" style={{ color: "var(--mote-text-tertiary)" }}>
                    目录：{backupDir || "backups/ai"}
                  </div>
                </div>
                <MoteSwitch checked={abEnabled} onChange={setAbEnabled} ariaLabel="开启定时自动备份" />
              </div>

              <div className="grid grid-cols-4 gap-2 text-[11px]">
                <label className="flex flex-col gap-1" style={{ color: "var(--mote-text-secondary)" }}>
                  周期 (小时)
                  <MoteInput type="number" value={String(abInterval)} onChange={(e) => setAbInterval(Math.max(1, Number(e.target.value) || 24))} />
                </label>
                <label className="flex flex-col gap-1" style={{ color: "var(--mote-text-secondary)" }}>
                  保留天数
                  <MoteInput type="number" value={String(abRetDays)} onChange={(e) => setAbRetDays(Math.max(1, Number(e.target.value) || 15))} />
                </label>
                <label className="flex flex-col gap-1" style={{ color: "var(--mote-text-secondary)" }}>
                  最多保留份数
                  <MoteInput type="number" value={String(abMaxCount)} onChange={(e) => setAbMaxCount(Math.max(1, Number(e.target.value) || 20))} />
                </label>
                <label className="flex flex-col gap-1" style={{ color: "var(--mote-text-secondary)" }}>
                  加密方式
                  <select
                    value={abFormat}
                    onChange={(e) => {
                      setAbFormat(normalizeBackupFormat(e.target.value));
                      if (errorText) setErrorText("");
                    }}
                    className="h-9 rounded-[8px] px-2 text-xs outline-none"
                    style={{ backgroundColor: "var(--mote-surface)", color: "var(--mote-text-primary)", border: "1px solid var(--mote-border)" }}
                  >
                    <option value="vault">本机密钥库</option>
                    <option value="encrypted">主密码加密</option>
                  </select>
                </label>
              </div>

              {abFormat === "encrypted" && (
                <div>
                  <label className="mb-1 flex items-center gap-1 text-[11px] font-medium" style={{ color: "var(--mote-text-secondary)" }}>
                    <Lock size={11} />
                    手动加密备份主密码（定时自动备份默认使用本机密钥库加密）
                  </label>
                  <div className="relative">
                    <MoteInput
                      type={showBackupPassphrase ? "text" : "password"}
                      value={backupPassphrase}
                      onChange={(e) => {
                        setBackupPassphrase(e.target.value);
                        if (errorText) setErrorText("");
                      }}
                      placeholder="至少 6 位加密口令"
                      className="pr-9"
                    />
                    <button
                      type="button"
                      aria-label={showBackupPassphrase ? "隐藏备份主密码" : "显示备份主密码"}
                      onClick={() => setShowBackupPassphrase((v) => !v)}
                      className="mote-focus-ring absolute right-2 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded-[6px] cursor-pointer transition-colors hover:bg-[var(--mote-surface)]"
                      style={{ color: "var(--mote-text-tertiary)" }}
                    >
                      {showBackupPassphrase ? <EyeOff size={13} /> : <Eye size={13} />}
                    </button>
                  </div>
                </div>
              )}

              <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
                <div className="flex flex-wrap items-center gap-1.5">
                  <MoteButton
                    size="sm"
                    variant="primary"
                    disabled={activeAction === "create_backup"}
                    icon={<Archive size={12} />}
                    onClick={() => void handleCreateManagedBackup()}
                  >
                    立即加密备份
                  </MoteButton>
                  <MoteButton
                    size="sm"
                    variant="secondary"
                    icon={<Sparkles size={12} />}
                    onClick={async () => {
                      const res = await env.backend.call("ai.cleanupBackups", {}).catch(() => ({ removed: 0 }));
                      await loadBackups();
                      showMoteToast(`已清理 ${res.removed ?? 0} 份过期备份`);
                    }}
                  >
                    清理过期
                  </MoteButton>
                  <MoteButton
                    size="sm"
                    variant="ghost"
                    icon={<FolderOpen size={12} />}
                    onClick={() => void env.backend.call("ai.openBackupDir", {})}
                  >
                    打开目录
                  </MoteButton>
                </div>
                <MoteButton
                  size="sm"
                  variant="soft"
                  onClick={async () => {
                    await updateGlobalSettings({
                      ...globalSettings,
                      autoBackup: {
                        ...autoBackupSettings,
                        enabled: abEnabled,
                        intervalHours: abInterval,
                        retentionDays: abRetDays,
                        maxCount: abMaxCount,
                        format: abFormat,
                      },
                    });
                    showMoteToast("已保存自动备份策略");
                  }}
                >
                  保存策略
                </MoteButton>
              </div>
            </div>

            <div className="flex min-h-[120px] flex-1 flex-col gap-1.5 overflow-y-auto pr-1">
              {backups.length === 0 ? (
                <div
                  className="flex flex-1 items-center justify-center rounded-[10px] px-4 py-6 text-center text-xs"
                  style={{
                    backgroundColor: "var(--mote-surface-subtle)",
                    border: "1px dashed var(--mote-border)",
                    color: "var(--mote-text-tertiary)",
                  }}
                >
                  尚无本地托管备份，点击「立即加密备份」生成首份 AES-256-GCM 密文快照。
                </div>
              ) : (
                backups.map((b) => (
                  <div
                    key={b.fileName}
                    className="flex items-center justify-between gap-2 rounded-[10px] px-3 py-2 text-xs"
                    style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
                  >
                    <div className="min-w-0">
                      <div className="flex items-center gap-1.5">
                        <span className="truncate font-mono text-[11px] font-medium" style={{ color: "var(--mote-text-primary)" }}>
                          {b.fileName}
                        </span>
                        <MoteBadge tone={b.trigger === "auto" ? "accent" : "neutral"}>{b.trigger === "auto" ? "自动" : "手动"}</MoteBadge>
                        <MoteBadge tone={b.format === "vault" || b.format === "encrypted" ? "success" : "warning"}>
                          {b.format === "vault" ? "本机加密" : b.format === "encrypted" ? "口令加密" : "旧版文件"}
                        </MoteBadge>
                      </div>
                      <div className="mt-0.5 font-mono text-[10px] tabular-nums" style={{ color: "var(--mote-text-tertiary)" }}>
                        {formatShortDateTime(b.createdAt)} · {b.accountCount} 账号 · {(b.sizeBytes / 1024).toFixed(1)} KB
                      </div>
                    </div>
                    <div className="flex shrink-0 items-center gap-1">
                      {restoreConfirm?.fileName === b.fileName ? (
                        <>
                          <MoteButton size="sm" variant="primary" disabled={activeAction === "restore_backup"} onClick={() => void handleRestoreEntry(b)}>
                            确认还原
                          </MoteButton>
                          <MoteButton size="sm" variant="ghost" onClick={() => setRestoreConfirm(null)}>
                            取消
                          </MoteButton>
                        </>
                      ) : (
                        <>
                          <MoteButton size="sm" variant="secondary" icon={<RotateCcw size={11} />} onClick={() => setRestoreConfirm(b)}>
                            还原
                          </MoteButton>
                          <MoteIconButton
                            size="sm"
                            variant="danger"
                            title="删除备份"
                            aria-label="删除备份"
                            onClick={async () => {
                              await env.backend.call("ai.deleteBackup", { fileName: b.fileName });
                              await loadBackups();
                            }}
                          >
                            <Trash2 size={12} />
                          </MoteIconButton>
                        </>
                      )}
                    </div>
                  </div>
                ))
              )}
            </div>

            <MoteInlineFeedback
              message={errorText}
              tone="danger"
              testId="backup-inline-error"
              className="mt-auto shrink-0"
            />
          </div>
        )}
      </div>
    </MoteDialogFrame>
  );
};
