import React, { useEffect, useState } from "react";
import {
  CheckCircle2,
  CloudUpload,
  Download,
  Eye,
  EyeOff,
  KeyRound,
  Lock,
  ShieldCheck,
} from "lucide-react";
import {
  formatWebdavDateTime,
  validateWebdavUrlHint,
  WebdavProviderPresets,
  type WebdavOperation,
  type WebdavStatusSnapshot,
} from "@motehalo/domain";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { MoteHaloBadge, MoteHaloButton, MoteHaloInput, MoteHaloSwitch } from "@motehalo/core-design-system";
import "../locales/zh-CN";

export interface WebdavConfigFormProps {
  readonly snapshot: WebdavStatusSnapshot;
  readonly autoSync: boolean;
  readonly url: string;
  readonly username: string;
  readonly passwordDraft: string;
  readonly syncPassDraft: string;
  readonly remoteDir: string;
  readonly retentionDays: number;
  readonly busy: boolean;
  readonly operation: WebdavOperation;
  readonly onChangeAutoSync: (v: boolean) => void;
  readonly onChangeUrl: (v: string) => void;
  readonly onChangeUsername: (v: string) => void;
  readonly onChangePasswordDraft: (v: string) => void;
  readonly onChangeSyncPassDraft: (v: string) => void;
  readonly onChangeRemoteDir: (v: string) => void;
  readonly onChangeRetentionDays: (v: number) => void;
  readonly onBlurPersist: () => void;
  readonly onApplyPreset: (url: string, remoteDir: string) => void;
  readonly onTest: () => void;
  readonly onUploadNow: () => void;
  readonly onPreviewLatest: () => void;
}

