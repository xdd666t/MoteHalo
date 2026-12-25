import "../locales/zh-CN";
import React, { useEffect, useState } from "react";
import { Unlock, X } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { FileUnlockerCore } from "../studios/FileUnlockerCore";

const DragRegionStyle = { WebkitAppRegion: "drag" } as React.CSSProperties;
const NoDragStyle = { WebkitAppRegion: "no-drag" } as React.CSSProperties;

function readInitialTargetFromURL(): string {
  if (typeof window === "undefined") return "";
  return new URLSearchParams(window.location.search).get("target")?.trim() ?? "";
}

export const FileUnlockerWindowApp: React.FC = () => {
  const locale = useAppLocale();
  const env = useAppEnvironment();
  const [targetPath, setTargetPath] = useState<string>(() => readInitialTargetFromURL());

  useEffect(() => {
    if (typeof document !== "undefined") {
      document.title = t("systools:unlockerWin.title");
    }
  }, [locale]);

  useEffect(() => {
    const unsub = env.backend.subscribe("systools.unlockerTarget", (payload) => {
      if (payload?.targetPath) {
        setTargetPath(payload.targetPath);
      }
    });
    return () => unsub();
  }, [env]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented) return;
      if (document.querySelector('[role="dialog"]')) return;
      void env.backend.call("systools.closeUnlockerWindow", {}).catch(() => {});
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [env]);

  return (
    <div
      data-testid="systools-unlocker-window"
      className="flex h-screen w-screen flex-col overflow-hidden"
      style={{
        backgroundColor: "var(--motehalo-bg)",
        color: "var(--motehalo-text-primary)",
        border: "1px solid var(--motehalo-border)",
      }}
    >
      {/* 自定义冷通透无边框标题栏 */}
      <header
        className="flex h-10 shrink-0 items-center justify-between px-3.5 select-none"
        style={{
          ...DragRegionStyle,
          backgroundColor: "var(--motehalo-surface)",
          borderBottom: "1px solid var(--motehalo-border)",
        }}
      >
        <div className="flex items-center gap-2 text-xs font-semibold">
          <span
            className="flex h-6 w-6 items-center justify-center rounded-[7px]"
            style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent-text)" }}
          >
            <Unlock size={13} />
          </span>
          <span>{t("systools:unlockerWin.title")}</span>
        </div>

        <button
          type="button"
          style={NoDragStyle}
          title={t("systools:unlockerWin.closeTitle")}
          onClick={() => void env.backend.call("systools.closeUnlockerWindow", {}).catch(() => {})}
          className="flex h-7 w-7 items-center justify-center rounded-[7px] cursor-pointer transition-colors hover:bg-[var(--motehalo-danger-soft)] hover:text-[var(--motehalo-danger)]"
        >
          <X size={14} />
        </button>
      </header>

      <FileUnlockerCore
        targetPath={targetPath}
        onTargetPathChange={setTargetPath}
        compact
        autoScanOnMount
      />
    </div>
  );
};
