import React from "react";
import {
  AlertTriangle,
  ExternalLink,
  Globe,
  Power,
  RefreshCw,
  Sparkles,
  Wrench,
  X,
} from "lucide-react";
import type { AppSettings, SettingsSnapshot, StartupStatus, UpdaterStatus } from "@motehalo/domain";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloCard,
  MoteHaloInput,
  MoteHaloProgressBar,
  MoteHaloSwitch,
} from "@motehalo/core-design-system";
import { LanguageSettingsCard } from "./LanguageSettingsCard";
import { McpAutomationCard } from "./McpAutomationCard";
import "../locales/zh-CN";

export interface GeneralSettingsSectionProps {
  readonly snapshot: SettingsSnapshot;
  readonly updaterStatus: UpdaterStatus;
  readonly checkingUpdate: boolean;
  readonly autoCheckUpdate: boolean;
  readonly mirrorDraft: string;
  readonly onChangeMirrorDraft: (val: string) => void;
  readonly onSaveSettings: (next: AppSettings, toastMsg?: string) => Promise<void> | void;
  readonly onToggleAutoCheckUpdate: (next: boolean) => void;
  readonly onManualCheckUpdate: () => Promise<void> | void;
  readonly onOpenUpdaterModal: (status: UpdaterStatus) => void;
  readonly onInstallUpdate: () => void;
  readonly onOpenSystemStartupSettings: () => void;
}

function resolveStartupBadge(startup: StartupStatus): {
  tone: "success" | "neutral" | "warning" | "danger";
  label: string;
  dot?: boolean;
} {
  switch (startup.state) {
    case "enabled":
      return { tone: "success", label: t("settings:general.startupEnabled"), dot: true };
    case "stale_path":
      return { tone: "warning", label: t("settings:general.startupStalePath"), dot: true };
    case "blocked_by_system":
      return { tone: "danger", label: t("settings:general.startupBlocked"), dot: true };
    case "unsupported":
      return { tone: "neutral", label: t("settings:general.startupUnsupported") };
    default:
      return { tone: "neutral", label: t("settings:general.startupDisabled") };
  }
}

