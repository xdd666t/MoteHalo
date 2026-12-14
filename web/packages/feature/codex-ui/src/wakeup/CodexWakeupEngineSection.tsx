import React from "react";
import {
  AlertTriangle,
  Download,
  Globe,
  Loader2,
  RefreshCw,
  Terminal,
} from "lucide-react";
import { MoteBadge, MoteButton, MoteProgressBar } from "@mote/core-design-system";
import type { CodexCLIStatus, CodexWakeupEngine } from "../types";

export function isCliInstallBusy(st: CodexCLIStatus | null): boolean {
  if (!st) return false;
  if (st.installing) return true;
  return (
    st.installPhase === "checking" ||
    st.installPhase === "downloading" ||
    st.installPhase === "verifying" ||
    st.installPhase === "installing"
  );
}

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

export interface CodexWakeupEngineSectionProps {
  readonly engine: CodexWakeupEngine;
  readonly running: boolean;
  readonly checkingCli: boolean;
  readonly cliStatus: CodexCLIStatus | null;
  readonly onSelectEngine: (next: CodexWakeupEngine) => void;
  readonly onProbeCli: () => void;
  readonly onInstallCli: () => void;
  readonly onCancelInstallCli: () => void;
}

export const CodexWakeupEngineSection: React.FC<CodexWakeupEngineSectionProps> = ({
  engine,
  running,
  checkingCli,
  cliStatus,
  onSelectEngine,
  onProbeCli,
  onInstallCli,
  onCancelInstallCli,
}) => {
  const cliInstalling = isCliInstallBusy(cliStatus);
  const cliUnavailable =
    engine === "cli" && !checkingCli && !cliInstalling && cliStatus !== null && !cliStatus.available;

  return (
    <>
      <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
        <button
          type="button"
          disabled={running}
          data-testid="codex-wakeup-engine-cli"
          onClick={() => onSelectEngine("cli")}
          className="flex flex-col gap-1 rounded-[10px] p-2.5 text-left cursor-pointer transition-colors disabled:opacity-60"
          style={{
            backgroundColor:
              engine === "cli" ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
            border:
              engine === "cli"
                ? "1px solid var(--mote-accent)"
                : "1px solid var(--mote-border)",
          }}
        >
          <div className="flex items-center justify-between gap-1.5">
            <span
              className="inline-flex items-center gap-1.5 text-xs font-semibold"
              style={{ color: "var(--mote-text-primary)" }}
            >
              <Terminal size={13} />
              官方 Codex CLI
            </span>
            <div className="flex items-center gap-1">
              <MoteBadge tone="success">推荐 · 最稳</MoteBadge>
              {checkingCli ? (
                <MoteBadge tone="neutral">检测中</MoteBadge>
              ) : cliInstalling ? (
                <MoteBadge tone="accent">安装中</MoteBadge>
              ) : cliStatus?.available ? (
                <MoteBadge tone="success">
                  {cliStatus.version ? `v${cliStatus.version}` : "已就绪"}
                </MoteBadge>
              ) : (
                <MoteBadge tone="warning">未安装</MoteBadge>
              )}
            </div>
          </div>
          <span className="text-[10px] leading-4" style={{ color: "var(--mote-text-secondary)" }}>
            在独立沙盒 CODEX_HOME 中调用真机官方 codex exec，指纹与协议 100% 原生，自动走账号代理并回采轮换 Token。
          </span>
        </button>

        <button
          type="button"
          disabled={running}
          data-testid="codex-wakeup-engine-api"
          onClick={() => onSelectEngine("api")}
          className="flex flex-col gap-1 rounded-[10px] p-2.5 text-left cursor-pointer transition-colors disabled:opacity-60"
          style={{
            backgroundColor:
              engine === "api" ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
            border:
              engine === "api"
                ? "1px solid var(--mote-accent)"
                : "1px solid var(--mote-border)",
          }}
        >
          <div className="flex items-center justify-between gap-1.5">
            <span
              className="inline-flex items-center gap-1.5 text-xs font-semibold"
              style={{ color: "var(--mote-text-primary)" }}
            >
              <Globe size={13} />
              API 直连
            </span>
            <MoteBadge tone="neutral">备选 · 免装 CLI</MoteBadge>
          </div>
          <span className="text-[10px] leading-4" style={{ color: "var(--mote-text-secondary)" }}>
            直接携带 OAuth 凭据请求官方对话接口，速度更快但存在非原生指纹风险，建议配合独立代理低频使用。
          </span>
        </button>
      </div>

      {engine === "cli" && cliInstalling && cliStatus && (
        <div
          data-testid="codex-wakeup-cli-installing"
          className="flex flex-col gap-1.5 rounded-[9px] px-3 py-2 text-[11px]"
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
              data-testid="codex-wakeup-cancel-install-btn"
              onClick={onCancelInstallCli}
              className="shrink-0 font-semibold underline cursor-pointer"
              style={{ color: "var(--mote-text-secondary)" }}
            >
              取消安装
            </button>
          </div>
          <MoteProgressBar percent={calcInstallPercent(cliStatus)} tone="accent" height={4} />
        </div>
      )}

      {cliUnavailable && (
        <div
          data-testid="codex-wakeup-cli-missing"
          className="flex flex-wrap items-center justify-between gap-2 rounded-[9px] px-3 py-2 text-[11px]"
          style={{
            backgroundColor: "var(--mote-warning-soft)",
            color: "var(--mote-warning)",
            border: "1px solid var(--mote-border)",
          }}
        >
          <div className="flex min-w-0 flex-1 flex-col gap-0.5">
            <span className="flex items-center gap-1.5 font-medium">
              <AlertTriangle size={13} className="shrink-0" />
              <span className="truncate">
                {cliStatus?.installPhase === "failed" && cliStatus.installError
                  ? `自动安装失败：${cliStatus.installError}`
                  : "未检测到本机官方 Codex CLI，可由 Mote 免 Node.js 一键自动下载官方二进制"}
              </span>
            </span>
            <span className="pl-5 text-[10px] opacity-85">
              直连官方 npm / GitHub 源并校验 SHA-512 完整性，安装到 Mote 独立工具目录
            </span>
          </div>
          <div className="flex shrink-0 items-center gap-2">
            <MoteButton
              size="sm"
              variant="primary"
              data-testid="codex-wakeup-install-cli-btn"
              icon={<Download size={12} />}
              onClick={onInstallCli}
            >
              {cliStatus?.installPhase === "failed" ? "重试安装" : "一键安装 CLI"}
            </MoteButton>
            <button
              type="button"
              onClick={onProbeCli}
              className="inline-flex items-center gap-1 font-semibold underline cursor-pointer"
            >
              <RefreshCw size={11} className={checkingCli ? "animate-spin" : ""} />
              重新检测
            </button>
            <button
              type="button"
              data-testid="codex-wakeup-switch-to-api"
              onClick={() => onSelectEngine("api")}
              className="font-semibold underline cursor-pointer"
            >
              改用 API 直连
            </button>
          </div>
        </div>
      )}
    </>
  );
};
