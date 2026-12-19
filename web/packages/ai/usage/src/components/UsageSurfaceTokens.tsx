import React, { useCallback, useRef, useState } from "react";

/**
 * 独立用量统计窗口的局部低饱和视觉变量。
 * 派生自全局 --motehalo-* 语义变量，在浅色与深色主题下自动协调，不污染全局设计令牌。
 */
export const UsageThemeStyle = {
  "--usage-canvas": "color-mix(in srgb, var(--motehalo-surface) 88%, var(--motehalo-app-bg))",
  "--usage-card-bg": "var(--motehalo-surface)",
  "--usage-card-border": "color-mix(in srgb, var(--motehalo-border) 84%, transparent)",
  "--usage-primary": "color-mix(in srgb, var(--motehalo-accent) 72%, #64748b)",
  "--usage-primary-soft": "color-mix(in srgb, var(--usage-primary) 11%, var(--motehalo-surface))",
  "--usage-metric-bg":
    "linear-gradient(155deg, color-mix(in srgb, var(--usage-primary) 4.8%, var(--motehalo-surface)), var(--motehalo-surface) 70%)",
  "--usage-success-fill": "color-mix(in srgb, var(--motehalo-success) 72%, #64748b)",
  "--usage-success-text": "color-mix(in srgb, var(--motehalo-success) 78%, var(--motehalo-text-primary))",
  "--usage-danger-fill": "color-mix(in srgb, #e55353 84%, var(--motehalo-danger))",
  "--usage-danger-text": "color-mix(in srgb, var(--motehalo-danger) 78%, var(--motehalo-text-primary))",
  "--usage-cell-empty": "color-mix(in srgb, var(--motehalo-surface-subtle) 86%, var(--motehalo-border))",
  "--usage-pill-track": "color-mix(in srgb, var(--motehalo-surface-subtle) 70%, transparent)",
  "--usage-pill-active": "var(--motehalo-surface)",
} as React.CSSProperties;

/** 将大请求数格式化为紧凑形式（如 3.29K），千以下保持精确整数。 */
export function formatCompactCount(val: number | null | undefined): string {
  if (val == null || !Number.isFinite(val)) return "-";
  const abs = Math.abs(val);
  if (abs >= 1e9) return `${(val / 1e9).toFixed(2)}B`;
  if (abs >= 1e6) return `${(val / 1e6).toFixed(abs >= 1e8 ? 1 : 2)}M`;
  if (abs >= 1e3) return `${(val / 1e3).toFixed(abs >= 1e5 ? 0 : abs >= 1e4 ? 1 : 2)}K`;
  return String(Math.round(val));
}

export interface HoverTipState {
  readonly text: string;
  readonly subtext?: string;
  readonly x: number;
  readonly y: number;
  readonly containerWidth: number;
}

/**
 * 在相对定位卡片容器内提供零延迟悬浮提示状态，避免原生 title 延迟与样式割裂。
 */
export function useUsageHoverTip() {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const [tip, setTip] = useState<HoverTipState | null>(null);

  const showTip = useCallback((el: Element, text: string, subtext?: string) => {
    const host = containerRef.current;
    if (!host) return;
    const hostRect = host.getBoundingClientRect();
    const rect = el.getBoundingClientRect();
    setTip({
      text,
      subtext,
      x: rect.left - hostRect.left + rect.width / 2,
      y: rect.top - hostRect.top,
      containerWidth: hostRect.width,
    });
  }, []);

  const hideTip = useCallback(() => setTip(null), []);

  return { containerRef, tip, showTip, hideTip };
}

export const UsageHoverTooltip: React.FC<{ readonly tip: HoverTipState | null }> = ({ tip }) => {
  if (!tip) return null;
  const halfEst = 110;
  const clampedX =
    tip.containerWidth > halfEst * 2
      ? Math.max(halfEst, Math.min(tip.containerWidth - halfEst, tip.x))
      : tip.x;
  const placeBelow = tip.y < 44;

  return (
    <div
      role="tooltip"
      className="pointer-events-none absolute z-30 whitespace-nowrap rounded-[9px] px-2.5 py-1.5 text-[11.5px] leading-snug tabular-nums"
      style={{
        left: clampedX,
        top: placeBelow ? tip.y + 22 : tip.y - 8,
        transform: placeBelow ? "translate(-50%, 0)" : "translate(-50%, -100%)",
        backgroundColor: "var(--motehalo-tooltip-card-bg, var(--motehalo-surface))",
        color: "var(--motehalo-text-primary)",
        border: "1px solid var(--motehalo-tooltip-card-border, var(--motehalo-border))",
        boxShadow: "var(--motehalo-tooltip-card-shadow, var(--motehalo-shadow-float))",
      }}
    >
      <div className="font-medium">{tip.text}</div>
      {tip.subtext && (
        <div className="mt-0.5 text-[10.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
          {tip.subtext}
        </div>
      )}
    </div>
  );
};
