import React from "react";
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
  Sparkles,
  Trash2,
} from "lucide-react";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloIconButton,
  MoteHaloInlineFeedback,
  MoteHaloInput,
  MoteHaloSwitch,
} from "@motehalo/core-design-system";
import { formatShortDateTime, type AutoBackupEntry, type AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { t, useAppLocale } from "@motehalo/core-i18n";

export type ExportMode = "encrypted" | "cockpit_json";

interface ExportTrackMeta {
  readonly id: ExportMode;
  readonly titleKey: string;
  readonly descKey: string;
  readonly singleDescKey: string;
  readonly badgeKey: string;
  readonly tone: "accent" | "success" | "neutral" | "warning";
}

const ExportTracks: readonly ExportTrackMeta[] = [
  {
    id: "encrypted",
    titleKey: "aiWorkbench:backup.trackEncryptedTitle",
    descKey: "aiWorkbench:backup.trackEncryptedDesc",
    singleDescKey: "aiWorkbench:backup.trackEncryptedSingleDesc",
    badgeKey: "aiWorkbench:backup.trackEncryptedBadge",
    tone: "success",
  },
  {
    id: "cockpit_json",
    titleKey: "aiWorkbench:backup.trackCockpitTitle",
    descKey: "aiWorkbench:backup.trackCockpitDesc",
    singleDescKey: "aiWorkbench:backup.trackCockpitSingleDesc",
    badgeKey: "aiWorkbench:backup.trackCockpitBadge",
    tone: "warning",
  },
];

export interface BackupExportTabProps {
  readonly isSingleAccount: boolean;
  readonly singleAccountLabel?: string;
  readonly singlePlatformLabel: string;
  readonly scopedIds?: readonly string[];
  readonly platform: string;
  readonly plugins: readonly AIPlatformClientPlugin[];
  readonly mode: ExportMode;
  readonly passphrase: string;
  readonly showPassphrase: boolean;
  readonly cockpitRiskAck: boolean;
  readonly savingFile: boolean;
  readonly copied: boolean;
  readonly errorText: string;
  readonly onChangePlatform: (p: string) => void;
  readonly onSelectMode: (m: ExportMode) => void;
  readonly onChangePassphrase: (v: string) => void;
  readonly onToggleShowPassphrase: () => void;
  readonly onChangeCockpitAck: (checked: boolean) => void;
  readonly onExport: (toFile: boolean) => void;
}

export const BackupExportTab: React.FC<BackupExportTabProps> = ({
  isSingleAccount,
  singleAccountLabel,
  singlePlatformLabel,
  scopedIds,
  platform,
  plugins,
  mode,
  passphrase,
  showPassphrase,
  cockpitRiskAck,
  savingFile,
  copied,
  errorText,
  onChangePlatform,
  onSelectMode,
  onChangePassphrase,
  onToggleShowPassphrase,
  onChangeCockpitAck,
  onExport,
}) => {
  useAppLocale();
  return (
  <div className="flex flex-col gap-3">
    <div className="flex items-center justify-between gap-2 text-xs">
      <span className="font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:backup.scopeLabel")}</span>
      {isSingleAccount ? (
        <MoteHaloBadge tone="accent">
          {singleAccountLabel} · {singlePlatformLabel}
        </MoteHaloBadge>
      ) : scopedIds ? (
        <MoteHaloBadge tone="accent">{t("aiWorkbench:backup.lockedAccountsBadge", { count: scopedIds.length })}</MoteHaloBadge>
      ) : (
        <select
          value={platform}
          onChange={(e) => onChangePlatform(e.target.value)}
          className="h-7 rounded-[8px] px-2.5 text-xs outline-none cursor-pointer"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            color: "var(--motehalo-text-primary)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <option value="all">{t("aiWorkbench:backup.scopeAllOption", { count: plugins.length })}</option>
          {plugins.map((p) => (
            <option key={p.id} value={p.id}>
              {t("aiWorkbench:backup.scopeSingleOption", { name: p.displayName })}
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
            onClick={() => onSelectMode(tr.id)}
            className="motehalo-focus-ring flex flex-col gap-1 rounded-[11px] p-3 text-left cursor-pointer transition-colors"
            style={{
              backgroundColor: selected ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
              border: selected ? "1.5px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
            }}
          >
            <div className="flex items-center justify-between gap-1.5">
              <span className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                {t(tr.titleKey)}
              </span>
              <MoteHaloBadge tone={tr.tone}>{t(tr.badgeKey)}</MoteHaloBadge>
            </div>
            <p className="text-[11px] leading-4" style={{ color: "var(--motehalo-text-secondary)" }}>
              {isSingleAccount ? t(tr.singleDescKey) : t(tr.descKey)}
            </p>
          </button>
        );
      })}
    </div>

    {mode === "encrypted" && (
      <div
        className="flex min-h-[90px] flex-col justify-center gap-1.5 rounded-[11px] p-3 motehalo-animate-fade"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-center justify-between gap-2">
          <label className="flex items-center gap-1 text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
            <Lock size={11} />
            {t("aiWorkbench:backup.passphraseLabel")}
          </label>
          <span className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("aiWorkbench:backup.passphraseHint")}
          </span>
        </div>
        <div className="relative">
          <MoteHaloInput
            data-testid="export-passphrase-input"
            type={showPassphrase ? "text" : "password"}
            value={passphrase}
            onChange={(e) => onChangePassphrase(e.target.value)}
            placeholder={t("aiWorkbench:backup.passphrasePlaceholder")}
            className="pr-9"
          />
          <button
            type="button"
            data-testid="export-passphrase-toggle"
            aria-label={showPassphrase ? t("aiWorkbench:backup.hidePassphraseAria") : t("aiWorkbench:backup.showPassphraseAria")}
            title={showPassphrase ? t("aiWorkbench:backup.hidePassphraseAria") : t("aiWorkbench:backup.showPassphraseAria")}
            onClick={onToggleShowPassphrase}
            className="motehalo-focus-ring absolute right-2 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded-[6px] cursor-pointer transition-colors hover:bg-[var(--motehalo-surface)]"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            {showPassphrase ? <EyeOff size={13} /> : <Eye size={13} />}
          </button>
        </div>
      </div>
    )}

    {mode === "cockpit_json" && (
      <div
        data-testid="export-cockpit-warning"
        className="flex min-h-[90px] flex-col justify-center gap-2 rounded-[11px] p-3 text-xs motehalo-animate-fade"
        style={{
          backgroundColor: "var(--motehalo-warning-soft, rgba(217, 119, 6, 0.1))",
          border: "1px solid var(--motehalo-warning)",
        }}
      >
        <div className="flex items-start gap-2" style={{ color: "var(--motehalo-warning)" }}>
          <AlertTriangle size={14} className="mt-0.5 shrink-0" />
          <span className="leading-4">
            {t("aiWorkbench:backup.cockpitWarning")}
          </span>
        </div>
        <label
          className="flex cursor-pointer items-center gap-2 text-[11px] font-medium"
          style={{ color: "var(--motehalo-text-primary)" }}
        >
          <input
            type="checkbox"
            data-testid="export-cockpit-ack"
            checked={cockpitRiskAck}
            onChange={(e) => onChangeCockpitAck(e.target.checked)}
          />
          <span>{t("aiWorkbench:backup.cockpitAckLabel")}</span>
        </label>
      </div>
    )}

    <div className="flex items-center gap-2.5 pt-1" data-testid="export-action-row">
      <div className="flex shrink-0 items-center gap-2">
        <MoteHaloButton
          variant="primary"
          data-testid="export-save-file-btn"
          disabled={savingFile || (mode === "cockpit_json" && !cockpitRiskAck)}
          icon={<Download size={13} />}
          onClick={() => onExport(true)}
        >
          {t("aiWorkbench:backup.saveFileBtn")}
        </MoteHaloButton>
        <MoteHaloButton
          variant="secondary"
          data-testid="export-copy-btn"
          disabled={mode === "cockpit_json" && !cockpitRiskAck}
          icon={copied ? <Check size={13} /> : <Copy size={13} />}
          className="min-w-[126px]"
          style={
            copied
              ? {
                  border: "1px solid var(--motehalo-success)",
                  color: "var(--motehalo-success)",
                  backgroundColor: "var(--motehalo-success-soft)",
                }
              : undefined
          }
          onClick={() => onExport(false)}
        >
          {copied ? t("aiWorkbench:backup.copiedBtn") : t("aiWorkbench:backup.copyBtn")}
        </MoteHaloButton>
      </div>
      <MoteHaloInlineFeedback message={errorText} tone="danger" testId="export-inline-error" />
    </div>
  </div>
  );
};

