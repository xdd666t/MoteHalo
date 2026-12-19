import React, { useMemo } from "react";
import { Copy, RefreshCw, Trash2 } from "lucide-react";
import { useTraceState, useTraceString } from "@motehalo/app-desktop-ipc";
import { formatTimeShort } from "@motehalo/core-foundation";
import { OperationTraceKeys } from "@motehalo/core-persistence";
import type { LogEntry } from "@motehalo/domain";
import {
  MoteHaloBadge,
  MoteHaloCard,
  MoteHaloIconButton,
  MoteHaloInput,
  showMoteHaloToast,
} from "@motehalo/core-design-system";

export interface DiagnosticsSettingsSectionProps {
  readonly logs: readonly LogEntry[];
  readonly refreshing?: boolean;
  readonly onRefresh: () => void;
  readonly onClear: () => Promise<void> | void;
  readonly onCopyText: (text: string) => Promise<void> | void;
}

type LogLevelFilter = "ALL" | "INFO" | "WARN" | "ERROR";

const LEVEL_FILTERS: readonly { id: LogLevelFilter; label: string }[] = [
  { id: "ALL", label: "全部" },
  { id: "INFO", label: "INFO" },
  { id: "WARN", label: "WARN" },
  { id: "ERROR", label: "ERROR" },
];

const normalizeLogLevelFilter = (raw: string): LogLevelFilter =>
  raw === "INFO" || raw === "WARN" || raw === "ERROR" ? raw : "ALL";

export const DiagnosticsSettingsSection: React.FC<DiagnosticsSettingsSectionProps> = ({
  logs,
  refreshing = false,
  onRefresh,
  onClear,
  onCopyText,
}) => {
  const [levelFilter, setLevelFilter] = useTraceState<LogLevelFilter>(
    OperationTraceKeys.settingsDiagnosticsLevel,
    normalizeLogLevelFilter,
  );
  const [keyword, setKeyword] = useTraceString(OperationTraceKeys.settingsDiagnosticsQuery);

  const filteredLogs = useMemo(() => {
    const kw = keyword.trim().toLowerCase();
    return logs.filter((entry) => {
      if (levelFilter !== "ALL" && entry.level.toUpperCase() !== levelFilter) {
        return false;
      }
      if (!kw) return true;
      return (
        entry.message.toLowerCase().includes(kw) ||
        entry.scope.toLowerCase().includes(kw) ||
        entry.level.toLowerCase().includes(kw)
      );
    });
  }, [logs, levelFilter, keyword]);

  const handleCopyLogs = async () => {
    if (filteredLogs.length === 0) {
      showMoteHaloToast("当前没有可复制的日志");
      return;
    }
    const text = filteredLogs
      .map((entry) => `${formatTimeShort(entry.timestamp)} [${entry.level}] (${entry.scope}) ${entry.message}`)
      .join("\n");
    await onCopyText(text);
  };

  return (
    <MoteHaloCard className="flex flex-col gap-3 p-4" data-testid="settings-diagnostics-section">
      <div className="flex flex-wrap items-center justify-between gap-2.5">
        <div className="flex flex-wrap items-center gap-1.5">
          {LEVEL_FILTERS.map((item) => {
            const active = levelFilter === item.id;
            return (
              <button
                key={item.id}
                type="button"
                data-testid={`diagnostics-level-${item.id.toLowerCase()}`}
                onClick={() => setLevelFilter(item.id)}
                className="motehalo-focus-ring h-8 rounded-[9px] px-2.5 text-xs font-medium cursor-pointer transition-all"
                style={{
                  backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                  color: active ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
                  border: active ? "1px solid var(--motehalo-accent-ring)" : "1px solid transparent",
                }}
              >
                {item.label}
              </button>
            );
          })}
          <MoteHaloBadge tone="neutral">{filteredLogs.length} 条</MoteHaloBadge>
        </div>

        <div className="flex items-center gap-1.5">
          <div className="w-44 sm:w-52">
            <MoteHaloInput
              className="h-8 text-xs"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              placeholder="筛选模块或关键字..."
            />
          </div>
          <MoteHaloIconButton title="复制当前日志" onClick={() => void handleCopyLogs()}>
            <Copy size={13} />
          </MoteHaloIconButton>
          <MoteHaloIconButton title="刷新日志" onClick={onRefresh}>
            <RefreshCw size={13} className={refreshing ? "animate-spin" : ""} />
          </MoteHaloIconButton>
          <MoteHaloIconButton variant="danger" title="清空日志" onClick={() => void onClear()}>
            <Trash2 size={13} />
          </MoteHaloIconButton>
        </div>
      </div>

      <div
        className="max-h-[480px] select-text overflow-y-auto rounded-[11px] p-3.5 font-mono text-[12px] leading-6"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
      >
        {filteredLogs.length === 0 ? (
          <div className="py-10 text-center" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {logs.length === 0 ? "暂无运行日志" : "没有匹配的日志记录"}
          </div>
        ) : (
          filteredLogs.map((entry) => (
            <div key={entry.id} className="flex gap-2">
              <span className="shrink-0 tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {formatTimeShort(entry.timestamp)}
              </span>
              <span
                className="shrink-0 font-semibold"
                style={{
                  color:
                    entry.level === "ERROR"
                      ? "var(--motehalo-danger)"
                      : entry.level === "WARN"
                        ? "var(--motehalo-warning)"
                        : "var(--motehalo-accent)",
                }}
              >
                [{entry.level}]
              </span>
              <span className="shrink-0" style={{ color: "var(--motehalo-text-secondary)" }}>
                ({entry.scope})
              </span>
              <span className="break-all" style={{ color: "var(--motehalo-text-primary)" }}>
                {entry.message}
              </span>
            </div>
          ))
        )}
      </div>
    </MoteHaloCard>
  );
};
