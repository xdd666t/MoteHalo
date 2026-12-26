import React, { useRef, useState } from "react";
import { CheckCircle2, FolderInput, Loader2, Lock, Upload } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloInlineFeedback, MoteHaloInput } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  PlatformBrandIcon,
  getAIPlatformPlugin,
  maskEmailsInText,
  maskIdentity,
  type AIPlatformClientPlugin,
  type ClientStatus,
  type ImportPreviewResult,
} from "@motehalo/ai-sdk";

export interface ImportWizardFileTabProps {
  readonly registeredNames: string;
  readonly preview: ImportPreviewResult | null;
  readonly passphrase: string;
  readonly previewError: string;
  readonly selectedPlatforms: Readonly<Record<string, boolean>>;
  readonly importGroups: boolean;
  readonly refreshAfter: boolean;
  readonly parsing: boolean;
  readonly committing: boolean;
  readonly chosenCount: number;
  readonly privacyMode?: boolean;
  readonly onChangePassphrase: (v: string) => void;
  readonly onTogglePlatform: (pid: string, checked: boolean) => void;
  readonly onChangeImportGroups: (v: boolean) => void;
  readonly onChangeRefreshAfter: (v: boolean) => void;
  readonly onPickFiles: (fallbackClick: () => void) => void;
  readonly onBrowserFiles: (files: readonly File[]) => void;
  readonly onDecryptPreview: () => void;
  readonly onCommit: () => void;
}

