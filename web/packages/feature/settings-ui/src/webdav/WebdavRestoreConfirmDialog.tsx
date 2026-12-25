import React from "react";
import { CheckCircle2, KeyRound, Lock } from "lucide-react";
import { formatBytes } from "@motehalo/core-foundation";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatWebdavDateTime,
  type WebdavRestorePreviewResult,
} from "@motehalo/domain";
import "../locales/zh-CN";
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
  useAppLocale();
  const manifest = preview?.manifest;
  const st = manifest?.stats;
  const totalAccounts = Object.values(st?.aiPlatformCounts ?? {}).reduce(
    (sum, n) => sum + (Number.isFinite(n) ? n : 0),
    0,
  );
  const summaryParts = st
    ? [
        t("settings:webdav.dlgStatSettings", { mark: st.hasSettings ? "✓" : "—" }),
        st.hasTaskbarConfig ? t("settings:webdav.dlgStatTaskbar") : "",
        t("settings:webdav.dlgStatAccounts", { count: totalAccounts }),
        st.proxyCount ? t("settings:webdav.dlgStatProxies", { count: st.proxyCount }) : "",
        st.instanceCount ? t("settings:webdav.dlgStatInstances", { count: st.instanceCount }) : "",
        t("settings:webdav.dlgStatGroups", { count: st.groupCount }),
        t("settings:webdav.dlgStatHosts", { count: st.hostsProfileCount }),
        st.freebiesKeyCount ? t("settings:webdav.dlgStatFreebies", { count: st.freebiesKeyCount }) : "",
        st.traceKeyCount ? t("settings:webdav.dlgStatTrace", { count: st.traceKeyCount }) : "",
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
    restoreMode === "replace" ? t("settings:webdav.dlgReplaceWarnShort") : "";
  const footerFeedbackMessage = decryptErrorText || replaceWarningText;
  const footerFeedbackTestId = decryptErrorText
    ? "webdav-decrypt-error"
    : replaceWarningText
      ? "webdav-replace-warning"
      : undefined;
  const footerFeedbackTitle = decryptErrorText
    ? decryptErrorText
    : replaceWarningText
      ? t("settings:webdav.dlgReplaceWarnLong")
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
      title={t("settings:webdav.dlgTitle")}
      subtitle={t("settings:webdav.dlgSubtitle")}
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
              {t("settings:webdav.dlgCancel")}
            </MoteHaloButton>
            <MoteHaloButton
              size="sm"
              variant={restoreMode === "replace" ? "danger" : "primary"}
              disabled={applyBusy || (!usingVaultAuto && !customDecryptPwd.trim())}
              onClick={onConfirm}
            >
              {applyBusy
                ? t("settings:webdav.dlgApplying")
                : restoreMode === "replace"
                  ? t("settings:webdav.dlgConfirmReplace")
                  : t("settings:webdav.dlgConfirmMerge")}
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
              {t("settings:webdav.dlgFileName")}
            </div>
            <div className="mt-0.5 break-all font-mono font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              {preview.fileName}
            </div>
          </div>
          <div>
            <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("settings:webdav.dlgTimeAndDevice")}
            </div>
            <div className="mt-0.5 font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
              {formatWebdavDateTime(manifest.createdAtMs)}
              {manifest.deviceName ? ` · ${manifest.deviceName}` : ""}
            </div>
          </div>
          <div>
            <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("settings:webdav.dlgSizeAndAlgo")}
            </div>
            <div className="mt-0.5 font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
              {algoText}
            </div>
          </div>
          <div>
            <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("settings:webdav.dlgModules")}
            </div>
            <div className="mt-0.5 font-semibold" style={{ color: "var(--motehalo-accent-text)" }}>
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
                title: t("settings:webdav.dlgModeMergeTitle"),
                desc: t("settings:webdav.dlgModeMergeDesc"),
                danger: false,
              },
              {
                id: "replace" as const,
                title: t("settings:webdav.dlgModeReplaceTitle"),
                desc: t("settings:webdav.dlgModeReplaceDesc"),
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
                    style={{ color: opt.danger ? "var(--motehalo-danger-text)" : "var(--motehalo-text-primary)" }}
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
              color: "var(--motehalo-success-text)",
            }}
          >
            <span className="inline-flex items-center gap-1.5 font-medium">
              <CheckCircle2 size={14} />
              {t("settings:webdav.dlgVaultAutoOk")}
            </span>
            <button
              type="button"
              onClick={onToggleCustomDecryptPwd}
              className="text-[11px] font-semibold underline cursor-pointer hover:opacity-80"
            >
              {t("settings:webdav.dlgUseOtherPass")}
            </button>
          </div>
        ) : (
          <div className="flex flex-col gap-2">
            <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              <KeyRound size={13} style={{ color: "var(--motehalo-accent-text)" }} />
              <span>{t("settings:webdav.dlgEnterPassHeading")}</span>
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
                  placeholder={t("settings:webdav.dlgEnterPassPlaceholder")}
                />
              </div>
              <MoteHaloButton
                size="sm"
                variant="secondary"
                disabled={!customDecryptPwd.trim() || previewBusy || applyBusy}
                onClick={onDecryptPreview}
                icon={<Lock size={13} />}
              >
                {previewBusy ? t("settings:webdav.dlgDecrypting") : t("settings:webdav.dlgDecryptPreviewBtn")}
              </MoteHaloButton>
            </div>
          </div>
        )}
      </div>
      ) : null}
    </MoteHaloDialogFrame>
  );
};
