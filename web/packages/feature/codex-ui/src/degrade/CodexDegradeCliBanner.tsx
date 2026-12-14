import React from "react";
import { AlertTriangle, CheckCircle2, Download, Loader2, RefreshCw, ShieldCheck } from "lucide-react";
import { MoteBadge, MoteButton, MoteProgressBar } from "@mote/core-design-system";
import { isCliInstallBusy } from "../wakeup/CodexWakeupEngineSection";
import type { CodexCLIStatus } from "../types";

function formatMB(bytes?: number): string {
  if (!bytes || bytes <= 0) return "0 MB";
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function calcInstallPercent(st: CodexCLIStatus | null): number {
  if (!st) return 0;
  switch (st.installPhase) {
    case "checking":
      return 8;
    case "downloading":
      if (st.totalBytes && st.totalBytes > 0) {
        return Math.min(
          90,
          Math.max(10, Math.round(((st.receivedBytes ?? 0) * 80) / st.totalBytes) + 10),
        );
      }
      return 30;
    case "verifying":
      return 92;
    case "installing":
      return 96;
    case "installed":
      return 100;
    default:
      return 0;
  }
}

export interface CodexDegradeCliBannerProps {
  readonly checkingCli: boolean;
  readonly cliStatus: CodexCLIStatus | null;
  readonly onProbeCli: () => void;
  readonly onInstallCli: () => void;
  readonly onCancelInstallCli: () => void;
}

export const CodexDegradeCliBanner: React.FC<CodexDegradeCliBannerProps> = ({
  checkingCli,
  cliStatus,
  onProbeCli,
  onInstallCli,
  onCancelInstallCli,
}) => {
  const cliInstalling = isCliInstallBusy(cliStatus);
  const available = Boolean(cliStatus?.available);

  if (cliInstalling && cliStatus) {
    return (
      <div
        data-testid="codex-degrade-cli-installing"
        className="flex flex-col gap-1.5 rounded-[10px] px-3 py-2 text-[11px]"
        style={{
          backgroundColor: "var(--mote-accent-soft)",
          border: "1px solid var(--mote-border)",
          color: "var(--mote-text-primary)",
        }}
      >
        <div className="flex items-center justify-between gap-2">
          <span className="flex min-w-0 items-center gap-1.5 font-medium">
            <Loader2 size={12} className="shrink-0 animate-spin" style={{ color: "var(--mote-accent)" }} />
            <span className="truncate">
              {cliStatus.installPhase === "downloading"
                ? `正在下载官方 Codex CLI${cliStatus.targetVersion ? ` v${cliStatus.targetVersion}` : ""}（${formatMB(cliStatus.receivedBytes)}${cliStatus.totalBytes ? ` / ${formatMB(cliStatus.totalBytes)}` : ""}）`
                : cliStatus.message || "正在安装官方 Codex CLI..."}
            </span>
          </span>
          <button
            type="button"
            onClick={onCancelInstallCli}
            className="shrink-0 cursor-pointer font-semibold underline"
            style={{ color: "var(--mote-text-secondary)" }}
          >
            取消安装
          </button>
        </div>
        <MoteProgressBar percent={calcInstallPercent(cliStatus)} tone="accent" height={4} />
      </div>
    );
  }

  if (!checkingCli && cliStatus !== null && !available) {
    return (
      <div
        data-testid="codex-degrade-cli-missing"
        className="flex flex-wrap items-center justify-between gap-2 rounded-[10px] px-3 py-2 text-[11px]"
        style={{
          backgroundColor: "var(--mote-warning-soft)",
          border: "1px solid var(--mote-border)",
          color: "var(--mote-warning)",
        }}
      >
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="flex items-center gap-1.5 font-medium">
            <AlertTriangle size={13} className="shrink-0" />
            <span className="truncate">
              {cliStatus.installPhase === "failed" && cliStatus.installError
                ? `CLI 安装失败：${cliStatus.installError}`
                : "未检测到本机官方 Codex CLI（本检测严禁直连 HTTP，仅允许官方 CLI 只读沙盒运行）"}
            </span>
          </span>
          <span className="pl-5 text-[10px] opacity-90">
            点击一键免 Node.js 安装官方二进制（SHA-512 校验），自动配置隔离沙盒环境
          </span>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <MoteButton
            size="sm"
            variant="primary"
            data-testid="codex-degrade-install-cli-btn"
            icon={<Download size={12} />}
            onClick={onInstallCli}
          >
            {cliStatus.installPhase === "failed" ? "重试安装" : "一键安装 CLI"}
          </MoteButton>
          <button
            type="button"
            onClick={onProbeCli}
            className="inline-flex cursor-pointer items-center gap-1 font-semibold underline"
          >
            <RefreshCw size={11} />
            重新检测
          </button>
        </div>
      </div>
    );
  }

  return (
    <div
      data-testid="codex-degrade-cli-ready"
      className="flex flex-wrap items-center justify-between gap-2 rounded-[10px] px-3 py-2 text-[11px]"
      style={{
        backgroundColor: "var(--mote-surface-subtle)",
        border: "1px solid var(--mote-border)",
      }}
    >
      <div className="flex min-w-0 items-center gap-2">
        {checkingCli ? (
          <Loader2 size={13} className="shrink-0 animate-spin" style={{ color: "var(--mote-accent)" }} />
        ) : (
          <ShieldCheck size={14} className="shrink-0" style={{ color: "var(--mote-success)" }} />
        )}
        <span className="truncate font-medium" style={{ color: "var(--mote-text-primary)" }}>
          纯官方 Codex CLI 只读沙盒隔离 · 零直连 HTTP 请求
        </span>
        {available && (
          <MoteBadge tone="success">
            <span className="inline-flex items-center gap-1">
              <CheckCircle2 size={10} />
              {cliStatus?.version ? `CLI v${cliStatus.version}` : "已就绪"}
            </span>
          </MoteBadge>
        )}
      </div>
      <span className="text-[10px]" style={{ color: "var(--mote-text-tertiary)" }}>
        --sandbox read-only · 账号独立代理 + Fail-Closed · Token 自动回采
      </span>
    </div>
  );
};