export const ImportWizardFileTab: React.FC<ImportWizardFileTabProps> = ({
  registeredNames,
  preview,
  passphrase,
  previewError,
  selectedPlatforms,
  importGroups,
  refreshAfter,
  parsing,
  committing,
  chosenCount,
  privacyMode = false,
  onChangePassphrase,
  onTogglePlatform,
  onChangeImportGroups,
  onChangeRefreshAfter,
  onPickFiles,
  onBrowserFiles,
  onDecryptPreview,
  onCommit,
}) => {
  useAppLocale();
  const [dragActive, setDragActive] = useState(false);
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  return (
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
          const dropped = Array.from(e.dataTransfer.files ?? []);
          if (dropped.length > 0) onBrowserFiles(dropped);
        }}
        className={`flex flex-col items-center justify-center gap-2 rounded-[12px] px-4 text-center transition-all duration-200 ${
          preview ? "py-4" : "py-9"
        }`}
        style={{
          backgroundColor: dragActive ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
          border: dragActive ? "1.5px dashed var(--motehalo-accent)" : "1.5px dashed var(--motehalo-border-strong)",
        }}
      >
        <Upload size={20} style={{ color: "var(--motehalo-accent-text)" }} />
        <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {t("aiWorkbench:importWizard.dropTitle")}
        </div>
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("aiWorkbench:importWizard.dropDesc", { platforms: registeredNames || t("aiWorkbench:importWizard.allRegisteredFallback") })}
        </div>
        <div className="flex flex-wrap items-center justify-center gap-2 pt-1">
          <MoteHaloButton
            size="sm"
            variant="primary"
            data-testid="import-pick-file-btn"
            disabled={parsing}
            onClick={() => onPickFiles(() => fileInputRef.current?.click())}
          >
            {parsing ? t("aiWorkbench:importWizard.parsingBtn") : t("aiWorkbench:importWizard.pickFileBtn")}
          </MoteHaloButton>
          <input
            ref={fileInputRef}
            data-testid="import-file-input"
            type="file"
            multiple
            accept=".zip,.json,.txt,.motehalo"
            className="hidden"
            onChange={(e) => {
              const selected = Array.from(e.target.files ?? []);
              e.target.value = "";
              if (selected.length > 0) onBrowserFiles(selected);
            }}
          />
        </div>
      </div>

      {preview?.needsPassphrase && (
        <div
          className="flex flex-col gap-2 rounded-[11px] p-3.5"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
        >
          <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            <Lock size={13} style={{ color: "var(--motehalo-accent-text)" }} />
            {t("aiWorkbench:importWizard.encryptedPrompt", { source: preview.sourceLabel })}
          </div>
          <div className="flex items-center gap-2">
            <MoteHaloInput
              data-testid="import-passphrase-input"
              type="password"
              value={passphrase}
              onChange={(e) => onChangePassphrase(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && !parsing && passphrase.trim()) {
                  e.preventDefault();
                  onDecryptPreview();
                }
              }}
              placeholder={t("aiWorkbench:importWizard.passphrasePlaceholder")}
            />
            <MoteHaloButton
              data-testid="import-decrypt-btn"
              variant="primary"
              disabled={parsing || !passphrase.trim()}
              onClick={onDecryptPreview}
            >
              {t("aiWorkbench:importWizard.decryptPreviewBtn")}
            </MoteHaloButton>
          </div>
        </div>
      )}

      {preview && !preview.needsPassphrase && (
        <div
          data-testid="import-preview-card"
          className="flex flex-col gap-3 rounded-[12px] p-3.5"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
        >
          <div className="flex items-center justify-between gap-2 text-xs">
            <div className="min-w-0">
              <span className="font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                {preview.sourceLabel}
              </span>
              <span className="ml-2 font-mono text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {preview.detectedFormat}
              </span>
            </div>
            <MoteHaloBadge tone="accent">{t("aiWorkbench:importWizard.totalAccountsBadge", { count: preview.totalAccounts })}</MoteHaloBadge>
          </div>

          <div className="grid grid-cols-3 gap-2">
            {(preview.platforms ?? []).map((p) => {
              const pPlugin = getAIPlatformPlugin(p.platform);
              const checked = Boolean(selectedPlatforms[p.platform]);
              return (
                <label
                  key={p.platform}
                  title={
                    p.samples && p.samples.length > 0
                      ? p.samples.map((s) => maskIdentity(s, privacyMode)).join(", ")
                      : undefined
                  }
                  className="flex cursor-pointer flex-col gap-1 rounded-[10px] p-2.5 text-xs"
                  style={{
                    backgroundColor: "var(--motehalo-surface)",
                    border: checked && p.count > 0 ? "1.5px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                    opacity: p.count === 0 ? 0.55 : 1,
                  }}
                >
                  <div className="flex items-center justify-between gap-1">
                    <span className="flex items-center gap-1.5 font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                      <PlatformBrandIcon platformId={p.platform} size={13} />
                      {pPlugin?.displayName ?? p.label ?? p.platform}
                    </span>
                    <input
                      type="checkbox"
                      disabled={p.count === 0}
                      checked={checked && p.count > 0}
                      onChange={(e) => onTogglePlatform(p.platform, e.target.checked)}
                      className="h-3.5 w-3.5 cursor-pointer accent-[var(--motehalo-accent)]"
                    />
                  </div>
                  <div className="font-mono text-[11px] tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
                    {t("aiWorkbench:importWizard.platformCounts", { added: p.newCount, merged: p.mergeCount })}
                  </div>
                </label>
              );
            })}
          </div>

          {preview.skippedPlatforms && preview.skippedPlatforms.length > 0 && (
            <div className="rounded-[8px] px-2.5 py-1.5 text-[11px]" style={{ backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-text-secondary)" }}>
              {t("aiWorkbench:importWizard.skippedPlatforms", { list: preview.skippedPlatforms.map((s) => `${s.platform} (${s.count})`).join(t("aiWorkbench:common.listSep")) })}
            </div>
          )}

          {preview.warnings && preview.warnings.length > 0 && (
            <div
              className="rounded-[8px] px-2.5 py-1.5 text-[11px]"
              style={{ backgroundColor: "var(--motehalo-warning-soft)", color: "var(--motehalo-warning-text)" }}
            >
              {maskEmailsInText(preview.warnings.join(t("aiWorkbench:common.semiSep")), privacyMode)}
            </div>
          )}

          <div className="flex flex-wrap items-center justify-between gap-2 pt-1 text-xs">
            <div className="flex flex-wrap items-center gap-3" style={{ color: "var(--motehalo-text-secondary)" }}>
              {preview.groupCount > 0 && (
                <label className="inline-flex cursor-pointer items-center gap-1.5">
                  <input
                    type="checkbox"
                    checked={importGroups}
                    onChange={(e) => onChangeImportGroups(e.target.checked)}
                    className="h-3.5 w-3.5 accent-[var(--motehalo-accent)]"
                  />
                  {t("aiWorkbench:importWizard.syncGroupsLabel", { count: preview.groupCount })}
                </label>
              )}
              <label className="inline-flex cursor-pointer items-center gap-1.5">
                <input
                  type="checkbox"
                  checked={refreshAfter}
                  onChange={(e) => onChangeRefreshAfter(e.target.checked)}
                  className="h-3.5 w-3.5 accent-[var(--motehalo-accent)]"
                />
                {t("aiWorkbench:importWizard.refreshAfterLabel")}
              </label>
            </div>
            <MoteHaloButton
              variant="primary"
              data-testid="import-commit-btn"
              disabled={committing || chosenCount === 0 || !preview.previewId}
              icon={committing ? <Loader2 size={13} className="animate-spin" /> : <CheckCircle2 size={13} />}
              onClick={onCommit}
            >
              {committing ? t("aiWorkbench:importWizard.committingBtn") : t("aiWorkbench:importWizard.commitBtn", { count: chosenCount })}
            </MoteHaloButton>
          </div>
        </div>
      )}

      <MoteHaloInlineFeedback message={maskEmailsInText(previewError, privacyMode)} tone="danger" testId="import-preview-error" />
    </div>
  );
};