export const WebdavConfigForm: React.FC<WebdavConfigFormProps> = ({
  snapshot,
  autoSync,
  url,
  username,
  passwordDraft,
  syncPassDraft,
  remoteDir,
  retentionDays,
  busy,
  operation,
  onChangeAutoSync,
  onChangeUrl,
  onChangeUsername,
  onChangePasswordDraft,
  onChangeSyncPassDraft,
  onChangeRemoteDir,
  onChangeRetentionDays,
  onBlurPersist,
  onApplyPreset,
  onTest,
  onUploadNow,
  onPreviewLatest,
}) => {
  useAppLocale();
  const [showPass, setShowPass] = useState(false);
  const [showSyncPass, setShowSyncPass] = useState(false);
  const [retentionDraft, setRetentionDraft] = useState(String(retentionDays));

  useEffect(() => {
    setRetentionDraft(String(retentionDays));
  }, [retentionDays]);

  const urlHint = validateWebdavUrlHint(url);
  const activePreset = WebdavProviderPresets.find((p) => url.trim().startsWith(p.url.replace("USERNAME/", "")));
  const hasSyncKey = snapshot.config.hasSyncPassphrase || Boolean(syncPassDraft.trim());

  return (
    <div className="flex flex-col gap-3">
      {/* E2EE 安全护栏横幅 */}
      <div
        className="flex items-center justify-between gap-2.5 rounded-[11px] px-3 py-2 text-xs"
        style={{
          backgroundColor: hasSyncKey ? "var(--motehalo-success-soft)" : "var(--motehalo-warning-soft)",
          color: hasSyncKey ? "var(--motehalo-success-text)" : "var(--motehalo-warning-text)",
          border: `1px solid color-mix(in srgb, ${hasSyncKey ? "var(--motehalo-success)" : "var(--motehalo-warning)"} 28%, transparent)`,
        }}
      >
        <div className="flex min-w-0 flex-1 items-center gap-2">
          <ShieldCheck size={15} className="shrink-0" />
          <span className="truncate font-medium" title={hasSyncKey ? t("settings:webdav.e2eeReady") : t("settings:webdav.e2eePending")}>
            {hasSyncKey ? t("settings:webdav.e2eeReady") : t("settings:webdav.e2eePending")}
          </span>
        </div>
        <MoteHaloBadge tone={hasSyncKey ? "success" : "warning"}>
          {hasSyncKey ? t("settings:webdav.e2eeReadyBadge") : t("settings:webdav.e2eePendingBadge")}
        </MoteHaloBadge>
      </div>

      {/* 快捷服务商预设 */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("settings:webdav.presetsLabel")}
          </span>
          {WebdavProviderPresets.map((preset) => {
            const selected = url.trim().startsWith(preset.url.replace("USERNAME/", ""));
            return (
              <button
                key={preset.id}
                type="button"
                data-testid={`webdav-preset-${preset.id}`}
                onClick={() => onApplyPreset(preset.url, preset.remoteDir)}
                className="motehalo-focus-ring rounded-full px-2.5 py-1 text-[11px] font-medium cursor-pointer transition-all"
                style={{
                  backgroundColor: selected ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                  color: selected ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                  border: selected ? "1px solid var(--motehalo-accent-ring)" : "1px solid transparent",
                }}
              >
                {preset.label}
              </button>
            );
          })}
        </div>
        {activePreset && (
          <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {activePreset.hint}
          </span>
        )}
      </div>

      {/* 服务地址 */}
      <div className="flex flex-col gap-1">
        <label className="text-xs font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("settings:webdav.urlLabel")}
        </label>
        <MoteHaloInput
          type="url"
          data-testid="webdav-url-input"
          value={url}
          onChange={(e) => onChangeUrl(e.target.value)}
          onBlur={onBlurPersist}
          placeholder="https://dav.jianguoyun.com/dav/"
          className="font-mono text-xs"
        />
        {urlHint && (
          <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-danger-text)" }}>
            {urlHint}
          </span>
        )}
      </div>

      {/* 账号 & 应用专用密码 */}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div className="flex flex-col gap-1">
          <label className="text-xs font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("settings:webdav.usernameLabel")}
          </label>
          <MoteHaloInput
            type="text"
            data-testid="webdav-username-input"
            value={username}
            onChange={(e) => onChangeUsername(e.target.value)}
            onBlur={onBlurPersist}
            placeholder="name@example.com"
          />
        </div>

        <div className="flex flex-col gap-1">
          <div className="flex items-center justify-between gap-2">
            <label className="text-xs font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("settings:webdav.passwordLabel")}
            </label>
            <span
              className="text-[11px] font-medium"
              style={{
                color:
                  snapshot.config.hasPassword && !passwordDraft
                    ? "var(--motehalo-success-text)"
                    : "var(--motehalo-text-tertiary)",
              }}
            >
              {snapshot.config.hasPassword && !passwordDraft ? t("settings:webdav.passwordSaved") : t("settings:webdav.passwordManaged")}
            </span>
          </div>
          <div className="relative">
            <MoteHaloInput
              type={showPass ? "text" : "password"}
              data-testid="webdav-password-input"
              value={passwordDraft}
              onChange={(e) => onChangePasswordDraft(e.target.value)}
              onBlur={onBlurPersist}
              placeholder={snapshot.config.hasPassword ? t("settings:webdav.passwordSavedPlaceholder") : t("settings:webdav.passwordPlaceholder")}
              className="pr-9"
            />
            <button
              type="button"
              tabIndex={-1}
              aria-label={showPass ? t("settings:webdav.hidePassword") : t("settings:webdav.showPassword")}
              onClick={() => setShowPass((v) => !v)}
              className="absolute right-2.5 top-1/2 -translate-y-1/2 cursor-pointer opacity-60 hover:opacity-100"
              style={{ color: "var(--motehalo-text-secondary)" }}
            >
              {showPass ? <EyeOff size={14} /> : <Eye size={14} />}
            </button>
          </div>
        </div>
      </div>

      {/* 同步加密主密码 & 远端目录 & 保留天数 */}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-[1.15fr_1fr_0.85fr]">
        <div className="flex flex-col gap-1">
          <div className="flex items-center justify-between gap-2">
            <label
              className="inline-flex items-center gap-1 text-xs font-medium"
              style={{ color: "var(--motehalo-text-secondary)" }}
            >
              <KeyRound size={12} />
              {t("settings:webdav.syncPassLabel")}
            </label>
            <span
              className="text-[11px] font-medium"
              style={{
                color:
                  snapshot.config.hasSyncPassphrase && !syncPassDraft
                    ? "var(--motehalo-success-text)"
                    : !hasSyncKey
                      ? "var(--motehalo-warning-text)"
                      : "var(--motehalo-text-tertiary)",
              }}
            >
              {snapshot.config.hasSyncPassphrase && !syncPassDraft
                ? t("settings:webdav.syncPassManaged")
                : !hasSyncKey
                  ? t("settings:webdav.syncPassRequired")
                  : t("settings:webdav.syncPassPending")}
            </span>
          </div>
          <div className="relative">
            <MoteHaloInput
              type={showSyncPass ? "text" : "password"}
              data-testid="webdav-sync-pass-input"
              value={syncPassDraft}
              onChange={(e) => onChangeSyncPassDraft(e.target.value)}
              onBlur={onBlurPersist}
              placeholder={
                snapshot.config.hasSyncPassphrase ? t("settings:webdav.syncPassSavedPlaceholder") : t("settings:webdav.syncPassPlaceholder")
              }
              className="pr-9"
              style={
                !hasSyncKey
                  ? {
                      border: "1px solid var(--motehalo-warning)",
                    }
                  : undefined
              }
            />
            <button
              type="button"
              tabIndex={-1}
              aria-label={showSyncPass ? t("settings:webdav.hideSyncPass") : t("settings:webdav.showSyncPass")}
              onClick={() => setShowSyncPass((v) => !v)}
              className="absolute right-2.5 top-1/2 -translate-y-1/2 cursor-pointer opacity-60 hover:opacity-100"
              style={{ color: "var(--motehalo-text-secondary)" }}
            >
              {showSyncPass ? <EyeOff size={14} /> : <Eye size={14} />}
            </button>
          </div>
        </div>

        <div className="flex min-w-0 flex-col gap-1">
          <label className="truncate whitespace-nowrap text-xs font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("settings:webdav.remoteDirLabel")}
          </label>
          <MoteHaloInput
            type="text"
            data-testid="webdav-dir-input"
            value={remoteDir}
            onChange={(e) => onChangeRemoteDir(e.target.value)}
            onBlur={onBlurPersist}
            placeholder="MoteHaloBackups"
            className="font-mono text-xs"
          />
        </div>

        <div className="flex min-w-0 flex-col gap-1">
          <label
            className="truncate whitespace-nowrap text-xs font-medium"
            style={{ color: "var(--motehalo-text-secondary)" }}
            title={t("settings:webdav.retentionTitle")}
          >
            {t("settings:webdav.retentionLabel")}
          </label>
          <MoteHaloInput
            type="number"
            min={0}
            max={3650}
            value={retentionDraft}
            onChange={(e) => {
              const raw = e.target.value;
              setRetentionDraft(raw);
              if (raw.trim() !== "") {
                const parsed = Number(raw);
                if (Number.isFinite(parsed)) {
                  onChangeRetentionDays(Math.max(0, Math.min(3650, Math.round(parsed))));
                }
              }
            }}
            onBlur={() => {
              if (retentionDraft.trim() === "") {
                setRetentionDraft(String(retentionDays));
              }
              onBlurPersist();
            }}
          />
        </div>
      </div>

      {/* 24h 自动备份开关 */}
      <div
        className="flex items-center justify-between gap-4 rounded-[11px] px-3.5 py-2.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
      >
        <div className="min-w-0">
          <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            <Lock size={13} style={{ color: "var(--motehalo-accent-text)" }} />
            <span>{t("settings:webdav.autoSyncTitle")}</span>
          </div>
          <div className="mt-0.5 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("settings:webdav.autoSyncDesc")}
          </div>
        </div>
        <MoteHaloSwitch
          checked={autoSync}
          disabled={!hasSyncKey && !autoSync}
          ariaLabel={t("settings:webdav.autoSyncAria")}
          onChange={onChangeAutoSync}
        />
      </div>

      {/* 遥测状态摘要 */}
      {(snapshot.lastSyncAt || snapshot.lastAutoSkipAt || snapshot.lastRestoreAt) && (
        <div
          className="flex flex-col gap-1 rounded-[10px] px-3 py-2 text-[11px]"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            color: "var(--motehalo-text-secondary)",
          }}
        >
          {snapshot.lastSyncAt && (
            <div>
              {t("settings:webdav.lastSyncLabel", { time: formatWebdavDateTime(snapshot.lastSyncAt) })}
              <span
                style={{
                  color: snapshot.lastSyncStatus === "error" ? "var(--motehalo-danger-text)" : "var(--motehalo-success-text)",
                  fontWeight: 600,
                }}
              >
                {snapshot.lastSyncStatus === "error"
                  ? t("settings:webdav.lastSyncErr", { msg: snapshot.lastSyncError || t("settings:webdav.unknownErr") })
                  : t("settings:webdav.lastSyncOk", { file: snapshot.lastUploadFileName || t("settings:webdav.uploaded") })}
              </span>
            </div>
          )}
          {snapshot.lastAutoSkipAt && (
            <div>{t("settings:webdav.lastAutoSkip", { time: formatWebdavDateTime(snapshot.lastAutoSkipAt) })}</div>
          )}
          {snapshot.lastRestoreAt && (
            <div>{t("settings:webdav.lastRestore", { time: formatWebdavDateTime(snapshot.lastRestoreAt), file: snapshot.lastRestoreFileName ?? "" })}</div>
          )}
        </div>
      )}

      {/* 动作按钮组 */}
      <div className="flex flex-wrap items-center gap-2 pt-0.5">
        <MoteHaloButton
          size="sm"
          variant="secondary"
          disabled={busy}
          data-testid="webdav-test-btn"
          icon={<CheckCircle2 size={14} />}
          onClick={onTest}
        >
          {operation === "testing" ? t("settings:webdav.testingBtn") : t("settings:webdav.testBtn")}
        </MoteHaloButton>
        <MoteHaloButton
          size="sm"
          variant="primary"
          disabled={busy || Boolean(urlHint) || !hasSyncKey}
          data-testid="webdav-upload-btn"
          title={!hasSyncKey ? t("settings:webdav.uploadNeedPassHint") : undefined}
          icon={hasSyncKey ? <CloudUpload size={14} /> : <Lock size={14} />}
          onClick={onUploadNow}
        >
          {operation === "uploading" ? t("settings:webdav.uploadingBtn") : t("settings:webdav.uploadBtn")}
        </MoteHaloButton>
        <MoteHaloButton
          size="sm"
          variant="soft"
          disabled={busy}
          data-testid="webdav-restore-latest-btn"
          icon={<Download size={14} />}
          onClick={onPreviewLatest}
        >
          {operation === "restoring" ? t("settings:webdav.restoringBtn") : t("settings:webdav.restoreLatestBtn")}
        </MoteHaloButton>
        {!hasSyncKey && (
          <span
            data-testid="webdav-upload-passphrase-hint"
            className="inline-flex items-center gap-1 text-[11px] font-medium"
            style={{ color: "var(--motehalo-warning-text)" }}
          >
            <Lock size={12} />
            {t("settings:webdav.uploadNeedPassInline")}
          </span>
        )}
      </div>
    </div>
  );
};