export interface BackupHistoryTabProps {
  readonly backupDir: string;
  readonly backups: readonly AutoBackupEntry[];
  readonly abEnabled: boolean;
  readonly abInterval: number;
  readonly abRetDays: number;
  readonly abMaxCount: number;
  readonly abFormat: "vault" | "encrypted";
  readonly backupPassphrase: string;
  readonly showBackupPassphrase: boolean;
  readonly activeAction: null | "save_file" | "create_backup" | "restore_backup";
  readonly restoreConfirm: AutoBackupEntry | null;
  readonly errorText: string;
  readonly onChangeAbEnabled: (v: boolean) => void;
  readonly onChangeAbInterval: (v: number) => void;
  readonly onChangeAbRetDays: (v: number) => void;
  readonly onChangeAbMaxCount: (v: number) => void;
  readonly onChangeAbFormat: (v: "vault" | "encrypted") => void;
  readonly onChangeBackupPassphrase: (v: string) => void;
  readonly onToggleShowBackupPassphrase: () => void;
  readonly onCreateBackup: () => void;
  readonly onCleanupBackups: () => void;
  readonly onOpenBackupDir: () => void;
  readonly onSaveAutoBackupPolicy: () => void;
  readonly onRequestRestore: (entry: AutoBackupEntry | null) => void;
  readonly onConfirmRestore: (entry: AutoBackupEntry) => void;
  readonly onDeleteBackup: (fileName: string) => void;
}

