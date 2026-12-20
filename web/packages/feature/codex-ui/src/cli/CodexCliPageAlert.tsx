import "../locales/zh-CN";
import React, { useCallback, useEffect, useState } from "react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { CodexCLIStatus } from "../types";
import { CodexCliBanner, isCliInstallBusy, isCliReadyAndCompatible } from "./CodexCliBanner";

/**
 * 零打扰策略：仅在本机未安装 Codex CLI、版本过低不兼容 app-server 或正在安装/升级时展示顶部提示；
 * CLI 已兼容可用时返回 null，不占用页面任何空间。
 */
export const CodexCliPageAlert: React.FC = () => {
  useAppLocale();
  const env = useAppEnvironment();
  const [cliStatus, setCliStatus] = useState<CodexCLIStatus | null>(null);
  const [checking, setChecking] = useState(false);

  const probe = useCallback(async () => {
    setChecking(true);
    try {
      const st = await env.backend.call("codex.wakeupCliStatus", {});
      if (st && typeof st.available === "boolean") {
        setCliStatus(st);
      }
    } catch {
      // 页面级提示失败保持静默，由各功能弹窗兜底探测
    } finally {
      setChecking(false);
    }
  }, [env.backend]);

  useEffect(() => {
    void probe();
  }, [probe]);

  const busy = isCliInstallBusy(cliStatus);
  useEffect(() => {
    if (!busy) return;
    let alive = true;
    const timer = setInterval(() => {
      void env.backend
        .call("codex.wakeupCliStatus", {})
        .then((next) => {
          if (!alive || !next || typeof next.available !== "boolean") return;
          setCliStatus(next);
          if (!isCliInstallBusy(next) && isCliReadyAndCompatible(next)) {
            showMoteHaloToast(
              t("codex:cli.alertReadyToast", { version: next.version ? ` (v${next.version})` : "" }),
            );
          }
        })
        .catch(() => {});
    }, 600);
    return () => {
      alive = false;
      clearInterval(timer);
    };
  }, [busy, env.backend]);

  if (!cliStatus) return null;
  if (!busy && isCliReadyAndCompatible(cliStatus)) return null;

  return (
    <div className="shrink-0 px-4 pt-3">
      <CodexCliBanner
        testIdPrefix="codex-page"
        checkingCli={checking}
        cliStatus={cliStatus}
        readyTitle={t("codex:cli.pageReadyTitle")}
        readyHint=""
        onProbeCli={() => void probe()}
        onInstallCli={() => {
          void env.backend
            .call("codex.installCli", {})
            .then(setCliStatus)
            .catch((err) => showMoteHaloToast(err instanceof Error ? err.message : t("codex:cli.startInstallFailed")));
        }}
        onCancelInstallCli={() => {
          void env.backend
            .call("codex.cancelCliInstall", {})
            .then(setCliStatus)
            .catch(() => {});
        }}
      />
    </div>
  );
};