export const GeneralSettingsSection: React.FC<GeneralSettingsSectionProps> = ({
  snapshot,
  updaterStatus,
  checkingUpdate,
  autoCheckUpdate,
  mirrorDraft,
  onChangeMirrorDraft,
  onSaveSettings,
  onToggleAutoCheckUpdate,
  onManualCheckUpdate,
  onOpenUpdaterModal,
  onInstallUpdate,
  onOpenSystemStartupSettings,
}) => {
  useAppLocale();
  const s = snapshot.settings;
  const startup = snapshot.startup;
  const startupBadge = resolveStartupBadge(startup);
  const startupUnsupported = startup.state === "unsupported";
  const trimmedDraft = mirrorDraft.trim().replace(/\/+$/, "");
  const savedMirror = s.behavior.downloadMirrorPrefix.trim().replace(/\/+$/, "");
  const mirrorDirty = trimmedDraft !== savedMirror;

  const commitMirror = (nextPrefix: string, toastMsg: string) => {
    void onSaveSettings(
      { ...s, behavior: { ...s.behavior, downloadMirrorPrefix: nextPrefix } },
      toastMsg,
    );
  };

  return (
    <div className="flex flex-col gap-3.5" data-testid="settings-general-section">
      {/* 0. 界面语言 */}
      <LanguageSettingsCard settings={s} onSaveSettings={onSaveSettings} />

      {/* 1. 启动与驻留 */}
      <MoteHaloCard className="flex flex-col p-5" data-testid="settings-startup-card">
        <div className="mb-3 flex items-center gap-2">
          <Power size={15} style={{ color: "var(--motehalo-accent-text)" }} />
          <span className="text-[13px] font-semibold tracking-tight">{t("settings:general.startupCardTitle")}</span>
        </div>

        {/* 开机自启总开关 */}
        <div className="flex items-center justify-between gap-4 py-1">
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-[14px] font-semibold">{t("settings:general.openAtLogin")}</span>
              <span data-testid="startup-status-badge" className="inline-flex">
                <MoteHaloBadge tone={startupBadge.tone} dot={startupBadge.dot}>
                  {startupBadge.label}
                </MoteHaloBadge>
              </span>
            </div>
            <div className="mt-0.5 text-xs leading-5" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("settings:general.openAtLoginDesc")}
            </div>
          </div>
          <MoteHaloSwitch
            checked={s.behavior.openAtLogin}
            disabled={startupUnsupported}
            ariaLabel={t("settings:general.openAtLogin")}
            onChange={(v) =>
              void onSaveSettings(
                { ...s, behavior: { ...s.behavior, openAtLogin: v } },
                v ? t("settings:general.openAtLoginOn") : t("settings:general.openAtLoginOff"),
              )
            }
          />
        </div>

        {/* 异常自启状态诊断条（仅 stale_path / blocked_by_system 渲染，正常态 0px 隐藏） */}
        {startup.state === "stale_path" && (
          <div
            data-testid="startup-stale-banner"
            className="mt-3 flex flex-wrap items-center justify-between gap-2.5 rounded-[10px] px-3.5 py-2.5 text-xs"
            style={{
              backgroundColor: "var(--motehalo-warning-soft)",
              color: "var(--motehalo-text-primary)",
            }}
          >
            <div className="flex min-w-0 flex-1 items-start gap-2">
              <AlertTriangle size={14} className="mt-0.5 shrink-0" style={{ color: "var(--motehalo-warning)" }} />
              <div className="min-w-0">
                <div className="font-medium">{t("settings:general.staleBannerTitle")}</div>
                {startup.registeredPath && (
                  <div className="mt-0.5 truncate font-mono text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }} title={startup.registeredPath}>
                    {t("settings:general.staleBannerOldPath", { path: startup.registeredPath })}
                  </div>
                )}
              </div>
            </div>
            <MoteHaloButton
              size="sm"
              variant="primary"
              data-testid="startup-repair-btn"
              icon={<Wrench size={12} />}
              onClick={() =>
                void onSaveSettings(
                  { ...s, behavior: { ...s.behavior, openAtLogin: true } },
                  t("settings:general.staleRepairToast"),
                )
              }
            >
              {t("settings:general.staleRepairBtn")}
            </MoteHaloButton>
          </div>
        )}

        {startup.state === "blocked_by_system" && (
          <div
            data-testid="startup-blocked-banner"
            className="mt-3 flex flex-wrap items-center justify-between gap-2.5 rounded-[10px] px-3.5 py-2.5 text-xs"
            style={{
              backgroundColor: "var(--motehalo-danger-soft)",
              color: "var(--motehalo-text-primary)",
            }}
          >
            <div className="flex min-w-0 flex-1 items-center gap-2">
              <AlertTriangle size={14} className="shrink-0" style={{ color: "var(--motehalo-danger)" }} />
              <span>
                {snapshot.hostOs === "darwin"
                  ? t("settings:general.blockedMac")
                  : snapshot.hostOs === "linux"
                    ? t("settings:general.blockedLinux")
                    : t("settings:general.blockedWin")}
              </span>
            </div>
            <div className="flex shrink-0 items-center gap-1.5">
              <MoteHaloButton
                size="sm"
                variant="secondary"
                data-testid="startup-open-system-btn"
                icon={<ExternalLink size={12} />}
                onClick={onOpenSystemStartupSettings}
              >
                {t("settings:general.openSystemStartupBtn")}
              </MoteHaloButton>
              <MoteHaloButton
                size="sm"
                variant="primary"
                data-testid="startup-reenable-btn"
                onClick={() =>
                  void onSaveSettings(
                    { ...s, behavior: { ...s.behavior, openAtLogin: true } },
                    t("settings:general.reenableToast"),
                  )
                }
              >
                {t("settings:general.reenableBtn")}
              </MoteHaloButton>
            </div>
          </div>
        )}

        {/* 条件显隐：仅开机自启开启时展示静默驻留托盘子选项，关闭时 0px 收起 */}
        {s.behavior.openAtLogin && (
          <div
            data-testid="startup-silent-row"
            className="mt-3.5 flex items-center justify-between gap-4 rounded-[10px] px-3.5 py-3"
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              border: "1px solid var(--motehalo-border)",
            }}
          >
            <div className="min-w-0 flex-1">
              <div className="text-[13px] font-semibold">{t("settings:general.startSilentTitle")}</div>
              <div className="mt-0.5 text-xs leading-5" style={{ color: "var(--motehalo-text-secondary)" }}>
                {snapshot.hostOs === "darwin"
                  ? t("settings:general.startSilentMac")
                  : t("settings:general.startSilentOther")}
              </div>
            </div>
            <MoteHaloSwitch
              checked={s.behavior.startMinimizedToTray}
              ariaLabel={t("settings:general.startSilentTitle")}
              onChange={(v) =>
                void onSaveSettings(
                  { ...s, behavior: { ...s.behavior, startMinimizedToTray: v } },
                  v ? t("settings:general.startSilentOn") : t("settings:general.startSilentOff"),
                )
              }
            />
          </div>
        )}

        {/* 关闭窗口行为 */}
        <div
          className="mt-4 flex items-center justify-between gap-4 pt-4"
          style={{ borderTop: "1px solid var(--motehalo-border)" }}
        >
          <div className="min-w-0 flex-1">
            <div className="text-[14px] font-semibold">{t("settings:general.closeToTrayTitle")}</div>
            <div className="mt-0.5 text-xs leading-5" style={{ color: "var(--motehalo-text-secondary)" }}>
              {snapshot.hostOs === "darwin"
                ? t("settings:general.closeToTrayMac")
                : t("settings:general.closeToTrayOther")}
            </div>
          </div>
          <MoteHaloSwitch
            checked={s.behavior.closeToTray}
            ariaLabel={t("settings:general.closeToTrayTitle")}
            onChange={(v) =>
              void onSaveSettings({ ...s, behavior: { ...s.behavior, closeToTray: v } }, t("settings:general.closeToTrayToast"))
            }
          />
        </div>

        {snapshot.hostOs === "darwin" && (
          <div
            data-testid="settings-hide-dock-row"
            className="mt-4 flex items-center justify-between gap-4 pt-4"
            style={{ borderTop: "1px solid var(--motehalo-border)" }}
          >
            <div className="min-w-0 flex-1">
              <div className="text-[14px] font-semibold">{t("settings:general.hideDockTitle")}</div>
              <div className="mt-0.5 text-xs leading-5" style={{ color: "var(--motehalo-text-secondary)" }}>
                {t("settings:general.hideDockDesc")}
              </div>
            </div>
            <MoteHaloSwitch
              checked={Boolean(s.behavior.hideDockIcon)}
              ariaLabel={t("settings:general.hideDockTitle")}
              onChange={(v) =>
                void onSaveSettings(
                  { ...s, behavior: { ...s.behavior, hideDockIcon: v } },
                  v ? t("settings:general.hideDockOn") : t("settings:general.hideDockOff"),
                )
              }
            />
          </div>
        )}
      </MoteHaloCard>

      {/* 2. 应用更新 */}
      <MoteHaloCard className="flex flex-col gap-4 p-5" data-testid="settings-updater-card">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              <Sparkles size={15} style={{ color: "var(--motehalo-accent-text)" }} />
              <span className="text-[14px] font-semibold">{t("settings:general.updaterTitle")}</span>
              <MoteHaloBadge tone="neutral">v{updaterStatus.currentVersion || snapshot.appVersion}</MoteHaloBadge>
              {updaterStatus.readyToInstall ? (
                <MoteHaloBadge tone="success" dot>
                  {t("settings:general.updaterReady", { version: updaterStatus.latestVersion })}
                </MoteHaloBadge>
              ) : updaterStatus.phase === "Downloading" ? (
                <MoteHaloBadge tone="accent" dot>
                  {t("settings:general.updaterDownloading", { percent: updaterStatus.progressPercent })}
                </MoteHaloBadge>
              ) : updaterStatus.phase === "Failed" ? (
                <MoteHaloBadge tone="danger">{t("settings:general.updaterFailed")}</MoteHaloBadge>
              ) : !updaterStatus.updateEnabled ? (
                <MoteHaloBadge tone="neutral">{t("settings:general.updaterDevMode")}</MoteHaloBadge>
              ) : (
                <MoteHaloBadge tone="neutral">{t("settings:general.updaterLatest")}</MoteHaloBadge>
              )}
            </div>
            <div className="mt-1 text-xs leading-5" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("settings:general.updaterDesc")}
            </div>
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-2">
            {updaterStatus.readyToInstall ? (
              <>
                <MoteHaloButton size="sm" variant="secondary" onClick={() => onOpenUpdaterModal(updaterStatus)}>
                  {t("settings:general.viewNotesBtn")}
                </MoteHaloButton>
                <MoteHaloButton
                  size="sm"
                  variant="primary"
                  data-testid="settings-relaunch-update-btn"
                  onClick={onInstallUpdate}
                >
                  {t("settings:general.restartUpdateBtn")}
                </MoteHaloButton>
              </>
            ) : (
              <MoteHaloButton
                size="sm"
                variant="primary"
                disabled={checkingUpdate || updaterStatus.phase === "Downloading"}
                data-testid="settings-check-update-btn"
                icon={<RefreshCw size={13} className={checkingUpdate ? "animate-spin" : ""} />}
                onClick={() => void onManualCheckUpdate()}
              >
                {checkingUpdate
                  ? t("settings:general.checkingBtn")
                  : updaterStatus.phase === "Downloading"
                    ? t("settings:general.updaterDownloading", { percent: updaterStatus.progressPercent })
                    : t("settings:general.checkUpdateBtn")}
              </MoteHaloButton>
            )}
          </div>
        </div>

        {updaterStatus.phase === "Downloading" && (
          <MoteHaloProgressBar percent={updaterStatus.progressPercent} tone="accent" height={5} />
        )}

        <div
          className="flex items-center justify-between gap-4 pt-4"
          style={{ borderTop: "1px solid var(--motehalo-border)" }}
        >
          <div className="min-w-0 flex-1">
            <div className="text-[13px] font-semibold">{t("settings:general.autoCheckTitle")}</div>
            <div className="mt-0.5 text-xs leading-5" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("settings:general.autoCheckDesc")}
            </div>
          </div>
          <MoteHaloSwitch
            checked={autoCheckUpdate}
            ariaLabel={t("settings:general.autoCheckTitle")}
            onChange={onToggleAutoCheckUpdate}
          />
        </div>
      </MoteHaloCard>

      {/* 3. 网络与下载加速 */}
      <MoteHaloCard className="flex flex-col gap-3 p-5" data-testid="settings-mirror-card">
        <div className="flex items-center gap-2">
          <Globe size={15} style={{ color: "var(--motehalo-accent-text)" }} />
          <span className="text-[14px] font-semibold">{t("settings:general.mirrorTitle")}</span>
        </div>
        <div className="text-xs leading-5" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("settings:general.mirrorDesc")}
        </div>
        <div className="flex items-center gap-2">
          <MoteHaloInput
            value={mirrorDraft}
            onChange={(e) => onChangeMirrorDraft(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && mirrorDirty) {
                e.preventDefault();
                commitMirror(trimmedDraft, t("settings:general.mirrorSavedToast"));
              }
            }}
            placeholder={t("settings:general.mirrorPlaceholder")}
          />
          {(savedMirror !== "" || mirrorDraft.trim() !== "") && (
            <MoteHaloButton
              variant="secondary"
              icon={<X size={13} />}
              onClick={() => {
                onChangeMirrorDraft("");
                if (savedMirror !== "") {
                  commitMirror("", t("settings:general.mirrorClearedToast"));
                }
              }}
            >
              {t("settings:general.clearBtn")}
            </MoteHaloButton>
          )}
          <MoteHaloButton
            variant="primary"
            disabled={!mirrorDirty}
            onClick={() => commitMirror(trimmedDraft, t("settings:general.mirrorSavedToast"))}
          >
            {t("settings:general.saveBtn")}
          </MoteHaloButton>
        </div>
      </MoteHaloCard>

      {/* 4. CLI 与本机 MCP 接入 */}
      <McpAutomationCard />
    </div>
  );
};