export const BackupHistoryTab: React.FC<BackupHistoryTabProps> = ({
  backupDir,
  backups,
  abEnabled,
  abInterval,
  abRetDays,
  abMaxCount,
  abFormat,
  backupPassphrase,
  showBackupPassphrase,
  activeAction,
  restoreConfirm,
  errorText,
  onChangeAbEnabled,
  onChangeAbInterval,
  onChangeAbRetDays,
  onChangeAbMaxCount,
  onChangeAbFormat,
  onChangeBackupPassphrase,
  onToggleShowBackupPassphrase,
  onCreateBackup,
  onCleanupBackups,
  onOpenBackupDir,
  onSaveAutoBackupPolicy,
  onRequestRestore,
  onConfirmRestore,
  onDeleteBackup,
}) => {
  useAppLocale();
  return (
  <div className="flex flex-1 flex-col gap-3">
    <div
      className="flex flex-col gap-2.5 rounded-[11px] p-3"
      style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
    >
      <div className="flex items-center justify-between gap-2">
        <div>
          <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("aiWorkbench:backup.autoBackupTitle")}
          </div>
          <div className="truncate font-mono text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("aiWorkbench:backup.backupDirPrefix", { dir: backupDir || "backups/ai" })}
          </div>
        </div>
        <MoteHaloSwitch checked={abEnabled} onChange={onChangeAbEnabled} ariaLabel={t("aiWorkbench:backup.autoBackupAria")} />
      </div>

      <div className="grid grid-cols-4 gap-2 text-[11px]">
        <label className="flex flex-col gap-1" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("aiWorkbench:backup.intervalLabel")}
          <MoteHaloInput
            type="number"
            value={String(abInterval)}
            onChange={(e) => onChangeAbInterval(Math.max(1, Number(e.target.value) || 24))}
          />
        </label>
        <label className="flex flex-col gap-1" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("aiWorkbench:backup.retentionDaysLabel")}
          <MoteHaloInput
            type="number"
            value={String(abRetDays)}
            onChange={(e) => onChangeAbRetDays(Math.max(1, Number(e.target.value) || 15))}
          />
        </label>
        <label className="flex flex-col gap-1" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("aiWorkbench:backup.maxCountLabel")}
          <MoteHaloInput
            type="number"
            value={String(abMaxCount)}
            onChange={(e) => onChangeAbMaxCount(Math.max(1, Number(e.target.value) || 20))}
          />
        </label>
        <label className="flex flex-col gap-1" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("aiWorkbench:backup.formatLabel")}
          <select
            value={abFormat}
            onChange={(e) => onChangeAbFormat(e.target.value === "encrypted" ? "encrypted" : "vault")}
            className="h-9 rounded-[8px] px-2 text-xs outline-none"
            style={{ backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-text-primary)", border: "1px solid var(--motehalo-border)" }}
          >
            <option value="vault">{t("aiWorkbench:backup.formatVault")}</option>
            <option value="encrypted">{t("aiWorkbench:backup.formatEncrypted")}</option>
          </select>
        </label>
      </div>

      {abFormat === "encrypted" && (
        <div>
          <label className="mb-1 flex items-center gap-1 text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
            <Lock size={11} />
            {t("aiWorkbench:backup.manualPassphraseLabel")}
          </label>
          <div className="relative">
            <MoteHaloInput
              type={showBackupPassphrase ? "text" : "password"}
              value={backupPassphrase}
              onChange={(e) => onChangeBackupPassphrase(e.target.value)}
              placeholder={t("aiWorkbench:backup.passphrasePlaceholder")}
              className="pr-9"
            />
            <button
              type="button"
              aria-label={showBackupPassphrase ? t("aiWorkbench:backup.hideBackupPassphraseAria") : t("aiWorkbench:backup.showBackupPassphraseAria")}
              onClick={onToggleShowBackupPassphrase}
              className="motehalo-focus-ring absolute right-2 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded-[6px] cursor-pointer transition-colors hover:bg-[var(--motehalo-surface)]"
              style={{ color: "var(--motehalo-text-tertiary)" }}
            >
              {showBackupPassphrase ? <EyeOff size={13} /> : <Eye size={13} />}
            </button>
          </div>
        </div>
      )}

      <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
        <div className="flex flex-wrap items-center gap-1.5">
          <MoteHaloButton
            size="sm"
            variant="primary"
            disabled={activeAction === "create_backup"}
            icon={<Archive size={12} />}
            onClick={onCreateBackup}
          >
            {t("aiWorkbench:backup.createBackupBtn")}
          </MoteHaloButton>
          <MoteHaloButton size="sm" variant="secondary" icon={<Sparkles size={12} />} onClick={onCleanupBackups}>
            {t("aiWorkbench:backup.cleanupBtn")}
          </MoteHaloButton>
          <MoteHaloButton size="sm" variant="ghost" icon={<FolderOpen size={12} />} onClick={onOpenBackupDir}>
            {t("aiWorkbench:backup.openDirBtn")}
          </MoteHaloButton>
        </div>
        <MoteHaloButton size="sm" variant="soft" onClick={onSaveAutoBackupPolicy}>
          {t("aiWorkbench:backup.savePolicyBtn")}
        </MoteHaloButton>
      </div>
    </div>

    <div className="flex min-h-[120px] flex-1 flex-col gap-1.5 overflow-y-auto pr-1">
      {backups.length === 0 ? (
        <div
          className="flex flex-1 items-center justify-center rounded-[10px] px-4 py-6 text-center text-xs"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px dashed var(--motehalo-border)",
            color: "var(--motehalo-text-tertiary)",
          }}
        >
          {t("aiWorkbench:backup.backupsEmpty")}
        </div>
      ) : (
        backups.map((b) => (
          <div
            key={b.fileName}
            className="flex items-center justify-between gap-2 rounded-[10px] px-3 py-2 text-xs"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
          >
            <div className="min-w-0">
              <div className="flex items-center gap-1.5">
                <span className="truncate font-mono text-[11px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
                  {b.fileName}
                </span>
                <MoteHaloBadge tone={b.trigger === "auto" ? "accent" : "neutral"}>
                  {b.trigger === "auto" ? t("aiWorkbench:backup.triggerAuto") : t("aiWorkbench:backup.triggerManual")}
                </MoteHaloBadge>
                <MoteHaloBadge tone={b.format === "vault" || b.format === "encrypted" ? "success" : "warning"}>
                  {b.format === "vault" ? t("aiWorkbench:backup.badgeVault") : b.format === "encrypted" ? t("aiWorkbench:backup.badgeEncrypted") : t("aiWorkbench:backup.badgeLegacy")}
                </MoteHaloBadge>
              </div>
              <div className="mt-0.5 font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {t("aiWorkbench:backup.backupMeta", { time: formatShortDateTime(b.createdAt), count: b.accountCount, size: (b.sizeBytes / 1024).toFixed(1) })}
              </div>
            </div>
            <div className="flex shrink-0 items-center gap-1">
              {restoreConfirm?.fileName === b.fileName ? (
                <>
                  <MoteHaloButton
                    size="sm"
                    variant="primary"
                    disabled={activeAction === "restore_backup"}
                    onClick={() => onConfirmRestore(b)}
                  >
                    {t("aiWorkbench:backup.confirmRestoreBtn")}
                  </MoteHaloButton>
                  <MoteHaloButton size="sm" variant="ghost" onClick={() => onRequestRestore(null)}>
                    {t("aiWorkbench:backup.cancel")}
                  </MoteHaloButton>
                </>
              ) : (
                <>
                  <MoteHaloButton size="sm" variant="secondary" icon={<RotateCcw size={11} />} onClick={() => onRequestRestore(b)}>
                    {t("aiWorkbench:backup.restoreBtn")}
                  </MoteHaloButton>
                  <MoteHaloIconButton
                    size="sm"
                    variant="danger"
                    title={t("aiWorkbench:backup.deleteBackupTitle")}
                    aria-label={t("aiWorkbench:backup.deleteBackupTitle")}
                    onClick={() => onDeleteBackup(b.fileName)}
                  >
                    <Trash2 size={12} />
                  </MoteHaloIconButton>
                </>
              )}
            </div>
          </div>
        ))
      )}
    </div>

    <MoteHaloInlineFeedback message={errorText} tone="danger" testId="backup-inline-error" className="mt-auto shrink-0" />
  </div>
  );
};
