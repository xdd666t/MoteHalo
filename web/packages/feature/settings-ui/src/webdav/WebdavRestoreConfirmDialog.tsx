import React from "react";
import { CheckCircle2, KeyRound, Lock } from "lucide-react";
import { formatBytes } from "@motehalo/core-foundation";
import {
  formatWebdavDateTime,
  type WebdavRestorePreviewResult,
} from "@motehalo/domain";
import { MoteHaloButton, MoteHaloDialogFrame, MoteHaloInlineFeedback, MoteHaloInput } from "@motehalo/core-design-system";
import { WebdavDiffPreviewPanel } from "./WebdavDiffPreviewPanel";

export interface WebdavRestoreConfirmDialogProps {
  readonly preview: WebdavRestorePreviewResult | null;
  readonly restoreMode: "merge" | "replace";
  readonly customDecryptPwd: string;
  readonly useCustomDecryptPwd: boolean;
  readonly previewBusy: boolean;
  readonly applyBusy: boolean;
  readonly onChangeMode: (mode: "merge" | "replace") => void;
  readonly onChangeDecryptPwd: (val: string) => void;
  readonly onToggleCustomDecryptPwd: () => void;
  readonly onDecryptPreview: () => void;
  readonly onCancel: () => void;
  readonly onConfirm: () => void;
}

