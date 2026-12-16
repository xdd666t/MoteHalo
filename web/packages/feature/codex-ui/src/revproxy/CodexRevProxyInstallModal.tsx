import React from "react";
import { AlertTriangle, Download, Loader2 } from "lucide-react";
import { MoteButton, MoteDialogFrame, MoteProgressBar } from "@mote/core-design-system";
import type { CodexRevProxyEngineInfo } from "./types";

export interface CodexRevProxyInstallModalProps {
  readonly open: boolean;
  readonly engine: CodexRevProxyEngineInfo | null;
  readonly busy: boolean;
  readonly onCancel: () => void;
  readonly onConfirm: () => void;
  readonly onManualConfig: () => void;
}

export const CodexRevProxyInstallModal: React.FC<CodexRevProxyInstallModalProps> = ({
  open,
  engine,
  busy,
  onCancel,
  onConfirm,
  onManualConfig,
}) => {
  const downloading = Boolean(engine?.downloading) || busy;
  const pct = engine?.downloadPercent ?? 0;
  const errMsg = !downloading ? engine?.downloadError : undefined;

  return (
    <MoteDialogFrame
      open={open}
      onClose={onCancel}
      tier="confirm"
      size="sm"
      maxWidth="460px"
      testId="codex-revproxy-install-modal"
      title="确认安装反代引擎"
      subtitle="启动 Codex 本地反代前需先安装开源 CLIProxyAPI 引擎"
      icon={
        <span
          className="flex h-8 w-8 items-center justify-center rounded-[10px]"
          style={{ backgroundColor: "var(--mote-warning-soft)", color: "var(--mote-warning)" }}
        >
          <Download size={17} />
        </span>
      }
      footer={
        <div className="flex items-center justify-between gap-2">
          <MoteButton size="sm" variant="ghost" disabled={downloading} onClick={onManualConfig}>
            手动指定路径
          </MoteButton>
          <div className="flex items-center gap-2">
            <MoteButton size="sm" variant="secondary" onClick={onCancel}>
              {downloading ? "后台继续" : "暂不安装"}
            </MoteButton>
            <MoteButton
              size="sm"
              variant="primary"
              data-testid="codex-revproxy-install-confirm"
              disabled={downloading}
              icon={downloading ? <Loader2 size={12} className="animate-spin" /> : <Download size={12} />}
              onClick={onConfirm}
            >
              {downloading
                ? pct > 0
                  ? `安装中 ${pct}%`
                  : "安装中..."
                : errMsg
                  ? "重试安装"
                  : "确认安装引擎"}
            </MoteButton>
          </div>
        </div>
      }
    >
      <div className="flex flex-col gap-3 text-xs leading-relaxed">
        <div
          className="rounded-[12px] p-3"
          style={{
            backgroundColor: "var(--mote-surface-subtle)",
            border: "1px solid var(--mote-border)",
            color: "var(--mote-text-secondary)",
          }}
        >
          <div>
            当前未检测到本机 <code className="font-mono">CLIProxyAPI</code> 引擎。点击确认将从官方仓库{" "}
            <code className="font-mono">router-for-me/CLIProxyAPI</code>（MIT）自动下载适配当前系统的预编译包，并完成 SHA-256 校验与托管安装。
          </div>
          <div className="mt-1.5 text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
            安装完成后将自动衔接后续启动流程；也可点左下角手动指定已有本地二进制。
          </div>
        </div>

        {downloading && (
          <div
            className="flex flex-col gap-1.5 rounded-[10px] p-2.5"
            style={{ backgroundColor: "var(--mote-surface)", border: "1px solid var(--mote-border)" }}
          >
            <div className="flex items-center justify-between text-[11px]">
              <span className="truncate" style={{ color: "var(--mote-text-primary)" }}>
                {engine?.downloadStage || "正在拉取并安装 CLIProxyAPI 引擎..."}
              </span>
              <span className="shrink-0 font-mono font-semibold tabular-nums">{pct}%</span>
            </div>
            <MoteProgressBar percent={pct} tone="accent" height={5} />
          </div>
        )}

        {errMsg && (
          <div
            className="flex items-start gap-2 rounded-[10px] px-3 py-2 text-[11px]"
            style={{
              backgroundColor: "color-mix(in srgb, var(--mote-danger) 10%, var(--mote-surface))",
              border: "1px solid color-mix(in srgb, var(--mote-danger) 30%, transparent)",
              color: "var(--mote-danger)",
            }}
          >
            <AlertTriangle size={14} className="mt-0.5 shrink-0" />
            <span>{errMsg}</span>
          </div>
        )}
      </div>
    </MoteDialogFrame>
  );
};
