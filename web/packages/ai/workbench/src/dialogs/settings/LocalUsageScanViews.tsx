import React from "react";
import { CheckCircle2, Database, FolderSearch, UserCheck } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloSelect } from "@motehalo/core-design-system";
import {
  maskIdentity,
  type PlatformRecoveryRunResult,
  type UsageRecoveryRunResult,
  type UsageRecoveryStatus,
} from "@motehalo/ai-sdk";

function formatBytesShort(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
  if (bytes >= 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024 * 1024)).toFixed(1)} GB`;
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${Math.round(bytes)} B`;
}

const StatTile: React.FC<{
  readonly label: string;
  readonly value: string;
  readonly tone?: "neutral" | "success" | "accent";
}> = ({ label, value, tone = "neutral" }) => {
  const color =
    tone === "success"
      ? "var(--motehalo-success)"
      : tone === "accent"
        ? "var(--motehalo-accent)"
        : "var(--motehalo-text-primary)";
  return (
    <div
      className="flex flex-col gap-0.5 rounded-[10px] px-3 py-2"
      style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
    >
      <span className="text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{label}</span>
      <span className="font-mono text-base font-bold tabular-nums" style={{ color }}>{value}</span>
    </div>
  );
};

export interface UsageScanResultViewProps {
  readonly result: UsageRecoveryRunResult;
  readonly privacyMode: boolean;
  readonly assignTargets: Readonly<Record<string, string>>;
  readonly assigningPlat: string | null;
  readonly onChangeAssignTarget: (plat: string, val: string) => void;
  readonly onAssignUnattributed: (item: PlatformRecoveryRunResult) => void;
}

export const UsageScanResultView: React.FC<UsageScanResultViewProps> = ({
  result,
  privacyMode,
  assignTargets,
  assigningPlat,
  onChangeAssignTarget,
  onAssignUnattributed,
}) => (
  <div data-testid="usage-recovery-result" className="flex flex-col gap-3">
    <div className="grid grid-cols-3 gap-2">
      <StatTile label="已解析请求" value={String(result.totalEvents)} />
      <StatTile label="已精确归属" value={String(result.totalAttributed)} tone="success" />
      <StatTile label="已校准账号" value={String(result.totalCalibrated)} tone="accent" />
    </div>

    <div className="flex max-h-[280px] flex-col gap-2 overflow-y-auto pr-0.5">
      {result.platforms.map((item) => {
        const attr = item.attribution;
        const evidences: string[] = [];
        if (attr?.instanceBoundDirs) evidences.push(`多开实例 ${attr.instanceBoundDirs} 目录`);
        if (attr?.logAnchors) evidences.push(`客户端日志 ${attr.logAnchors} 条`);
        if (attr?.windowAnchors) evidences.push(`窗口指纹 ${attr.windowAnchors} 处`);
        if (attr?.credMtimeAnchors) evidences.push("本机凭据时间锚点");

        return (
          <div
            key={item.platform}
            data-testid={`usage-recovery-result-${item.platform}`}
            className="flex flex-col gap-2 rounded-[12px] p-3"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="inline-flex items-center gap-1.5 font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                <CheckCircle2 size={13} style={{ color: "var(--motehalo-success)" }} />
                <span>{item.displayName}</span>
              </span>
              <div className="flex flex-wrap items-center gap-1.5">
                <MoteHaloBadge tone="neutral">{item.parsedEvents} 条记录</MoteHaloBadge>
                <MoteHaloBadge tone="success">已归属 {item.attributedEvents}</MoteHaloBadge>
                {item.gapAccounts > 0 && <MoteHaloBadge tone="warning">断层补算 {item.gapAccounts} 号</MoteHaloBadge>}
              </div>
            </div>

            {evidences.length > 0 && (
              <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                归属依据：{evidences.join(" · ")}
              </div>
            )}

            {item.unattributedEvents > 0 && (item.availableAccountKeys?.length ?? 0) > 0 && (
              <div
                className="flex flex-wrap items-center justify-between gap-2 rounded-[9px] px-2.5 py-2"
                style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
              >
                <span className="inline-flex items-center gap-1.5 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                  <UserCheck size={12} style={{ color: "var(--motehalo-warning)" }} />
                  <span>仍有 {item.unattributedEvents} 条重装前未归属记录，可归并至：</span>
                </span>
                <div className="flex items-center gap-1.5">
                  <MoteHaloSelect
                    compact
                    aria-label={`选择 ${item.displayName} 归并目标账号`}
                    data-testid={`usage-recovery-assign-select-${item.platform}`}
                    value={assignTargets[item.platform] ?? item.availableAccountKeys![0]!}
                    onValueChange={(v) => onChangeAssignTarget(item.platform, v)}
                    className="h-7 max-w-[180px] text-[11px]"
                  >
                    {item.availableAccountKeys!.map((k) => (
                      <option key={k} value={k}>{maskIdentity(k, privacyMode)}</option>
                    ))}
                  </MoteHaloSelect>
                  <MoteHaloButton
                    size="sm"
                    variant="secondary"
                    data-testid={`usage-recovery-assign-btn-${item.platform}`}
                    disabled={assigningPlat === item.platform}
                    onClick={() => onAssignUnattributed(item)}
                  >
                    {assigningPlat === item.platform ? "归并中..." : "一键归并"}
                  </MoteHaloButton>
                </div>
              </div>
            )}
          </div>
        );
      })}
    </div>
  </div>
);

