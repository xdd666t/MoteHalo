import React from "react";
import { AlertTriangle, CheckCircle2, Info } from "lucide-react";
import { cn } from "./cn";

export type MoteHaloInlineFeedbackTone = "danger" | "warning" | "info" | "success";

export interface MoteHaloInlineFeedbackProps {
  readonly message?: string | null;
  readonly tone?: MoteHaloInlineFeedbackTone;
  readonly testId?: string;
  readonly slotTestId?: string;
  readonly align?: "start" | "end";
  readonly title?: string;
  readonly className?: string;
}

const TONE_STYLE: Record<MoteHaloInlineFeedbackTone, React.CSSProperties> = {
  danger: {
    backgroundColor: "var(--motehalo-danger-soft)",
    border: "1px solid color-mix(in srgb, var(--motehalo-danger) 24%, transparent)",
    color: "var(--motehalo-danger-text)",
  },
  warning: {
    backgroundColor: "var(--motehalo-warning-soft, rgba(217, 119, 6, 0.1))",
    border: "1px solid color-mix(in srgb, var(--motehalo-warning) 28%, transparent)",
    color: "var(--motehalo-warning-text)",
  },
  info: {
    backgroundColor: "var(--motehalo-accent-soft)",
    border: "1px solid color-mix(in srgb, var(--motehalo-accent) 24%, transparent)",
    color: "var(--motehalo-accent-text)",
  },
  success: {
    backgroundColor: "var(--motehalo-success-soft)",
    border: "1px solid color-mix(in srgb, var(--motehalo-success) 24%, transparent)",
    color: "var(--motehalo-success-text)",
  },
};

/**
 * 零位移单行内联反馈槽：
 * 专用于操作按钮右侧或弹窗底栏左侧，固定占位高度（min-h-8）且单行截断，
 * 无论消息显隐都不会导致弹窗高度跳动或相邻控件错位。
 */
export const MoteHaloInlineFeedback: React.FC<MoteHaloInlineFeedbackProps> = ({
  message,
  tone = "danger",
  testId,
  slotTestId,
  align = "start",
  title,
  className,
}) => {
  const trimmed = message?.trim() ?? "";
  const icon =
    tone === "success" ? (
      <CheckCircle2 size={12.5} className="shrink-0" />
    ) : tone === "info" ? (
      <Info size={12.5} className="shrink-0" />
    ) : (
      <AlertTriangle size={12.5} className="shrink-0" />
    );

  return (
    <div
      data-testid={slotTestId}
      className={cn(
        "flex min-h-8 min-w-0 flex-1 items-center",
        align === "end" ? "justify-end" : "justify-start",
        className,
      )}
    >
      {trimmed ? (
        <div
          data-testid={testId}
          role={tone === "danger" ? "alert" : "status"}
          title={title ?? trimmed}
          className="motehalo-animate-fade inline-flex max-w-full items-center gap-1.5 rounded-[8px] px-2.5 py-1 text-[11px] font-medium leading-4"
          style={TONE_STYLE[tone]}
        >
          {icon}
          <span className="truncate">{trimmed}</span>
        </div>
      ) : null}
    </div>
  );
};
