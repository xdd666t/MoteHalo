import "../locales/zh-CN";
import React, { useCallback, useEffect, useState } from "react";
import { ExternalLink, MousePointerClick, Wrench } from "lucide-react";
import { useAppEnvironment, useTraceString } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloCard, MoteHaloSwitch, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { SysToolsTraceKeys } from "../generated/traceKeys";
import type { ContextMenuStatus } from "../types";
import { FileUnlockerCore } from "./FileUnlockerCore";

export interface FileUnlockerStudioProps {
  readonly initialPath?: string;
}

export const FileUnlockerStudio: React.FC<FileUnlockerStudioProps> = ({ initialPath }) => {
  useAppLocale();
  const env = useAppEnvironment();
  const [savedPath, setSavedPath] = useTraceString(SysToolsTraceKeys.systoolsUnlockerLastPath);
  const [ctxStatus, setCtxStatus] = useState<ContextMenuStatus | null>(null);
  const [togglingCtx, setTogglingCtx] = useState(false);

  const effectivePath = initialPath || savedPath;

  const loadContextMenu = useCallback(async () => {
    try {
      const res = await env.backend.call("systools.contextMenuStatus", {});
      setCtxStatus(res);
    } catch {
      // ignore
    }
  }, [env]);

  useEffect(() => {
    void loadContextMenu();
  }, [loadContextMenu]);

  useEffect(() => {
    if (initialPath && initialPath !== savedPath) {
      setSavedPath(initialPath);
    }
  }, [initialPath, savedPath, setSavedPath]);

  const toggleContextMenu = async (enabled: boolean) => {
    setTogglingCtx(true);
    try {
      const res = await env.backend.call("systools.setContextMenu", { enabled });
      setCtxStatus(res);
      showMoteHaloToast(
        t(enabled ? "systools:unlocker.ctxEnabledToast" : "systools:unlocker.ctxDisabledToast"),
      );
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("systools:unlocker.ctxFailedToast"), { id: "systools-unlocker-ctx-error", tone: "error" });
    } finally {
      setTogglingCtx(false);
    }
  };

  return (
    <div className="flex h-full min-h-0 flex-col gap-3.5 overflow-hidden p-4">
      {/* 资源管理器零管理员右键菜单集成卡 */}
      <MoteHaloCard className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
        <div className="flex min-w-0 items-center gap-3">
          <div
            className="flex h-9 w-9 shrink-0 items-center justify-center rounded-[10px]"
            style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent-text)" }}
          >
            <MousePointerClick size={17} />
          </div>
          <div className="flex min-w-0 flex-col gap-0.5">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-[13px] font-semibold">{t("systools:unlocker.ctxTitle")}</span>
              {ctxStatus?.registered ? (
                ctxStatus.pathMatches ? (
                  <MoteHaloBadge tone="success">{t("systools:unlocker.ctxRegistered")}</MoteHaloBadge>
                ) : (
                  <MoteHaloBadge tone="warning">{t("systools:unlocker.ctxMismatch")}</MoteHaloBadge>
                )
              ) : (
                <MoteHaloBadge tone="neutral">{t("systools:unlocker.ctxDisabled")}</MoteHaloBadge>
              )}
            </div>
            <span className="truncate text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {ctxStatus?.win11Hint || t("systools:unlocker.ctxHintFallback")}
            </span>
          </div>
        </div>

        <div className="flex shrink-0 items-center gap-2.5">
          {ctxStatus?.registered && !ctxStatus.pathMatches && (
            <MoteHaloButton
              size="sm"
              variant="soft"
              icon={<Wrench size={12} />}
              disabled={togglingCtx}
              onClick={() => void toggleContextMenu(true)}
            >
              {t("systools:unlocker.fixPath")}
            </MoteHaloButton>
          )}
          <MoteHaloButton
            size="sm"
            variant="secondary"
            icon={<ExternalLink size={12} />}
            onClick={() =>
              void env.backend
                .call("systools.openUnlockerWindow", { targetPath: effectivePath })
                .catch(() => {})
            }
          >
            {t("systools:unlocker.openWindow")}
          </MoteHaloButton>
          <MoteHaloSwitch
            checked={Boolean(ctxStatus?.registered)}
            disabled={togglingCtx || ctxStatus?.supported === false}
            ariaLabel={t("systools:unlocker.ctxAria")}
            onChange={(checked) => void toggleContextMenu(checked)}
          />
        </div>
      </MoteHaloCard>

      {/* 共用高质感解锁主视图 */}
      <FileUnlockerCore
        targetPath={effectivePath}
        onTargetPathChange={setSavedPath}
        autoScanOnMount={Boolean(effectivePath)}
      />
    </div>
  );
};
