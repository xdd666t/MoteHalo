import React from "react";
import { Copy, FileText, FolderOpen } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloSwitch } from "@motehalo/core-design-system";
import type { PlatformDescriptor, QuotaRefreshStrategySettings } from "@motehalo/ai-sdk";

function parentDirOf(filePath: string): string {
  const trimmed = filePath.trim();
  const idx = Math.max(trimmed.lastIndexOf("\\"), trimmed.lastIndexOf("/"));
  return idx > 0 ? trimmed.slice(0, idx) : trimmed;
}

interface LocalCalcStrategySectionProps {
  readonly descriptor: PlatformDescriptor;
  readonly strategy: QuotaRefreshStrategySettings;
  readonly pricingMode: "standard" | "promo";
  readonly liveQuotaLogPath?: string;
  readonly onChangePricingMode: (v: "standard" | "promo") => void;
  readonly onPatchStrategy: (patch: Partial<QuotaRefreshStrategySettings>) => void;
  readonly onOpenPath?: (path: string) => void;
  readonly onCopyText?: (text: string, label?: string) => void;
}

export const LocalCalcStrategySection: React.FC<LocalCalcStrategySectionProps> = ({
  descriptor,
  strategy,
  pricingMode,
  liveQuotaLogPath,
  onChangePricingMode,
  onPatchStrategy,
  onOpenPath,
  onCopyText,
}) => {
  const logDir = liveQuotaLogPath ? parentDirOf(liveQuotaLogPath) : "";
  const pricing = (
    <PillRow<"standard" | "promo">
      title="本地费用估算计价口径"
      desc="选择标准官方价或限时促销价进行用量估算。"
      ariaLabel="本地费用估算计价口径"
      options={[
        { val: "standard", label: "标准官方价" },
        { val: "promo", label: "促销口径" },
      ]}
      value={pricingMode}
      testIdPrefix="qrs-pricing"
      onChange={onChangePricingMode}
    />
  );

  if (!descriptor.supportsLive) {
    return (
      <div className="flex flex-col gap-3" data-testid="qrs-tab-local">
        <div
          className="rounded-[12px] border border-[var(--motehalo-border)] bg-[var(--motehalo-surface-subtle)] p-3.5 text-xs"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          {descriptor.supportsUsage
            ? `${descriptor.displayName} 的额度来自远端，可在此调整本地用量估算口径。`
            : `${descriptor.displayName} 仅支持远端配额刷新，无本地推算或计费设置。`}
        </div>
        {descriptor.supportsUsage && (
          <div className="rounded-[12px] border border-[var(--motehalo-border)] bg-[var(--motehalo-surface-subtle)] p-3.5">
            {pricing}
          </div>
        )}
      </div>
    );
  }

  const liveOn = strategy.mode !== "manual_only" && (strategy.platformLiveProjection?.[descriptor.id] ?? true);
  const dimWhenLiveOff = liveOn ? "" : "opacity-60 transition-opacity";

  return (
    <div className="flex flex-col gap-3" data-testid="qrs-tab-local">
      <div
        className="flex flex-col gap-3 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <ToggleRow
          title={`${descriptor.displayName} 本地消费实时推算余量`}
          desc={
            liveOn
              ? "以远端额度为锚点，按本地新增消费推算窗口余量。"
              : "已关闭本地实时推算；调整下方推算参数将自动切为自定义并重新启用。"
          }
          checked={liveOn}
          onChange={(enabled) => onPatchStrategy({ platformLiveProjection: { [descriptor.id]: enabled } })}
          ariaLabel={`启用 ${descriptor.displayName} 本地实时推算`}
        />

        <div className={`flex flex-col gap-3 ${dimWhenLiveOff}`} data-testid="qrs-live-projection-dependents">
          <PillRow
            title="本地消费扫描周期"
            desc="仅在会话文件指纹变动时解析（无变更零 CPU）；10s 响应最快，60s 最省电"
            ariaLabel="本地消费扫描周期"
            options={[
              { val: 10, label: "10s" },
              { val: 20, label: "20s (推荐)" },
              { val: 30, label: "30s" },
              { val: 60, label: "60s" },
            ]}
            value={strategy.localPollSeconds}
            testIdPrefix="qrs-poll"
            onChange={(v) => onPatchStrategy({ localPollSeconds: v })}
          />

          <PillRow<QuotaRefreshStrategySettings["budgetSourceMode"]>
            title="周期 100% 容量基准口径"
            desc="决定每消耗 $1 对应扣除多少百分比；智能分层优先本周期实测校准，其次 EWMA，最后套餐先验"
            ariaLabel="周期容量基准口径"
            options={[
              { val: "auto", label: "智能分层" },
              { val: "ewma_prior", label: "EWMA+先验" },
              { val: "prior_only", label: "仅套餐先验" },
            ]}
            value={strategy.budgetSourceMode}
            testIdPrefix="qrs-budget"
            onChange={(v) => onPatchStrategy({ budgetSourceMode: v })}
          />

          <PillRow
            title="防误判耗尽安全封底"
            desc="远端未返回 0% 前，本地扣减最低封底值（防止估算偏差将可用账号误标 0%）"
            ariaLabel="防误判耗尽安全封底"
            options={[
              { val: 0, label: "不封底 (0%)" },
              { val: 1, label: "1% (推荐)" },
              { val: 2, label: "2%" },
              { val: 5, label: "5%" },
            ]}
            value={strategy.floorClampPct}
            testIdPrefix="qrs-floor"
            onChange={(v) => onPatchStrategy({ floorClampPct: v })}
          />
        </div>

        {pricing}

        <div className={`flex flex-col gap-3 ${dimWhenLiveOff}`}>
          <ToggleRow
            borderTop
            title="跨过重置时间后从 100% 虚拟满血续算"
            desc="当窗口跨过 ResetAt 但尚未拉取远端时，以 ResetAt 为新起点从 100% 开始扣除本机新消费"
            checked={strategy.crossResetVirtualAnchor}
            onChange={(v) => onPatchStrategy({ crossResetVirtualAnchor: v })}
            ariaLabel="跨过重置时间后从 100% 虚拟满血续算"
          />

          <ToggleRow
            borderTop
            title="跨设备消耗断层防污染保护"
            desc="远端校验发现本机无消费或真实跌幅远超推算时标记为跨端断层，阻断污染 EWMA 容量记忆"
            checked={strategy.remoteGapAntiPollution}
            onChange={(v) => onPatchStrategy({ remoteGapAntiPollution: v })}
            ariaLabel="跨设备消耗断层防污染保护"
          />

          {!descriptor.autoSwitchUnsupported && (
            <ToggleRow
              borderTop
              title="推算跌破自动切号/预警阈值时提前远端核验"
              desc="推算跌破阈值时触发受冷却保护的远端核验。"
              checked={strategy.lowQuotaPreGuardVerify}
              onChange={(v) => onPatchStrategy({ lowQuotaPreGuardVerify: v })}
              ariaLabel="推算跌破自动切号阈值时提前远端核验"
            />
          )}
        </div>
      </div>

      {/* 本地计算调试日志卡片（默认关闭） */}
      <div
        className="flex flex-col gap-2.5 rounded-[12px] p-3.5"
        data-testid="qrs-debug-log-card"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-start justify-between gap-3">
          <div className="flex items-start gap-2">
            <FileText size={14} className="mt-0.5 shrink-0" style={{ color: "var(--motehalo-accent)" }} />
            <div>
              <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                <span>本地计算调试日志（算法分析与调优）</span>
                <MoteHaloBadge tone={strategy.localCalcDebugLog ? "accent" : "neutral"}>
                  {strategy.localCalcDebugLog ? "记录中" : "默认关闭"}
                </MoteHaloBadge>
              </div>
              <div className="mt-0.5 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                默认关闭（零磁盘写入）。开启后将每次本地外推、远端校验误差（含隐含容量与偏差 Δ%）及触发决策写入结构化 JSONL 日志（满 10MB 自动轮转），便于后续离线分析优化算法。
              </div>
            </div>
          </div>
          <MoteHaloSwitch
            checked={strategy.localCalcDebugLog}
              onChange={(v) => onPatchStrategy({ localCalcDebugLog: v })}
            ariaLabel="开启本地计算调试日志"
          />
        </div>

        {liveQuotaLogPath && (
          <div
            className="flex flex-wrap items-center justify-between gap-2 rounded-[9px] px-2.5 py-2"
            style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
          >
            <span
              className="min-w-0 flex-1 truncate font-mono text-[10px]"
              title={liveQuotaLogPath}
              style={{ color: "var(--motehalo-text-secondary)" }}
            >
              {liveQuotaLogPath}
            </span>
            <div className="flex shrink-0 items-center gap-1">
              {onCopyText && (
                <MoteHaloButton
                  size="sm"
                  variant="ghost"
                  data-testid="qrs-copy-log-path"
                  icon={<Copy size={11} />}
                  onClick={() => onCopyText(liveQuotaLogPath, "调试日志路径")}
                >
                  复制路径
                </MoteHaloButton>
              )}
              {onOpenPath && logDir && (
                <MoteHaloButton
                  size="sm"
                  variant="secondary"
                  data-testid="qrs-open-log-dir"
                  icon={<FolderOpen size={11} />}
                  onClick={() => onOpenPath(logDir)}
                >
                  打开日志目录
                </MoteHaloButton>
              )}
            </div>
          </div>
        )}
      </div>
    </div>
  );
};