export interface ImportWizardLocalTabProps {
  readonly platform: string;
  readonly currentLabel: string;
  readonly currentPlugin?: AIPlatformClientPlugin;
  readonly clientStatus?: ClientStatus;
  readonly partitionKey: string;
  readonly isImportingLocal: boolean;
  readonly importingAllLocal: boolean;
  readonly onChangePartitionKey: (key: string) => void;
  readonly onImportLocal: () => void;
  readonly onImportAllLocal: () => void;
  readonly onClose: () => void;
}

export const ImportWizardLocalTab: React.FC<ImportWizardLocalTabProps> = ({
  platform,
  currentLabel,
  currentPlugin,
  clientStatus,
  partitionKey,
  isImportingLocal,
  importingAllLocal,
  onChangePartitionKey,
  onImportLocal,
  onImportAllLocal,
  onClose,
}) => {
  useAppLocale();
  return (
  <div
    className="flex flex-col gap-3 rounded-[12px] p-4"
    style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
  >
    <div className="flex items-center justify-between gap-2">
      <span className="text-[13px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
        {t("aiWorkbench:importWizard.localDetectTitle", { label: currentLabel })}
      </span>
      <MoteHaloBadge tone={clientStatus?.detected ? "success" : "neutral"} dot>
        {clientStatus?.detected ? t("aiWorkbench:importWizard.detectedBadge") : t("aiWorkbench:importWizard.notDetectedBadge")}
      </MoteHaloBadge>
    </div>
    {currentPlugin?.renderImportLocalExtras?.({
      platform,
      partitionKey,
      onChangePartitionKey,
      onDone: onClose,
    })}
    <div
      className="rounded-[9px] px-3 py-2 font-mono text-[11px] break-all"
      style={{ backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-text-secondary)" }}
    >
      {clientStatus?.credentialPath || t("aiWorkbench:importWizard.credPathFallback")}
    </div>
    <p className="text-xs leading-5" style={{ color: "var(--motehalo-text-secondary)" }}>
      {currentPlugin?.localImportDesc ??
        t("aiWorkbench:importWizard.localDescDefault", { label: currentLabel })}
    </p>
    <div className="flex flex-wrap items-center gap-2.5 pt-1">
      <MoteHaloButton
        variant="primary"
        className="min-w-[232px]"
        disabled={isImportingLocal || importingAllLocal}
        icon={isImportingLocal ? <Loader2 size={14} className="animate-spin" /> : <FolderInput size={14} />}
        onClick={onImportLocal}
      >
        {isImportingLocal ? t("aiWorkbench:importWizard.importingLocalBtn") : t("aiWorkbench:importWizard.importLocalBtn", { label: currentLabel })}
      </MoteHaloButton>
      <MoteHaloButton
        variant="secondary"
        className="min-w-[172px]"
        data-testid="import-all-local-btn"
        disabled={isImportingLocal || importingAllLocal}
        icon={importingAllLocal ? <Loader2 size={14} className="animate-spin" /> : <FolderInput size={14} />}
        onClick={onImportAllLocal}
      >
        {importingAllLocal ? t("aiWorkbench:importWizard.importingAllBtn") : t("aiWorkbench:importWizard.importAllBtn")}
      </MoteHaloButton>
    </div>
  </div>
  );
};
