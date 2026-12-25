import React, { useMemo } from "react";
import { Copy, RefreshCw, Trash2 } from "lucide-react";
import { useTraceState, useTraceString } from "@motehalo/app-desktop-ipc";
import { formatTimeShort } from "@motehalo/core-foundation";
import { OperationTraceKeys } from "@motehalo/core-persistence";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { LogEntry } from "@motehalo/domain";
import "../locales/zh-CN";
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

type LogLevelFilter = "ALL" | "DEBUG" | "INFO" | "WARN" | "ERROR";

const LEVEL_FILTERS: readonly { id: LogLevelFilter; labelKey?: string; label?: string }[] = [
  { id: "ALL", labelKey: "settings:diagnostics.all" },
  { id: "DEBUG", label: "DEBUG" },
  { id: "INFO", label: "INFO" },
  { id: "WARN", label: "WARN" },
  { id: "ERROR", label: "ERROR" },
];

const normalizeLogLevelFilter = (raw: string): LogLevelFilter =>
  raw === "DEBUG" || raw === "INFO" || raw === "WARN" || raw === "ERROR" ? raw : "ALL";

export const DiagnosticsSettingsSection: React.FC<DiagnosticsSettingsSectionProps> = ({
  logs,
  refreshing = false,
  onRefresh,
  onClear,
  onCopyText,
}) => {
  useAppLocale();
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
      showMoteHaloToast(t("settings:diagnostics.noLogsToCopy"));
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
                  color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                  border: active ? "1px solid var(--motehalo-accent-ring)" : "1px solid transparent",
                }}
              >
                {item.labelKey ? t(item.labelKey) : item.label}
              </button>
            );
          })}
          <MoteHaloBadge tone="neutral">{t("settings:diagnostics.count", { count: filteredLogs.length })}</MoteHaloBadge>
        </div>

        <div className="flex items-center gap-1.5">
          <div className="w-44 sm:w-52">
            <MoteHaloInput
              className="h-8 text-xs"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              placeholder={t("settings:diagnostics.searchPlaceholder")}
            />
          </div>
          <MoteHaloIconButton title={t("settings:diagnostics.copyTitle")} onClick={() => void handleCopyLogs()}>
            <Copy size={13} />
          </MoteHaloIconButton>
          <MoteHaloIconButton title={t("settings:diagnostics.refreshTitle")} onClick={onRefresh}>
            <RefreshCw size={13} className={refreshing ? "animate-spin" : ""} />
          </MoteHaloIconButton>
          <MoteHaloIconButton variant="danger" title={t("settings:diagnostics.clearTitle")} onClick={() => void onClear()}>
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
            {logs.length === 0 ? t("settings:diagnostics.empty") : t("settings:diagnostics.noMatch")}
          </div>
        ) : (
          filteredLogs.map((entry) => (
            <div key={entry.id} className="flex gap-2">
              <span className="shrink-0 tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {formatTimeShort(entry.timestamp)}
              </span>
              <span
                data-testid={`diagnostics-log-level-${entry.level.toLowerCase()}`}
                className="shrink-0 font-semibold"
                style={{
                  color:
                    entry.level === "ERROR"
                      ? "var(--motehalo-danger-text)"
                      : entry.level === "WARN"
                        ? "var(--motehalo-warning-text)"
                        : entry.level === "DEBUG"
                          ? "var(--motehalo-text-secondary)"
                          : "var(--motehalo-accent-text)",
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