export interface UsageScanProbeViewProps {
  readonly loadingStatus: boolean;
  readonly status: UsageRecoveryStatus | null;
  readonly forceReparse: boolean;
  readonly onChangeForceReparse: (v: boolean) => void;
}

export const UsageScanProbeView: React.FC<UsageScanProbeViewProps> = ({
  loadingStatus,
  status,
  forceReparse,
  onChangeForceReparse,
}) => (
  <>
    {loadingStatus ? (
      <div
        className="flex flex-1 items-center justify-center gap-2 rounded-[12px] p-4"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)", color: "var(--motehalo-text-secondary)" }}
      >
        <FolderSearch size={15} className="animate-pulse" />
        <span>正在轻量探测本机历史会话文件...</span>
      </div>
    ) : (
      <div className="flex max-h-[168px] flex-col gap-2 overflow-y-auto pr-0.5">
        {(status?.platforms ?? []).map((p) => (
          <div
            key={p.platform}
            data-testid={`usage-recovery-probe-${p.platform}`}
            className="flex flex-wrap items-center justify-between gap-2 rounded-[11px] px-3 py-2.5"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
          >
            <div className="flex min-w-0 flex-col gap-0.5">
              <div className="flex items-center gap-1.5">
                <Database size={12} style={{ color: "var(--motehalo-accent)" }} />
                <span className="font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>{p.displayName}</span>
                <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{p.sourceLabel}</span>
              </div>
              <span className="text-[11px] tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
                发现 {p.candidateFiles} 个本地记录文件（{formatBytesShort(p.totalBytes)}）
                {p.instanceDirs > 0 ? ` · 含 ${p.instanceDirs} 个隔离多开目录` : ""}
                {(p.lastScanAt ?? 0) > 0 ? ` · 已索引 ${p.totalParsedEvents} 条记录` : ""}
              </span>
            </div>
            <div className="flex items-center gap-1.5">
              {p.gapAccountCount > 0 && <MoteHaloBadge tone="warning">待补算断层 {p.gapAccountCount} 号</MoteHaloBadge>}
              {p.unattributedCount > 0 && <MoteHaloBadge tone="neutral">未归属 {p.unattributedCount} 条</MoteHaloBadge>}
              {p.gapAccountCount === 0 && p.unattributedCount === 0 && (
                <MoteHaloBadge tone={p.candidateFiles > 0 ? "accent" : "neutral"}>
                  {p.candidateFiles > 0 ? `${p.accountCount} 个账号` : "暂无本地文件"}
                </MoteHaloBadge>
              )}
            </div>
          </div>
        ))}
        {(status?.platforms ?? []).length === 0 && (
          <div className="py-6 text-center" style={{ color: "var(--motehalo-text-tertiary)" }}>
            当前作用域暂未发现支持本地历史扫描的平台。
          </div>
        )}
      </div>
    )}

    <div
      className="flex flex-col gap-2 rounded-[11px] p-3"
      style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
    >
      <span className="text-[11.5px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>扫描模式</span>
      <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
        <button
          type="button"
          onClick={() => onChangeForceReparse(false)}
          className="flex flex-col gap-0.5 rounded-[9px] p-2.5 text-left cursor-pointer transition-colors"
          style={{
            backgroundColor: !forceReparse ? "var(--motehalo-surface)" : "transparent",
            border: !forceReparse ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
          }}
        >
          <span className="font-medium" style={{ color: "var(--motehalo-text-primary)" }}>增量扫描与断层补算（推荐）</span>
          <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>复用已缓存索引，秒级补齐归属与周额校准</span>
        </button>
        <button
          type="button"
          onClick={() => onChangeForceReparse(true)}
          className="flex flex-col gap-0.5 rounded-[9px] p-2.5 text-left cursor-pointer transition-colors"
          style={{
            backgroundColor: forceReparse ? "var(--motehalo-surface)" : "transparent",
            border: forceReparse ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
          }}
        >
          <span className="font-medium" style={{ color: "var(--motehalo-text-primary)" }}>全量重建索引与校准</span>
          <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>强制重新解析全部历史文件并重算所有检查点</span>
        </button>
      </div>
    </div>
  </>
);
