import React, { useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import type { WebdavModuleDiff, WebdavSyncDiffPreview } from "@motehalo/domain";

export interface WebdavDiffPreviewPanelProps {
  readonly diff: WebdavSyncDiffPreview | null | undefined;
}

function formatModuleSummary(m: WebdavModuleDiff, mode: "merge" | "replace"): string {
  const parts: string[] = [];
  if (mode === "replace") {
    const writeCnt = m.added + m.updated;
    if (writeCnt > 0) parts.push(`写入 ${writeCnt}`);
    if (m.removed > 0) parts.push(`移除本地独有 ${m.removed}`);
    return parts.join(" · ") || "无变化";
  }
  if (m.added > 0) parts.push(`新增 +${m.added}`);
  if (m.updated > 0) parts.push(`更新 ${m.updated}`);
  if (m.keptLocal > 0) parts.push(`保留本地 ${m.keptLocal}`);
  return parts.join(" · ") || "无变化";
}

export const WebdavDiffPreviewPanel: React.FC<WebdavDiffPreviewPanelProps> = ({ diff }) => {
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
            差异预览：
          </span>
          {isMerge ? (
            <>
              <span
                className="rounded-md px-2 py-0.5 text-[11px] font-semibold"
                style={{ backgroundColor: "var(--motehalo-success-soft)", color: "var(--motehalo-success)" }}
              >
                预计新增 +{diff.totalAdded}
              </span>
              <span
                className="rounded-md px-2 py-0.5 text-[11px] font-semibold"
                style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent)" }}
              >
                更新 {diff.totalUpdated}
              </span>
              <span
                className="rounded-md px-2 py-0.5 text-[11px]"
                style={{
                  backgroundColor: "var(--motehalo-surface-subtle)",
                  color: "var(--motehalo-text-secondary)",
                }}
              >
                保留本地 {diff.totalKept}
              </span>
              {noEffectiveChanges && (
                <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  （本地已包含全部最新配置）
                </span>
              )}
            </>
          ) : (
            <>
              <span
                className="rounded-md px-2 py-0.5 text-[11px] font-semibold"
                style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent)" }}
              >
                预计写入 {diff.totalAdded + diff.totalUpdated} 项
              </span>
              {diff.totalRemoved > 0 && (
                <span
                  className="rounded-md px-2 py-0.5 text-[11px] font-semibold"
                  style={{ backgroundColor: "var(--motehalo-danger-soft)", color: "var(--motehalo-danger)" }}
                >
                  移除本地独有 {diff.totalRemoved} 项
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
            {expanded ? "收起明细" : `模块明细 (${diff.modules.length})`}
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
