import React, { useEffect, useState } from "react";
import {
  AlertTriangle,
  Copy,
  FolderOpen,
  Laptop,
  Loader2,
  Play,
  Terminal,
  Wrench,
} from "lucide-react";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, MoteHaloInput } from "@motehalo/core-design-system";
import {
  PlatformBrandIcon,
  getAIPlatformPlugin,
  launchDialogModeTraceKey,
  launchDialogWorkdirTraceKey,
  type ClientStatus,
  type GlobalAISettings,
  type SwitchOptions,
} from "@motehalo/ai-sdk";

export interface LaunchDialogTarget {
  readonly platform: string;
  readonly accountId: string;
  readonly accountLabel: string;
  readonly partitionKey?: string;
}

export interface AccountLaunchDialogProps {
  readonly open?: boolean;
  readonly target: LaunchDialogTarget | null;
  readonly traceManager?: AppEnvironment["traceManager"];
  readonly client: ClientStatus | undefined;
  readonly settings: GlobalAISettings;
  readonly platformSettings?: Record<string, unknown>;
  readonly busy: boolean;
  readonly onClose: () => void;
  readonly onExecuteSwitch: (opts: SwitchOptions) => Promise<boolean>;
  readonly onPickClientExe: (label: string) => Promise<string | null>;
  readonly onPickDirectory: (title: string) => Promise<string | null>;
  readonly onSaveCustomPath: (pathKey: string, exePath: string) => Promise<void>;
  readonly onCopyText: (text: string, label: string) => void;
}

type LaunchModeKey = "restart" | "ide" | "cli" | "specified";

const normalizeLaunchMode = (raw: string | undefined): LaunchModeKey =>
  raw === "ide" || raw === "cli" || raw === "specified" ? raw : "restart";

