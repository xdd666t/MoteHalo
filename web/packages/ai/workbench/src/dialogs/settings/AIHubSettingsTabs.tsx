import React from "react";
import { CalendarCheck2, FolderOpen, RotateCcw, SlidersHorizontal, Trash2 } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloInput, MoteHaloSwitch } from "@motehalo/core-design-system";
import { formatShortDateTime, type CheckinLogRecord, type ClientStatus } from "@motehalo/ai-sdk";

export interface AutoCheckinDraft {
  enabled: boolean;
  startTime: string;
  endTime: string;
}

export interface SettingsGeneralTabProps {
  readonly privacyMode: boolean;
  readonly paths: Readonly<Record<string, string>>;
  readonly pathEntries: readonly { readonly key: string; readonly label: string; readonly platformId: string }[];
  readonly clients: readonly ClientStatus[];
  readonly onChangePrivacyMode: (v: boolean) => void;
  readonly onChangePath: (key: string, val: string) => void;
  readonly onPickClientExe: (label: string) => Promise<string | null>;
  readonly onOpenRefreshStrategy?: () => void;
}

function resolveDetectedClientPath(
  item: { readonly key: string; readonly platformId: string },
  clients: readonly ClientStatus[],
): string {
  const client = clients.find((c) => c.platform === item.platformId);
  if (!client) return "";
  if (client.targets && client.targets.length > 0) {
    const suffix = item.key.startsWith(`${item.platformId}_`)
      ? item.key.slice(item.platformId.length + 1)
      : "";
    const matchedTarget =
      client.targets.find((t) => t.id === item.key) ??
      (suffix ? client.targets.find((t) => t.id === suffix) : undefined) ??
      (item.key === item.platformId ? client.targets.find((t) => t.id === "desktop") : undefined);
    if (matchedTarget) {
      if (matchedTarget.path) return matchedTarget.path;
      return "";
    }
    return "";
  }
  if (item.key !== item.platformId) return "";
  if (client.installKind === "msix") {
    return `已自动识别 Store MSIX (${client.storeAppId || "WindowsApps"})`;
  }
  return client.clientExePath || "";
}