export const WebdavRestoreConfirmDialog: React.FC<WebdavRestoreConfirmDialogProps> = ({
  preview,
  restoreMode,
  customDecryptPwd,
  useCustomDecryptPwd,
  previewBusy,
  applyBusy,
  onChangeMode,
  onChangeDecryptPwd,
  onToggleCustomDecryptPwd,
  onDecryptPreview,
  onCancel,
  onConfirm,
}) => {
  const manifest = preview?.manifest;
  const st = manifest?.stats;
  const totalAccounts = Object.values(st?.aiPlatformCounts ?? {}).reduce(
    (sum, n) => sum + (Number.isFinite(n) ? n : 0),
    0,
  );
  const summaryParts = st
    ? [
        `设置 ${st.hasSettings ? "✓" : "—"}`,
        st.hasTaskbarConfig ? "任务栏 ✓" : "",
        `AI 账号 ${totalAccounts} 个`,
        st.proxyCount ? `代理 ${st.proxyCount}` : "",
        st.instanceCount ? `多开 ${st.instanceCount}` : "",
        `分组 ${st.groupCount}`,
        `Hosts ${st.hostsProfileCount}`,
        st.freebiesKeyCount ? `羊毛 Key ${st.freebiesKeyCount}` : "",
        st.traceKeyCount ? `现场记忆 ${st.traceKeyCount}` : "",
      ].filter(Boolean)
    : [];
  const summaryText = summaryParts.join(" · ");
  const activeDiff = restoreMode === "replace" ? preview?.replaceDiff : preview?.mergeDiff;
  const usingVaultAuto = Boolean(preview?.unlocked && preview.autoUnlockedVault && !useCustomDecryptPwd);
  const algoText = preview && manifest
    ? [
        formatBytes(preview.sizeBytes),
        manifest.compression ? manifest.compression.toUpperCase() : "",
        `${manifest.kdf} / ${manifest.cipher}`,
      ]
        .filter(Boolean)
        .join(" · ")
    : "";

  const decryptErrorText = !usingVaultAuto ? (preview?.decryptError ?? "") : "";
  const replaceWarningText =
    restoreMode === "replace"
      ? "当前已选「完整覆盖」：快照外账号、分组与 Hosts 将被移除，本机路径保留"
      : "";
  const footerFeedbackMessage = decryptErrorText || replaceWarningText;
  const footerFeedbackTestId = decryptErrorText
    ? "webdav-decrypt-error"
    : replaceWarningText
      ? "webdav-replace-warning"
      : undefined;
  const footerFeedbackTitle = decryptErrorText
    ? decryptErrorText
    : replaceWarningText
      ? "当前已选「完整覆盖」：本机未包含在此快照中的账号、分组与 Hosts 方案将被移除，本机客户端路径保留不变。"
      : undefined;

  const handleClose = () => {
    if (!applyBusy) {
      onCancel();
    }
  };

  return (
    <MoteHaloDialogFrame
      open={Boolean(preview)}
      onClose={handleClose}
      dismissible={!applyBusy}
      title="确认从云端快照恢复"
      subtitle="已完成归档完整性校验 · 请核对来源设备、模块差异与恢复模式，本机自定义路径将自动保留"
      size="lg"
      fixedHeight="min(590px, 84vh)"
      footer={
        <div className="flex w-full items-center justify-between gap-4">
          <MoteHaloInlineFeedback
            message={footerFeedbackMessage}
            tone="danger"
            testId={footerFeedbackTestId}
            title={footerFeedbackTitle}
          />
          <div className="flex shrink-0 items-center gap-2">
            <MoteHaloButton size="sm" variant="secondary" disabled={applyBusy} onClick={handleClose}>
              取消
            </MoteHaloButton>
            <MoteHaloButton
              size="sm"
              variant={restoreMode === "replace" ? "danger" : "primary"}
              disabled={applyBusy || (!usingVaultAuto && !customDecryptPwd.trim())}
              onClick={onConfirm}
            >
              {applyBusy
                ? "正在解密并写入..."
                : restoreMode === "replace"
                  ? "确认完整覆盖恢复"
                  : "确认智能合并恢复"}
            </MoteHaloButton>
          </div>
        </div>
      }
    >
      {preview && manifest ? (
      <div className="flex flex-col gap-3.5" data-testid="webdav-restore-confirm-dialog">
        {/* 4 格元数据摘要 */}
        <div
          className="grid grid-cols-1 gap-2.5 rounded-[11px] p-3.5 text-xs sm:grid-cols-2"
          style={{
            backgroundColor: "var(--motehalo-app-bg)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <div>
            <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              快照文件名
            </div>
            <div className="mt-0.5 break-all font-mono font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              {preview.fileName}
            </div>
          </div>
          <div>
            <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              备份时间与来源设备
            </div>
            <div className="mt-0.5 font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
              {formatWebdavDateTime(manifest.createdAtMs)}
              {manifest.deviceName ? ` · ${manifest.deviceName}` : ""}
            </div>
          </div>
          <div>
            <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              归档大小与算法
            </div>
            <div className="mt-0.5 font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
              {algoText}
            </div>
          </div>
          <div>
            <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              包含核心模块
            </div>
            <div className="mt-0.5 font-semibold" style={{ color: "var(--motehalo-accent)" }}>
              {summaryText}
            </div>
          </div>
        </div>

        {/* 差异预览面板 */}
        {preview.unlocked && <WebdavDiffPreviewPanel diff={activeDiff} />}

        {/* 恢复模式单选卡片 */}
        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          {(
            [
              {
                id: "merge" as const,
                title: "智能合并（推荐）",
                desc: "按更新时间增量合并 AI 账号、分组、Hosts 方案与设置，保留本地较新修改",
                danger: false,
              },
              {
                id: "replace" as const,
                title: "完整覆盖",
                desc: "用此份云端快照替换本机账号、分组、Hosts 方案与设置（保留本机路径）",
                danger: true,
              },
            ] as const
          ).map((opt) => {
            const checked = restoreMode === opt.id;
            return (
              <label
                key={opt.id}
                className="flex cursor-pointer items-start gap-2.5 rounded-[11px] p-3 text-xs transition-all"
                style={{
                  backgroundColor: checked
                    ? opt.danger
                      ? "var(--motehalo-danger-soft)"
                      : "var(--motehalo-accent-soft)"
                    : "var(--motehalo-app-bg)",
                  border: checked
                    ? `1.5px solid ${opt.danger ? "var(--motehalo-danger)" : "var(--motehalo-accent)"}`
                    : "1.5px solid var(--motehalo-border)",
                }}
              >
                <input
                  type="radio"
                  name="motehalo-webdav-restore-mode"
                  checked={checked}
                  onChange={() => onChangeMode(opt.id)}
                  className="mt-0.5"
                />
                <div>
                  <div
                    className="font-semibold"
                    style={{ color: opt.danger ? "var(--motehalo-danger)" : "var(--motehalo-text-primary)" }}
                  >
                    {opt.title}
                  </div>
                  <div className="mt-0.5 text-[11px] leading-4" style={{ color: "var(--motehalo-text-secondary)" }}>
                    {opt.desc}
                  </div>
                </div>
              </label>
            );
          })}
        </div>

        {/* 解密密码校验区 */}
        {usingVaultAuto ? (
          <div
            className="flex flex-wrap items-center justify-between gap-2 rounded-[10px] px-3.5 py-2.5 text-xs"
            style={{
              backgroundColor: "var(--motehalo-success-soft)",
              color: "var(--motehalo-success)",
            }}
          >
            <span className="inline-flex items-center gap-1.5 font-medium">
              <CheckCircle2 size={14} />
              已使用本机 SecretVault 托管同步主密码自动完成校验与差异预览
            </span>
            <button
              type="button"
              onClick={onToggleCustomDecryptPwd}
              className="text-[11px] font-semibold underline cursor-pointer hover:opacity-80"
            >
              改用其他密码
            </button>
          </div>
        ) : (
          <div className="flex flex-col gap-2">
            <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              <KeyRound size={13} style={{ color: "var(--motehalo-accent)" }} />
              <span>输入解密主密码（若此快照由其他密码加密，输入后点击解密预览）</span>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <div className="min-w-[220px] flex-1">
                <MoteHaloInput
                  type="password"
                  value={customDecryptPwd}
                  onChange={(e) => onChangeDecryptPwd(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && customDecryptPwd.trim() && !previewBusy && !applyBusy) {
                      e.preventDefault();
                      onDecryptPreview();
                    }
                  }}
                  placeholder="输入备份时的同步加密主密码..."
                />
              </div>
              <MoteHaloButton
                size="sm"
                variant="secondary"
                disabled={!customDecryptPwd.trim() || previewBusy || applyBusy}
                onClick={onDecryptPreview}
                icon={<Lock size={13} />}
              >
                {previewBusy ? "解密中..." : "解密预览差异"}
              </MoteHaloButton>
            </div>
          </div>
        )}
      </div>
      ) : null}
    </MoteHaloDialogFrame>
  );
};