export const AccountLaunchDialog: React.FC<AccountLaunchDialogProps> = ({
  open,
  target,
  traceManager,
  client,
  settings,
  platformSettings,
  busy,
  onClose,
  onExecuteSwitch,
  onPickClientExe,
  onPickDirectory,
  onSaveCustomPath,
  onCopyText,
}) => {
  const platform = (target?.platform ?? "").trim().toLowerCase();
  const modeTraceKey = platform ? launchDialogModeTraceKey(platform) : "";
  const workdirTraceKey = platform ? launchDialogWorkdirTraceKey(platform) : "";
  const [mode, setModeState] = useState<LaunchModeKey>(() =>
    normalizeLaunchMode(modeTraceKey ? traceManager?.get(modeTraceKey as never) : undefined),
  );
  const [workDir, setWorkDirState] = useState<string>(
    () => (workdirTraceKey ? traceManager?.get(workdirTraceKey as never) : undefined) ?? "",
  );
  const [savingPath, setSavingPath] = useState(false);

  const setMode = (next: LaunchModeKey) => {
    setModeState(next);
    if (modeTraceKey) traceManager?.set(modeTraceKey as never, next);
  };
  const setWorkDir = (next: string) => {
    setWorkDirState(next);
    if (workdirTraceKey) traceManager?.set(workdirTraceKey as never, next);
  };

  useEffect(() => {
    if (!target || !platform) return;
    setModeState(normalizeLaunchMode(traceManager?.get(launchDialogModeTraceKey(platform) as never)));
    setWorkDirState(traceManager?.get(launchDialogWorkdirTraceKey(platform) as never) ?? "");
  }, [platform, target, traceManager]);

  const plugin = platform ? getAIPlatformPlugin(platform) : undefined;
  const label = plugin?.displayName ?? platform;
  const softBg = plugin?.brandSoftBg ?? "var(--motehalo-accent-soft)";
  const accent = plugin?.brandColorLight ?? "var(--motehalo-accent)";
  const isMSIX = client?.installKind === "msix";
  const partitionTarget = target?.partitionKey
    ? client?.targets?.find((t) => t.id === target.partitionKey)
    : undefined;
  const activeTargetLabel = partitionTarget?.label || label;
  const exeReady = partitionTarget
    ? Boolean(partitionTarget.path || settings.customClientPaths?.[partitionTarget.id] || isMSIX)
    : Boolean(client?.clientExeExists || isMSIX);
  const ideTarget = client?.targets?.find((t) => t.id === "ide");
  const cliTarget = client?.targets?.find((t) => t.id === "cli");
  const specifiedPath =
    typeof platformSettings?.specifiedAppPath === "string"
      ? platformSettings.specifiedAppPath.trim()
      : "";
  const idePathKey = `${platform}_ide`;
  const cliCommandBase = plugin?.launchCliCommand || platform;

  const needsExePath =
    (mode === "restart" && !exeReady) ||
    (mode === "ide" && !ideTarget?.path && !settings.customClientPaths?.[idePathKey]);

  const customPathKey = mode === "ide" ? idePathKey : partitionTarget?.id || platform;
  const cliCommandPreview = workDir.trim()
    ? `cd "${workDir.trim()}" && ${cliCommandBase}`
    : cliCommandBase;

  const handlePickAndSavePath = async () => {
    setSavingPath(true);
    try {
      const picked = await onPickClientExe(mode === "ide" ? `${label} IDE` : activeTargetLabel);
      if (picked) {
        await onSaveCustomPath(customPathKey, picked);
      }
    } finally {
      setSavingPath(false);
    }
  };

  const handleConfirm = async () => {
    if (!target) return;
    const opts: SwitchOptions =
      mode === "ide"
        ? { platform, id: target.accountId, target: "ide", trigger: "manual" }
        : mode === "cli"
          ? {
              platform,
              id: target.accountId,
              target: "cli",
              workDir: workDir.trim(),
              trigger: "manual",
            }
          : mode === "specified"
            ? { platform, id: target.accountId, target: "specified", trigger: "manual" }
            : { platform, id: target.accountId, target: "desktop", trigger: "manual" };

    const ok = await onExecuteSwitch(opts);
    if (ok) onClose();
  };

  const restartDesc =
    plugin?.launchRestartDesc ??
    (isMSIX
      ? `先完整结束 ${label} 进程树，原子写入本机凭据后通过 Store AppsFolder 重新拉起。`
      : `原子写入 ${label} 本机凭据后优雅关闭并重新拉起桌面端。`);

  return (
    <MoteHaloDialogFrame
      open={open ?? Boolean(target)}
      onClose={onClose}
      title={`切号与启动选项 · ${label}`}
      subtitle={target ? `目标账号：${target.accountLabel}` : undefined}
      maxWidth="min(520px, 94vw)"
      fixedHeight="430px"
      footer={
        <>
          <MoteHaloButton variant="secondary" onClick={onClose}>
            取消
          </MoteHaloButton>
          <MoteHaloButton
            variant="primary"
            disabled={busy || savingPath}
            data-testid="launch-dialog-confirm"
            icon={busy ? <Loader2 size={13} className="animate-spin" /> : <Play size={13} />}
            onClick={() => void handleConfirm()}
          >
            {mode === "cli" ? "切号并在终端启动" : "执行切号并重启"}
          </MoteHaloButton>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <div
          className="flex items-center justify-between gap-2 rounded-[11px] px-3 py-2 text-xs"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
        >
          <div className="flex min-w-0 items-center gap-2">
            <span
              className="flex h-6 w-6 shrink-0 items-center justify-center rounded-[7px]"
              style={{ backgroundColor: softBg, color: accent }}
            >
              <PlatformBrandIcon platformId={platform} size={13} />
            </span>
            <div className="min-w-0">
              <div className="truncate font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                {isMSIX
                  ? `Windows Store MSIX${client?.installedVersion ? ` v${client.installedVersion}` : ""}`
                  : client?.clientExePath || "未自动探测到可执行文件"}
              </div>
              <div className="truncate font-mono text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {client?.storeAppId || client?.credentialPath || "本机凭据路径"}
              </div>
            </div>
          </div>
          <MoteHaloBadge tone={client?.running ? "success" : exeReady ? "accent" : "warning"}>
            {client?.running ? "运行中" : exeReady ? "已就绪" : "待指定路径"}
          </MoteHaloBadge>
        </div>

        <div className="flex flex-col gap-2">
          <ModeOptionCard
            selected={mode === "restart"}
            icon={<Laptop size={15} />}
            title={`切号并重启 ${label} 桌面端（推荐）`}
            description={restartDesc}
            badge={isMSIX ? "MSIX 安全模式" : undefined}
            onClick={() => setMode("restart")}
          />

          {ideTarget && (
            <ModeOptionCard
              selected={mode === "ide"}
              icon={<Wrench size={15} />}
              title={`切号并重启 ${ideTarget.label || `${label} IDE`}`}
              description={`原子事务更新 ${ideTarget.label || "IDE"} 本地状态并重启。`}
              badge={ideTarget.detected ? "已检出" : "需路径"}
              onClick={() => setMode("ide")}
            />
          )}

          {cliTarget && (
            <ModeOptionCard
              selected={mode === "cli"}
              icon={<Terminal size={15} />}
              title={`切号并打开终端启动 ${cliTarget.label || `${label} CLI`}`}
              description={`同步写入 CLI 凭据，并在指定工作目录唤起终端执行 ${cliCommandBase}。`}
              badge={cliTarget.detected ? "CLI 就绪" : "自动探测"}
              onClick={() => setMode("cli")}
            />
          )}

          {specifiedPath && (
            <ModeOptionCard
              selected={mode === "specified"}
              icon={<Wrench size={15} />}
              title="切号并重启自定义联动应用"
              description={`当前配置：${specifiedPath}`}
              onClick={() => setMode("specified")}
            />
          )}
        </div>

        {cliTarget && mode === "cli" && (
          <div
            className="flex flex-col gap-2 rounded-[11px] p-3"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
          >
            <div className="text-[11px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              终端启动工作目录（可选）
            </div>
            <div className="flex items-center gap-1.5">
              <MoteHaloInput
                value={workDir}
                onChange={(e) => setWorkDir(e.target.value)}
                placeholder="留空则使用默认用户目录"
              />
              <MoteHaloButton
                size="sm"
                variant="secondary"
                icon={<FolderOpen size={12} />}
                onClick={() =>
                  void onPickDirectory("选择 CLI 工作目录").then((dir) => {
                    if (dir) setWorkDir(dir);
                  })
                }
              >
                目录
              </MoteHaloButton>
              <MoteHaloButton
                size="sm"
                variant="ghost"
                icon={<Copy size={12} />}
                onClick={() => onCopyText(cliCommandPreview, "CLI 启动命令")}
              >
                复制命令
              </MoteHaloButton>
            </div>
          </div>
        )}

        {needsExePath && (
          <div
            data-testid="launch-dialog-missing-path"
            className="flex items-center justify-between gap-3 rounded-[11px] px-3 py-2.5 text-xs"
            style={{
              backgroundColor: "var(--motehalo-warning-soft)",
              border: "1px solid var(--motehalo-warning)",
              color: "var(--motehalo-warning)",
            }}
          >
            <div className="flex min-w-0 items-center gap-2">
              <AlertTriangle size={14} className="shrink-0" />
              <span className="leading-4">
                未检测到 {mode === "ide" ? `${label} IDE` : label} 可执行文件，可就地指定后立即切号并启动。
              </span>
            </div>
            <MoteHaloButton
              size="sm"
              variant="secondary"
              disabled={savingPath}
              icon={<FolderOpen size={12} />}
              onClick={() => void handlePickAndSavePath()}
            >
              选择程序
            </MoteHaloButton>
          </div>
        )}
      </div>
    </MoteHaloDialogFrame>
  );
};

const ModeOptionCard: React.FC<{
  readonly selected: boolean;
  readonly icon: React.ReactNode;
  readonly title: string;
  readonly description: string;
  readonly badge?: string;
  readonly onClick: () => void;
}> = ({ selected, icon, title, description, badge, onClick }) => (
  <button
    type="button"
    onClick={onClick}
    className="motehalo-focus-ring flex items-start gap-2.5 rounded-[11px] p-3 text-left cursor-pointer transition-colors"
    style={{
      backgroundColor: selected ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
      border: selected ? "1.5px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
    }}
  >
    <span
      className="mt-0.5 flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px]"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        color: selected ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
      }}
    >
      {icon}
    </span>
    <div className="min-w-0 flex-1">
      <div className="flex items-center justify-between gap-2">
        <span className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {title}
        </span>
        {badge && <MoteHaloBadge tone={selected ? "accent" : "neutral"}>{badge}</MoteHaloBadge>}
      </div>
      <div className="mt-0.5 text-[11px] leading-4" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {description}
      </div>
    </div>
  </button>
);