export const SettingsGeneralTab: React.FC<SettingsGeneralTabProps> = ({
  privacyMode,
  paths,
  pathEntries,
  clients,
  onChangePrivacyMode,
  onChangePath,
  onPickClientExe,
  onOpenRefreshStrategy,
}) => (
  <div className="flex flex-col gap-3.5">
    {onOpenRefreshStrategy && (
      <div
        className="flex items-center justify-between gap-3 rounded-[12px] px-3.5 py-2.5"
        style={{ backgroundColor: "var(--motehalo-accent-soft)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-start gap-2">
          <SlidersHorizontal size={14} className="mt-0.5 shrink-0" style={{ color: "var(--motehalo-accent)" }} />
          <div>
            <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              全平台额度刷新与本地计算策略已统一收纳
            </div>
            <div className="text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
              后台巡检、静默时段、全平台独立刷新开关、本地消费实时推算、调试日志与消费触发刷新均在专属策略弹窗内配置
            </div>
          </div>
        </div>
        <MoteHaloButton size="sm" variant="secondary" data-testid="settings-open-refresh-strategy" onClick={onOpenRefreshStrategy}>
          打开刷新策略
        </MoteHaloButton>
      </div>
    )}

    <div
      className="flex flex-col gap-3 rounded-[12px] p-3.5"
      style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
    >
      <div className="flex items-center justify-between gap-3">
        <div>
          <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>隐私脱敏模式</div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            隐藏卡片和列表中的完整邮箱与账号 UID
          </div>
        </div>
        <MoteHaloSwitch checked={privacyMode} onChange={onChangePrivacyMode} ariaLabel="隐私脱敏模式" />
      </div>
    </div>

    <div className="flex flex-col gap-2">
      <div>
        <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          客户端可执行文件路径（留空自动探测）
        </div>
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          自动探测默认目录及自定义安装路径（注册表 / 快捷方式 / PATH / 运行中进程），仅需在未能识别时手动指定
        </div>
      </div>
      {pathEntries.map((item) => {
        const detectedExe = resolveDetectedClientPath(item, clients);
        const val = paths[item.key] ?? "";
        const placeholder = detectedExe || `自动探测 ${item.label}`;
        return (
          <div key={item.key} className="flex items-center gap-1.5">
            <span
              className="w-[136px] shrink-0 text-[11px] font-medium leading-tight"
              style={{ color: "var(--motehalo-text-secondary)" }}
            >
              {item.label}
            </span>
            <MoteHaloInput
              value={val}
              title={val || placeholder}
              onChange={(e) => onChangePath(item.key, e.target.value)}
              placeholder={placeholder}
            />
            <MoteHaloButton
              size="sm"
              variant="secondary"
              icon={<FolderOpen size={12} />}
              onClick={() => void onPickClientExe(item.label).then((p) => { if (p) onChangePath(item.key, p); })}
            >
              选择
            </MoteHaloButton>
            {val && (
              <MoteHaloButton size="sm" variant="ghost" icon={<RotateCcw size={12} />} onClick={() => onChangePath(item.key, "")} />
            )}
          </div>
        );
      })}
    </div>
  </div>
);

export interface SettingsCheckinTabProps {
  readonly checkinPlatforms: readonly { readonly id: string; readonly label: string }[];
  readonly checkinPlatform: string;
  readonly checkinDrafts: Readonly<Record<string, AutoCheckinDraft>>;
  readonly checkinLogs: readonly CheckinLogRecord[];
  readonly onSelectPlatform: (id: string) => void;
  readonly onUpdateCheckinDraft: (pid: string, patch: Partial<AutoCheckinDraft>) => void;
  readonly onCheckinAll: (pid: string) => void;
  readonly onClearLogs: (pid: string) => void;
}

export const SettingsCheckinTab: React.FC<SettingsCheckinTabProps> = ({
  checkinPlatforms,
  checkinPlatform,
  checkinDrafts,
  checkinLogs,
  onSelectPlatform,
  onUpdateCheckinDraft,
  onCheckinAll,
  onClearLogs,
}) => {
  if (checkinPlatforms.length === 0) {
    return (
      <div className="py-10 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
        暂无支持每日签到的平台
      </div>
    );
  }
  const activePlat = checkinPlatforms.find((p) => p.id === checkinPlatform) ?? checkinPlatforms[0];
  const draft = checkinDrafts[activePlat.id] ?? { enabled: false, startTime: "08:30", endTime: "10:30" };

  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center gap-1.5">
        {checkinPlatforms.map((p) => (
          <button
            key={p.id}
            type="button"
            data-testid={`settings-checkin-tab-${p.id}`}
            onClick={() => onSelectPlatform(p.id)}
            className="h-7 rounded-full px-3 text-xs font-medium cursor-pointer transition-colors"
            style={{
              backgroundColor: checkinPlatform === p.id ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
              color: checkinPlatform === p.id ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
              border: checkinPlatform === p.id ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
            }}
          >
            {p.label}
          </button>
        ))}
      </div>

      <div
        className="flex flex-col gap-2.5 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-center justify-between gap-3">
          <div>
            <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              {activePlat.label} 每日错峰自动签到
            </div>
            <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              在时间窗口内为每个账号随机分配独立分钟执行签到，避免集中请求
            </div>
          </div>
          <MoteHaloSwitch
            checked={draft.enabled}
            onChange={(checked) => onUpdateCheckinDraft(activePlat.id, { enabled: checked })}
            ariaLabel={`开启 ${activePlat.label} 错峰自动签到`}
          />
        </div>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-xs">
            <span style={{ color: "var(--motehalo-text-secondary)" }}>窗口：</span>
            <div className="w-[96px]">
              <MoteHaloInput
                type="time"
                value={draft.startTime}
                onChange={(e) => onUpdateCheckinDraft(activePlat.id, { startTime: e.target.value })}
              />
            </div>
            <span style={{ color: "var(--motehalo-text-tertiary)" }}>至</span>
            <div className="w-[96px]">
              <MoteHaloInput
                type="time"
                value={draft.endTime}
                onChange={(e) => onUpdateCheckinDraft(activePlat.id, { endTime: e.target.value })}
              />
            </div>
          </div>
          <div className="flex items-center gap-1.5">
            <MoteHaloButton size="sm" variant="secondary" icon={<CalendarCheck2 size={12} />} onClick={() => onCheckinAll(activePlat.id)}>
              立即全签
            </MoteHaloButton>
            {checkinLogs.length > 0 && (
              <MoteHaloButton size="sm" variant="ghost" icon={<Trash2 size={12} />} onClick={() => onClearLogs(activePlat.id)}>
                清空日志
              </MoteHaloButton>
            )}
          </div>
        </div>
      </div>

      <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
        近 30 天签到执行记录 ({checkinLogs.length})
      </div>
      <div className="flex max-h-[210px] flex-col gap-1.5 overflow-y-auto pr-1">
        {checkinLogs.length === 0 ? (
          <div className="py-8 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
            暂无签到日志
          </div>
        ) : (
          checkinLogs.map((log, idx) => {
            const ts = log.createdAt || 0;
            const d = ts ? new Date(ts) : null;
            const dateStr = d
              ? `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`
              : "—";
            const totalCount = log.entries?.length ?? log.successCount + log.alreadyCheckedCount + log.failedCount;
            return (
              <div
                key={`${log.id || ts}-${idx}`}
                className="flex flex-col gap-1 rounded-[10px] px-3 py-2 text-xs"
                style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-1.5">
                    <span className="font-mono font-semibold">{dateStr}</span>
                    <MoteHaloBadge tone={log.trigger === "auto" ? "accent" : "neutral"}>
                      {log.trigger === "auto" ? "自动" : "手动"}
                    </MoteHaloBadge>
                  </div>
                  <span className="font-mono text-[11px] tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
                    新签 {log.successCount} · 已签 {log.alreadyCheckedCount} · 失败 {log.failedCount}
                  </span>
                </div>
                <div className="text-[10px] font-mono" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  执行于 {formatShortDateTime(ts)} · 共 {totalCount} 个账号
                </div>
              </div>
            );
          })
        )}
      </div>
    </div>
  );
};