export const ToggleRow: React.FC<{
  readonly title: string;
  readonly desc: string;
  readonly checked: boolean;
  readonly disabled?: boolean;
  readonly onChange: (checked: boolean) => void;
  readonly ariaLabel: string;
  readonly borderTop?: boolean;
}> = ({ title, desc, checked, disabled, onChange, ariaLabel, borderTop }) => (
  <div
    className={`flex items-center justify-between gap-3 ${borderTop ? "pt-2" : ""}`}
    style={borderTop ? { borderTop: "1px solid var(--motehalo-border)" } : undefined}
  >
    <div>
      <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
        {title}
      </div>
      <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {desc}
      </div>
    </div>
    <MoteHaloSwitch checked={checked} disabled={disabled} onChange={onChange} ariaLabel={ariaLabel} />
  </div>
);

export function PillRow<T extends string | number>({
  title,
  desc,
  ariaLabel,
  options,
  value,
  disabled = false,
  testIdPrefix,
  onChange,
}: {
  readonly title: string;
  readonly desc: string;
  readonly ariaLabel: string;
  readonly options: readonly { readonly val: T; readonly label: string }[];
  readonly value: T;
  readonly disabled?: boolean;
  readonly testIdPrefix: string;
  readonly onChange: (val: T) => void;
}) {
  return (
    <div
      className="flex flex-wrap items-center justify-between gap-2 pt-2"
      style={{ borderTop: "1px solid var(--motehalo-border)" }}
    >
      <div className="min-w-0 flex-1">
        <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {title}
        </div>
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {desc}
        </div>
      </div>
      <div
        role="radiogroup"
        aria-label={ariaLabel}
        className="inline-flex max-w-full flex-wrap items-center gap-0.5 rounded-xl p-0.5"
        style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
      >
        {options.map((opt) => (
          <button
            key={String(opt.val)}
            type="button"
            role="radio"
            disabled={disabled}
            aria-checked={value === opt.val}
            data-testid={`${testIdPrefix}-${String(opt.val)}`}
            onClick={() => onChange(opt.val)}
            className={`motehalo-focus-ring h-6 rounded-full px-2.5 font-mono text-[11px] font-medium transition-colors ${disabled ? "cursor-not-allowed opacity-60" : "cursor-pointer"}`}
            style={{
              backgroundColor: value === opt.val ? "var(--motehalo-accent-soft)" : "transparent",
              color: value === opt.val ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
            }}
          >
            {opt.label}
          </button>
        ))}
      </div>
    </div>
  );
}

export const NumberFieldCard: React.FC<{
  readonly label: string;
  readonly suffix: string;
  readonly min: number;
  readonly max: number;
  readonly step: number;
  readonly disabled?: boolean;
  readonly testId: string;
  readonly value: number;
  readonly onChange: (v: number) => void;
}> = ({ label, suffix, min, max, step, disabled = false, testId, value, onChange }) => (
  <div
    className="flex flex-col justify-between gap-1.5 rounded-[9px] px-2.5 py-2"
    style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
  >
    <span className="font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
      {label}
    </span>
    <div className="flex items-center gap-1.5 font-mono text-[11px]">
      <input
        type="number"
        min={min}
        max={max}
        step={step}
        disabled={disabled}
        data-testid={testId}
        value={value}
        onChange={(e) => {
          const parsed = Number(e.target.value);
          if (Number.isFinite(parsed)) onChange(parsed);
        }}
        className="h-6 w-20 rounded-[6px] px-2 outline-none disabled:cursor-not-allowed disabled:opacity-60"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          color: "var(--motehalo-text-primary)",
          border: "1px solid var(--motehalo-border)",
        }}
      />
      <span style={{ color: "var(--motehalo-text-tertiary)" }}>{suffix}</span>
    </div>
  </div>
);
