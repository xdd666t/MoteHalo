import "./locales/zh-CN";
import React, { useState } from "react";
import { useAppEnvironment, useRpcQuery } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloSwitch, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { PlatformSettingsRenderContext } from "@motehalo/ai-sdk";
import type { CodeBuddySettings } from "./types";

export const CodeBuddyLinkageSection: React.FC<{
  readonly ctx: PlatformSettingsRenderContext<CodeBuddySettings>;
}> = ({ ctx }) => {
  useAppLocale();
  const s = ctx.settings;
  const env = useAppEnvironment();
  const { data: status } = useRpcQuery("codebuddy.linkageStatus", {}, { staleTime: 30_000 });
  const { data: followStatus, refetch: refetchFollow } = useRpcQuery(
    "codebuddy.terminalFollowStatus",
    {},
    { staleTime: 15_000 },
  );
  const [followBusy, setFollowBusy] = useState(false); // @ephemeral-state: 终端跟随安装按钮瞬时忙碌态
  const installedJB = (status?.jetbrainsTargets ?? []).filter((t) => t.pluginInstalled);

  const handleToggleFollow = async (install: boolean) => {
    setFollowBusy(true);
    try {
      await env.backend.call(
        install ? "codebuddy.installTerminalFollow" : "codebuddy.uninstallTerminalFollow",
        {},
      );
      await refetchFollow();
      showMoteHaloToast(t(install ? "codebuddy:linkage.toastInstalled" : "codebuddy:linkage.toastUninstalled"));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("codebuddy:linkage.toastFailed"));
    } finally {
      setFollowBusy(false);
    }
  };

  return (
    <div
      className="flex flex-col gap-2.5 rounded-[12px] p-3.5"
      style={{
        backgroundColor: "var(--motehalo-surface-subtle)",
        border: "1px solid var(--motehalo-border)",
      }}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {t("codebuddy:linkage.title")}
        </div>
        <div className="flex flex-wrap items-center gap-1">
          <MoteHaloBadge tone={status?.cliAvailable || status?.cliAuthExists ? "success" : "neutral"}>
            {status?.cliAvailable
              ? t("codebuddy:linkage.cliReady")
              : status?.cliAuthExists
                ? t("codebuddy:linkage.cliLoggedIn")
                : t("codebuddy:linkage.cliMissing")}
          </MoteHaloBadge>
          {installedJB.length > 0 && (
            <MoteHaloBadge tone="accent">
              {t("codebuddy:linkage.jetbrainsCount", { count: installedJB.length })}
            </MoteHaloBadge>
          )}
        </div>
      </div>

      <div className="flex items-center justify-between gap-3">
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("codebuddy:linkage.syncCliTitle")}
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("codebuddy:linkage.syncCliDesc")}
          </div>
        </div>
        <MoteHaloSwitch
          checked={Boolean(s.syncCliOnSwitch)}
          onChange={(v) => ctx.onChange({ ...s, syncCliOnSwitch: v })}
          ariaLabel={t("codebuddy:linkage.syncCliAria")}
        />
      </div>

      <div
        className="flex items-center justify-between gap-3 pt-2"
        style={{ borderTop: "1px solid var(--motehalo-border)" }}
      >
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("codebuddy:linkage.syncVscodeTitle")}
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("codebuddy:linkage.syncVscodeDesc")}
          </div>
        </div>
        <MoteHaloSwitch
          checked={Boolean(s.syncVscodeExtOnSwitch)}
          onChange={(v) => ctx.onChange({ ...s, syncVscodeExtOnSwitch: v })}
          ariaLabel={t("codebuddy:linkage.syncVscodeAria")}
        />
      </div>

      <div
        className="flex items-center justify-between gap-3 pt-2"
        style={{ borderTop: "1px solid var(--motehalo-border)" }}
      >
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("codebuddy:linkage.syncJetbrainsTitle")}
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {installedJB.length > 0
              ? t("codebuddy:linkage.syncJetbrainsFound", {
                  names: installedJB.map((tItem) => tItem.name).join(t("codebuddy:linkage.listSep")),
                })
              : t("codebuddy:linkage.syncJetbrainsDesc")}
          </div>
        </div>
        <MoteHaloSwitch
          checked={Boolean(s.syncJetbrainsOnSwitch)}
          onChange={(v) => ctx.onChange({ ...s, syncJetbrainsOnSwitch: v })}
          ariaLabel={t("codebuddy:linkage.syncJetbrainsAria")}
        />
      </div>

      <div
        className="flex items-center justify-between gap-3 pt-2"
        style={{ borderTop: "1px solid var(--motehalo-border)" }}
      >
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("codebuddy:linkage.shareSessionsTitle")}
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("codebuddy:linkage.shareSessionsDesc")}
          </div>
        </div>
        <MoteHaloSwitch
          checked={Boolean(s.shareSessionsOnSwitch)}
          onChange={(v) => ctx.onChange({ ...s, shareSessionsOnSwitch: v })}
          ariaLabel={t("codebuddy:linkage.shareSessionsAria")}
        />
      </div>

      <div
        className="flex items-center justify-between gap-3 pt-2"
        style={{ borderTop: "1px solid var(--motehalo-border)" }}
      >
        <div>
          <div className="flex items-center gap-1.5 text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            <span>{t("codebuddy:linkage.terminalFollowTitle")}</span>
            <MoteHaloBadge tone={followStatus?.installed ? "success" : "neutral"}>
              {t(followStatus?.installed ? "codebuddy:linkage.installed" : "codebuddy:linkage.notInstalled")}
            </MoteHaloBadge>
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("codebuddy:linkage.terminalFollowDesc")}
          </div>
        </div>
        <MoteHaloButton
          size="sm"
          variant={followStatus?.installed ? "ghost" : "secondary"}
          disabled={followBusy}
          onClick={() => void handleToggleFollow(!followStatus?.installed)}
        >
          {t(followStatus?.installed ? "codebuddy:linkage.uninstallHook" : "codebuddy:linkage.installHook")}
        </MoteHaloButton>
      </div>
    </div>
  );
};
