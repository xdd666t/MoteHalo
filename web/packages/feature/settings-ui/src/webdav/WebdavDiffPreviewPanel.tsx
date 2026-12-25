import React, { useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { WebdavModuleDiff, WebdavSyncDiffPreview } from "@motehalo/domain";
import "../locales/zh-CN";

export interface WebdavDiffPreviewPanelProps {
  readonly diff: WebdavSyncDiffPreview | null | undefined;
}

function formatModuleSummary(m: WebdavModuleDiff, mode: "merge" | "replace"): string {
  const parts: string[] = [];
  if (mode === "replace") {
    const writeCnt = m.added + m.updated;
    if (writeCnt > 0) parts.push(t("settings:webdav.diffWrite", { count: writeCnt }));
    if (m.removed > 0) parts.push(t("settings:webdav.diffRemoveLocal", { count: m.removed }));
    return parts.join(" · ") || t("settings:webdav.diffNoChange");
  }
  if (m.added > 0) parts.push(t("settings:webdav.diffAdded", { count: m.added }));
  if (m.updated > 0) parts.push(t("settings:webdav.diffUpdated", { count: m.updated }));
  if (m.keptLocal > 0) parts.push(t("settings:webdav.diffKept", { count: m.keptLocal }));
  return parts.join(" · ") || t("settings:webdav.diffNoChange");
}

export const WebdavDiffPreviewPanel: React.FC<WebdavDiffPreviewPanelProps> = ({ diff }) => {
  useAppLocale();
  const [expanded, setExpanded] = useState(false);
  if (!diff) return null;

  const isMerge = diff.mode === "merge";
  const noEffectiveChanges = isMerge && diff.totalAdded === 0 && diff.totalUpdated === 0;

  return (
    <div
      className="flex flex-col gap-2 rounded-[11px] p-3 text-xs"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border)",
      }}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("settings:webdav.diffTitle")}
          </span>
          {isMerge ? (
            <>
              <span
                className="rounded-md px-2 py-0.5 text-[11px] font-semibold"
                style={{ backgroundColor: "var(--motehalo-success-soft)", color: "var(--motehalo-success-text)" }}
              >
                {t("settings:webdav.diffTotalAdded", { count: diff.totalAdded })}
              </span>
              <span
                className="rounded-md px-2 py-0.5 text-[11px] font-semibold"
                style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent-text)" }}
              >
                {t("settings:webdav.diffTotalUpdated", { count: diff.totalUpdated })}
              </span>
              <span
                className="rounded-md px-2 py-0.5 text-[11px]"
                style={{
                  backgroundColor: "var(--motehalo-surface-subtle)",
                  color: "var(--motehalo-text-secondary)",
                }}
              >
                {t("settings:webdav.diffTotalKept", { count: diff.totalKept })}
              </span>
              {noEffectiveChanges && (
                <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {t("settings:webdav.diffLocalUpToDate")}
                </span>
              )}
            </>
          ) : (
            <>
              <span
                className="rounded-md px-2 py-0.5 text-[11px] font-semibold"
                style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent-text)" }}
              >
                {t("settings:webdav.diffTotalWrite", { count: diff.totalAdded + diff.totalUpdated })}
              </span>
              {diff.totalRemoved > 0 && (
                <span
                  className="rounded-md px-2 py-0.5 text-[11px] font-semibold"
                  style={{ backgroundColor: "var(--motehalo-danger-soft)", color: "var(--motehalo-danger-text)" }}
                >
                  {t("settings:webdav.diffTotalRemoved", { count: diff.totalRemoved })}
                </span>
              )}
            </>
          )}
        </div>

        {diff.modules.length > 0 && (
          <button
            type="button"
            onClick={() => setExpanded((v) => !v)}
            className="inline-flex items-center gap-0.5 text-[11px] font-medium cursor-pointer hover:underline"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            {expanded ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
            {expanded ? t("settings:webdav.diffCollapse") : t("settings:webdav.diffExpand", { count: diff.modules.length })}
          </button>
        )}
      </div>

      {expanded && diff.modules.length > 0 && (
        <div
          className="flex flex-col gap-1.5 pt-2 text-[11px]"
          style={{ borderTop: "1px solid var(--motehalo-border)" }}
        >
          {diff.modules.map((m) => (
            <div key={m.label} className="flex items-center justify-between gap-2">
              <span className="font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
                {m.label}
              </span>
              <span style={{ color: "var(--motehalo-text-secondary)" }}>
                {formatModuleSummary(m, diff.mode)}
              </span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
};
